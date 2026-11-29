# -*- coding: utf-8 -*-
import json
from contextlib import redirect_stdout
from copy import deepcopy
import io
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'zmf-backend'))
import wallpaper_spec as ws
import rating_feedback
import server
import daily_generator


def load_hub():
    text = (ROOT / 'handraw-skill/gallery/zmf-data.js').read_text(encoding='utf-8')
    hub = json.loads(text[text.index('{'):text.rindex('}') + 1])
    hub['POOL_REVISION'] = 'test-revision'
    return hub


class WallpaperSpecTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.hub = load_hub()
        cls.profile = ROOT / 'evidence/real-samples-20261128/model_profile.json'
        cls.profile_v2 = ROOT / 'evidence/real-samples-20261128/model_profile_v2.json'
        cls.recipe = next(q for q in cls.hub['RECIPES']
                          if q['auto'] and not ws.is_blocked_style(q['style']))

    def spec(self):
        return ws.spec_from_recipe(self.hub, self.recipe, self.recipe['themes'][0], self.profile)

    def rich_spec(self):
        spec = self.spec()
        spec.update(
            hero_appearance='红袍人物居于画面中心，衣摆层叠，金色纹样沿领袖与袖口展开，发冠轮廓清晰，衣料转折与远近层次分明，面部朝向画面右前方，整体形成鲜明而稳定的人物剪影',
            hero_action='抬手望向云海',
            hero_relation='人物与天梯形成纵向引导',
            supporting_environment=['云海', '远处宫阙'],
        )
        return spec

    def test_natural_prompt_budget(self):
        result = ws.compile_wallpaper_spec(self.rich_spec(), self.hub, self.profile)
        self.assertLessEqual(result['prompt_chars'], ws.CONFIG['max_prompt_chars'])
        self.assertGreaterEqual(result['ratios']['subject'], ws.CONFIG['subject_min_ratio'])
        self.assertLessEqual(result['ratios']['environment'], ws.CONFIG['environment_max_ratio'])
        self.assertIn('唯一视觉焦点', result['prompt'])
        self.assertNotIn('画面没有', result['prompt'])

    def test_bbox_budget_and_centralized_coordinates(self):
        result = ws.compile_wallpaper_spec(self.rich_spec(), self.hub, self.profile, output_mode='bbox')
        layout = result['layout']
        self.assertLessEqual(result['prompt_chars'], ws.CONFIG['max_prompt_chars'])
        self.assertGreaterEqual(result['ratios']['subject'], ws.CONFIG['subject_min_ratio'])
        self.assertLessEqual(result['ratios']['environment'], ws.CONFIG['environment_max_ratio'])
        self.assertEqual(layout['bbox_coord_space'], 'abs_centralized')
        self.assertEqual(layout['bbox_format'], 'yxyx')
        y1, x1, y2, x2 = layout['items'][0]['bbox']
        width, height = ws.CONFIG['bbox_canvas']
        self.assertTrue(-width / 2 <= x1 < x2 <= width / 2)
        self.assertTrue(-height / 2 <= y1 < y2 <= height / 2)
        self.assertLess(x1, 0)
        self.assertGreater(x2, 0)
        self.assertLess(y1, 0)
        self.assertGreater(y2, 0)

    def test_missing_subject_is_rejected(self):
        spec = self.rich_spec()
        spec.pop('hero_subject')
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(caught.exception.code, 'missing_fields')
        self.assertEqual(caught.exception.field, 'hero_subject')

    def test_source_asset_ids_are_required(self):
        spec = self.rich_spec()
        spec['source_asset_ids'] = []
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(caught.exception.field, 'source_asset_ids')

    def test_negative_condition_is_rejected(self):
        spec = self.rich_spec()
        spec['conditional_avoid'] = ['不要新增人物']
        with self.assertRaises(ws.SpecError):
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)

    def test_environment_budget_and_clipping(self):
        spec = self.rich_spec()
        spec['supporting_environment'] = ['远山', '云雾', '栈桥', '亭台']
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(caught.exception.field, 'supporting_environment')
        spec['supporting_environment'] = [
            '云海与远处宫阙层层铺展，山势回环，亭台隐现，雾气沿石阶流动，整体保持低对比远景' * 2,
            '山门与回廊向透视灭点延伸，两侧松柏形成框架，檐角被薄雾柔化并沉入远景' * 2,
        ]
        result = ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(result['spec']['supporting_environment'], [])
        self.assertLessEqual(result['ratios']['environment'], ws.CONFIG['environment_max_ratio'])

    def test_short_appearance_requires_migration(self):
        spec = self.rich_spec()
        spec['hero_appearance'] = '人物'
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(caught.exception.code, 'budget_conflict')
        self.assertEqual(caught.exception.source_ids, spec['source_asset_ids'])

    def test_unknown_id_is_rejected(self):
        spec = self.rich_spec()
        spec['layout_id'] = 'LR-NOT-REAL'
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(caught.exception.field, 'layout_id')

    def test_version_contract_is_enforced(self):
        spec = self.rich_spec()
        spec['source_data_hash'] = '0' * 64
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_wallpaper_spec(spec, self.hub, self.profile)
        self.assertEqual(caught.exception.field, 'source_data_hash')

    def test_legacy_prompt_bypass_is_closed(self):
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_request({'legacy_prompt': True, 'prompt': '旧提示词'}, self.hub, self.profile)
        self.assertEqual(caught.exception.code, 'migration_review_required')
        self.assertEqual(caught.exception.field, 'legacy_prompt')

    def test_unstructured_old_text_requires_migration(self):
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_request({'prompt': '一位红袍人物站在云海前'}, self.hub, self.profile)
        self.assertEqual(caught.exception.code, 'migration_review_required')

    def test_recipe_short_theme_requires_migration(self):
        with self.assertRaises(ws.SpecError) as caught:
            ws.compile_request({
                'prompt': self.recipe['themes'][0], 'recipe': self.recipe['id'],
                'pool_revision': self.hub['POOL_REVISION'],
            }, self.hub, self.profile)
        self.assertEqual(caught.exception.code, 'migration_review_required')
        self.assertEqual(caught.exception.field, 'hero_subject')

    def test_legacy_lamp_lock_is_normalized(self):
        hub = deepcopy(self.hub)
        color_id = self.recipe['color']
        hub['LAMP'][color_id] = ['暖光落在主体边缘，远景保持冷暗', '', '', '', '新增无关光源']
        spec = self.rich_spec()
        spec['lamp'] = None
        spec['source_data_hash'] = ws.source_data_hash(hub)
        result = ws.compile_wallpaper_spec(spec, hub, self.profile)
        self.assertEqual(result['spec']['lamp'][0], '暖光落在主体边缘,远景保持冷暗')
        self.assertEqual(result['spec']['lamp'][1:], ['环境光服从上述明暗分布', '暗部延续上述明暗关系'])

    def test_r4_legacy_lamp_recipe_compiles_with_structured_fields(self):
        recipe = next(q for q in self.hub['RECIPES'] if q['id'] == 'ZR4-010')
        result = ws.compile_request({
            'prompt': self.rich_spec()['hero_appearance'],
            'recipe': recipe['id'],
            'pool_revision': self.hub['POOL_REVISION'],
            'hero_subject': '浪脊托起的巨大龙形主体，腹侧与浪尖接受金白光',
            'hero_action': '龙形主体沿浪脊向前游动，长尾形成横向引导',
            'hero_relation': '龙形主体占据画面中心，浪谷与远处楼群退居远景',
            'visual_hook': '金白浪尖与龙形腹侧形成连续而清晰的亮边',
        }, self.hub, self.profile)
        self.assertEqual(len(result['spec']['lamp']), 3)
        self.assertTrue(all(result['spec']['lamp']))
        self.assertGreaterEqual(result['ratios']['subject'], ws.CONFIG['subject_min_ratio'])

    def test_positive_traits_keep_affirmative_clauses(self):
        value = '近瓦用错列短线和硬棱，远云用宽软面，檐底不补满装饰；人物不额外环绕长带。'
        self.assertEqual(ws.positive_traits(value), '近瓦用错列短线和硬棱；远云用宽软面')

    def test_r4_123_mixed_trait_clauses_compile(self):
        recipe = next(q for q in self.hub['RECIPES'] if q['id'] == 'ZR4-123')
        self.assertEqual(ws._style(self.hub, recipe['style']), '近瓦用错列短线和硬棱；远云用宽软面')
        result = ws.compile_request({
            'prompt': max(recipe['themes'], key=len),
            'recipe': recipe['id'],
            'pool_revision': self.hub['POOL_REVISION'],
            'hero_subject': '守檐人坐在柱脚，身旁的瓦坡通向云谷',
            'hero_action': '守檐人静坐柱脚晾鞋，身体朝向左侧瓦坡',
            'hero_relation': '人物位于檐下近景，云谷在左侧远处展开',
            'visual_hook': '斜瓦硬棱与云面宽软面形成清晰材质对照',
        }, self.hub, self.profile)
        self.assertIn('近瓦用错列短线和硬棱', result['prompt'])
        self.assertIn('远云用宽软面', result['prompt'])
        self.assertNotIn('不补满', result['prompt'])
        self.assertNotIn('不额外', result['prompt'])

    def test_same_spec_has_identical_hash_across_entries(self):
        spec = self.rich_spec()
        direct = ws.compile_request({'spec': spec}, self.hub, self.profile)
        body = {key: value for key, value in spec.items()
                if key not in ('model_profile_hash', 'source_data_hash')}
        body.update(prompt=spec['hero_appearance'], recipe=spec['recipe_id'])
        normalized = ws.compile_request(body, self.hub, self.profile)
        self.assertEqual(direct['prompt'], normalized['prompt'])
        self.assertEqual(ws.sha256_json(direct['spec']), ws.sha256_json(normalized['spec']))

    def test_semantic_dedup_and_quota(self):
        row = self.rich_spec()
        row.update(id='A', theme_id='T', source_asset_ids=['S1', 'S2'])
        report = ws.dedup_report([row, dict(row, id='B')])
        self.assertEqual(report['accepted'], 0)
        self.assertEqual(len(report['rejected']), 2)
        self.assertEqual(report['source_counts'], {'S1': 2, 'S2': 2})

    def test_theme_source_and_action_quotas(self):
        rows = []
        for index in range(5):
            row = self.rich_spec()
            row.update(id='S%d' % index, theme_id='T%d' % index,
                       source_asset_ids=['SHARED'], visual_hook='钩子%d' % index)
            rows.append(row)
        report = ws.dedup_report(rows)
        self.assertEqual(report['accepted'], 0)
        self.assertTrue(all('同源素材超过 4 条' in row['reasons'] for row in report['rejected']))

        rows = []
        for index in range(3):
            row = self.rich_spec()
            row.update(id='T%d' % index, theme_id='SHARED', source_asset_ids=['S%d' % index])
            rows.append(row)
        self.assertEqual(ws.dedup_report(rows)['accepted'], 0)

        rows = []
        for index in range(4):
            row = self.rich_spec()
            row.update(id='A%d' % index, theme_id='T%d' % index, source_asset_ids=['S%d' % index],
                       visual_hook='钩子%d' % index)
            rows.append(row)
        self.assertEqual(ws.dedup_report(rows)['accepted'], 0)

    def test_server_wrapper_and_negative_injection(self):
        spec = self.rich_spec()
        spec['hero_subject'] = '两位女侠'
        with patch.object(server, 'current_catalog', return_value=self.hub), \
                patch.object(server, 'MODEL_PROFILE', str(self.profile)):
            prompt, meta = server.compile_generation_prompt({'spec': spec})
        expected = ws.compile_wallpaper_spec(spec, self.hub, self.profile)['prompt']
        self.assertEqual(prompt, expected)
        graph = {'26': {'class_type': 'CLIPTextEncode', 'inputs': {'text': 'old negative'}}}
        server.inject_compiled_negative(graph, meta)
        self.assertEqual(graph['26']['inputs']['text'], meta['negative_prompt'])
        self.assertNotIn('multiple characters', graph['26']['inputs']['text'])
        self.assertNotIn('mature woman', graph['26']['inputs']['text'])

    def test_v2_graph_builder_uses_v2_profile_and_guard(self):
        spec = self.rich_spec()
        spec['model_profile_hash'] = ws.model_profile_hash(self.profile_v2)
        graph, meta, parameters = server.build_v2_generation_graph({
            'spec': spec, 'tag': 'TEST', 'moss_seed': 123,
            'krea2_seed': 456, 'krea2_start_at_step': 4,
        }, self.hub)
        self.assertEqual(meta['spec']['model_profile_hash'], ws.model_profile_hash(self.profile_v2))
        expected_prompt = ws.compile_wallpaper_spec(spec, self.hub, self.profile_v2)['prompt']
        self.assertEqual(graph['76']['inputs']['value'], expected_prompt)
        self.assertEqual(graph['16']['inputs']['seed'], 123)
        self.assertEqual(graph['276']['inputs']['noise_seed'], 456)
        self.assertEqual(graph['276']['inputs']['start_at_step'], 4)
        self.assertEqual(graph['26']['inputs']['text'], meta['negative_prompt'])
        self.assertEqual(graph['437']['inputs']['filename_prefix'], 'ZMF_V2_TEST_M1')
        self.assertEqual(graph['407']['inputs']['filename_prefix'], 'ZMF_V2_TEST_M2')
        self.assertEqual(parameters['moss_seed'], 123)

    def test_v2_graph_builder_rejects_invalid_seed(self):
        spec = self.rich_spec()
        spec['model_profile_hash'] = ws.model_profile_hash(self.profile_v2)
        with self.assertRaises(server.workflow_v2.WorkflowGuardError):
            server.build_v2_generation_graph({'spec': spec, 'moss_seed': -1}, self.hub)

    def test_assembled_spec_recompiles_against_active_catalog(self):
        status, response = server.recipe_response(
            self.hub, set(), '/api/assemble',
            {'recipe': self.recipe['id'], 'theme': self.rich_spec()['hero_appearance'], 'automatic': True},
        )
        self.assertEqual(status, 200)
        compile_hub = server.active_catalog(self.hub, set())
        with patch.object(server, 'current_catalog', return_value=compile_hub), \
                patch.object(server, 'MODEL_PROFILE', str(self.profile)):
            prompt, meta = server.compile_generation_prompt({'spec': response['spec']})
        self.assertEqual(prompt, response['prompt'])
        self.assertEqual(meta['spec']['source_data_hash'], response['spec']['source_data_hash'])

    def test_startup_contract_audit(self):
        output = io.StringIO()
        with patch.object(server, 'current_catalog', return_value=self.hub), \
                patch.object(server, 'MODEL_PROFILE', str(self.profile)), redirect_stdout(output):
            server.print_startup_contract()
        line = output.getvalue().strip()
        self.assertTrue(line.startswith('[contract] '))
        audit = json.loads(line[len('[contract] '):])
        self.assertEqual(audit['compiler_version'], ws.COMPILER_VERSION)
        self.assertEqual(audit['schema_version'], ws.SCHEMA_VERSION)
        self.assertEqual(set(audit['sources']), {'hub', 'model_profile', 'compiler_config',
                                                 'schema', 'version', 'model_capabilities'})

    def test_daily_catalog_uses_compiled_negative_and_schema(self):
        appearance = self.rich_spec()['hero_appearance']
        plan = {'items': [{
            'id': 'D1', 'recipe': self.recipe['id'], 'theme': appearance,
            **{field: self.rich_spec()[field] for field in ws.RECIPE_REQUIRED_FIELDS},
        }]}

        def fake_api(route, body=None):
            self.assertEqual(route, '/api/compile')
            with patch.object(server, 'current_catalog', return_value=self.hub), \
                    patch.object(server, 'MODEL_PROFILE', str(self.profile)):
                prompt, meta = server.compile_generation_prompt(body)
            return {'ok': True, 'prompt': prompt, **meta}

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            plan_path = root / 'plan.json'
            plan_path.write_text(json.dumps(plan, ensure_ascii=False), encoding='utf-8')
            with patch.object(daily_generator, 'load_catalog', return_value=self.hub), \
                    patch.object(daily_generator, 'api', side_effect=fake_api):
                catalog, _ = daily_generator.build(plan_path, root / 'out')
        self.assertEqual(catalog['schema_version'], ws.SCHEMA_VERSION)
        record = catalog['records'][0]
        expected_negative, _ = ws.negative_prompt_for_spec(record['spec'], hub=self.hub)
        self.assertEqual(record['negative_prompt'], expected_negative)
        self.assertIn('text', record['negative_prompt'])
        self.assertIn('watermark', record['negative_prompt'])

    def test_conditional_negative_keeps_text_and_watermark(self):
        spec = self.rich_spec()
        spec['hero_subject'] = '两位女侠'
        negative, removed = ws.negative_prompt_for_spec(spec, hub=self.hub)
        self.assertNotIn('multiple characters', negative)
        self.assertNotIn('mature woman', negative)
        self.assertNotIn('cluttered background', negative)
        self.assertIn('text', negative)
        self.assertIn('watermark', negative)
        self.assertIn('multiple characters', removed)
        self.assertIn('mature woman', removed)

    def test_graph_negative_sanitizer_always_keeps_text_and_watermark(self):
        graph = {'1': {'class_type': 'CLIPTextEncode', 'inputs': {'text':
                 '2D anime, multiple characters, mature woman, cluttered background'}}}
        ws.sanitize_graph_negatives(graph)
        text = graph['1']['inputs']['text']
        self.assertIn('multiple characters', text)
        self.assertIn('mature woman', text)
        self.assertIn('cluttered background', text)
        self.assertIn('text', text)
        self.assertIn('watermark', text)


class FeedbackTests(unittest.TestCase):
    def test_human_selection_is_separate_from_automatic_verdict(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            out = root / 'out'
            out.mkdir()
            for name in ('a.png', 'b.png'):
                (out / name).write_bytes(b'fake')
            manifest = root / 'manifest.json'
            manifest.write_text(json.dumps({'batches': [{'prompts': [{'images': [
                {'file': 'a.png', 'mode': 'MOSS'}, {'file': 'b.png', 'mode': 'Krea2'}]}]}]}), encoding='utf-8')
            mapping = root / '人物挑片映射.json'
            mapping.write_text(json.dumps({
                'a.png': {'recipe': 'R1', 'group': 'G1', 'stage': 'MOSS'},
                'b.png': {'recipe': 'R1', 'group': 'G1', 'stage': 'Krea2'},
            }), encoding='utf-8')
            hub = {'RECIPES': [{'id': 'R1', 'style': 'S1', 'color': 'C1',
                                'layout': 'L1', 'series': 'SC1'}]}
            result = rating_feedback.view(root, manifest, out, hub, lambda fn: True,
                                          {'file': 'a.png', 'selection': 'selected'})
            self.assertEqual(result['human']['counts']['selected'], 1)
            self.assertEqual(result['human']['dimensions']['bystyle']['S1']['selection_rate'], 1.0)
            self.assertFalse(result['visual_constraint_check']['selected'])
            self.assertFalse(result['prompt_precheck']['selected'])
            self.assertEqual(result['ratings']['b.png'], 0)
            self.assertNotIn('未评为1', result['rule'])
            self.assertEqual(rating_feedback.REJECTION_REASONS, set(ws.REJECTION_REASONS))


if __name__ == '__main__':
    unittest.main()

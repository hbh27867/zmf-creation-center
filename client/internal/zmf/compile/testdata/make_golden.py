from copy import deepcopy
import hashlib
import json
from pathlib import Path
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[5]
BACKEND = ROOT / 'zmf-source-repo' / 'zmf-backend'
sys.path.insert(0, str(BACKEND))
import wallpaper_spec as ws
import server as gallery_server

HUB = {
    'STYLES': [{'number': 'ST-TEST', 'traits': '工笔线条；平面色块；创作备注：不使用'}],
    'COLORS': [{'id': 'C-TEST', 'name_zh': '测试青金'}],
    'LAYOUTS': [{'id': 'L-TEST', 'mechanism': '主体居左，右侧留白，远景沿中轴收敛'}],
    'SCENES': [{'id': 'R-TEST'}],
    'LAMP': {'C-TEST': ['左侧暖光', '冷色环境漫射', '暗部占三成']},
    'COMPGUIDE': {'L-TEST': '主体居左，右侧留白'},
    'RECIPES': [{'id': 'R-TEST', 'series': '测试主题', 'style': 'ST-TEST', 'color': 'C-TEST',
                 'layout': 'L-TEST', 'title': '青衣女子', 'source': 'BV1TEST00001/s00',
                 'sources': ['BV1TEST00001/s00'], 'auto': True}],
    'POOL_REVISION': 'abcdef0123456789',
    'EXTRA': {'text': '<tag>&\u2028', 'floats': [1.0, 1e20, 1e-5]},
}
PROFILE = {'model': 'MOSS', 'steps': 4, 'cfg': 1.0}
PROFILE_DIR = tempfile.TemporaryDirectory()
PROFILE_PATH = Path(PROFILE_DIR.name) / 'model_profile.json'
PROFILE_PATH.write_text(json.dumps(PROFILE, ensure_ascii=False), encoding='utf-8')
MODEL_HASH = ws.sha256_json(PROFILE)
SOURCE_HASH = ws.source_data_hash(HUB)


def base_spec():
    return {
        'theme_id': '测试主题', 'hero_subject': '青衣女子', 'hero_appearance': '月白襦裙，手持白玉盏',
        'hero_action': '倚栏望月', 'hero_relation': '主体与月色形成稳定重心', 'focal_scale': 62.5,
        'focal_position': 'left', 'visual_hook': '白玉盏沿边缘泛起一圈金色微光',
        'layout_id': 'L-TEST', 'color_id': 'C-TEST', 'lamp': None, 'style_id': 'ST-TEST',
        'quiet_zone': 'right', 'supporting_environment': [], 'conditional_avoid': [],
        'recipe_id': 'R-TEST', 'pool_revision': HUB['POOL_REVISION'], 'compiler_version': ws.COMPILER_VERSION,
        'model_profile_hash': MODEL_HASH, 'source_data_hash': SOURCE_HASH,
        'source_asset_ids': ['BV1TEST00001/s00'],
    }


cases = []


def add_compile(name, mutate=None, mode=None):
    value = base_spec()
    if mutate:
        mutate(value)
    try:
        cases.append({'name': name, 'input': value, 'output_mode': mode,
                      'expected': ws.compile_wallpaper_spec(value, HUB, output_mode=mode)})
    except ws.SpecError as exc:
        cases.append({'name': name, 'input': value, 'output_mode': mode,
                      'error': {'message': str(exc), 'code': exc.code, 'field': exc.field,
                                'source_ids': exc.source_ids}})


add_compile('natural_default')
add_compile('natural_nfkc', lambda s: s.update(hero_subject='　青衣　女子　', hero_appearance='月白襦裙，　手持白玉盏'))
add_compile('natural_conditions', lambda s: s.update(conditional_avoid=['人物轮廓保持完整', '衣纹层次清晰'],
                                                      supporting_environment=['远处宫灯', '薄雾']))
add_compile('bbox_group', lambda s: s.update(hero_subject='双人', focal_position='right_bottom', focal_scale=55,
                                             supporting_environment=['远处宫灯', '薄雾'], output_mode='bbox'), 'bbox')
add_compile('negative_semantics', lambda s: s.update(hero_action='不要走动'))
add_compile('missing_field', lambda s: s.pop('hero_appearance'))
add_compile('bad_pool', lambda s: s.update(pool_revision='wrong'))
add_compile('budget_conflict', lambda s: s.update(hero_subject='山', hero_appearance='山',
                                                  hero_action='静立', hero_relation='山与山',
                                                  visual_hook='山', supporting_environment=['远山'] * 3))

request_cases = []
for name, body in [
    ('request_spec', {'spec': base_spec()}),
    ('request_legacy_rejected', {'prompt': '旧提示词', 'legacy_prompt': True}),
    ('request_migration_required', {'prompt': '旧提示词', 'recipe': 'R-TEST'}),
    ('request_recipe', {'prompt': '月下凭栏的佳人', 'recipe': 'R-TEST',
                        'hero_subject': '青衣女子', 'hero_action': '倚栏望月',
                        'hero_relation': '主体与月色形成稳定重心', 'visual_hook': '白玉盏微光'}),
]:
    try:
        request_cases.append({'name': name, 'input': body,
                              'expected': ws.compile_request(body, HUB, PROFILE_PATH)})
    except ws.SpecError as exc:
        request_cases.append({'name': name, 'input': body,
                              'error': {'message': str(exc), 'code': exc.code, 'field': exc.field,
                                        'source_ids': exc.source_ids}})

rows = []
for index in range(5):
    value = base_spec()
    value['id'] = f'row-{index}'
    value['hero_action'] = '静立' if index < 4 else '凭栏'
    value['visual_hook'] = '相同钩子' if index < 2 else f'钩子{index}'
    rows.append(value)
rows[4]['source_asset_ids'] = ['BV1TEST00002/s00']

golden = {
    'oracle_sha256': hashlib.sha256((BACKEND / 'wallpaper_spec.py').read_bytes()).hexdigest(),
    'config_sha256': hashlib.sha256((BACKEND / 'wallpaper_spec_config.json').read_bytes()).hexdigest(),
    'hub': HUB, 'profile': PROFILE, 'compile_cases': cases, 'request_cases': request_cases,
    'dedup': {'input': rows, 'expected': ws.dedup_report(rows)},
    'canonical': {'input': HUB['EXTRA'], 'expected': ws.canonical_json(HUB['EXTRA'])},
    'active_catalog': {'denied': ['BV1TEST00001/s00'],
                       'revision_canonical': json.dumps([HUB, ['BV1TEST00001/s00']], sort_keys=True, ensure_ascii=True),
                       'expected': gallery_server.active_catalog(HUB, {'BV1TEST00001/s00'})},
}
output = Path(__file__).with_name('golden.json')
output.write_text(json.dumps(golden, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
print(output)

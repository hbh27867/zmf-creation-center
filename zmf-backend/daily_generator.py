# -*- coding: utf-8 -*-
"""Compiler-first ZMF daily catalog builder; generation is opt-in with --run."""
import argparse
from datetime import datetime
import hashlib
import json
from pathlib import Path
import sys
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'zmf-backend'))
import wallpaper_spec as ws

GALLERY = 'http://127.0.0.1:8191'


def api(route, body=None):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode('utf-8')
    request = urllib.request.Request(GALLERY + route, data=data, headers={'Content-Type': 'application/json'})
    with urllib.request.urlopen(request, timeout=60) as response:
        return json.loads(response.read().decode('utf-8'))


def load_catalog():
    text = api('/handraw/gallery/zmf-data.js')
    return json.JSONDecoder().raw_decode(text[text.index('{'):])[0]


def atomic_json(path, value):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(path.suffix + '.tmp')
    tmp.write_text(json.dumps(value, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    tmp.replace(path)


def build(plan_path, output_dir):
    plan = json.loads(Path(plan_path).read_text(encoding='utf-8-sig'))
    if not isinstance(plan, dict) or not isinstance(plan.get('items'), list) or not plan['items']:
        raise ValueError('计划必须是包含非空 items 的 JSON 对象')
    hub = load_catalog()
    recipes = {q['id']: q for q in hub['RECIPES'] if q.get('auto')}
    compiled = []
    for index, item in enumerate(plan['items']):
        if not isinstance(item, dict) or not isinstance(item.get('id'), str) or not item['id']:
            raise ValueError(f'第 {index + 1} 项缺少有效 id')
        recipe_id = item.get('recipe')
        if recipe_id not in recipes:
            raise ValueError(f"{item['id']} 配方不存在、已暂停或已移出生产池：{recipe_id}")
        theme = item.get('theme') or item.get('prompt')
        if not isinstance(theme, str) or not theme.strip():
            raise ValueError(f"{item['id']} 缺少 theme")
        body = {
            'prompt': theme, 'recipe': recipe_id, 'pool_revision': hub['POOL_REVISION'],
            'source_asset_id': item.get('source_asset_id', recipes[recipe_id].get('source', '')),
            'theme_id': item.get('theme_id', recipes[recipe_id].get('series', recipe_id)),
        }
        for field in ws.REQUEST_FIELDS:
            if field in item:
                body[field] = item[field]
        result = api('/api/compile', body)
        if not result.get('ok'):
            raise ValueError(f"{item['id']} 编译失败")
        spec = result['spec']
        spec.update({'id': item['id'], 'theme_id': item.get('theme_id', recipes[recipe_id].get('series', recipe_id)),
                     'source_asset_id': item.get('source_asset_id', recipes[recipe_id].get('source', ''))})
        seed = item.get('seed', 20261128 + index)
        if type(seed) is not int or not 0 <= seed < 2**63:
            raise ValueError(f"{item['id']} seed 无效")
        compiled.append({
            'id': item['id'], 'theme': theme, 'recipe': recipe_id,
            'source': recipes[recipe_id].get('source', ''), 'prompt': result['prompt'],
            'prompt_sha256': hashlib.sha256(result['prompt'].encode('utf-8')).hexdigest(),
            'negative_prompt': result['negative_prompt'],
            'seed': seed, 'spec': spec, 'pool_revision': hub['POOL_REVISION'],
            'compiler_version': result['compiler_version'],
            'model_profile_hash': spec['model_profile_hash'],
            'source_data_hash': spec['source_data_hash'],
            'prompt_precheck': {'reviewer_type': 'automatic', 'pass': True, 'selected': False},
            'visual_constraint_check': {'reviewer_type': 'automatic_vision', 'selected': False},
            'human_gallery_selection': {'reviewer_type': 'human', 'selection': None, 'selected': False},
        })
    report = ws.dedup_report([x['spec'] for x in compiled])
    rejected = {x['index'] for x in report['rejected']}
    records = [x for i, x in enumerate(compiled) if i not in rejected]
    output_dir = Path(output_dir)
    catalog = {'schema_version': ws.SCHEMA_VERSION, 'created_at': datetime.now().astimezone().isoformat(timespec='seconds'),
               'pool_revision': hub['POOL_REVISION'], 'compiler_version': ws.COMPILER_VERSION,
               'model_profile_hash': ws.model_profile_hash(ROOT / 'evidence/real-samples-20261128/model_profile.json'),
               'records': records, 'dedup_report': report}
    atomic_json(output_dir / 'catalog.json', catalog)
    atomic_json(output_dir / 'dedup_report.json', report)
    return catalog, hub


def run(catalog, hub, output_dir, max_groups):
    ledger_path = Path(output_dir) / 'ledger.json'
    ledger = json.loads(ledger_path.read_text(encoding='utf-8')) if ledger_path.exists() else []
    done = {x['id'] for x in ledger if x.get('state') in ('accepted', 'done')}
    for row in catalog['records']:
        if len(done) >= max_groups:
            break
        if row['id'] in done:
            continue
        tag = 'DAILY_' + row['id']
        entry = {'id': row['id'], 'state': 'submitting', 'tag': tag, 'seed': row['seed'],
                 'prompt_sha256': row['prompt_sha256'], 'spec': row['spec']}
        ledger.append(entry)
        atomic_json(ledger_path, ledger)
        result = api('/api/generate_dual', {'spec': row['spec'], 'recipe': row['recipe'],
                     'pool_revision': hub['POOL_REVISION'], 'tag': tag, 'seed': row['seed']})
        if not result.get('ok') or not result.get('prompt_id'):
            entry['state'] = 'review'
            atomic_json(ledger_path, ledger)
            raise ValueError(f"{row['id']} 未取得任务回执，停止且不重提")
        entry.update(state='accepted', prompt_id=result['prompt_id'])
        done.add(row['id'])
        atomic_json(ledger_path, ledger)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('plan', type=Path)
    parser.add_argument('--output', type=Path, default=ROOT / 'daily_output')
    parser.add_argument('--run', action='store_true')
    parser.add_argument('--max-groups', type=int, default=60)
    args = parser.parse_args()
    if not 1 <= args.max_groups <= 300:
        parser.error('--max-groups 须为 1–300')
    catalog, hub = build(args.plan, args.output)
    print(json.dumps({'accepted': len(catalog['records']), 'rejected': len(catalog['dedup_report']['rejected']),
                      'pool_revision': catalog['pool_revision'], 'output': str(args.output)}, ensure_ascii=False))
    if args.run:
        run(catalog, hub, args.output, args.max_groups)


if __name__ == '__main__':
    main()

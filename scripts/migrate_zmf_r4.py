# -*- coding: utf-8 -*-
"""Migrate ZMF candidate data to the WallpaperSpec contract; backs up before apply."""
import argparse
from copy import deepcopy
from datetime import datetime
import hashlib
import json
from pathlib import Path
import re
import shutil
import sys

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'zmf-backend'))
import wallpaper_spec as ws

HUB = ROOT / 'handraw-skill/gallery/zmf-data.js'
CAPS = ROOT / 'handraw-skill/references/model_capabilities.json'
VERSION = ROOT / 'handraw-skill/references/version.json'
SKILL = ROOT / 'handraw-skill/SKILL.md'
PROFILE = ROOT / 'evidence/real-samples-20261128/model_profile.json'


def read_hub():
    text = HUB.read_text(encoding='utf-8')
    return json.loads(text[text.index('{'):text.rindex('}') + 1])


def write_hub(hub):
    HUB.write_text('const ZMF_DATA = ' + json.dumps(hub, ensure_ascii=False, separators=(',', ':')) + ';\n', encoding='utf-8')


def clean_style(style):
    style = deepcopy(style)
    original = style.get('traits', '')
    style['traits_raw'] = original
    notes = []
    kept = []
    for part in re.split(r'[。；;\n]+', original):
        part = part.strip(' ，,')
        if not part:
            continue
        if any(marker in part for marker in ws.NEGATIVE_MARKERS) or re.search(r'适用于|适配|不建议|常用于|可用作|策展|创作备注', part):
            notes.append(part)
        else:
            kept.append(part)
    style['traits'] = '；'.join(kept)
    style['curation_notes'] = notes
    return style


def migrate_hub(hub):
    hub = deepcopy(hub)
    hub['SCHEMA_VERSION'] = ws.SCHEMA_VERSION
    hub['COMPILER_VERSION'] = ws.COMPILER_VERSION
    hub['MODEL_PROFILE_HASH'] = ws.model_profile_hash(PROFILE)
    hub['RELEASE_VERSION'] = hub.get('VERSION', 'ZMF-R4-candidate')
    hub['SKILL_VERSION'] = '1.0.3'
    hub['REFERENCE_VERSION'] = '1.9.11'
    hub['DEPRECATED_REFERENCES'] = {
        'references/styles.json': 'ZMF 生产池以 gallery/zmf-data.js 为准',
        'references/scenes.json': 'ZMF 生产池以 gallery/zmf-data.js 为准',
        'references/props.json': 'ZMF 壁纸链路不使用道具库',
    }
    retired = {style['number']: style for style in hub.get('RETIRED_STYLES', [])}
    styles = []
    for style in hub['STYLES']:
        if ws.is_blocked_style(style['number']):
            style = deepcopy(style)
            style['production_status'] = 'retired'
            style['retired_reason'] = '摄影、数字合成、科幻或无笔触写实条目移出壁纸生产池'
            retired[style['number']] = style
        else:
            styles.append(clean_style(style))
    hub['RETIRED_STYLES'] = list(retired.values())
    hub['STYLES'] = styles
    rename = {
        'ZM26-ST-ST-008': 'ZM26-ST-ST-008·檐下灯火',
        'ZM26-ST-ST-009': 'ZM26-ST-ST-009·巨树冠层',
        'ZM26-ST-ST-010': 'ZM26-ST-ST-010·雪面硬切',
    }
    for style in hub['STYLES']:
        if style['number'] in rename:
            style['generation_name'] = rename[style['number']]
    existing_colors = {x['id'] for x in hub['COLORS']}
    for color_id, (name, key, ambient, shadow) in ws.METHODOLOGY_COLORS.items():
        if color_id in existing_colors:
            continue
        prompt = f'主题色：{name}——主光为{key}，环境为{ambient}，暗部呈{shadow}。'
        hub['COLORS'].append({'id': color_id, 'name_zh': name, 'name_en': name,
                              'prompt_zh': prompt, 'quote_zh': f'{name}灯锁',
                              'sources': ['methodology:zmf_methodology.md']})
        hub['LAMP'][color_id] = [key, ambient, shadow, prompt, '']
    existing_layouts = {x['id'] for x in hub['LAYOUTS']}
    for layout_id, (name, mechanism) in ws.METHODOLOGY_LAYOUTS.items():
        if layout_id in existing_layouts:
            continue
        hub['LAYOUTS'].append({'id': layout_id, 'name': name, 'mechanism': mechanism,
                               'keywords': [name], 'sources': ['methodology:zmf_methodology.md']})
        guide = ROOT / f'handraw-skill/references/layouts/{layout_id}.md'
        hub['COMPGUIDE'][layout_id] = guide.read_text(encoding='utf-8') if guide.exists() else mechanism
    return hub


def migrate_caps(caps):
    caps = deepcopy(caps)
    extras = {k: caps.pop(k) for k in list(caps) if re.fullmatch(r'F[A-Z]-\d+', k)}
    if extras:
        caps.setdefault('models', {}).setdefault('gpt-image-2', {}).setdefault('styles', {}).update(extras)
    caps['models']['MOSS'] = {
        'name_activation': 'none',
        'traits_activation': 'strong',
        'use_reference_image': False,
        'note': 'MOSS 文本编码器依赖可见媒介机制句，不依赖风格名召唤；主体与光色由 WallpaperSpec 强制。',
        'model_profile_sha256': ws.model_profile_hash(PROFILE),
    }
    return caps


def migrate_version(version):
    version = deepcopy(version)
    version.update({'pool_revision': 'content-derived', 'compiler_version': ws.COMPILER_VERSION,
                    'release_version': 'ZMF-R4-candidate', 'skill_version': '1.0.3'})
    return version


def migrate_skill(text):
    if 'pool_revision:' in text:
        return text
    return text.replace('version: 1.0.3\n', 'version: 1.0.3\npool_revision: content-derived\n', 1)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument('--apply', action='store_true')
    parser.add_argument('--rollback', type=Path)
    args = parser.parse_args()
    if args.rollback:
        for source in args.rollback.rglob('*'):
            if source.is_file() and source.name != 'migration_report.json':
                target = ROOT / source.relative_to(args.rollback)
                target.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(source, target)
        print('已回滚', args.rollback)
        return
    hub = migrate_hub(read_hub())
    caps = migrate_caps(json.loads(CAPS.read_text(encoding='utf-8')))
    version = migrate_version(json.loads(VERSION.read_text(encoding='utf-8')))
    skill = migrate_skill(SKILL.read_text(encoding='utf-8'))
    report = {
        'styles_before': len(read_hub()['STYLES']), 'styles_after': len(hub['STYLES']),
        'retired_styles': [x['number'] for x in hub['RETIRED_STYLES']],
        'colors_after': len(hub['COLORS']), 'layouts_after': len(hub['LAYOUTS']),
        'compiler_version': ws.COMPILER_VERSION,
        'model_profile_hash': ws.model_profile_hash(PROFILE),
        'source_data_hash': ws.source_data_hash(hub),
    }
    print(json.dumps(report, ensure_ascii=False, indent=2))
    if not args.apply:
        return
    stamp = datetime.now().strftime('%Y%m%d_%H%M%S')
    backup = ROOT / 'migrations' / 'backups' / stamp
    backup.mkdir(parents=True, exist_ok=False)
    for path in (HUB, CAPS, VERSION, SKILL):
        target = backup / path.relative_to(ROOT)
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(path, target)
    write_hub(hub)
    CAPS.write_text(json.dumps(caps, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    VERSION.write_text(json.dumps(version, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
    SKILL.write_text(skill, encoding='utf-8')
    (backup / 'migration_report.json').write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding='utf-8')
    print('备份', backup)


if __name__ == '__main__':
    main()

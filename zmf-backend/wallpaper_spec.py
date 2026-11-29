# -*- coding: utf-8 -*-
"""ZMF WallpaperSpec validation, compilation and batch deduplication."""
from collections import Counter
from copy import deepcopy
import hashlib
import json
from pathlib import Path
import re
import unicodedata

CONFIG_PATH = Path(__file__).with_name('wallpaper_spec_config.json')
CONFIG = json.loads(CONFIG_PATH.read_text(encoding='utf-8'))
COMPILER_VERSION = CONFIG['compiler_version']
SCHEMA_VERSION = CONFIG['schema_version']
REQUIRED_FIELDS = (
    'theme_id', 'hero_subject', 'hero_appearance', 'hero_action', 'hero_relation',
    'focal_scale', 'focal_position', 'visual_hook', 'layout_id', 'color_id', 'lamp',
    'style_id', 'quiet_zone', 'supporting_environment', 'conditional_avoid',
    'recipe_id', 'pool_revision', 'compiler_version', 'model_profile_hash', 'source_data_hash', 'source_asset_ids',
)
POSITIONS = ('left_top', 'top', 'right_top', 'left', 'center', 'right', 'left_bottom', 'bottom', 'right_bottom')
OUTPUT_MODES = ('natural', 'bbox')
RECIPE_REQUIRED_FIELDS = ('hero_subject', 'hero_action', 'hero_relation', 'visual_hook')
REQUEST_FIELDS = (
    'hero_subject', 'hero_appearance', 'hero_action', 'hero_relation', 'visual_hook',
    'focal_scale', 'focal_position', 'layout_id', 'color_id', 'style_id', 'quiet_zone',
    'supporting_environment', 'conditional_avoid', 'output_mode', 'subject_type',
)
FORBIDDEN_PROMPT_MARKERS = (
    '16:9', '9:16', '21:9', 'obscured', 'uncertain', 'hidden', 'camera orbit', 'one beat',
    '被遮挡', '不确定', '隐藏', '镜头环绕', '一个节拍',
)
NEGATIVE_MARKERS = (
    '不要', '不准', '禁止', '不能', '不把', '不描', '不补', '不额外', '不引入',
    '只保留', '不得', '不应', '严禁', '避免', '避开', '没有', '无题字', '无水印',
    'multiple characters', 'mature woman', 'cluttered background', 'no text',
    'without text', 'no watermark',
)
BLOCKED_STYLES = {'ST-002', 'ST-011', 'ST-015', 'ST-016'}
METHODOLOGY_COLORS = {
    'C-37': ('仙金蓝', '暖金侧逆光勾亮主体轮廓', '靛蓝夜空冷调', '深青绿约占三成'),
    'C-38': ('妖夜橙', '暖橙灯笼光自下方照亮主体', '深蓝夜空', '蓝黑约占三成'),
    'C-39': ('冥暗红', '熔岩与火光的自发光暖橙', '炭黑与暗青环境', '焦黑约占四成'),
    'C-40': ('水乡青绿', '明亮日光自上方漫射', '蓝绿水色反射环境', '暗部约占四分之一'),
    'C-41': ('红金撞色', '暖金侧光照亮主体', '深蓝或暗红背景', '深红褐约占两成半'),
    'C-42': ('暮色青橙', '暖橙烛光自下方照亮主体', '暮色青蓝环境', '蓝黑约占三成'),
}
METHODOLOGY_LAYOUTS = {
    'ZL-001': ('对称纵深', '中轴线上主体、道路或门楼笔直延伸向透视灭点，两侧元素严格镜像对称，纵深层次沿中轴递进'),
    'ZL-002': ('横铺全景', '大场景沿水平方向横向铺展，散点透视排布元素，左右边角自然裁切，视线横向扫读'),
    'ZL-003': ('大景小人', '巨型的建筑、奇观或自然元素占据画面主体，人物以极小比例点缀其间，占比约一成'),
    'ZL-004': ('近景特写', '人物头像或半身近景占画面主体，浅景深把背景虚化成色块，面部细节与情绪成为视觉核心'),
    'ZL-005': ('俯瞰全景', '高角度俯瞰视角，地面元素的水平布局与图案感成为画面主体，透视向远处收敛'),
    'ZL-006': ('跟拍背影', '镜头跟随主体背影前行，背影居画面中轴或一侧，前方景物构成纵深引导线'),
    'ZL-007': ('POV 第一人称', '第一人称主观镜头，画面边缘出现观者自己的手部或身体前景，所见即所感'),
    'ZL-008': ('环形漩涡', '云层、水流或绸带卷成巨大的环形或漩涡，环绕画面中心，中心点承载主体或透视灭点'),
    'ZL-009': ('上下分层', '画面被水平线或水面分为上下两个世界，上层天界或建筑，下层倒影或暗域'),
    'ZL-010': ('框架构图', '利用门洞、窗框或巨构的开口作为画框，框内是主体或远景，框外框架结构形成遮挡与纵深'),
}
REJECTION_REASONS = (
    '重复', '无效风景', '背景抢主体', '主体太小', '主体错误', '动作错误', '构图普通',
    '色彩失败', '国风不足', '风格漂移', '人物异常', '材质廉价', '缺视觉钩子', '留白不合格',
    '分辨率或画质不足',
)


class SpecError(ValueError):
    def __init__(self, message, code='invalid_spec', field=None, source_ids=None):
        super().__init__(message)
        self.code = code
        self.field = field
        self.source_ids = list(source_ids or [])


def canonical_json(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(',', ':'))


def sha256_json(value):
    return hashlib.sha256(canonical_json(value).encode('utf-8')).hexdigest()


def sha256_file(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def model_profile_hash(path):
    profile = json.loads(Path(path).read_text(encoding='utf-8-sig'))
    return sha256_json(profile)


def source_data_hash(hub):
    value = deepcopy(hub)
    value.pop('POOL_REVISION', None)
    value.pop('EXCLUDED_COUNT', None)
    return sha256_json(value)


def clean_text(value, field, limit=600):
    if not isinstance(value, str):
        raise SpecError(f'{field} 必须是字符串')
    value = unicodedata.normalize('NFKC', value).strip()
    value = re.sub(r'\s+', ' ', value)
    if not value:
        raise SpecError(f'{field} 不能为空')
    if len(value) > limit:
        raise SpecError(f'{field} 超过 {limit} 字符')
    lowered = value.casefold()
    for marker in NEGATIVE_MARKERS:
        if marker.casefold() in lowered:
            raise SpecError(f'{field} 含否定语义，请改写为正向肯定句')
    return value.rstrip('。！？；;,.!')


def positive_traits(value):
    if not isinstance(value, str):
        return ''
    parts = re.split(r'[。；;\n，,]+', value)
    kept = []
    for part in parts:
        part = part.strip(' ，,')
        if not part:
            continue
        lowered = part.casefold()
        if any(marker.casefold() in lowered for marker in NEGATIVE_MARKERS):
            continue
        if re.search(r'适用于|适配|不建议|常用于|可用作|策展|创作备注', part):
            continue
        kept.append(part)
    return '；'.join(kept)


def _layout(hub, layout_id):
    row = next((x for x in hub.get('LAYOUTS', []) if x.get('id') == layout_id), None)
    if row:
        return row.get('mechanism') or METHODOLOGY_LAYOUTS[layout_id][1]
    if layout_id in METHODOLOGY_LAYOUTS:
        return METHODOLOGY_LAYOUTS[layout_id][1]
    raise SpecError(f'未知构图 ID：{layout_id}')


def is_blocked_style(style_id):
    return style_id in BLOCKED_STYLES or any(style_id.endswith('-' + x) for x in BLOCKED_STYLES)


def _style(hub, style_id):
    row = next((x for x in hub.get('STYLES', []) if x.get('number') == style_id), None)
    if not row:
        raise SpecError(f'未知风格 ID：{style_id}')
    if is_blocked_style(style_id):
        raise SpecError(f'风格 {style_id} 已移出壁纸生产池')
    traits = positive_traits(row.get('traits') or row.get('traits_raw'))
    if not traits:
        raise SpecError(f'风格 {style_id} 缺少可用正向媒介机制')
    return traits


def _lamp(hub, color_id, supplied):
    if supplied is None:
        row = next((x for x in hub.get('COLORS', []) if x.get('id') == color_id), None)
        if row and color_id in hub.get('LAMP', {}):
            lamp = list(hub['LAMP'][color_id])
            if len(lamp) >= 5 and not lamp[1] and not lamp[2]:
                description = clean_text(lamp[0], 'lamp[0]', 120)
                return [description, '环境光服从上述明暗分布', '暗部延续上述明暗关系']
            return [clean_text(value, f'lamp[{index}]', 120) for index, value in enumerate(lamp[:3])]
        if color_id in METHODOLOGY_COLORS:
            return list(METHODOLOGY_COLORS[color_id][1:])
        raise SpecError(f'色彩 {color_id} 缺少灯锁三元组')
    if not isinstance(supplied, (list, tuple)) or len(supplied) != 3:
        raise SpecError('lamp 必须是主光、环境、暗部占比三元组')
    return [clean_text(x, f'lamp[{i}]', 120) for i, x in enumerate(supplied)]


def validate_spec(spec, hub, profile_path=None, check_contract=True):
    if not isinstance(spec, dict):
        raise SpecError('WallpaperSpec 必须是 JSON 对象')
    missing = [x for x in REQUIRED_FIELDS if x not in spec]
    if missing:
        raise SpecError('WallpaperSpec 缺字段：' + ', '.join(missing), code='missing_fields', field=missing[0])
    clean = deepcopy(spec)
    text_fields = (
        'theme_id', 'hero_subject', 'hero_appearance', 'hero_action', 'hero_relation',
        'visual_hook', 'layout_id', 'color_id', 'style_id', 'quiet_zone', 'recipe_id', 'pool_revision',
    )
    for field in text_fields:
        clean[field] = clean_text(clean[field], field, 300 if field in ('hero_appearance', 'visual_hook') else 160)
    if clean['compiler_version'] != COMPILER_VERSION:
        raise SpecError(f'compiler_version 必须是 {COMPILER_VERSION}', field='compiler_version')
    for field in ('model_profile_hash', 'source_data_hash'):
        if not isinstance(clean[field], str) or not re.fullmatch(r'[0-9a-f]{64}', clean[field]):
            raise SpecError(f'{field} 必须是 64 位小写 SHA-256', field=field)
    scale = clean['focal_scale']
    if isinstance(scale, bool) or not isinstance(scale, (int, float)) or not 0 < scale <= 100:
        raise SpecError('focal_scale 必须是 0–100 的数值', field='focal_scale')
    if clean['focal_position'] not in POSITIONS:
        raise SpecError('focal_position 必须是九宫格位置', field='focal_position')
    if clean['quiet_zone'] not in POSITIONS:
        raise SpecError('quiet_zone 必须是九宫格位置', field='quiet_zone')
    if clean['color_id'] not in METHODOLOGY_COLORS and not any(x.get('id') == clean['color_id'] for x in hub.get('COLORS', [])):
        raise SpecError(f"未知色彩 ID：{clean['color_id']}", field='color_id')
    if clean['layout_id'] not in METHODOLOGY_LAYOUTS and not any(x.get('id') == clean['layout_id'] for x in hub.get('LAYOUTS', [])):
        raise SpecError(f"未知构图 ID：{clean['layout_id']}", field='layout_id')
    env = clean.get('supporting_environment')
    if not isinstance(env, list) or len(env) > CONFIG['max_environment_items']:
        raise SpecError('supporting_environment 必须是最多 %d 项的数组' % CONFIG['max_environment_items'], field='supporting_environment')
    clean['supporting_environment'] = [clean_text(x, f'supporting_environment[{i}]', 120) for i, x in enumerate(env)]
    if len(set(clean['supporting_environment'])) != len(clean['supporting_environment']):
        raise SpecError('supporting_environment 不能重复', field='supporting_environment')
    conditional = clean.get('conditional_avoid')
    if not isinstance(conditional, list) or len(conditional) > CONFIG['max_environment_items']:
        raise SpecError('conditional_avoid 必须是最多 %d 项的正向限定数组' % CONFIG['max_environment_items'], field='conditional_avoid')
    clean['conditional_avoid'] = [clean_text(x, f'conditional_avoid[{i}]', 120) for i, x in enumerate(conditional)]
    source_ids = clean.get('source_asset_ids')
    if not isinstance(source_ids, list) or not source_ids:
        raise SpecError('source_asset_ids 必须是非空数组', field='source_asset_ids')
    clean['source_asset_ids'] = [clean_text(x, f'source_asset_ids[{i}]', 160) for i, x in enumerate(source_ids)]
    if len(set(clean['source_asset_ids'])) != len(clean['source_asset_ids']):
        raise SpecError('source_asset_ids 不能重复', field='source_asset_ids')
    if clean.get('output_mode') is not None and clean['output_mode'] not in OUTPUT_MODES:
        raise SpecError('output_mode 必须是 natural 或 bbox', field='output_mode')
    if check_contract:
        expected_pool = hub.get('POOL_REVISION')
        if expected_pool and clean['pool_revision'] != expected_pool:
            raise SpecError('pool_revision 与当前配置不一致', field='pool_revision')
        expected_source = source_data_hash(hub)
        if clean['source_data_hash'] != expected_source:
            raise SpecError('source_data_hash 与当前数据源不一致', field='source_data_hash')
        if profile_path is not None and clean['model_profile_hash'] != model_profile_hash(profile_path):
            raise SpecError('model_profile_hash 与冻结模型档案不一致', field='model_profile_hash')
    clean['lamp'] = _lamp(hub, clean['color_id'], clean.get('lamp'))
    return clean


def _shorten(text, limit):
    if len(text) <= limit:
        return text
    head = text[:limit]
    cuts = [head.rfind(x) for x in ('，', '；', '。', ',', ';')]
    cut = max(cuts)
    return head[:cut].rstrip('，,；;。 ') if cut >= limit // 2 else head


def visible_len(text):
    return len(re.sub(r'\s+', '', text))


def _position_xy(position, width, height):
    column, row = position.split('_', 1) if '_' in position else ('center', position)
    x = {'left': -width / 3, 'center': 0, 'right': width / 3}[column]
    y = {'top': -height / 3, 'center': 0, 'bottom': height / 3}[row]
    return x, y


def _bbox_layout(clean, hub):
    width, height = CONFIG['bbox_canvas']
    subject_type = clean.get('subject_type', 'default')
    joined = clean['hero_subject'] + clean['hero_appearance']
    if subject_type not in CONFIG['bbox_width_ratios']:
        if any(x in joined for x in ('两人', '双人', '群像', '新人', '孩童')):
            subject_type = 'group'
        elif any(x in joined for x in ('鹤', '龙', '鲸', '兽')):
            subject_type = 'animal'
        else:
            subject_type = 'default'
    ratio_w = CONFIG['bbox_width_ratios'].get(subject_type, CONFIG['bbox_width_ratios']['default'])
    box_w = width * ratio_w
    box_h = height * clean['focal_scale'] / 100
    cx, cy = _position_xy(clean['focal_position'], width, height)
    cx = min(max(cx, -width / 2 + box_w / 2), width / 2 - box_w / 2)
    cy = min(max(cy, -height / 2 + box_h / 2), height / 2 - box_h / 2)
    bbox = [round(cy - box_h / 2), round(cx - box_w / 2), round(cy + box_h / 2), round(cx + box_w / 2)]
    return bbox, subject_type


def _natural_segments(clean, hub, detail, env_items):
    limits = {
        'full': (70, 70, 100, 120),
        'short': (50, 50, 70, 80),
        'minimal': (20, 20, 25, 25),
    }
    layout_limit, style_limit, hook_limit, condition_limit = limits[detail]
    layout = _shorten(_layout(hub, clean['layout_id']), layout_limit)
    style = _shorten(_style(hub, clean['style_id']), style_limit)
    hook = _shorten(clean['visual_hook'], hook_limit)
    key_light, ambient, shadow = clean['lamp']
    color_row = next((x for x in hub.get('COLORS', []) if x.get('id') == clean['color_id']), None)
    color_name = (color_row.get('name_zh') or color_row.get('name')) if color_row else METHODOLOGY_COLORS.get(clean['color_id'], (clean['color_id'],))[0]
    subject = f'{clean["hero_subject"]}，{clean["hero_appearance"]}；{clean["hero_action"]}，{clean["hero_relation"]}。'
    if detail == 'minimal':
        key_light, ambient, shadow = (_shorten(x, 18) for x in clean['lamp'])
        composition = (f'{layout}；{clean["focal_position"]}，主体占画高{clean["focal_scale"]:g}%，'
                       f'安静区{clean["quiet_zone"]}。')
        light = f'{key_light}；{ambient}；{shadow}。'
        finish = f'{style}；{hook}。'
    else:
        composition = (f'{layout}；主体位于{clean["focal_position"]}，占画高{clean["focal_scale"]:g}%，'
                       f'安静区位于{clean["quiet_zone"]}。')
        light = f'主光{key_light}；环境{ambient}；暗部{shadow}。色板统一为{color_name}。'
        finish = f'横画幅东方幻想世界。{style}。视觉钩子：{hook}。'
    conditions = '；'.join(clean['conditional_avoid'])
    if conditions:
        finish += _shorten(conditions, condition_limit) + '。'
    environment = ('环境仅取' + '、'.join(env_items) + '，远景沉入焦外。') if env_items else ''
    return {'subject': subject, 'composition': composition, 'light': light, 'style': finish, 'environment': environment}


def _compile_natural(clean, hub):
    env = clean['supporting_environment']
    env_variants = (env, env[:max(1, (len(env) + 1) // 2)] if env else [], [])
    last = None
    for env_items in env_variants:
        for detail in ('full', 'short', 'minimal'):
            segments = _natural_segments(clean, hub, detail, env_items)
            prompt = '\n\n'.join(x for x in segments.values() if x)
            total = visible_len(prompt)
            subject_ratio = visible_len(segments['subject']) / total if total else 0
            environment_ratio = visible_len(segments['environment']) / total if total else 0
            last = (total, subject_ratio, environment_ratio)
            if total > CONFIG['max_prompt_chars']:
                continue
            if subject_ratio + 1e-12 < CONFIG['subject_min_ratio']:
                continue
            if environment_ratio > CONFIG['environment_max_ratio'] + 1e-12:
                continue
            lowered = prompt.casefold()
            forbidden = next((x for x in FORBIDDEN_PROMPT_MARKERS if x.casefold() in lowered), None)
            if forbidden:
                raise SpecError(f'编译结果含禁用句式：{forbidden}', code='forbidden_phrase', field='prompt')
            return prompt, segments, {'subject': subject_ratio, 'environment': environment_ratio}, list(env_items)
    total, subject_ratio, environment_ratio = last or (0, 0, 0)
    raise SpecError(
        f'预算冲突：最短候选 {total} 字，主体 {subject_ratio:.1%}，环境 {environment_ratio:.1%}；'
        f'要求主体≥{CONFIG["subject_min_ratio"]:.0%}、环境≤{CONFIG["environment_max_ratio"]:.0%}、总长≤{CONFIG["max_prompt_chars"]}',
        code='budget_conflict', field='hero_appearance', source_ids=clean['source_asset_ids'],
    )


def _compile_bbox(clean, hub):
    bbox, subject_type = _bbox_layout(clean, hub)
    segments = _natural_segments(clean, hub, 'minimal', clean['supporting_environment'][:1])
    subject_caption = segments['subject']
    summary_caption = '；'.join(segments[k] for k in ('composition', 'light', 'style', 'environment') if segments[k])
    for subject_limit, summary_limit in ((180, 140), (140, 100), (100, 70), (70, 45)):
        layout = {
            'summary': {'meta': ['wallpaper'], 'canvas': 'single', 'caption': _shorten(summary_caption, summary_limit)},
            'items': [{'label': 'object', 'caption': _shorten(subject_caption, subject_limit), 'bbox': bbox}],
            'bbox_coord_space': 'abs_centralized', 'bbox_format': 'yxyx',
        }
        prompt = canonical_json(layout)
        if visible_len(prompt) <= CONFIG['max_prompt_chars']:
            caption_total = visible_len(layout['items'][0]['caption']) + visible_len(layout['summary']['caption'])
            ratios = {
                'subject': visible_len(layout['items'][0]['caption']) / caption_total if caption_total else 0,
                'environment': visible_len(segments['environment']) / caption_total if caption_total else 0,
            }
            if ratios['subject'] + 1e-12 < CONFIG['subject_min_ratio']:
                continue
            if ratios['environment'] > CONFIG['environment_max_ratio'] + 1e-12:
                continue
            return prompt, layout, ratios
    raise SpecError('bbox JSON 超过总长预算', code='budget_conflict', field='output_mode', source_ids=clean['source_asset_ids'])


def compile_wallpaper_spec(spec, hub, profile_path=None, output_mode=None):
    clean = validate_spec(spec, hub, profile_path)
    mode = output_mode or clean.get('output_mode') or CONFIG['default_output_mode']
    if mode not in OUTPUT_MODES:
        raise SpecError('output_mode 必须是 natural 或 bbox', field='output_mode')
    clean['output_mode'] = mode
    if mode == 'bbox':
        prompt, layout, ratios = _compile_bbox(clean, hub)
        clean['supporting_environment'] = clean['supporting_environment'][:1]
        segments = {'bbox': layout}
    else:
        prompt, segments, ratios, compiled_environment = _compile_natural(clean, hub)
        clean['supporting_environment'] = compiled_environment
        layout = None
    negative_prompt, removed = negative_prompt_for_spec(clean, hub=hub)
    return {
        'prompt': prompt, 'spec': clean, 'prompt_chars': visible_len(prompt),
        'segment_chars': {k: visible_len(v) if isinstance(v, str) else None for k, v in segments.items()},
        'ratios': ratios, 'output_mode': mode, 'layout': layout,
        'negative_prompt': negative_prompt, 'negative_removed': removed,
        'compiler_version': COMPILER_VERSION,
    }


def _source_ids(spec):
    ids = spec.get('source_asset_ids')
    if isinstance(ids, list) and ids:
        return list(ids)
    return [spec['source_asset_id']] if spec.get('source_asset_id') else []


def semantic_signature(spec):
    base = {
        'hero_subject': spec['hero_subject'], 'hero_action': spec['hero_action'],
        'hero_relation': spec['hero_relation'], 'visual_hook': spec['visual_hook'],
        'layout_id': spec['layout_id'], 'source_asset_ids': sorted(_source_ids(spec)),
    }
    return hashlib.sha256(canonical_json(base).encode('utf-8')).hexdigest()


def branch_changes(a, b):
    keys = ('hero_subject', 'hero_action', 'layout_id', 'color_id', 'visual_hook')
    return sum(a.get(k) != b.get(k) for k in keys)


def dedup_report(rows):
    theme_counts = Counter(x.get('theme_id', x.get('recipe_id', '')) for x in rows)
    source_counts = Counter(source for x in rows for source in _source_ids(x))
    action_counts = Counter((x.get('hero_subject'), x.get('hero_action'), x.get('hero_relation')) for x in rows)
    signatures = Counter(semantic_signature(x) for x in rows)
    rejected = []
    for i, row in enumerate(rows):
        reasons = []
        if theme_counts[row.get('theme_id', row.get('recipe_id', ''))] > 2:
            reasons.append('同主题超过 2 条')
        if any(source_counts[source] > 4 for source in _source_ids(row)):
            reasons.append('同源素材超过 4 条')
        if action_counts[(row.get('hero_subject'), row.get('hero_action'), row.get('hero_relation'))] > 3:
            reasons.append('同主体动作关系超过 3 次')
        if signatures[semantic_signature(row)] > 1:
            reasons.append('语义签名重复')
        for prior in rows[:i]:
            same_branch = all(row.get(k) == prior.get(k) for k in
                              ('theme_id', 'layout_id', 'color_id')) and bool(set(_source_ids(row)) & set(_source_ids(prior)))
            if same_branch and branch_changes(row, prior) < 2:
                reasons.append('分支变化不足 2 项')
                break
        if reasons:
            rejected.append({'index': i, 'id': row.get('id', row.get('recipe_id', '')), 'reasons': sorted(set(reasons))})
    return {'accepted': len(rows) - len(rejected), 'rejected': rejected,
            'theme_counts': dict(theme_counts), 'source_counts': dict(source_counts),
            'action_counts': {canonical_json(k): v for k, v in action_counts.items()}}


def normalize_prompt(prompt, hub, recipe_id='manual', pool_revision=None, model_profile_hash_value='',
                     source_asset_id='', theme_id=None, fields=None):
    text = clean_text(prompt, 'prompt', 4000)
    fields = fields or {}
    recipe = next((x for x in hub.get('RECIPES', []) if x.get('id') == recipe_id and x.get('auto')), None)
    if recipe_id != 'manual' and recipe is None:
        raise SpecError(f'配方不存在、已暂停或已移出生产池：{recipe_id}', code='migration_review_required', field='recipe_id')
    if recipe:
        missing = [field for field in RECIPE_REQUIRED_FIELDS
                   if not isinstance(fields.get(field), str) or not fields[field].strip()]
        if missing:
            source_ids = list(fields.get('source_asset_ids') or recipe.get('sources') or
                              ([recipe['source']] if recipe.get('source') else []))
            raise SpecError(
                '旧文本缺少结构化字段，标记 migration_review_required：' + ', '.join(missing),
                code='migration_review_required', field=missing[0], source_ids=source_ids,
            )
        subject_default = recipe.get('title') or text
        appearance_default = text
        action_default = '静立'
        relation_default = '主体与场景形成稳定重心'
        hook_default = subject_default + '的独特轮廓作为唯一视觉焦点'
        style_default = recipe['style']
        color_default = recipe['color']
        layout_default = recipe['layout']
        scale_default = 10 if layout_default == 'ZL-003' else 60
        source_default = recipe.get('sources') or ([recipe['source']] if recipe.get('source') else [])
        theme_default = recipe.get('series') or recipe_id
    else:
        required = ('hero_subject', 'hero_appearance', 'hero_action', 'hero_relation', 'visual_hook',
                    'style_id', 'color_id', 'layout_id', 'focal_scale', 'focal_position', 'quiet_zone', 'source_asset_ids')
        missing = [x for x in required if x not in fields]
        if missing:
            raise SpecError(
                '旧文本缺少结构化字段，标记 migration_review_required：' + ', '.join(missing),
                code='migration_review_required', field=missing[0], source_ids=_source_ids(fields),
            )
        subject_default = fields['hero_subject']
        appearance_default = fields['hero_appearance']
        action_default = fields['hero_action']
        relation_default = fields['hero_relation']
        hook_default = fields['visual_hook']
        style_default = fields['style_id']
        color_default = fields['color_id']
        layout_default = fields['layout_id']
        scale_default = fields['focal_scale']
        source_default = fields['source_asset_ids']
        theme_default = theme_id or fields.get('theme_id') or recipe_id
    source_ids = list(fields.get('source_asset_ids') or source_default or [])
    if source_asset_id and source_asset_id not in source_ids:
        source_ids.append(source_asset_id)
    spec = {
        'theme_id': theme_id or fields.get('theme_id') or theme_default,
        'hero_subject': clean_text(fields.get('hero_subject') or subject_default, 'hero_subject', 160),
        'hero_appearance': clean_text(fields.get('hero_appearance') or appearance_default, 'hero_appearance', 300),
        'hero_action': clean_text(fields.get('hero_action') or action_default, 'hero_action', 160),
        'hero_relation': clean_text(fields.get('hero_relation') or relation_default, 'hero_relation', 160),
        'focal_scale': fields.get('focal_scale', scale_default),
        'focal_position': fields.get('focal_position', 'center'),
        'visual_hook': clean_text(fields.get('visual_hook') or hook_default, 'visual_hook', 300),
        'layout_id': fields.get('layout_id') or layout_default,
        'color_id': fields.get('color_id') or color_default,
        'lamp': _lamp(hub, fields.get('color_id') or color_default, fields.get('lamp')),
        'style_id': fields.get('style_id') or style_default,
        'quiet_zone': fields.get('quiet_zone', 'top'),
        'supporting_environment': fields.get('supporting_environment', []),
        'conditional_avoid': fields.get('conditional_avoid', []),
        'recipe_id': recipe_id, 'pool_revision': pool_revision or hub.get('POOL_REVISION', 'manual'),
        'compiler_version': COMPILER_VERSION, 'model_profile_hash': model_profile_hash_value,
        'source_data_hash': source_data_hash(hub), 'source_asset_ids': source_ids,
    }
    for optional in ('output_mode', 'subject_type'):
        if optional in fields:
            spec[optional] = fields[optional]
    return spec


def spec_from_recipe(hub, recipe, theme, profile_path):
    style_id = recipe['style']
    color_id = recipe['color']
    layout_id = recipe['layout']
    if is_blocked_style(style_id):
        raise SpecError(f'配方 {recipe["id"]} 使用已停产风格 {style_id}')
    lamp = _lamp(hub, color_id, None)
    subject = clean_text(recipe.get('title') or theme, 'hero_subject', 160)
    appearance = clean_text(theme, 'hero_appearance', 300)
    source_ids = recipe.get('sources') or ([recipe['source']] if recipe.get('source') else [])
    return {
        'theme_id': recipe.get('series') or recipe['id'],
        'hero_subject': subject, 'hero_appearance': appearance,
        'hero_action': '静立', 'hero_relation': '主体与场景形成稳定重心',
        'focal_scale': 10 if layout_id == 'ZL-003' else 60, 'focal_position': 'center',
        'visual_hook': subject + '的独特轮廓作为唯一视觉焦点',
        'layout_id': layout_id, 'color_id': color_id, 'lamp': lamp, 'style_id': style_id,
        'quiet_zone': 'top', 'supporting_environment': [], 'conditional_avoid': [],
        'recipe_id': recipe['id'], 'pool_revision': hub.get('POOL_REVISION') or 'manual',
        'compiler_version': COMPILER_VERSION, 'model_profile_hash': model_profile_hash(profile_path),
        'source_data_hash': source_data_hash(hub), 'source_asset_ids': source_ids,
    }


def compile_request(body, hub, profile_path):
    if not isinstance(body, dict):
        raise SpecError('请求体必须是 JSON 对象')
    if body.get('legacy_prompt') is True:
        raise SpecError('legacy_prompt 旁路已关闭；旧文本必须先迁移为 WallpaperSpec',
                        code='migration_review_required', field='legacy_prompt')
    if body.get('spec') is not None:
        return compile_wallpaper_spec(body['spec'], hub, profile_path, body.get('output_mode'))
    prompt = body.get('prompt')
    if not isinstance(prompt, str) or not prompt.strip():
        raise SpecError('提示词为空')
    spec = normalize_prompt(prompt, hub, body.get('recipe') or 'manual',
                            body.get('pool_revision') or hub.get('POOL_REVISION') or 'manual',
                            model_profile_hash(profile_path), body.get('source_asset_id', ''),
                            body.get('theme_id'), fields=body)
    return compile_wallpaper_spec(spec, hub, profile_path, body.get('output_mode'))


def negative_prompt_for_spec(spec, base_negative=None, hub=None):
    base = base_negative if base_negative is not None else CONFIG['negative_base']
    parts = [x.strip() for x in re.split(r'[,，]', base) if x.strip()]
    joined = ' '.join(str(spec.get(k, '')) for k in ('theme_id', 'hero_subject', 'hero_appearance', 'hero_action'))
    remove = set()
    if any(x in joined for x in ('两人', '双人', '两位', '多位', '群像', '新人', '孩童', '夜市', '群仙')):
        remove.add('multiple characters')
    if '女' in joined:
        remove.add('mature woman')
    if len(spec.get('supporting_environment') or []) >= 2 or any(x in joined for x in ('灯市', '楼阁', '水乡', '街市')):
        remove.add('cluttered background')
    medium = _style(hub, spec['style_id']) if hub is not None else ''
    if any(x in medium for x in ('工笔', '岩彩', '装饰', '绘画', '平面')):
        remove.update(('flat shading', 'thick outlines'))
    kept = [x for x in parts if x.casefold() not in remove]
    lowered = {x.casefold() for x in kept}
    for required in ('text', 'watermark'):
        if required not in lowered:
            kept.append(required)
    removed = sorted(x for x in parts if x.casefold() in remove)
    return ', '.join(kept), removed


def sanitize_negative_prompt(text, spec=None, hub=None):
    if not isinstance(text, str):
        return text
    if spec is None:
        parts = [x.strip() for x in re.split(r'[,，]', text) if x.strip()]
        lowered = {x.casefold() for x in parts}
        for required in ('text', 'watermark'):
            if required not in lowered:
                parts.append(required)
        return ', '.join(parts)
    return negative_prompt_for_spec(spec, text, hub)[0]


def sanitize_graph_negatives(graph, spec=None, hub=None):
    for node in graph.values():
        if not isinstance(node, dict):
            continue
        inputs = node.get('inputs', {})
        if node.get('class_type') == 'CLIPTextEncode' and isinstance(inputs.get('text'), str):
            inputs['text'] = sanitize_negative_prompt(inputs['text'], spec, hub)
    return graph

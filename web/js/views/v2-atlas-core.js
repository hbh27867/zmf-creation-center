// Pure ZMF atlas/workbench helpers. Kept DOM-free so route and validation contracts are testable.
export const ATLAS_LIBRARIES = Object.freeze([
  ["styles", "画风"], ["layouts", "图型"], ["colors", "主题色"], ["tones", "影调"], ["assets", "资产"],
]);
export const SCENE_FAMILIES = Object.freeze(["街道", "室内", "水岸", "山野", "楼阁", "庭院", "城墙", "道路"]);
export const ZM_LIGHT_LOCKS = Object.freeze(Array.from({ length: 6 }, (_, i) => `C-${37 + i}`));

export const LOCAL_COLORS_KEY = "zmf-v2-local-colors";
export const CURRENT_SERIES_KEY = "zmf-v2-current-series";
export const COMPARE_LIMIT = 4;
export const SERIES_SLOTS = 15;
export const SUBJECT_MIN_RATIO = 0.25;

// Slot fields a workbench form can edit; shared fields come from the series lock.
export const SLOT_FIELDS = Object.freeze([
  ["title", "镜头标题", "text"], ["scene_family", "场景族", "text"], ["light", "灯锁", "text"],
  ["camera", "运镜", "text"], ["action", "动作", "textarea"], ["composition", "构图", "text"],
  ["costume", "服饰规则", "text"], ["notes", "备注", "textarea"],
]);
export const SHARED_FIELDS = Object.freeze([["style", "画风"], ["color", "色光"], ["light", "灯锁"], ["scene_family", "场景族"], ["costume", "服饰规则"]]);
export const LOCKABLE_KINDS = Object.freeze({ styles: "style_id", colors: "color_id" });

export function resourceCode(item) {
  return String(item?.number || item?.id || item?.code || "").trim();
}
export function resourceName(item) {
  return String(item?.nameZh || item?.name_zh || item?.generation_name || item?.generationName || item?.name || item?.name_en || resourceCode(item)).trim();
}
export function resourceTraits(item) {
  const values = [item?.traits, item?.traitsEn, item?.desc_zh, item?.description, item?.prompt_zh, item?.prompt_en, ...(item?.tags || []), ...(item?.keywords || [])];
  return values.filter(Boolean).map(String);
}
export function atlasGroup(item) {
  return String(item?.groupZh || item?.group_zh || item?.category_zh || item?.categoryZh || item?.category || item?.group || item?.kind || "其他");
}

function storageOf(storage) {
  if (storage) return storage;
  try { return globalThis.localStorage || null; } catch { return null; }
}
export function readLocalColors(storage) {
  const store = storageOf(storage);
  try { const value = JSON.parse(store?.getItem(LOCAL_COLORS_KEY) || "[]"); return Array.isArray(value) ? value : []; } catch { return []; }
}
export function writeLocalColors(colors, storage) {
  const store = storageOf(storage);
  const list = Array.isArray(colors) ? colors : [];
  try { store?.setItem(LOCAL_COLORS_KEY, JSON.stringify(list)); } catch {}
  return list;
}
export function rememberSeries(id, name = "", storage) {
  const store = storageOf(storage);
  try { if (id) store?.setItem(CURRENT_SERIES_KEY, JSON.stringify({ id, name: name || id })); } catch {}
}
export function currentSeries(storage) {
  const store = storageOf(storage);
  try { const value = JSON.parse(store?.getItem(CURRENT_SERIES_KEY) || "null"); return value?.id ? value : null; } catch { return null; }
}

// Bigrams retain Chinese words without a dictionary; ASCII words remain whole.
export function traitTokens(value) {
  const text = String(value || "").toLowerCase().replace(/[\s,，、;；。.!！?？:：/\\|·\-_]+/g, " ").trim();
  if (!text) return new Set();
  const tokens = new Set();
  for (const word of text.split(" ")) {
    if (!word) continue;
    tokens.add(word);
    const runs = word.match(/[\u3400-\u9fff]+|[a-z0-9]+/g) || [];
    for (const run of runs) {
      if (/^[a-z0-9]+$/.test(run)) {
        if (run.length <= 2) tokens.add(run);
        for (let i = 0; i < run.length - 1; i++) tokens.add(run.slice(i, i + 2));
      } else {
        tokens.add(run);
        for (let i = 0; i < run.length - 1; i++) tokens.add(run.slice(i, i + 2));
      }
    }
  }
  return tokens;
}
export function jaccard(a, b) {
  if (!a?.size || !b?.size) return 0;
  let intersection = 0;
  for (const token of a) if (b.has(token)) intersection++;
  return intersection / (a.size + b.size - intersection);
}
export function similarStyles(source, items, limit = 12) {
  const sourceTokens = traitTokens(resourceTraits(source).join(" "));
  return (Array.isArray(items) ? items : [])
    .filter((item) => item !== source && resourceCode(item) !== resourceCode(source))
    .map((item) => ({ item, score: jaccard(sourceTokens, traitTokens(resourceTraits(item).join(" "))) }))
    .filter((entry) => entry.score > 0)
    .sort((a, b) => b.score - a.score || resourceCode(a.item).localeCompare(resourceCode(b.item), "en", { numeric: true }))
    .slice(0, Math.max(0, limit)).map((entry) => entry.item);
}

// Trait rules only match multi-character words so pigment or style vocabulary
// (朱砂, 石青, 留白, 泥金, 宋式, 山水) is never mistaken for a person, costume, scene or action.
const PERSON_NAMES = "李白|杜甫|王维|白居易|李清照|苏轼|辛弃疾|陆游|王安石|司马光|欧阳修|朱熹|岳飞|文天祥|戚继光|郑成功|李世民|武则天|杨贵妃|杨玉环|秦始皇|汉武帝|曹操|刘备|孙权|诸葛亮|司马懿|项羽|刘邦|吕布|关羽|张飞|赵云|周瑜|貂蝉|王昭君|西施|嫦娥|后羿|精卫|夸父|女娲|盘古|孙悟空|猪八戒|沙僧|唐僧|哪吒|二郎神|姜子牙|花木兰|穆桂英|白素贞|许仙|法海|林黛玉|贾宝玉|鲁智深|武松|宋江|包拯|展昭|康熙|乾隆|雍正|成吉思汗|忽必烈|唐伯虎|祝枝山|甄嬛|白浅|夜华|东方不败|令狐冲|郭靖|黄蓉|杨过|小龙女|张无忌|韦小宝|楚乔|霓凰|梅长苏";
const TRAIT_RULES = Object.freeze([
  ["人物", /女将|男将|少将|将军|人物|角色|主角|少女|少年|女子|男子|女人|男人|女孩|男孩|孩童|老人|贵妃|公子|小姐|侠客|书生|诗人|农夫|僧人|道士|神女|妖魔|妖精|人像|剪影|仕女|美人|佳人|帝王|皇帝|皇后|太子|公主|士兵|侍女|随从|旅人|行人|骑手|船夫|渔夫|牧童|仙子|仙人|武士|剑客|盗贼|百姓|人群|背影|\b(girl|boy|woman|man|princess|warrior|empress|queen|monk|poet|figure|portrait)\b/gi],
  ["服装", /服装|服饰|汉服|圆领袍|披帛|襦裙|长袍|战甲|铠甲|衣袖|裙摆|腰带|木簪|发簪|发冠|帽子|头饰|披风|靴子|绣鞋|锦衣|龙袍|衣襟|领口|袖口|衣袂|发髻|\b(dress|robe|armor|kimono|hanfu|costume)\b/gi],
  ["场景", /场景|街道|室内|水岸|山野|楼阁|庭院|城墙|道路|长安|洛阳|市集|茶楼|书斋|庙宇|宫廷|园林|石阶|楼台|云海|雪山|河灯|古城|宫殿|宫阙|村落|码头|渡口|竹林|森林|田野|乡村|城市|屋顶|屋檐|雨檐|窗棂|门槛|小径|石桥|舟楫|远山|江面|湖面|海岸|\b(street|interior|garden|temple|palace|bridge|boat|village)\b/gi],
  ["动作", /持剑|握剑|挥剑|舞剑|行走|奔跑|站立|端坐|静坐|抬手|挥手|回首|提灯|持扇|饮酒|骑马|飞行|打斗|战斗|转身|推镜|横移|跟拍|环绕|升降|拉远|凝视|微笑|哭泣|眺望|漫步|伫立|倚靠|攀爬|跳跃|划船|摇桨|\b(running|walking|standing|flying|fighting|dancing|sword)\b/gi],
  // Full names only: a single surname character (朱/石/白/金/宋) is pigment or dynasty vocabulary, not a character.
  ["角色名", new RegExp(PERSON_NAMES, "g")],
]);
export function checkTraitViolations(value) {
  const text = String(value || "");
  const found = [];
  for (const [category, regex] of TRAIT_RULES) {
    regex.lastIndex = 0;
    const matches = text.match(regex);
    if (matches?.length) found.push({ category, words: [...new Set(matches.map((word) => word.toLowerCase()))] });
  }
  return found;
}
export function traitViolationWords(value) {
  return checkTraitViolations(value).flatMap((entry) => entry.words);
}

export function nextLocalNumber(items, kind, existing = "") {
  if (existing) return existing;
  const prefixes = { styles: "ZM-U-S-", colors: "ZM-U-C-", layouts: "ZM-U-L-" };
  const prefix = prefixes[kind] || "ZM-U-A-";
  let max = 0;
  for (const item of Array.isArray(items) ? items : []) {
    const code = resourceCode(item);
    if (!code.startsWith(prefix)) continue;
    const n = Number(code.slice(prefix.length));
    if (Number.isInteger(n) && n > max) max = n;
  }
  return `${prefix}${String(max + 1).padStart(3, "0")}`;
}

export function rollWorldDice({ styles = [], light, sceneFamily, locks = {}, random = Math.random } = {}) {
  const pick = (list) => list.length ? list[Math.floor(Math.min(0.999999, Math.max(0, random())) * list.length)] : "";
  const zmStyles = styles.filter((style) => resourceCode(style).startsWith("ZM-") || style?.zmf === true);
  const style = locks.style ? (typeof locks.style === "string" ? locks.style : resourceCode(locks.style)) : resourceCode(pick(zmStyles));
  const lock = locks.light ? (typeof locks.light === "string" ? locks.light : resourceCode(locks.light)) : (light === undefined ? pick(ZM_LIGHT_LOCKS) : light);
  const scene = locks.sceneFamily || locks.scene_family || (sceneFamily === undefined ? pick(SCENE_FAMILIES) : sceneFamily);
  if (!ZM_LIGHT_LOCKS.includes(lock)) throw new Error("灯锁必须是 C-37 至 C-42");
  if (!SCENE_FAMILIES.includes(scene)) throw new Error("未知场景族");
  return { style, light: lock, scene_family: scene, sceneFamily: scene };
}
// The dice only produce a series draft: no status, no images, no task.
export function worldDiceDraft(roll, name = "") {
  return {
    name: name || `${roll.scene_family} · ${roll.light}`,
    world: `${roll.scene_family}场景族，灯锁 ${roll.light}，画风 ${roll.style || "待选"}。`,
    style: roll.style || "", light: roll.light, scene_family: roll.sceneFamily,
  };
}
// Locks hold the rolled value; locking or unlocking a die never changes the other dice.
export function toggleDiceLock(locks = {}, key, value) {
  const next = { ...(locks || {}) };
  if (next[key]) delete next[key]; else if (value) next[key] = value;
  return next;
}

export function createSpecDraft(slotNo, theme, shared = {}) {
  return {
    slot_no: Number(slotNo), theme: String(theme || "").trim(),
    title: String(theme || "").trim().slice(0, 40) || `镜头 ${String(slotNo).padStart(2, "0")}`,
    style: shared.style || "", color: shared.color || "", light: shared.light || "",
    scene_family: shared.scene_family || "", costume: shared.costume || "",
    orientation: shared.orientation || "landscape", status: "draft",
  };
}
export function bulkSlotDrafts(text, shared = {}, startSlot = 1) {
  return csvThemes(text)
    .map((theme, i) => createSpecDraft(startSlot + i, theme, shared));
}
// Accepts plain one-theme-per-line text or CSV (first column, quoted cells supported, optional header skipped).
export function csvThemes(text) {
  const lines = String(text || "").split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
  const themes = lines.map((line, index) => {
    if (!line.includes(",") && !line.startsWith('"')) return line;
    const cells = [];
    let cell = "", quoted = false;
    for (let i = 0; i < line.length; i++) {
      const char = line[i];
      if (quoted) {
        if (char === '"' && line[i + 1] === '"') { cell += '"'; i++; }
        else if (char === '"') quoted = false;
        else cell += char;
      } else if (char === '"') quoted = true;
      else if (char === ",") { cells.push(cell); cell = ""; }
      else cell += char;
    }
    cells.push(cell);
    return (index === 0 && /^(theme|主题|title|标题)$/i.test(cells[0].trim())) ? "" : cells[0].trim();
  });
  return themes.filter(Boolean);
}
// One pasted line = one subject theme; only the unlocked title field is patched so the series lock holds.
export function bulkSlotPatch(slot, theme, locks = {}) {
  if (locks.title) return {};
  const title = String(theme || "").trim().slice(0, 40);
  if (!title || title === (slot?.title || "")) return {};
  return { title };
}
// Send only the fields the user actually changed and that are not locked.
export function slotPatch(slot, values = {}, locks = {}) {
  return Object.fromEntries(SLOT_FIELDS.filter(([key]) => !locks[key] && String(values[key] ?? "") !== String(slot?.[key] ?? ""))
    .map(([key]) => [key, String(values[key] ?? "").trim()]));
}

export function lockPatch(kind, code) {
  const field = LOCKABLE_KINDS[kind];
  const value = String(code || "").trim();
  if (!field || !value) return null;
  return { field, code: value, body: { [field]: value } };
}

// Attribution is segmented by workflow_hash + pool_revision and never merged; the largest segment wins.
export function attributionStats(segments, dimension, key) {
  const code = String(key || "").trim();
  if (!code || !Array.isArray(segments)) return null;
  let best = null;
  for (const segment of segments) {
    const bucket = segment?.dimensions?.[dimension]?.[code];
    if (!bucket) continue;
    if (!best || Number(bucket.total || 0) > Number(best.total || 0)) best = bucket;
  }
  return best ? { ...best } : null;
}
// Card metrics come only from server evidence; missing evidence stays null and is never invented.
export function cardStats(item, attribution = null) {
  const code = resourceCode(item);
  const direct = item?.stats || item?.metrics || null;
  const dimension = item?.__kind === "styles" ? "bystyle" : item?.__kind === "colors" ? "bycolor" : item?.__kind === "layouts" ? "bylayout" : "";
  const bucket = dimension ? attributionStats(attribution, dimension, code) : null;
  const motion = Number(direct?.motion_pass_rate ?? item?.motion_pass_rate);
  const hasMotion = direct?.motion_pass_rate !== undefined || item?.motion_pass_rate !== undefined;
  const recent = item?.recent_7_nights || item?.recent7 || null;
  return {
    motion_pass_rate: hasMotion && Number.isFinite(motion) ? motion : null,
    recent: recent && typeof recent === "object" ? { selected: Number(recent.selected) || 0, total: Number(recent.total) || 0 } : null,
    selection_rate: bucket && bucket.total ? Number(bucket.selection_rate) : null,
    selected: bucket ? Number(bucket.selected) || 0 : null,
    total: bucket ? Number(bucket.total) || 0 : null,
  };
}

const PROMPT_SEGMENTS = Object.freeze([
  ["subject", "主体"], ["composition", "构图"], ["light", "光线"], ["style", "风格"], ["environment", "环境"],
]);
const LEGACY_SEGMENTS = Object.freeze([
  ["subject", "主体"], ["scene", "场景"], ["light", "光线"], ["color", "色彩"], ["style", "风格"], ["constraints", "约束"],
]);
export function segmentText(segment) {
  if (typeof segment === "string") return segment;
  if (!segment || typeof segment !== "object") return "";
  if (Array.isArray(segment)) return segment.filter(Boolean).join("\n");
  for (const key of ["text", "prompt", "content", "value", "description"]) {
    if (typeof segment[key] === "string") return segment[key];
  }
  return Object.entries(segment).filter(([, v]) => typeof v === "string" || typeof v === "number").map(([k, v]) => `${k}: ${v}`).join("\n");
}
// Audit follows the Go compiler: five prompt segments (subject first) plus a separate negative prompt.
export function promptAudit(compiled = {}) {
  const charsMap = { ...(compiled?.segment_chars || compiled?.segmentChars || {}) };
  const raw = compiled?.segments || compiled?.segment_texts || compiled?.segment_prompts || compiled?.prompt_segments || {};
  const source = Array.isArray(raw) ? Object.fromEntries(raw.map((segment) => [segment?.key || segment?.name || segment?.id, segment])) : (raw || {});
  const negativeText = String(compiled?.negative_prompt || "").trim();
  const segments = PROMPT_SEGMENTS.some(([key]) => key in charsMap || key in source) ? PROMPT_SEGMENTS : LEGACY_SEGMENTS;
  const rows = segments.map(([key, label]) => {
    const chars = Number(charsMap[key] ?? NaN);
    const text = segmentText(source[key]);
    return { key, label, text, chars: Number.isFinite(chars) ? chars : Array.from(text).length };
  });
  if (negativeText || "negative" in charsMap) rows.push({ key: "negative", label: "负向", text: negativeText, chars: Array.from(negativeText).length });
  // The negative prompt is shown for review but never counts toward the prompt budget.
  const total = rows.reduce((sum, row) => sum + (row.key === "negative" ? 0 : row.chars), 0);
  const serverRatios = compiled?.ratios && typeof compiled.ratios === "object" ? compiled.ratios : null;
  const serverSubject = Number(serverRatios?.subject);
  const subjectRatio = serverRatios && Number.isFinite(serverSubject) ? serverSubject : (total ? rows[0].chars / total : 0);
  const warnings = Array.isArray(compiled?.warnings) ? compiled.warnings.map(String) : [];
  return {
    rows,
    total,
    ratios: Object.fromEntries(rows.map((row) => [row.key, row.key === "negative" || !total ? 0 : row.chars / total])),
    subjectRatio,
    warning: total && subjectRatio < SUBJECT_MIN_RATIO ? "W_SUBJECT_THIN" : (warnings.includes("W_SUBJECT_THIN") ? "W_SUBJECT_THIN" : ""),
  };
}

// ---------------------------------------------------------------------------
// W3 catalog: legacy / v3 / reference tabs, style review, world dropdowns.
// Everything here is DOM-free and request-injected so the contracts stay testable.
// ---------------------------------------------------------------------------
export const CATALOG_TABS = Object.freeze([["legacy", "legacy"], ["v3", "v3"], ["reference", "参考库"]]);
// Seven legacy tracks, verbatim from internal/store/catalog_legacy.go:22.
export const LEGACY_TRACKS = Object.freeze([
  ["style", "画风"], ["color", "色彩"], ["layout", "图型"], ["scene", "场景"], ["recipe", "配方"], ["lamp", "灯锁"], ["compguide", "构图指南"],
]);
// Six v3 tracks, verbatim from internal/store/catalog_v3.go:14.
export const V3_TRACKS = Object.freeze([
  ["subject", "主体"], ["style", "画风"], ["lamp", "灯锁"], ["layout", "图型"], ["scene_family", "场景族"], ["series_template", "系列模板"],
]);
export const STYLE_STATUSES = Object.freeze(["production", "review_pending", "probe", "retired"]);
export const WORLD_STYLE_STATUSES = Object.freeze(["production", "review_pending"]);
export const REVIEW_MIN_REASON = 4;
export const REFERENCE_BADGE = "参考，不可用于生产";
// The v3 scene families mirror internal/zmf/catalog/v3.go manualSceneFamilies.
// No HTTP endpoint lists them, so the ids are copied from the backend constant
// instead of being invented in the browser.
export const V3_SCENE_FAMILIES = Object.freeze([
  { value: "SF-SG-01", label: "SF-SG-01 · 军帐内" },
  { value: "SF-SG-02", label: "SF-SG-02 · 楼船甲板" },
  { value: "SF-SG-03", label: "SF-SG-03 · 竹窗帷幕" },
  { value: "SF-SG-04", label: "SF-SG-04 · 江岸城楼" },
  { value: "SF-SG-05", label: "SF-SG-05 · 水面倒影" },
]);
// ST-SG-01 as built by internal/zmf/catalog/v3.go (lamp C-40, five scene families).
export const WORLD_TEMPLATE_ST_SG_01 = Object.freeze({
  id: "ST-SG-01", name: "青绶三国·江东帷帐", style_id: "ZM-R2-C", lamp_id: "C-40",
  scene_family_ids: Object.freeze(V3_SCENE_FAMILIES.map((family) => family.value)),
});

function textOf(...values) {
  for (const value of values) {
    const text = String(value ?? "").trim();
    if (text) return text;
  }
  return "";
}
function numberOrNull(value) {
  if (value === null || value === undefined || value === "") return null;
  const number = Number(value);
  return Number.isFinite(number) ? number : null;
}
function stringList(value) {
  if (Array.isArray(value)) return value.map((item) => String(item ?? "").trim()).filter(Boolean);
  const text = String(value ?? "").trim();
  return text ? [text] : [];
}

export function legacyRow(item = {}) {
  const payload = item.payload && typeof item.payload === "object" && !Array.isArray(item.payload) ? item.payload : {};
  return {
    card_id: textOf(item.cardId, item.card_id, item.id),
    track: textOf(item.track),
    source_version: textOf(item.sourceVersion, item.source_version),
    name: textOf(payload.generation_name, payload.name, item.generation_name),
    traits: textOf(payload.traits, payload.traits_raw),
    still: textOf(payload.img, payload.image),
    sources: Array.isArray(payload.sources) ? payload.sources.map(String) : [],
  };
}
// Feeds are one GET /api/zmf/legacy/{track} response each; a failed track stays
// visible as an error line rather than silently disappearing.
export function legacyGroups(feeds = [], tracks = LEGACY_TRACKS) {
  const byTrack = new Map();
  for (const feed of Array.isArray(feeds) ? feeds : []) {
    const track = textOf(feed?.track);
    if (track) byTrack.set(track, feed);
  }
  return tracks.map(([track, label]) => {
    const feed = byTrack.get(track) || { track, items: [] };
    return {
      track, label, error: textOf(feed.error),
      items: (Array.isArray(feed.items) ? feed.items : []).map(legacyRow).filter((row) => row.card_id),
    };
  });
}

export function v3TrackOf(item = {}) {
  return textOf(item.track, item.v3_track) || "style";
}
// zmf_catalog_map rows: legacy_card_id / action / reason (camelCase tolerated).
export function catalogMapRows(item = {}) {
  const raw = [item.catalog_map, item.catalogMap, item.map_rows, item.legacy_map].find((value) => Array.isArray(value));
  return (raw || []).map((row) => ({
    legacy_card_id: textOf(row?.legacy_card_id, row?.legacyCardId, row?.card_id),
    action: textOf(row?.action),
    reason: textOf(row?.reason),
  })).filter((row) => row.legacy_card_id);
}
export function v3Row(item = {}, track = "") {
  const payload = item.payload && typeof item.payload === "object" && !Array.isArray(item.payload) ? item.payload : null;
  const sources = Array.isArray(payload?.sources) ? payload.sources.map(String) : [];
  return {
    card_id: textOf(item.id, item.card_id, item.cardId),
    track: textOf(track) || v3TrackOf(item),
    generation_name: textOf(item.generation_name, item.name),
    status: textOf(item.status),
    origin: textOf(item.origin),
    selected_n: numberOrNull(item.selected_n ?? item.selected),
    total_n: numberOrNull(item.total_n ?? item.total),
    motion_pass_rate: numberOrNull(item.motion_pass_rate),
    map: catalogMapRows(item),
    payload,
    still: textOf(item.img, item.still) || sources.find((source) => /^BV[0-9A-Za-z]+\/s\d+$/.test(source)) || "",
    raw: item,
  };
}
// 素材库五类侧栏：画风 / 光色 / 构图 / 场景 / 主体。
// series_template 模板卡挂在「构图」类下（模板主要承载构图槽位布局）。
export const ATLAS_CATEGORIES = Object.freeze([
  ["style", "画风"], ["lamp", "光色"], ["layout", "构图"], ["scene_family", "场景"], ["subject", "主体"],
]);
export function atlasCategoryOf(track) {
  if (track === "lamp" || track === "color") return "lamp";
  if (track === "layout" || track === "compguide" || track === "series_template") return "layout";
  if (track === "scene_family" || track === "scene") return "scene_family";
  if (track === "subject") return "subject";
  if (track === "style") return "style";
  return "";
}
function pickText(...values) {
  for (const value of values) {
    const text = String(value ?? "").trim();
    if (text) return text;
  }
  return "";
}
// 中文名按各轨字段优先级取；都没有返回空串，由视图回退「未命名」。
// 优先级见 ZMF_UI_ATLAS2_REPORT.md「各轨 payload 实际键名」一节。
export function atlasCardName(row = {}) {
  const payload = row.payload && typeof row.payload === "object" && !Array.isArray(row.payload) ? row.payload : {};
  const track = row.track || "";
  if (track === "style") return pickText(payload.generation_name, payload.name, row.generation_name);
  if (track === "lamp" || track === "color") return pickText(payload.name_zh, payload.name);
  if (track === "layout" || track === "compguide") return pickText(payload.name, payload.generation_name);
  if (track === "scene_family" || track === "scene") return pickText(payload.title, payload.zmf_name, payload.name);
  if (track === "subject") return pickText(payload.name, payload.label, payload.generation_name);
  return pickText(payload.name, payload.generation_name, row.generation_name);
}
// 光色色板：payload.hex 可为字符串或数组；多段时分段画。无合法 HEX 返回空数组。
export function atlasHexList(row = {}) {
  const payload = row.payload && typeof row.payload === "object" && !Array.isArray(row.payload) ? row.payload : {};
  const raw = payload.hex ?? payload.colors ?? [];
  const list = Array.isArray(raw) ? raw : [raw];
  return list.map((hex) => String(hex ?? "").trim()).filter((hex) => /^#[0-9a-fA-F]{3,8}$/.test(hex));
}
// 排序：可用在前，其次待确认，再次试验，其余状态垫底。
const ATLAS_STATUS_ORDER = Object.freeze({ production: 0, review_pending: 1, probe: 2 });
export function atlasSortRows(rows = []) {
  return [...rows].sort((a, b) => (ATLAS_STATUS_ORDER[a.status] ?? 99) - (ATLAS_STATUS_ORDER[b.status] ?? 99));
}

export function v3Groups(items = [], tracks = V3_TRACKS) {
  const rows = (Array.isArray(items) ? items : []).map((item) => v3Row(item)).filter((row) => row.card_id);
  return tracks.map(([track, label]) => ({ track, label, items: rows.filter((row) => row.track === track) }));
}
// Detail rows fall back to the review fields when the server sends no payload blob.
export function payloadRows(card = {}) {
  const rows = [];
  const push = (key, value) => {
    const text = Array.isArray(value) ? value.filter(Boolean).join(" · ") : String(value ?? "").trim();
    if (text) rows.push({ key, value: text });
  };
  if (card.payload) {
    for (const [key, value] of Object.entries(card.payload)) push(key, value);
    return rows;
  }
  push("traits_before", card.raw?.traits_before);
  push("traits_after", card.raw?.traits_after);
  push("style_avoid", card.raw?.style_avoid);
  push("curation_notes", card.raw?.curation_notes);
  push("sources", card.raw?.sources);
  push("blockers", card.raw?.blockers);
  return rows;
}

// Status writes happen only on click: an invalid reason yields null, so no
// request is ever built from a half-filled form or during page load.
export function reasonValid(reason) {
  return Array.from(String(reason ?? "").trim()).length >= REVIEW_MIN_REASON;
}
export function styleStatusRequest(id, status, reason) {
  const cardId = textOf(id);
  if (!cardId) throw new Error("缺少风格卡 id");
  if (!STYLE_STATUSES.includes(status)) throw new Error(`status 必须是 ${STYLE_STATUSES.join(" / ")}`);
  if (!reasonValid(reason)) return null;
  return {
    method: "POST",
    path: `/api/zmf/styles/${encodeURIComponent(cardId)}/status`,
    body: { status, confirmed: true, reason: String(reason).trim() },
  };
}
export async function submitStyleStatus(request, id, status, reason) {
  const call = styleStatusRequest(id, status, reason);
  if (!call) return { sent: false, card: null };
  const card = await request(call.method, call.path, call.body);
  return { sent: true, card };
}
export async function loadStyleReview(request) {
  const body = await request("GET", "/api/zmf/styles/review");
  return {
    items: Array.isArray(body?.items) ? body.items : [],
    total: numberOrNull(body?.total) ?? 0,
    production: numberOrNull(body?.production) ?? 0,
    probe: numberOrNull(body?.probe) ?? 0,
  };
}
export function reviewCard(item = {}) {
  return {
    id: textOf(item.id, item.card_id),
    generation_name: textOf(item.generation_name),
    status: textOf(item.status),
    traits_before: String(item.traits_before ?? ""),
    traits_after: String(item.traits_after ?? ""),
    style_avoid: stringList(item.style_avoid),
    curation_notes: stringList(item.curation_notes),
    sources: numberOrNull(item.sources) ?? 0,
    selected_n: numberOrNull(item.selected_n) ?? 0,
    total_n: numberOrNull(item.total_n) ?? 0,
    blockers: stringList(item.blockers),
    logs: (Array.isArray(item.logs) ? item.logs : []).slice(0, 5),
  };
}

const REFERENCE_SOURCES = Object.freeze(["reference", "reference_library", "reference-library", "handraw"]);
export function isReferenceItem(item) {
  if (!item || typeof item !== "object") return false;
  if (item.not_for_production === true || item.notForProduction === true) return true;
  if (textOf(item.kind, item.library_kind).toLowerCase() === "reference_library") return true;
  return REFERENCE_SOURCES.includes(textOf(item.source).toLowerCase());
}
// The pack only exposes reference rows through ordinary resource reads, so the
// reference tab filters those responses instead of inventing a route.
export function referenceItems(feeds = []) {
  const items = [];
  for (const feed of Array.isArray(feeds) ? feeds : []) {
    const kind = textOf(feed?.kind);
    for (const item of Array.isArray(feed?.items) ? feed.items : []) {
      if (!isReferenceItem(item)) continue;
      items.push({ kind, card_id: resourceCode(item), name: resourceName(item), traits: resourceTraits(item), source: textOf(item.source) });
    }
  }
  return items;
}
export function referenceErrors(feeds = []) {
  return (Array.isArray(feeds) ? feeds : [])
    .filter((feed) => textOf(feed?.error))
    .map((feed) => `${textOf(feed.kind)}：${textOf(feed.error)}`);
}

// World dropdowns: only v3 style cards that are production or review_pending and
// never the legacy FA-/CR- id families; lamps are exactly C-37–C-42.
const STYLE_ID_DENY = Object.freeze(["FA-", "CR-"]);
export function styleIdAllowed(value) {
  const id = textOf(value);
  return Boolean(id) && !STYLE_ID_DENY.some((prefix) => id.toUpperCase().startsWith(prefix));
}
export function worldStyleOptions(items = []) {
  return (Array.isArray(items) ? items : [])
    .map((item) => ({ id: textOf(item.id, item.card_id), status: textOf(item.status), name: textOf(item.generation_name, item.name) }))
    .filter((row) => row.id && WORLD_STYLE_STATUSES.includes(row.status) && styleIdAllowed(row.id))
    .map((row) => ({ value: row.id, status: row.status, label: `${row.id}${row.name ? ` · ${row.name}` : ""} · ${row.status}` }));
}
export function worldLampOptions() {
  return ZM_LIGHT_LOCKS.map((value) => ({ value, label: value }));
}
export function worldSceneFamilyOptions(items = []) {
  const merged = new Map(V3_SCENE_FAMILIES.map((option) => [option.value, option]));
  for (const item of Array.isArray(items) ? items : []) {
    if (textOf(item?.track) !== "scene_family") continue;
    const value = textOf(item.id, item.card_id);
    if (!value) continue;
    const name = textOf(item.name, item.generation_name);
    merged.set(value, { value, label: name ? `${value} · ${name}` : value });
  }
  return [...merged.values()];
}
export function applyWorldTemplate(template = WORLD_TEMPLATE_ST_SG_01, options = {}) {
  const styles = Array.isArray(options.styles) ? options.styles : [];
  const lamps = Array.isArray(options.lamps) ? options.lamps : worldLampOptions();
  const families = Array.isArray(options.sceneFamilies) ? options.sceneFamilies : V3_SCENE_FAMILIES;
  const style = template?.style_id && styles.some((option) => option.value === template.style_id)
    ? template.style_id : (styles[0]?.value || template?.style_id || "");
  const lamp = lamps.some((option) => option.value === template?.lamp_id) ? template.lamp_id : (lamps[0]?.value || "");
  const ids = (template?.scene_family_ids || []).filter((id) => families.some((option) => option.value === id));
  return {
    style_id: style, lamp_id: lamp,
    scene_family_ids: ids.length ? [...ids] : families.slice(0, 1).map((option) => option.value),
  };
}

// The single-spec trial goes through the unified task entry: the server re-runs
// Resolve → Validate → Compile → Apply. Only the compiled Spec is sent; never a hand-edited prompt.
export function trialRequest(compiled, seed = 0) {
  const spec = compiled?.spec;
  if (!spec || typeof spec !== "object" || Array.isArray(spec)) throw new Error("请先编译当前 Spec，再提交出图");
  const modelProfileHash = String(spec.model_profile_hash || compiled.modelProfileHash || "").trim();
  if (!modelProfileHash) throw new Error("编译结果缺少 model_profile_hash，无法进入统一生成链");
  if (!Number.isSafeInteger(seed) || seed < 0) throw new Error("seed 必须是非负整数");
  const outputMode = compiled.output_mode || compiled.outputMode || "";
  if (!["natural", "bbox"].includes(outputMode)) throw new Error("output_mode 必须是 natural 或 bbox");
  return { spec, modelProfileHash, outputMode, seed, generate: true };
}

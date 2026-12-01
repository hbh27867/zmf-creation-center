import { api } from "./api.js";
import { LABELS, t } from "./zmf-labels.js";

export const V2_MODE_KEY = "zmf-v2-api-mode";
export const V2_MOCK_KEY = "zmf-v2-mock-v1";
export const PLATFORMS = ["xiaohongshu", "douyin", "bilibili", "weixin_channels"];
export const TRIAGE_STATES = ["pending", "accept", "reject", "hold"];
export const CHECK_STATES = ["unknown", "pass", "fail"];
export const V2_GROUP_HARD_LIMIT = 360;
export const V2_IMAGE_HARD_LIMIT = 406;

const SLOT_TEMPLATE = [
  ["晨启·朱雀街", "街道", "晨光", "推镜", "主角沿长街入画，衣袖被晨风扬起"],
  ["茶烟·东市", "室内", "暖灯", "横移", "茶盏热气升起，市集人影在窗后缓慢移动"],
  ["雨檐·更鼓", "街道", "雨光", "固定", "雨滴沿瓦当落下，更鼓声由远及近"],
  ["舟行·洛水", "水岸", "天光", "跟拍", "小舟顺流前行，岸边柳枝轻扫水面"],
  ["书斋·听雨", "室内", "暖灯", "缓慢推近", "翻页声与雨声交织，烛火轻轻摇曳"],
  ["灯市·黄昏", "街道", "黄昏", "环绕", "人群错身而过，灯盏逐一亮起"],
  ["山林·寻鹿", "山野", "林光", "跟随", "主角穿林前行，白鹿在雾中短暂驻足"],
  ["楼台·月出", "楼阁", "月光", "升降", "月升过飞檐，远处山影层层显现"],
  ["古桥·重逢", "水岸", "雨光", "拉远", "两人在桥心相认，纸伞沿石桥缓慢移动"],
  ["庭院·落叶", "庭院", "午后", "固定", "一片落叶旋过石阶，猫在墙头睁眼"],
  ["云海·鹤归", "山野", "晨光", "航拍", "群鹤穿过云海，山门在雾中显现"],
  ["雪径·独行", "山野", "冷光", "跟拍", "脚印向雪山延伸，披风在风中鼓起"],
  ["河灯·星夜", "水岸", "月光", "横移", "河灯顺水流散，星光在水面碎成细金"],
  ["城门·远望", "城墙", "黎明", "缓慢拉远", "城门开启，旅人背影没入晨雾"],
  ["归途·天明", "道路", "晨光", "跟随", "主角回望来路，第一缕阳光越过山脊"],
];

const PALETTES = [
  ["#eadfc8", "#405b59", "#a8442d", "#d5b46a"],
  ["#e8e1d2", "#314754", "#8d3e35", "#be9c65"],
  ["#e5e7dc", "#3e5950", "#9a5037", "#d6c28e"],
  ["#e9dfd2", "#4b4a67", "#a64b36", "#c8aa79"],
  ["#efe7d6", "#355b62", "#b45d3d", "#d5bd83"],
];

function clone(value) {
  return value == null ? value : JSON.parse(JSON.stringify(value));
}

function nowISO() {
  return new Date().toISOString();
}

function uid(prefix) {
  return `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

export function mockArt(seed = 1, portrait = false) {
  const n = Math.abs(Number(seed) || 1);
  const p = PALETTES[n % PALETTES.length];
  const w = portrait ? 720 : 1280;
  const h = portrait ? 1280 : 800;
  const moonX = 180 + (n * 83) % (w - 360);
  const moonY = 120 + (n * 37) % 230;
  const ridge = (base, amp, offset, color, opacity = 1) => {
    let d = `M0 ${h} L0 ${base}`;
    for (let x = 0; x <= w; x += 80) {
      const y = base - ((x * (n + 3) + offset * 170) % amp) - 20;
      d += ` L${x} ${y}`;
    }
    return `${d} L${w} ${h} Z`;
  };
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}">
  <defs>
    <linearGradient id="sky" x1="0" y1="0" x2="0" y2="1"><stop stop-color="${p[0]}"/><stop offset="1" stop-color="${p[1]}"/></linearGradient>
    <linearGradient id="water" x1="0" y1="0" x2="0" y2="1"><stop stop-color="${p[1]}"/><stop offset="1" stop-color="#182d31"/></linearGradient>
    <filter id="grain"><feTurbulence baseFrequency=".65" numOctaves="3" seed="${n}" type="fractalNoise"/><feColorMatrix type="saturate" values="0"/><feComponentTransfer><feFuncA type="linear" slope=".09"/></feComponentTransfer></filter>
  </defs>
  <rect width="${w}" height="${h}" fill="url(#sky)"/>
  <circle cx="${moonX}" cy="${moonY}" r="${portrait ? 62 : 78}" fill="${p[3]}" opacity=".88"/>
  <g fill="none" stroke="${p[0]}" stroke-linecap="round" opacity=".28">
    <path d="M40 ${moonY + 90} Q${w * .3} ${moonY + 20} ${w * .58} ${moonY + 100} T${w - 20} ${moonY + 55}" stroke-width="12"/>
    <path d="M0 ${moonY + 150} Q${w * .35} ${moonY + 80} ${w} ${moonY + 145}" stroke-width="5"/>
  </g>
  <path d="${ridge(h * .55, 150, n, p[1], .45)}" fill="${p[1]}" opacity=".42"/>
  <path d="${ridge(h * .66, 190, n + 2, p[1], .68)}" fill="${p[1]}" opacity=".7"/>
  <path d="${ridge(h * .76, 130, n + 5, "#233c3c", .9)}" fill="#233c3c"/>
  <rect y="${h * .76}" width="${w}" height="${h * .24}" fill="url(#water)"/>
  <g stroke="${p[3]}" opacity=".25" fill="none">
    <path d="M0 ${h * .83} H${w}" stroke-width="3"/><path d="M${w * .1} ${h * .9} H${w * .8}" stroke-width="2"/><path d="M${w * .25} ${h * .96} H${w * .92}" stroke-width="4"/>
  </g>
  <g transform="translate(${w * .68} ${h * .57})" fill="#1d302e">
    <path d="M-95 0 H95 L70 18 H-70 Z"/><path d="M-68 -35 H68 L92 0 H-92 Z"/><path d="M-42 -66 H42 L62 -35 H-62 Z"/>
    <rect x="-52" y="18" width="104" height="105"/><rect x="-12" y="48" width="24" height="75" fill="${p[3]}" opacity=".65"/>
    <path d="M-110 123 H110" stroke="#1d302e" stroke-width="12"/>
  </g>
  <g fill="#1b302d"><path d="M${w * .12} ${h * .78} q30 -160 60 0 q-28 -90 -60 0"/><path d="M${w * .18} ${h * .79} q22 -120 46 0 q-20 -70 -46 0"/></g>
  <g fill="none" stroke="#263b38" stroke-width="5" stroke-linecap="round" opacity=".85">
    <path d="M${w * .3} ${moonY} q18 -18 36 0 q18 -18 36 0"/><path d="M${w * .42} ${moonY + 38} q13 -13 26 0 q13 -13 26 0"/>
  </g>
  <rect width="${w}" height="${h}" filter="url(#grain)" opacity=".55"/>
  <rect x="18" y="18" width="${w - 36}" height="${h - 36}" fill="none" stroke="${p[3]}" opacity=".28" stroke-width="2"/>
</svg>`;
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

function makeCandidate(seriesId, slot, index) {
  const hasPrimary = [1, 2, 3, 5, 8].includes(slot.slot_no);
  const selected = index === 0 && hasPrimary;
  const state = hasPrimary && index <= 1 ? "accept" : TRIAGE_STATES[(slot.slot_no + index) % 4];
  return {
    id: `cand-${seriesId}-${slot.slot_no}-${index + 1}`,
    slot_id: slot.id,
    series_id: seriesId,
    image: mockArt(Number(seriesId.slice(-1)) * 100 + slot.slot_no * 4 + index),
    portrait_image: "",
    semantic_signature: `sig-${seriesId}-${slot.slot_no}-${index + 1}`,
    triage_pass: state,
    role: selected ? "primary" : (state === "accept" ? "backup" : "candidate"),
    selected,
    reviewer_type: "auto",
    series_check: index === 2 && slot.slot_no % 4 === 0 ? "fail" : "pass",
    motion_check: index === 1 && slot.slot_no % 5 === 0 ? "fail" : "pass",
    motion_risk: index === 0 && slot.slot_no === 4,
    series_mismatch: index === 2 && slot.slot_no % 4 === 0,
    consistency: { style: "pass", palette: "pass", light: "pass", character: "pass", scene: "pass" },
    motion: { camera: "pass", action: "pass", trajectory: "pass", rhythm: "pass", continuity: "pass" },
    auto_degraded: index === 0 && slot.slot_no === 4,
    source: "mock",
  };
}

function makeSeries(id, name, world, index) {
  const locks = { style: true, color: true, light: true, scene_family: false, costume: true };
  const series = {
    id, name, world,
    style: index === 0 ? "宋式山水 · 绢本设色" : "山海异闻 · 木刻彩印",
    color: index === 0 ? "黛青 / 朱砂 / 米金" : "石青 / 赭红 / 雾白",
    light: index === 0 ? "晨昏柔光，局部暖灯" : "漫射天光，边缘银光",
    scene_family: index === 0 ? "长安城乡" : "东海群岛",
    costume: index === 0 ? "圆领袍、披帛、木簪" : "短褐、蓑衣、贝饰",
    locks,
    reference_images: [mockArt(index + 1), mockArt(index + 9)],
    created_at: nowISO(),
    status: "active",
  };
  const slots = SLOT_TEMPLATE.map(([title, scene_family, light, camera, action], i) => {
    const slot = {
      id: `slot-${id}-${i + 1}`,
      slot_id: `slot-${id}-${i + 1}`,
      series_id: id,
      slot_no: i + 1,
      order: i + 1,
      title,
      scene_family: i === 0 ? series.scene_family : scene_family,
      light,
      camera,
      action,
      composition: i === 0 || i === 14 ? "主体居中偏上，下留白 20%" : "三分法，前景遮挡",
      costume: series.costume,
      notes: "",
      reference_images: clone(series.reference_images),
    };
    slot.candidates = Array.from({ length: i === 0 ? 4 : 3 }, (_, c) => makeCandidate(id, slot, c));
    return slot;
  });
  return { series, slots };
}

// Mock 目录四轨示例卡：字段与 style 轨一致，编号沿用仓库 ZM-* 惯例。
const MOCK_CATALOG_TRACKS = Object.freeze({
  lamp: [["ZM-C-37", "晨昏柔光，局部暖灯"], ["ZM-C-38", "夜雨冷光，檐下暖黄"], ["ZM-C-39", "雾中天光，均匀漫射"]],
  layout: [["ZM-U-L-001", "主体居中偏上，下留白"], ["ZM-U-L-002", "三分法，前景遮挡"], ["ZM-U-L-003", "对角线动线，远山压边"]],
  scene_family: [["ZM-SF-01", "青瓦长街"], ["ZM-SF-02", "水岸舟楫"], ["ZM-SF-03", "庭院落叶"]],
  subject: [["ZM-SBJ-01", "夜行旅人"], ["ZM-SBJ-02", "提灯少女"], ["ZM-SBJ-03", "白鹿入雾"]],
});

function mockCatalogTrack(track) {
  const cards = MOCK_CATALOG_TRACKS[track] || [];
  return {
    items: cards.map(([card_id, generation_name], index) => ({
      card_id, track, status: index === 1 ? "probe" : "production", origin: "derived",
      generation_name, selected_n: index, total_n: 3 + index,
      payload: { traits: generation_name }, catalog_map: [], transform_version: "v3-mock",
    })),
    track, total: cards.length,
  };
}

function quotaFor(slot) {
  const candidates = slot.candidates || [];
  const selected = candidates.filter((c) => c.selected && c.role !== "rejected").length;
  const backups = candidates.filter((c) => !c.selected && c.role === "backup").length;
  if (selected >= 1 && backups >= 1) return { state: "filled", decision: "S1", quota: 0, label: "主备齐备" };
  if (selected >= 1 && backups === 0) return { state: "topping", decision: "S2", quota: 2, label: "补备用" };
  if (selected === 0 && candidates.length >= 12) return { state: "redesign", decision: "S4", quota: 0, label: "重新设计" };
  if (candidates.some((c) => c.series_mismatch)) return { state: "relock", decision: "S5", quota: 1, label: "重新锁定" };
  if (candidates.some((c) => c.motion_risk)) return { state: "motion_risk", decision: "S6", quota: 1, label: "动态风险" };
  return { state: "pending", decision: "S3", quota: 3, label: "修复 Spec" };
}

function seedState() {
  const first = makeSeries("series-1", "雨隐长安", "暮春长安，细雨落在青瓦与河灯之间。旅人循更鼓入城，在十五个镜头里完成一次归途。", 0);
  const second = makeSeries("series-2", "山海邮局", "海岛上的邮局只在潮汐变换时出现。白鹿、纸船与远山信件串起一段温柔的异闻。", 1);
  const plans = [
    {
      id: "night-1", series_id: "series-1", name: "长安 · 槽位补图", status: "planned", frozen: false,
      budget: 75, quota_unit: "image", hard_limit: 406, main_budget: 52, backup_budget: 23,
      created_at: nowISO(), started_at: "", last_heartbeat_at: "", estimated_remaining_minutes: 48,
      disk_free_bytes: 86 * 1024 ** 3, comfyui_healthy: true, queue_depth: 0,
      items: first.slots.map((s) => ({ id: `item-night1-${s.slot_no}`, plan_id: "night-1", series_id: s.series_id, slot_id: s.id, slot_no: s.slot_no, status: "planned", quota: 3, candidate_count: s.candidates.length, attempt: 0, task_id: "", spec_hash: `sha256:planned-${s.slot_no}`, error_code: "" })),
    },
    {
      id: "night-2", series_id: "series-2", name: "山海 · 夜间主攻", status: "running", frozen: true,
      budget: 75, quota_unit: "image", hard_limit: 406, main_budget: 52, backup_budget: 23,
      created_at: nowISO(), started_at: nowISO(), last_heartbeat_at: nowISO(), estimated_remaining_minutes: 26,
      disk_free_bytes: 82 * 1024 ** 3, comfyui_healthy: true, queue_depth: 2,
      items: second.slots.map((s, i) => {
        const status = i < 8 ? "succeeded" : i < 10 ? "running" : i === 10 ? "failed" : i === 11 ? "unknown" : i === 12 ? "submitted" : "compiled";
        return { id: `item-night2-${s.slot_no}`, plan_id: "night-2", series_id: s.series_id, slot_id: s.id, slot_no: s.slot_no, status, quota: 3, candidate_count: s.candidates.length, attempt: status === "failed" ? 1 : 0, task_id: status === "planned" ? "" : `task-h3-${s.slot_no}`, spec_hash: `sha256:frozen-${s.slot_no}`, error_code: status === "failed" ? "E_RENDER" : status === "unknown" ? "SUBMIT_TIMEOUT" : "" };
      }),
    },
  ];
  const clips = [
    { id: "clip-1", series_id: "series-1", slot_id: first.slots[0].id, slot_no: 1, status: "succeeded", resolution: "2k", duration_sec: 4, retry_count: 0, cost_usd: .18, verdict: "accepted", remote_task_id: "h3-mock-1", video_url: "", created_at: nowISO() },
    { id: "clip-2", series_id: "series-1", slot_id: first.slots[1].id, slot_no: 2, status: "running", resolution: "768p", duration_sec: 4, retry_count: 0, cost_usd: .08, verdict: "pending", remote_task_id: "h3-mock-2", video_url: "", created_at: nowISO() },
    { id: "clip-3", series_id: "series-1", slot_id: first.slots[2].id, slot_no: 3, status: "failed", resolution: "768p", duration_sec: 4, retry_count: 1, cost_usd: .08, verdict: "pending", remote_task_id: "h3-mock-3", video_url: "", error_code: "E_VIDEO_RENDER", created_at: nowISO() },
    { id: "clip-4", series_id: "series-1", slot_id: first.slots[3].id, slot_no: 4, status: "unknown", resolution: "2k", duration_sec: 4, retry_count: 0, cost_usd: .18, verdict: "pending", remote_task_id: "h3-mock-4", video_url: "", error_code: "QUERY_TIMEOUT", created_at: nowISO() },
  ];
  const publishes = [
    { id: "pub-1", series_id: "series-1", platform: "xiaohongshu", title: "雨隐长安｜十五帧归途", url: "https://www.xiaohongshu.com/", note: "手动登记，未自动发布", status: "published", published_at: nowISO() },
    { id: "pub-2", series_id: "series-1", platform: "bilibili", title: "雨隐长安 · 动态化样片", url: "https://www.bilibili.com/", note: "样片链接", status: "published", published_at: nowISO() },
  ];
  return {
    version: 1,
    series: [first.series, second.series],
    slots: [...first.slots, ...second.slots],
    plans,
    clips,
    publishes,
    catalogActive: { version: null, available: [{ version: "v3-a", cards: 4 }, { version: "v3-b", cards: 5 }, { version: "v3-test", cards: 6 }] },
    quotaOverrides: {},
    events: [
      { ts: nowISO(), plan_id: "night-2", item_id: "item-night2-12", series_id: "series-2", slot_id: second.slots[11].id, stage: "submit", status: "unknown", attempt: 1, task_id: "task-h3-12", spec_hash: "sha256:frozen-12", error_code: "SUBMIT_TIMEOUT", message: "提交超时，等待人工对账", duration_ms: 30000 },
      { ts: nowISO(), plan_id: "night-2", item_id: "item-night2-11", series_id: "series-2", slot_id: second.slots[10].id, stage: "result", status: "failed", attempt: 1, task_id: "task-h3-11", spec_hash: "sha256:frozen-11", error_code: "E_RENDER", message: "远端渲染失败", duration_ms: 42000 },
    ],
  };
}

function mockImageSource(value) {
  const source = text(value);
  if (!source) return "";
  return /^(data:|https?:|\/)/.test(source) ? source : `/files/local?p=${encodeURIComponent(source)}`;
}

function fail(status, code, message) {
  const error = new Error(message);
  error.status = status;
  error.code = code;
  return error;
}

function validateChecks(body) {
  for (const key of ["consistency", "motion"]) {
    const group = body[key];
    if (!group || typeof group !== "object") throw fail(422, "E_REVIEW_CHECKS", `${key} 必须包含五项检查`);
    const values = Object.values(group);
    if (values.length !== 5 || values.some((v) => !CHECK_STATES.includes(v))) {
      throw fail(422, "E_REVIEW_CHECKS", `${key} 必须恰好包含五项 pass/fail/unknown 检查`);
    }
  }
  if (!CHECK_STATES.includes(body.series_check) || !CHECK_STATES.includes(body.motion_check)) {
    throw fail(422, "E_REVIEW_CHECKS", "系列与可动性总评无效");
  }
}

export function createV2MockStore(options = {}) {
  const reviewUndo = new Map();
  const storage = options.storage === undefined ? safeStorage() : options.storage;
  let state;
  try {
    state = storage?.getItem(V2_MOCK_KEY) ? JSON.parse(storage.getItem(V2_MOCK_KEY)) : null;
  } catch { state = null; }
  if (!state || state.version !== 1 || !Array.isArray(state.slots) || state.slots.length < 30) state = seedState();
  const persist = () => {
    try { storage?.setItem(V2_MOCK_KEY, JSON.stringify(state)); } catch { /* Keep the in-memory mock usable if storage is full. */ }
  };
  persist();

  function mockReviewSummary() {
    const verdicts = { selected: 0, backup: 0, rejected: 0, null: 0, pending: 0 };
    const missing_selected = [];
    for (const slot of state.slots) {
      let selected = 0;
      for (const candidate of slot.candidates || []) {
        const verdict = ["selected", "backup", "rejected", "null"].includes(candidate.verdict) ? candidate.verdict : "pending";
        verdicts[verdict] += 1;
        if (candidate.selected) selected += 1;
      }
      if (!selected) missing_selected.push(slot.slot_no);
    }
    const total = Object.entries(verdicts).reduce((sum, [key, count]) => sum + (key === "null" ? 0 : count), 0);
    return { slots: state.slots.map((slot) => ({ slot_no: slot.slot_no, selected: (slot.candidates || []).filter((c) => c.selected).length, backup: (slot.candidates || []).filter((c) => c.role === "backup").length })), verdicts, ratios: Object.fromEntries(Object.entries(verdicts).map(([key, count]) => [key, total ? count / total : 0])), batch_warnings: { "mock-batch": "mock 抽样批次：请结合人工复核结果检查淘汰质量" }, total, unattributed: 0, motion_risk: 0, series_mismatch: 0, missing_selected };
  }
  function mockQueue(seriesID, cohort) {
    const queue = { cohort, items: [], triage: [], pending: 0 };
    for (const series of state.series) {
      if (seriesID && series.id !== seriesID) continue;
      for (const slot of state.slots.filter((entry) => entry.series_id === series.id).sort((a, b) => a.order - b.order)) {
        const primary = (slot.candidates || []).find((candidate) => candidate.selected);
        const reference = primary ? (primary.image_id || primary.image || "") : "";
        for (const candidate of slot.candidates || []) {
          if (cohort === "portrait" || cohort === "probe") continue;
          if (["selected", "backup", "rejected", "null"].includes(candidate.verdict)) continue;
          const passed = candidate.triage_pass === true;
          const item = { candidate: { ...clone(candidate), triage_pass: passed, verdict: "", file: mockImageSource(candidate.file || candidate.image_url || candidate.image) }, series_id: series.id, series_name: series.name, slot: clone(slot), reference_image_id: reference, reference_image: mockImageSource(reference) };
          queue[passed ? "items" : "triage"].push(item);
          queue.pending += 1;
        }
      }
    }
    return queue;
  }

  function mockTaskQueue() {
    const active = new Set(["planned", "compiled", "submitting", "submitted", "running", "unknown", "stop_requested"]);
    const tasks = [];
    for (const plan of state.plans) {
      for (const item of plan.items || []) {
        const created = Date.parse(item.created_at || plan.created_at || "") || Date.now();
        const updated = Date.parse(item.updated_at || plan.last_heartbeat_at || "") || created;
        const end = active.has(item.status) ? Date.now() : updated;
        const outputPaths = (item.stage_images || []).map((entry) => entry.image).filter(Boolean);
        tasks.push({ id: item.id, kind: "nightrun", plan_id: plan.id, series_id: item.series_id, slot_id: item.slot_id,
          task_id: item.task_id || "", status: item.status, created_at: new Date(created).toISOString(), updated_at: new Date(updated).toISOString(),
          elapsed_seconds: Math.max(0, Math.floor((end - created) / 1000)), output_paths: outputPaths, output_path: outputPaths[0] || "",
          error_code: item.error_code || "", message: item.error_code || "" });
      }
    }
    for (const clip of state.clips) {
      const created = Date.parse(clip.created_at || "") || Date.now();
      const updated = Date.parse(clip.updated_at || clip.created_at || "") || created;
      const end = active.has(clip.status) ? Date.now() : updated;
      const outputPaths = [clip.file_path || clip.video_url].filter(Boolean);
      tasks.push({ id: clip.id, kind: "h3", series_id: clip.series_id, slot_id: clip.slot_id, task_id: clip.remote_task_id || "",
        status: clip.status, created_at: new Date(created).toISOString(), updated_at: new Date(updated).toISOString(),
        elapsed_seconds: Math.max(0, Math.floor((end - created) / 1000)), output_paths: outputPaths, output_path: outputPaths[0] || "",
        error_code: clip.error_code || "", message: clip.error_message || clip.error_code || "", duration_seconds: clip.duration_sec || 4,
        resolution: clip.resolution || "", cost_usd: Number(clip.cost_usd || 0) });
    }
    tasks.sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at) || a.id.localeCompare(b.id));
    return { active_count: tasks.filter((task) => active.has(task.status)).length, tasks };
  }

  function mockControllerStatus() {
    const running = state.plans.some((plan) => plan.status === "running") && !state.controllerStopRequested;
    return { status: state.controllerStopRequested ? "stop_requested" : running ? "running" : "exited", pid: running ? 4242 : 0,
      process_created_at: running ? nowISO() : null, exited: !running, stop_requested: Boolean(state.controllerStopRequested),
      locks: running ? [{ scope: "nightrun:active", owner: "mock", expires_at: Math.floor(Date.now() / 1000) + 300 }] : [],
      comfyui: { reachable: true, running: running ? 1 : 0, pending: running ? 1 : 0 },
      log_tail: running ? "mock nightrun active\n" : "", log_tail_bytes: running ? "mock nightrun active\n".length : 0 };
  }

  const seriesDetail = (id) => {
    const series = state.series.find((s) => s.id === id);
    if (!series) throw fail(404, "not_found", "系列不存在");
    const slots = state.slots.filter((s) => s.series_id === id).sort((a, b) => a.order - b.order).map((s) => ({ ...clone(s), quota: quotaFor(s) }));
    return { series: clone(series), slots };
  };

  const findSlot = (seriesId, slotId) => {
    const slot = state.slots.find((s) => s.series_id === seriesId && (s.id === slotId || s.slot_id === slotId));
    if (!slot) throw fail(404, "not_found", "槽位不存在");
    return slot;
  };

  const addEvent = (event) => {
    state.events.unshift({ ts: nowISO(), ...event });
    state.events = state.events.slice(0, 300);
  };

  async function request(method, path, body = {}) {
    const route = String(path).split("?")[0];
    const m = String(method || "GET").toUpperCase();
    let result;

    if (m === "GET" && route === "/api/zmf/series") {
      result = { series: state.series.map((series) => {
        const slots = state.slots.filter((s) => s.series_id === series.id);
        return { ...clone(series), slot_count: slots.length, candidate_count: slots.reduce((n, s) => n + s.candidates.length, 0), selected_count: slots.reduce((n, s) => n + s.candidates.filter((c) => c.selected).length, 0), review_pending: slots.reduce((n, s) => n + s.candidates.filter((c) => c.triage_pass === "pending" || c.triage_pass === false).length, 0) };
      }) };
      result.items = result.series;
    } else if (m === "GET" && route === "/api/zmf/today") {
      const cohorts = { main: 0, probe: 0, portrait: 0 };
      state.slots.forEach((slot) => (slot.candidates || []).forEach((candidate) => {
        if (candidate.verdict) return;
        cohorts.main += 1;
      }));
      result = { today: { date: nowISO().slice(0, 10), active_series: state.series.length, total_slots: state.slots.length, filled_slots: state.slots.filter((slot) => slot.candidates.some((c) => c.selected)).length, pending_review: cohorts.main, pending_probe: cohorts.probe, pending_portrait: cohorts.portrait, pending_cohorts: cohorts, series: state.series.map((series) => ({ series: clone(series) })) } };
    } else if (m === "GET" && route === "/api/zmf/review/queue") {
      const seriesID = new URLSearchParams(String(path).split("?")[1] || "").get("series_id") || "";
      const cohort = new URLSearchParams(String(path).split("?")[1] || "").get("cohort") || "main";
      result = mockQueue(seriesID, cohort);
    } else if (m === "GET" && route === "/api/zmf/review/summary") {
      const seriesID = new URLSearchParams(String(path).split("?")[1] || "").get("series_id") || "";
      const summary = mockReviewSummary();
      result = seriesID ? { ...summary, slots: summary.slots.filter((slot) => state.slots.some((entry) => entry.series_id === seriesID && entry.slot_no === slot.slot_no)), missing_selected: summary.missing_selected.filter((no) => state.slots.some((entry) => entry.series_id === seriesID && entry.slot_no === no)) } : summary;
    } else if (m === "GET" && route === "/api/zmf/review/rerun-draft") {
      result = { items: [], frozen: false, started: false };
    } else if (m === "GET" && route === "/api/zmf/review/sample") {
      result = { samples: [], report: null };
    } else if (m === "POST" && route === "/api/zmf/review/sample") {
      const count = list(body.results).length;
      result = { batch_id: text(body.batch_id), sample_count: count, overturned: 0, overturn_rate: 0, warning: "", original_hidden: true };
    } else if (m === "POST" && route === "/api/zmf/review/export") {
      result = { path: `mock-review-${text(body.batch_id) || "batch"}.csv` };
    } else if (m === "POST" && route === "/api/zmf/series") {
      const name = String(body.name || "").trim();
      if (!name) throw fail(422, "E_SERIES_NAME", "系列名称不能为空");
      const id = uid("series");
      const created = makeSeries(id, name, String(body.world || "尚未填写世界观"), state.series.length);
      created.series.style = String(body.style || created.series.style);
      created.series.color = String(body.color || created.series.color);
      created.series.light = String(body.light || created.series.light);
      created.series.scene_family = String(body.scene_family || created.series.scene_family);
      created.series.costume = String(body.costume || created.series.costume);
      created.series.locks = { ...created.series.locks, ...(body.locks || {}) };
      created.series.reference_images = Array.isArray(body.reference_images) ? body.reference_images.slice(0, 5) : created.series.reference_images;
      created.slots.forEach((slot) => { slot.reference_images = clone(created.series.reference_images); });
      state.series.push(created.series);
      state.slots.push(...created.slots);
      result = seriesDetail(id);
    } else if (m === "GET" && /^\/api\/zmf\/series\/[^/]+\/summary$/.test(route)) {
      const seriesId = decodeURIComponent(route.split("/")[4]);
      const detail = seriesDetail(seriesId);
      result = { summary: { total_slots: detail.slots.length, selected_images: detail.slots.reduce((n, slot) => n + slot.candidates.filter((c) => c.selected).length, 0), pending_review: detail.slots.reduce((n, slot) => n + slot.candidates.filter((c) => c.triage_pass === "pending" || c.triage_pass === false).length, 0), pending_portrait: 0, ready_for_motion: detail.slots.filter((slot) => slot.candidates.some((c) => c.selected && c.motion_check === "pass")).length } };
    } else if (m === "GET" && /^\/api\/zmf\/series\/[^/]+\/today$/.test(route)) {
      result = { today: { date: nowISO().slice(0, 10), series: [], pending_cohorts: { main: 0, probe: 0, portrait: 0 } } };
    } else if (m === "GET" && /^\/api\/zmf\/series\/[^/]+$/.test(route)) {
      result = seriesDetail(decodeURIComponent(route.split("/")[4]));
    } else if (m === "PATCH" && /^\/api\/zmf\/series\/[^/]+\/slots\/[^/]+$/.test(route)) {
      const [, , , , seriesId, , slotId] = route.split("/");
      const series = state.series.find((s) => s.id === seriesId);
      const slot = findSlot(seriesId, decodeURIComponent(slotId));
      for (const key of ["style", "color", "light", "scene_family", "costume"]) {
        if (body[key] !== undefined && series?.locks?.[key] && body[key] !== series[key]) {
          throw fail(422, "E_FIELD_LOCKED", `${key} 已锁定，不能直接修改槽位字段`);
        }
      }
      const allowed = ["title", "scene_family", "light", "camera", "action", "composition", "costume", "notes", "reference_images"];
      for (const key of allowed) if (body[key] !== undefined) slot[key] = clone(body[key]);
      result = { slot: clone(slot) };
    } else if (m === "POST" && /^\/api\/zmf\/series\/[^/]+\/review$/.test(route)) {
      const seriesId = decodeURIComponent(route.split("/")[4]);
      const slot = findSlot(seriesId, body.slot_id || body.slotId);
      const candidate = slot.candidates.find((c) => c.id === body.candidate_id || c.id === body.candidateId);
      if (!candidate) throw fail(404, "not_found", "候选不存在");
      if (body.undo === true) {
        const before = reviewUndo.get(candidate.id);
        if (!before) throw fail(409, "conflict", "没有可撤销的晨审记录");
        Object.assign(candidate, clone(before));
        reviewUndo.delete(candidate.id);
        result = { candidates: slot.candidates.map((entry) => entry.id === candidate.id ? clone(candidate) : entry) };
      } else if (body.verdict !== undefined || Array.isArray(body.consistency)) {
        if (!["", "selected", "backup", "rejected", "null"].includes(body.verdict)) throw fail(422, "invalid_input", "verdict 无效");
        reviewUndo.set(candidate.id, clone(candidate));
        candidate.triage_pass = body.triage_pass === true;
        candidate.verdict = body.verdict || "";
        candidate.selected = body.verdict === "selected";
        candidate.role = body.verdict === "selected" ? "primary" : body.verdict === "backup" ? "backup" : body.verdict === "rejected" ? "rejected" : "candidate";
        candidate.reject_reasons = list(body.reject_reasons);
        candidate.null_note = text(body.null_note);
        for (const [group, keys] of [["series_check", ["style", "dominant_color", "light_direction", "costume_color", "era_artifacts"]], ["motion_check", ["depth_separation", "motion_elements", "background_texture", "pose_motion", "edge_safety"]]]) {
          const items = list(body[group === "series_check" ? "consistency" : "motion"]);
          candidate[group] = { status: items.some((entry) => entry.status === "fail") ? "fail" : items.length === 5 && items.every((entry) => entry.status === "pass") ? "pass" : "", items };
          if (items.length && (items.length !== 5 || items.some((entry, index) => entry.key !== keys[index] || !["pass", "fail"].includes(entry.status) || (entry.status === "fail" && !text(entry.reason))))) throw fail(422, "E_REVIEW_CHECKS", "五项检查必须逐项选择 pass/fail，失败须填写原因");
        }
        if (body.verdict === "rejected" && !candidate.reject_reasons.length && body.unattributed !== true) throw fail(422, "invalid_input", "淘汰必须填写原因或标记暂不归因");
        if (body.verdict === "null" && !candidate.null_note) throw fail(422, "invalid_input", "null 必须填写 null_note");
        result = { candidates: slot.candidates.map((entry) => entry.id === candidate.id ? clone(candidate) : entry), warnings: [] };
      } else if (body.triage_pass === true && body.consistency === undefined && body.motion === undefined) {
        reviewUndo.set(candidate.id, clone({ ...candidate, triage_pass: false }));
        candidate.triage_pass = true;
        result = { candidates: slot.candidates.map((entry) => entry.id === candidate.id ? clone(candidate) : entry), warnings: [] };
      } else {
      validateChecks(body);
      if (!TRIAGE_STATES.includes(body.triage_pass)) throw fail(422, "E_TRIAGE_STATE", "快筛状态无效");
      Object.assign(candidate, {
        triage_pass: body.triage_pass,
        series_check: body.series_check,
        motion_check: body.motion_check,
        consistency: clone(body.consistency),
        motion: clone(body.motion),
      });
      let auto_degraded = null;
      if (candidate.selected && (body.series_check === "fail" || body.motion_check === "fail")) {
        candidate.selected = false;
        candidate.role = "backup";
        candidate.auto_degraded = true;
        if (body.motion_check === "fail") candidate.motion_risk = true;
        if (body.series_check === "fail") candidate.series_mismatch = true;
        auto_degraded = { candidate_id: candidate.id, to: "backup", reason: body.motion_check === "fail" ? "motion_risk" : "series_mismatch" };
      }
      if (body.selected === true && !auto_degraded && body.triage_pass === "accept" && body.series_check === "pass" && body.motion_check === "pass") {
        slot.candidates.forEach((c) => { c.selected = c.id === candidate.id; if (c.selected) c.role = "primary"; });
      } else if (body.selected === false || body.triage_pass === "reject") {
        candidate.selected = false;
        if (body.triage_pass === "reject") candidate.role = "rejected";
      }
      candidate.reviewed_at = nowISO();
      addEvent({ plan_id: "", item_id: "", series_id: seriesId, slot_id: slot.id, stage: "review", status: auto_degraded ? "degraded" : candidate.triage_pass, attempt: 1, task_id: "", spec_hash: candidate.semantic_signature, error_code: auto_degraded?.reason || "", message: auto_degraded ? "主选自动降为备用，等待人工重新选择" : "晨审结果已保存", duration_ms: 0 });
      result = { candidate: clone(candidate), slot: { ...clone(slot), quota: quotaFor(slot) }, auto_degraded };
      }
    } else if (m === "POST" && /^\/api\/zmf\/series\/[^/]+\/assemble$/.test(route)) {
      const seriesId = decodeURIComponent(route.split("/")[4]);
      const detail = seriesDetail(seriesId);
      const ids = detail.slots.map((s) => s.id);
      const order = Array.isArray(body.slot_order) ? body.slot_order : ids;
      if (order.length !== 15 || new Set(order).size !== 15 || order.some((id) => !ids.includes(id))) throw fail(422, "E_SLOT_ORDER", "换序必须恰好包含 15 个不同槽位");
      order.forEach((id, i) => { const slot = findSlot(seriesId, id); slot.order = i + 1; slot.slot_no = i + 1; });
      for (const slot of state.slots.filter((s) => s.series_id === seriesId)) {
        const primaryId = body.primary_by_slot?.[slot.id];
        const backupId = body.backup_by_slot?.[slot.id];
        if (primaryId) {
          const primary = slot.candidates.find((c) => c.id === primaryId);
          if (!primary) throw fail(422, "E_PRIMARY_CANDIDATE", "主选候选不属于该槽位");
          slot.candidates.forEach((c) => { c.selected = c.id === primaryId; if (c.selected) c.role = "primary"; });
        }
        if (backupId) {
          if (backupId === primaryId || slot.candidates.find((c) => c.id === backupId)?.selected) throw fail(422, "E_BACKUP_CANDIDATE", "备选不能与主选相同");
          const backup = slot.candidates.find((c) => c.id === backupId);
          if (!backup) throw fail(422, "E_BACKUP_CANDIDATE", "备选候选不属于该槽位");
          slot.candidates.forEach((c) => { if (c.role === "backup") c.role = "candidate"; });
          backup.role = "backup";
        }
      }
      result = seriesDetail(seriesId);
    } else if (m === "POST" && /^\/api\/zmf\/series\/[^/]+\/variants\/portrait$/.test(route)) {
      const seriesId = decodeURIComponent(route.split("/")[4]);
      const detail = seriesDetail(seriesId);
      const requested = Array.isArray(body.slot_ids) ? body.slot_ids : detail.slots.map((s) => s.id);
      const variants = [];
      for (const slotId of requested) {
        const slot = findSlot(seriesId, slotId);
        const candidate = slot.candidates.find((c) => c.selected) || slot.candidates[0];
        if (!candidate) continue;
        candidate.portrait_image = mockArt(slot.slot_no * 11 + Number(seriesId.slice(-1)) * 100, true);
        variants.push({ id: uid("variant"), series_id: seriesId, slot_id: slot.id, candidate_id: candidate.id, orientation: "portrait", width: 720, height: 1280, subject_position: "center_upper", safe_area: { top_percent: 15, bottom_percent: 20 }, image: candidate.portrait_image, spec_hash: `sha256:portrait-${slot.id}` });
      }
      result = { variants };
    } else if (m === "POST" && route === "/api/zmf/nightrun/plans") {
      const series = state.series.find((s) => s.id === body.series_id);
      if (!series) throw fail(404, "not_found", "系列不存在");
      const budget = Number(body.budget ?? 75);
      // Keep unitless mock calls compatible with the original image-plan shape;
      // the new UI explicitly requests group and exercises server-style expansion.
      const quotaUnit = body.quota_unit === undefined ? "image" : String(body.quota_unit);
      if (!["image", "group"].includes(quotaUnit)) throw fail(422, "E_QUOTA_UNIT", "quota_unit 必须是 image 或 group");
      const groupPlan = quotaUnit === "group";
      const hardLimit = groupPlan ? V2_GROUP_HARD_LIMIT : V2_IMAGE_HARD_LIMIT;
      const unit = groupPlan ? "组" : "张";
      if (!Number.isInteger(budget) || budget < 1 || budget > hardLimit) throw fail(422, "E_BUDGET", `预算必须是 1–${hardLimit} ${unit}的整数`);
      const id = uid("night");
      const slots = state.slots.filter((s) => s.series_id === series.id).sort((a, b) => a.order - b.order);
      const items = slots.flatMap((slot) => {
        const quota = quotaFor(slot);
        if (!groupPlan) return [{
          id: uid("item"), plan_id: id, series_id: series.id, slot_id: slot.id, slot_no: slot.slot_no,
          status: "planned", quota: quota.quota, decision: quota.decision, candidate_count: slot.candidates.length,
          attempt: 0, task_id: "", spec_hash: "", error_code: "",
        }];
        return Array.from({ length: quota.quota }, (_, groupIndex) => ({
          id: uid("item"), plan_id: id, series_id: series.id, slot_id: slot.id, slot_no: slot.slot_no,
          status: "planned", quota: 1, decision: quota.decision, candidate_count: 1, image_count: 2,
          stage_images: [
            { stage: "moss_base", image: mockArt(slot.slot_no * 41 + groupIndex * 2) },
            { stage: "krea2_refine", image: mockArt(slot.slot_no * 41 + groupIndex * 2 + 1) },
          ],
          attempt: 0, task_id: "", spec_hash: "", error_code: "",
        }));
      });
      const total = items.reduce((sum, item) => sum + item.quota, 0);
      if (total > hardLimit || total > budget) throw fail(422, "E_BUDGET", `总配额 ${total} 超过无人值守上限 ${hardLimit} ${unit}或计划预算 ${budget}`);
      const plan = { id, series_id: series.id, name: String(body.name || `${series.name} · 夜跑计划`), status: "planned", frozen: false, budget, quota_unit: quotaUnit, hard_limit: hardLimit, main_budget: Math.floor(budget * .7), backup_budget: budget - Math.floor(budget * .7), created_at: nowISO(), started_at: "", last_heartbeat_at: "", estimated_remaining_minutes: Math.ceil(budget / 1.6), disk_free_bytes: 80 * 1024 ** 3, comfyui_healthy: true, queue_depth: 0, items };
      state.plans.unshift(plan);
      result = { plan: clone(plan) };
    } else if (m === "GET" && route === "/api/zmf/nightrun/plans") {
      result = { plans: clone(state.plans) };
    } else if (m === "GET" && /^\/api\/zmf\/nightrun\/plans\/[^/]+\/summary$/.test(route)) {
      const plan = state.plans.find((entry) => entry.id === decodeURIComponent(route.split("/")[5]));
      if (!plan) throw fail(404, "not_found", "计划不存在");
      const generated = plan.items.reduce((n, item) => n + Number(item.candidate_count ?? item.quota ?? 0), 0);
      result = {
        generated, reviewed: 8, selected: 3, backup: 1, rejected: 2,
        top_reject_reasons: [{ reason: "主体太小", count: 2 }, { reason: "构图普通", count: 1 }],
      };
    } else if (m === "PATCH" && /^\/api\/zmf\/quota\/[^/]+\/slots\/[^/]+$/.test(route)) {
      const [, , , , seriesId, , slotNoRaw] = route.split("/");
      const slotNo = Number(slotNoRaw);
      if (!Number.isInteger(slotNo) || slotNo < 1 || slotNo > 15) throw fail(422, "invalid_slot_no", "槽位序号无效");
      const need = Number(body.need);
      if (!Number.isInteger(need) || need < 1) throw fail(422, "invalid_quota_need", "补图数量必须是至少 1 的整数");
      if (Array.from(text(body.reason || "")).length < 4) throw fail(422, "status_reason_required", "改配额必须填写至少 4 个字的理由");
      const plan = state.plans.find((entry) => entry.series_id === seriesId);
      if (plan && plan.frozen) throw fail(409, "frozen", "计划已冻结，先去夜跑页取消冻结");
      state.quotaOverrides[`${seriesId}:${slotNo}`] = need;
      result = { series_id: seriesId, slot_no: slotNo, need, reason: text(body.reason) };
    } else if (m === "GET" && route === "/api/zmf/nightrun/controller") {
      result = mockControllerStatus();
    } else if (m === "POST" && route === "/api/zmf/nightrun/stop") {
      if (body.confirm !== true) throw fail(422, "CONFIRM_REQUIRED", "停止夜跑必须显式 confirm=true");
      state.controllerStopRequested = true;
      result = { status: "stop_requested" };
    } else if (m === "GET" && route === "/api/zmf/queue") {
      result = mockTaskQueue();
    } else if (m === "POST" && route === "/api/zmf/queue/resume") {
      result = { status: "queried", resubmitted: false };
    } else if (m === "POST" && /^\/api\/zmf\/queue\/tasks\/[^/]+\/refresh$/.test(route)) {
      const id = decodeURIComponent(route.split("/")[6]);
      const task = mockTaskQueue().tasks.find((entry) => entry.id === id);
      if (!task) throw fail(404, "not_found", "队列任务不存在");
      result = clone(task);
    } else if (m === "POST" && /^\/api\/zmf\/queue\/tasks\/[^/]+\/fallback$/.test(route)) {
      const id = decodeURIComponent(route.split("/")[6]);
      const kind = new URLSearchParams(String(path).split("?")[1] || "").get("kind") || "nightrun";
      const task = mockTaskQueue().tasks.find((entry) => entry.id === id && entry.kind === kind);
      if (!task) throw fail(404, "not_found", "队列任务不存在");
      const sibling = mockTaskQueue().tasks.find((entry) => entry.kind === kind && entry.id !== id && entry.series_id === task.series_id && entry.slot_id === task.slot_id && entry.status === "succeeded" && entry.output_path);
      if (!sibling) throw fail(409, "BACKUP_NOT_FOUND", "没有已落盘的备选图；未创建新任务");
      result = { ...clone(task), status: "succeeded", output_path: sibling.output_path, output_paths: clone(sibling.output_paths) };
    } else if (m === "GET" && route.startsWith("/api/zmf/legacy/")) {
      result = { items: [], total: 0 };
    } else if (m === "GET" && route === "/api/zmf/catalog/active-version") {
      result = { version: state.catalogActive.version, available: clone(state.catalogActive.available) };
    } else if (m === "POST" && route === "/api/zmf/catalog/active-version") {
      if (Array.from(text(body.reason || "")).length < 4) throw fail(422, "status_reason_required", "启用版本必须填写至少 4 个字的理由");
      const activeVersion = text(body.version);
      if (!state.catalogActive.available.some((entry) => entry.version === activeVersion)) throw fail(422, "active_version_not_found", "所选版本不在目录可用版本内");
      state.catalogActive.version = activeVersion;
      result = { ok: true, active_version: activeVersion };
    } else if (m === "GET" && /^\/api\/zmf\/catalog\/[^/]+$/.test(route)) {
      const track = decodeURIComponent(route.split("/")[4]);
      if (!["subject", "style", "lamp", "layout", "scene_family", "series_template"].includes(track)) throw fail(404, "unknown_v3_track", "未知目录轨");
      result = mockCatalogTrack(track);
    } else if (m === "GET" && route.startsWith("/api/zmf/reference/")) {
      result = { items: [], kind: route.split("/").pop(), not_for_production: true, total: 0 };
    } else if (m === "GET" && route === "/api/zmf/styles/review") {
      result = { items: [], total: 0, production: 0, probe: 0 };
    } else if (m === "POST" && /^\/api\/zmf\/styles\/[^/]+\/status$/.test(route)) {
      if (!body.confirmed) throw fail(422, "human_confirmation_required", "人工复核必须显式 confirmed=true");
      if ([...String(body.reason || "").trim()].length < 4) throw fail(422, "status_reason_required", "状态变更必须填写至少 4 个字的 reason");
      result = { id: decodeURIComponent(route.split("/")[4]), status: body.status };
    } else if (m === "GET" && route === "/api/zmf/attribution/segments") {
      result = { segments: {}, merged: false };
    } else if (m === "POST" && route === "/api/zmf/control-plan") {
      if (!list(body.control_recipe_ids).length) throw fail(422, "control_recipe_required", "必须选择至少一个 control_recipe_id");
      result = { drafts: [], arms: { legacy_recipe: 0, v3: 0 }, workflow_template_sha256: "" };
    } else if (m === "GET" && route === "/api/zmf/attribution") {
      result = { segments: [] };
    } else if (m === "POST" && ["/api/zmf/compile", "/api/zmf/tasks"].includes(route)) {
      const specInput = body?.spec;
      if (!specInput || typeof specInput !== "object" || Array.isArray(specInput)) throw fail(422, "invalid_spec", "spec 必须是对象");
      const hash = text(body.modelProfileHash);
      if (!hash) throw fail(400, "missing_fields", "缺少 modelProfileHash");
      const mode = text(body.outputMode) || "natural";
      if (!["natural", "bbox"].includes(mode)) throw fail(400, "invalid_spec", "output_mode 必须是 natural 或 bbox");
      if (route === "/api/zmf/tasks") {
        if (body.generate !== true) throw fail(409, "conflict", "ZMF 任务必须显式 generate=true；仅预览请使用 /api/zmf/compile");
        if (!Number.isSafeInteger(body.seed) || body.seed < 0) throw fail(400, "invalid_input", "seed 不能为负数");
      }
      const segments = {
        subject: [specInput.hero_subject, specInput.hero_action].filter(Boolean).join("，"),
        composition: text(specInput.layout_id), light: text(specInput.color_id), style: text(specInput.style_id),
        environment: (Array.isArray(specInput.supporting_environment) ? specInput.supporting_environment : []).join("，"),
      };
      const segmentChars = Object.fromEntries(Object.entries(segments).map(([key, value]) => [key, [...String(value)].length]));
      const total = Object.values(segmentChars).reduce((sum, value) => sum + value, 0);
      const compiled = {
        prompt: Object.values(segments).filter(Boolean).join("；"),
        spec: { ...clone(specInput), model_profile_hash: hash, ...(route === "/api/zmf/tasks" ? { seed: body.seed } : {}) },
        prompt_chars: total, segment_chars: segmentChars,
        ratios: Object.fromEntries(Object.entries(segmentChars).map(([key, value]) => [key, total ? value / total : 0])),
        output_mode: mode, layout: {}, negative_prompt: "", negative_removed: [],
        compiler_version: "ZMF-WPS-2.0.1-MOCK", mock: true,
      };
      result = route === "/api/zmf/tasks" ? { taskId: uid("zmf-task"), runId: uid("run"), status: "queued", compiled } : compiled;
    } else if (m === "POST" && /^\/api\/zmf\/nightrun\/plans\/[^/]+\/freeze$/.test(route)) {
      const plan = state.plans.find((p) => p.id === decodeURIComponent(route.split("/")[5]));
      if (!plan) throw fail(404, "not_found", "计划不存在");
      if (plan.frozen) throw fail(409, "conflict", "计划已冻结，不能重复冻结或修改");
      if (plan.status !== "planned") throw fail(409, "conflict", "只有 planned 计划可以冻结");
      plan.frozen = true;
      plan.status = "frozen";
      plan.frozen_at = nowISO();
      plan.items.forEach((item) => { item.status = "compiled"; item.spec_hash = `sha256:${plan.id}-${item.slot_no}`; });
      addEvent({ plan_id: plan.id, item_id: "", series_id: plan.series_id, slot_id: "", stage: "freeze", status: "frozen", attempt: 1, task_id: "", spec_hash: "", error_code: "", message: "计划、决策与 Spec 已冻结", duration_ms: 0 });
      result = { plan: clone(plan) };
    } else if (m === "POST" && /^\/api\/zmf\/nightrun\/plans\/[^/]+\/start$/.test(route)) {
      const plan = state.plans.find((p) => p.id === decodeURIComponent(route.split("/")[5]));
      if (!plan) throw fail(404, "not_found", "计划不存在");
      if (!plan.frozen) throw fail(409, "conflict", "计划尚未冻结");
      if (plan.status === "running") return { plan: clone(plan), idempotent: true };
      if (plan.status !== "frozen") throw fail(409, "conflict", "当前计划状态不能启动");
      if (plan.items.some((i) => i.status === "unknown")) throw fail(409, "conflict", "存在 unknown 任务，必须先人工对账");
      plan.status = "running";
      plan.started_at = nowISO();
      plan.last_heartbeat_at = nowISO();
      plan.items.forEach((item, i) => { if (item.status === "compiled") item.status = i < 2 ? "submitting" : "compiled"; });
      addEvent({ plan_id: plan.id, item_id: "", series_id: plan.series_id, slot_id: "", stage: "start", status: "running", attempt: 1, task_id: "", spec_hash: "", error_code: "", message: "夜跑已启动，未自动写 selected", duration_ms: 0 });
      result = { plan: clone(plan) };
    } else if (m === "GET" && /^\/api\/zmf\/nightrun\/plans\/[^/]+$/.test(route)) {
      const plan = state.plans.find((p) => p.id === decodeURIComponent(route.split("/")[5]));
      if (!plan) throw fail(404, "not_found", "计划不存在");
      if (plan.status === "running") plan.last_heartbeat_at = nowISO();
      const aggregates = new Map();
      for (const row of state.plans.flatMap((p) => p.items)) {
        const key = `${row.series_id}\0${row.slot_id}`;
        const entry = aggregates.get(key) || { series_id: row.series_id, slot_id: row.slot_id, planned_outputs: 0, ledger_rows: 0, done_outputs: 0, accepted_outputs: 0, submitting_rows: 0, selected: 0 };
        entry.planned_outputs += 1;
        if (row.status === "succeeded") entry.done_outputs += 1;
        if (row.status === "submitting") entry.submitting_rows += 1;
        aggregates.set(key, entry);
      }
      result = { plan: clone(plan), aggregates: [...aggregates.values()] };
    } else if (m === "POST" && /^\/api\/zmf\/nightrun\/plans\/[^/]+\/settle$/.test(route)) {
      const plan = state.plans.find((p) => p.id === decodeURIComponent(route.split("/")[5]));
      if (!plan) throw fail(404, "not_found", "计划不存在");
      if (plan.items.some((i) => ["planned", "compiled", "submitting", "submitted", "running", "unknown"].includes(i.status))) throw fail(409, "conflict", "仍有未终态任务，不能结算");
      plan.status = "completed";
      plan.completed_at = nowISO();
      addEvent({ plan_id: plan.id, item_id: "", series_id: plan.series_id, slot_id: "", stage: "settle", status: "completed", attempt: 1, task_id: "", spec_hash: "", error_code: "", message: "计划已人工结算，未自动写 selected", duration_ms: 0 });
      result = { plan: clone(plan) };
    } else if (m === "POST" && /^\/api\/zmf\/nightrun\/items\/[^/]+\/reconcile$/.test(route)) {
      const item = state.plans.flatMap((p) => p.items).find((i) => i.id === decodeURIComponent(route.split("/")[5]));
      if (!item) throw fail(404, "not_found", "计划项不存在");
      if (item.status !== "unknown") throw fail(409, "conflict", "只有 unknown 任务允许对账");
      item.status = "succeeded";
      item.error_code = "";
      item.task_id = item.task_id || uid("task-reconciled");
      const slot = findSlot(item.series_id, item.slot_id);
      if (!slot.candidates.some((c) => c.source_run_id === item.id)) {
        slot.candidates.push({ id: uid("cand"), slot_id: slot.id, series_id: item.series_id, image: mockArt(slot.slot_no * 31 + item.attempt), portrait_image: "", semantic_signature: `sig-${item.id}`, triage_pass: "pending", role: "candidate", selected: false, reviewer_type: "auto", series_check: "unknown", motion_check: "unknown", consistency: Object.fromEntries(["style", "palette", "light", "character", "scene"].map((k) => [k, "unknown"])), motion: Object.fromEntries(["camera", "action", "trajectory", "rhythm", "continuity"].map((k) => [k, "unknown"])), source: "nightrun", source_run_id: item.id });
      }
      addEvent({ plan_id: item.plan_id, item_id: item.id, series_id: item.series_id, slot_id: item.slot_id, stage: "reconcile", status: "succeeded", attempt: item.attempt, task_id: item.task_id, spec_hash: item.spec_hash, error_code: "", message: "对账完成，候选已回写，未自动 selected", duration_ms: 0 });
      result = { item: clone(item) };
    } else if (m === "POST" && /^\/api\/zmf\/nightrun\/items\/[^/]+\/retry$/.test(route)) {
      const item = state.plans.flatMap((p) => p.items).find((i) => i.id === decodeURIComponent(route.split("/")[5]));
      if (!item) throw fail(404, "not_found", "计划项不存在");
      if (item.status === "unknown") throw fail(409, "conflict", "unknown 禁止重试，只能对账");
      if (item.status !== "failed") throw fail(409, "conflict", "只有 confirmed failed 允许显式重试");
      item.status = "compiled";
      item.attempt += 1;
      item.error_code = "";
      result = { item: clone(item) };
    } else if (m === "GET" && /^\/api\/zmf\/nightrun\/plans\/[^/]+\/events$/.test(route)) {
      const planId = decodeURIComponent(route.split("/")[5]);
      result = { events: clone(state.events.filter((e) => e.plan_id === planId)) };
    } else if (m === "POST" && route === "/api/zmf/h3/clips") {
      if (body.prompt !== undefined || body.prompt_template !== undefined) throw fail(422, "E_H3_TEMPLATE", "H3 提示词只能由模板字段替换，不允许自由拼接");
      const slot = findSlot(body.series_id, body.slot_id);
      if (body.retry_of) {
        const previous = state.clips.find((c) => c.id === body.retry_of);
        if (!previous) throw fail(404, "not_found", "原片段不存在");
        if (previous.status === "unknown") throw fail(409, "conflict", "H3 状态不明，禁止自动重试");
        if (previous.status !== "failed") throw fail(409, "conflict", "只有 confirmed failed 片段可显式重试");
      }
      if (!["768p", "2k"].includes(body.resolution)) throw fail(422, "E_H3_RESOLUTION", "分辨率仅支持 768P / 2K");
      const clip = { id: uid("clip"), series_id: slot.series_id, slot_id: slot.id, slot_no: slot.slot_no, status: "submitted", resolution: body.resolution, duration_sec: 4, retry_count: body.retry_of ? state.clips.find((c) => c.id === body.retry_of).retry_count + 1 : 0, cost_usd: body.resolution === "2k" ? .18 : .08, verdict: "pending", remote_task_id: uid("h3"), video_url: "", retry_of: body.retry_of || "", created_at: nowISO(), prompt_template: { subject: slot.title, scene: slot.scene_family, camera: slot.camera, action: slot.action, light: slot.light } };
      state.clips.unshift(clip);
      result = { clip: clone(clip) };
    } else if (m === "GET" && /^\/api\/zmf\/h3\/clips\/[^/]+$/.test(route)) {
      const clip = state.clips.find((c) => c.id === decodeURIComponent(route.split("/")[5]));
      if (!clip) throw fail(404, "not_found", "片段不存在");
      result = { clip: clone(clip) };
    } else if (m === "POST" && /^\/api\/zmf\/h3\/clips\/[^/]+\/refresh$/.test(route)) {
      const clip = state.clips.find((c) => c.id === decodeURIComponent(route.split("/")[5]));
      if (!clip) throw fail(404, "not_found", "片段不存在");
      result = { clip: clone(clip), message: clip.status === "unknown" ? "远端状态仍不明，只查询不重提" : "已查询远端状态" };
    } else if (m === "POST" && /^\/api\/zmf\/h3\/clips\/[^/]+\/verdict$/.test(route)) {
      const clip = state.clips.find((c) => c.id === decodeURIComponent(route.split("/")[5]));
      if (!clip) throw fail(404, "not_found", "片段不存在");
      if (clip.status !== "succeeded") throw fail(409, "conflict", "仅 succeeded 片段可验收");
      if (!["accepted", "rejected"].includes(body.verdict)) throw fail(422, "E_H3_VERDICT", "验收结果无效");
      clip.verdict = body.verdict;
      clip.verdict_note = String(body.note || "");
      result = { clip: clone(clip) };
    } else if (m === "POST" && /^\/api\/zmf\/series\/[^/]+\/cut-sheet$/.test(route)) {
      const seriesId = decodeURIComponent(route.split("/")[4]);
      const detail = seriesDetail(seriesId);
      const shots = detail.slots.map((slot, i) => {
        const clip = state.clips.find((c) => c.series_id === seriesId && c.slot_id === slot.id && c.verdict === "accepted");
        return { shot_no: i + 1, slot_id: slot.id, title: slot.title, start_sec: i * 4, end_sec: (i + 1) * 4, duration_sec: 4, clip_id: clip?.id || null, status: clip ? "accepted" : "pending", prompt: { subject: slot.title, scene: slot.scene_family, camera: slot.camera, action: slot.action, light: slot.light } };
      });
      result = { cut_sheet: { series_id: seriesId, title: detail.series.name, fps: 24, total_duration_sec: 60, generated_at: nowISO(), shots } };
    } else if (m === "GET" && route === "/api/zmf/publish") {
      result = { items: clone(state.publishes), summary: state.series.map((series) => {
        const slots = state.slots.filter((s) => s.series_id === series.id);
        const records = state.publishes.filter((p) => p.series_id === series.id);
        return { series_id: series.id, series_name: series.name, slot_count: slots.length, selected_count: slots.reduce((n, s) => n + s.candidates.filter((c) => c.selected).length, 0), portrait_count: slots.reduce((n, s) => n + s.candidates.filter((c) => c.portrait_image).length, 0), clip_count: state.clips.filter((c) => c.series_id === series.id).length, published_platforms: [...new Set(records.map((r) => r.platform))], published_count: records.filter((r) => r.status === "published").length };
      }) };
    } else if (m === "POST" && route === "/api/zmf/publish") {
      if (!PLATFORMS.includes(body.platform)) throw fail(422, "E_PLATFORM", "发布平台无效");
      if (!String(body.title || "").trim()) throw fail(422, "E_PUBLISH_TITLE", "发布标题不能为空");
      const series = state.series.find((s) => s.id === body.series_id);
      if (!series) throw fail(404, "not_found", "系列不存在");
      const record = { id: uid("pub"), series_id: series.id, platform: body.platform, title: String(body.title).trim(), url: String(body.url || "").trim(), note: String(body.note || ""), status: ["published", "draft", "unknown"].includes(body.status) ? body.status : "draft", published_at: body.status === "published" ? nowISO() : "", created_at: nowISO() };
      state.publishes.unshift(record);
      result = { item: clone(record) };
    } else {
      throw fail(404, "not_found", `Mock 未实现 ${m} ${route}`);
    }
    persist();
    return clone(result);
  }

  return {
    request,
    reset() { state = seedState(); persist(); },
    snapshot() { return clone(state); },
  };
}

// The real adapter deliberately contains no seed data, generated images, or
// optimistic writes. It only translates the standalone Go HTTP contracts.
const REAL_SERIES_DEFAULTS = Object.freeze({
  brief: "尚未填写世界观设定",
  style_id: "宋式山水 · 绢本设色",
  color_id: "黛青 / 朱砂 / 米金",
  lamp_id: "晨昏柔光，局部暖灯",
  scene_families: ["长安城乡"],
  costume_rule: "圆领袍、披帛、木簪",
  // An existing local asset, not a generated reference image.
  ref_image_path: "/img/logo.svg",
});
const CONSISTENCY_KEYS = Object.freeze({
  style: "style", palette: "dominant_color", light: "light_direction",
  character: "costume_color", scene: "era_artifacts",
});
const MOTION_KEYS = Object.freeze({
  camera: "depth_separation", action: "motion_elements", trajectory: "pose_motion",
  rhythm: "background_texture", continuity: "edge_safety",
});
const H3_PROMPT_KEYS = Object.freeze([
  "first_frame_anchor", "subject_lock", "visual_system", "series_id", "slot_id",
  "image_id", "orientation", "motion_arc", "camera_motion", "negative_constraints",
  "overall_soundscape", "non_diegetic_music",
]);
const H3_REJECT_REASONS = new Set([
  "motion_fail", "series_mismatch", "identity_drift", "composition_fail",
  "camera_motion_fail", "duration_mismatch", "resolution_mismatch", "audio_fail",
  "text_error", "visual_artifact", "content_policy", "source_image_mismatch",
  "continuity_fail", "other",
]);
const H3_PROMPT_HEADINGS = Object.freeze([
  "integrated_multimodal_description:", "overall_soundscape:",
  "non_diegetic_music:", "subject_definitions:", "retention_analysis:",
]);
const QUOTA_UI = Object.freeze({
  filled: ["S1", 0, "主备齐备"], topping: ["S2", 2, "补备用"],
  filling: ["S3", 5, "修复 Spec"], fix_spec: ["S3", 0, "修复 Spec"],
  redesign: ["S4", 0, "重新设计"], relock: ["S5", 1, "重新锁定"],
});

function realFail(status, code, message) { return fail(status, code, message); }
function notSupported(message) { return realFail(501, "not_supported", message); }
function text(value, fallback = "") { return value == null ? fallback : String(value).trim(); }
function list(value) { return Array.isArray(value) ? value : []; }
function segment(path, index) {
  try { return decodeURIComponent(String(path).split("?")[0].split("/")[index]); }
  catch { throw realFail(400, "invalid_path", "路径编码无效"); }
}
function seriesPath(path) { return /^\/api\/zmf\/series\/[^/]+$/.test(path); }
function requireID(value, field) {
  const id = text(value);
  if (!id || id.length > 200 || /[\r\n\0]/.test(id)) throw realFail(422, "invalid_input", `${field} 不能为空或格式无效`);
  return id;
}
function checkDimensions(group, mapping, field) {
  if (!group || typeof group !== "object" || Array.isArray(group)) throw realFail(422, "E_REVIEW_CHECKS", `${field} 必须包含五项检查`);
  return Object.entries(mapping).map(([uiKey, goKey]) => {
    const status = group[uiKey];
    if (!["pass", "fail"].includes(status)) throw realFail(422, "E_REVIEW_CHECKS", `${field}.${uiKey} 必须是 pass 或 fail；未知项不能提交终审`);
    return { key: goKey, status, reason: text(group[`${uiKey}_reason`]) };
  });
}
function dimensionsToUI(result, mapping) {
  return Object.fromEntries(Object.entries(mapping).map(([uiKey, goKey]) => [uiKey, list(result?.items).find((item) => item.key === goKey)?.status || "unknown"]));
}
function canonicalJSON(value) {
  if (Array.isArray(value)) return `[${value.map(canonicalJSON).join(",")}]`;
  if (value && typeof value === "object") return `{${Object.keys(value).sort().map((key) => `${JSON.stringify(key)}:${canonicalJSON(value[key])}`).join(",")}}`;
  return JSON.stringify(value);
}
async function sha256(value) {
  if (!globalThis.crypto?.subtle) throw realFail(422, "HASH_UNAVAILABLE", "当前环境无法计算真实 SHA-256");
  const bytes = new TextEncoder().encode(canonicalJSON(value));
  return [...new Uint8Array(await globalThis.crypto.subtle.digest("SHA-256", bytes))].map((b) => b.toString(16).padStart(2, "0")).join("");
}
function stableSeed(value) {
  let hash = 2166136261;
  for (const char of text(value)) { hash ^= char.charCodeAt(0); hash = Math.imul(hash, 16777619); }
  return hash >>> 0;
}
function toSeriesUI(series) {
  return {
    ...clone(series), world: series.brief || "", style: series.style_id || "",
    color: series.color_id || "", light: series.lamp_id || "",
    scene_family: list(series.scene_families)[0] || "", costume: series.costume_rule || "",
    reference_images: series.ref_image_path ? [series.ref_image_path] : [],
    // These are adapter guardrails; Go has no mutable per-slot lock flags.
    locks: { style: true, color: true, light: true, scene_family: false, costume: true },
  };
}
function toCandidateUI(candidate, slot) {
  const verdict = text(candidate.verdict);
  const triage = candidate.triage_pass ? "accept" : (verdict === "rejected" ? "reject" : "pending");
  const selected = Boolean(slot.primary_image_id) && slot.primary_image_id === candidate.image_id;
  const checks = { consistency: dimensionsToUI(candidate.series_check, CONSISTENCY_KEYS), motion: dimensionsToUI(candidate.motion_check, MOTION_KEYS) };
  return {
    ...clone(candidate), ...checks, series_id: slot.series_id, triage_pass: triage,
    role: selected ? "primary" : (verdict === "backup" ? "backup" : (verdict === "rejected" ? "rejected" : "candidate")),
    selected, image: candidateImage(candidate), portrait_image: "",
    semantic_signature: candidate.semantic_signature || "",
    series_check: candidate.series_check?.status || "unknown", motion_check: candidate.motion_check?.status || "unknown",
    motion_risk: candidate.risk === "motion_risk", series_mismatch: candidate.risk === "series_mismatch",
    auto_degraded: false,
  };
}
function candidateImage(candidate) {
  const source = text(candidate?.file || candidate?.image_url || candidate?.image_path || candidate?.image);
  if (!source) return "";
  return /^(data:|https?:|\/)/.test(source) ? source : `/files/local?p=${encodeURIComponent(source)}`;
}
function imageIDSources(candidates) {
  return new Map(list(candidates).map((candidate) => [text(candidate.image_id), candidateImage(candidate)]).filter(([id, image]) => id && image));
}
async function realReviewQueue(client, seriesID, cohort) {
  const query = new URLSearchParams({ series_id: seriesID, cohort });
  const queue = await client("GET", `/api/zmf/review/queue?${query}`);
  if (!queue || !Array.isArray(queue.items) || !Array.isArray(queue.triage)) throw realFail(502, "invalid_response", "后端未返回有效晨审队列");
  const sources = new Map();
  await Promise.all([...new Set([...queue.items, ...queue.triage].map((item) => `${item.series_id}\0${item.slot?.id}`))].map(async (key) => {
    const [id, slotID] = key.split("\0");
    const candidates = await rawCandidates(client, id, slotID);
    imageIDSources(candidates).forEach((image, imageID) => sources.set(imageID, image));
  }));
  const hydrate = (item) => ({ ...item, reference_image: sources.get(text(item.reference_image_id)) || "" });
  return { ...queue, items: queue.items.map(hydrate), triage: queue.triage.map(hydrate) };
}
function realQuotaFor(slot, allocation) {
  const fallback = QUOTA_UI[slot.decision] || ["S3", 0, "等待配额"];
  const decision = allocation?.decision || slot.decision;
  const ui = QUOTA_UI[decision] || fallback;
  return { state: decision || "pending", decision: ui[0], quota: allocation ? allocation.quota : ui[1], label: ui[2] };
}
function toSlotUI(slot, series, candidates = [], allocations = {}) {
  return {
    ...clone(slot), slot_id: slot.id, order: slot.slot_no, title: slot.role || `镜头 ${slot.slot_no}`,
    scene_family: slot.scene || list(series.scene_families)[0] || "", light: series.lamp_id || "",
    camera: slot.camera_move || "", action: list(slot.motion_elements)[0] || "",
    composition: slot.composition_id || "", costume: series.costume_rule || "", notes: "",
    reference_images: series.ref_image_path ? [candidateImage({ file: series.ref_image_path })] : [],
    candidates: candidates.map((candidate) => toCandidateUI(candidate, slot)),
    quota: realQuotaFor(slot, allocations[slot.id]),
  };
}
async function rawSeriesDetail(client, id) {
  const result = await client("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
  if (!result?.series) throw realFail(502, "invalid_response", "后端未返回 series");
  return { series: result.series, slots: [...list(result.slots)].sort((a, b) => (a.slot_no ?? 0) - (b.slot_no ?? 0)) };
}
async function rawCandidates(client, seriesID, slotID) {
  const result = await client("GET", `/api/zmf/series/${encodeURIComponent(seriesID)}/slots/${encodeURIComponent(slotID)}/candidates`);
  return list(result?.candidates);
}
async function rawQuota(client, seriesID) {
  const result = await client("GET", `/api/zmf/series/${encodeURIComponent(seriesID)}/quota`);
  return list(result?.plan?.items).filter((item) => item.series_id === seriesID);
}
async function realSeriesDetail(client, id) {
  const raw = await rawSeriesDetail(client, id);
  const [candidateGroups, allocations] = await Promise.all([
    Promise.all(raw.slots.map((slot) => rawCandidates(client, id, slot.id))),
    rawQuota(client, id),
  ]);
  const bySlot = Object.fromEntries(allocations.map((item) => [item.slot_id, item]));
  return {
    series: toSeriesUI(raw.series),
    slots: raw.slots.map((slot, index) => toSlotUI(slot, raw.series, candidateGroups[index], bySlot)),
  };
}
async function realSeriesList(client) {
  const result = await client("GET", "/api/zmf/series");
  const items = list(result?.series);
  const summaries = await Promise.all(items.map((series) => client("GET", `/api/zmf/series/${encodeURIComponent(series.id)}/summary`)));
  return {
    items: items.map((series, index) => {
      const summary = summaries[index]?.summary || {};
      return { ...toSeriesUI(series), slot_count: summary.total_slots ?? 0, selected_count: summary.selected_images ?? 0, review_pending: summary.pending_review ?? 0, portrait_pending: summary.pending_portrait ?? 0, motion_ready: summary.ready_for_motion ?? 0 };
    }),
  };
}
function seriesCreateBody(body) {
  const name = text(body.name);
  if (!name) throw realFail(422, "E_SERIES_NAME", "系列名称不能为空");
  const refs = list(body.reference_images);
  if (refs.length > 1) throw notSupported("Go Series 只有一个 ref_image_path，不能无损保存 UI 的多张参考图");
  if (refs.some((ref) => /^data:/i.test(text(ref)))) throw notSupported("真实后端没有参考图上传端点，不能把 data URL 当作 ref_image_path 持久化");
  const scenes = body.scene_families === undefined ? (text(body.scene_family) ? [text(body.scene_family)] : [...REAL_SERIES_DEFAULTS.scene_families]) : list(body.scene_families).map(text).filter(Boolean);
  return {
    name, brief: text(body.brief ?? body.world) || REAL_SERIES_DEFAULTS.brief,
    style_id: text(body.style_id ?? body.style) || REAL_SERIES_DEFAULTS.style_id,
    color_id: text(body.color_id ?? body.color) || REAL_SERIES_DEFAULTS.color_id,
    lamp_id: text(body.lamp_id ?? body.light) || REAL_SERIES_DEFAULTS.lamp_id,
    lamp_lock: body.lamp_lock === undefined ? undefined : list(body.lamp_lock),
    scene_families: scenes.length ? scenes : [...REAL_SERIES_DEFAULTS.scene_families],
    costume_rule: text(body.costume_rule ?? body.costume) || REAL_SERIES_DEFAULTS.costume_rule,
    ref_image_path: text(body.ref_image_path) || text(refs[0]) || REAL_SERIES_DEFAULTS.ref_image_path,
    status: text(body.status) || undefined, budget_role: text(body.budget_role) || undefined,
  };
}
function compact(object) { return Object.fromEntries(Object.entries(object).filter(([, value]) => value !== undefined)); }
async function createSeries(client, body) {
  const result = await client("POST", "/api/zmf/series", compact(seriesCreateBody(body)));
  if (!result?.series) throw realFail(502, "invalid_response", "后端未返回创建后的 series");
  const allocations = list((await rawQuota(client, result.series.id)));
  const bySlot = Object.fromEntries(allocations.map((item) => [item.slot_id, item]));
  return { series: toSeriesUI(result.series), slots: list(result.slots).map((slot) => toSlotUI(slot, result.series, [], bySlot)) };
}
async function updateSlot(client, seriesID, slotID, body) {
  const allowed = new Set(["title", "scene_family", "camera", "action", "constraints", "role", "scene", "composition_id", "camera_move", "motion_elements"]);
  const unsupported = Object.keys(body).filter((key) => !allowed.has(key));
  if (unsupported.length) throw notSupported(`真实槽位接口不支持字段：${unsupported.join(", ")}。参考图上传、灯锁、服饰、备注与自由构图需后端先提供契约`);
  const patch = {};
  if (body.title !== undefined || body.role !== undefined) patch.role = text(body.title ?? body.role);
  if (body.scene_family !== undefined || body.scene !== undefined) patch.scene = text(body.scene_family ?? body.scene);
  if (body.camera !== undefined || body.camera_move !== undefined) patch.camera_move = text(body.camera ?? body.camera_move);
  if (body.action !== undefined) {
    if (!text(body.action)) throw realFail(422, "invalid_input", "真实接口的清空可动元素会被拒绝，请直接编辑 motion_elements");
    patch.motion_elements = [text(body.action)];
  }
  if (body.motion_elements !== undefined) patch.motion_elements = list(body.motion_elements);
  if (body.composition_id !== undefined) patch.composition_id = text(body.composition_id);
  if (body.constraints !== undefined) patch.constraints = body.constraints;
  await client("PATCH", `/api/zmf/series/${encodeURIComponent(seriesID)}/slots/${encodeURIComponent(slotID)}`, patch);
  const raw = await rawSeriesDetail(client, seriesID);
  const slot = raw.slots.find((item) => item.id === slotID);
  if (!slot) throw realFail(404, "not_found", "槽位不存在");
  const [candidates, allocations] = await Promise.all([rawCandidates(client, seriesID, slotID), rawQuota(client, seriesID)]);
  return { slot: toSlotUI(slot, raw.series, candidates, Object.fromEntries(allocations.map((item) => [item.slot_id, item]))) };
}
async function registerCandidate(client, seriesID, slotID, imageID) {
  const result = await client("POST", `/api/zmf/series/${encodeURIComponent(seriesID)}/slots/${encodeURIComponent(slotID)}/candidates`, { image_id: imageID });
  const raw = await rawSeriesDetail(client, seriesID);
  const slot = raw.slots.find((item) => item.id === slotID);
  if (!slot) throw realFail(404, "not_found", "槽位不存在");
  return { candidate: toCandidateUI(result?.candidate, slot) };
}

async function reviewCandidates(client, seriesID, body) {
  if (body.undo === true) throw notSupported("Go HTTP 未提供晨审撤销端点，不能伪装撤销成功");
  if (!body._ui_dimensions && (body.verdict !== undefined || Array.isArray(body.consistency))) {
    const verdict = text(body.verdict);
    if (!["", "selected", "backup", "rejected", "null"].includes(verdict)) throw realFail(422, "invalid_input", "verdict 无效");
    const dimensions = (items, mapping) => Object.fromEntries(list(items).flatMap((entry) => {
      const uiKey = Object.keys(mapping).find((key) => mapping[key] === entry?.key);
      if (!uiKey) throw realFail(422, "E_REVIEW_CHECKS", "未知检查维度");
      if (!["pass", "fail"].includes(entry.status) || (entry.status === "fail" && !text(entry.reason))) throw realFail(422, "E_REVIEW_CHECKS", "十项检查必须逐项选择 pass/fail，失败须填写原因");
      return [[uiKey, entry.status], [`${uiKey}_reason`, text(entry.reason)]];
    }));
    const payload = {
      ...body, _ui_dimensions: true, triage_pass: body.triage_pass === true ? "accept" : verdict ? "accept" : "pending",
      selected: verdict === "selected" ? true : verdict === "backup" ? false : undefined,
      consistency: dimensions(body.consistency, CONSISTENCY_KEYS), motion: dimensions(body.motion, MOTION_KEYS),
      note: text(body.null_note), reject_reasons: list(body.reject_reasons),
    };
    if (["selected", "backup"].includes(verdict)) {
      for (const group of ["consistency", "motion"]) if (list(body[group]).length !== 5) throw realFail(422, "E_REVIEW_CHECKS", "主选与备选必须完成十项人工检查");
    }
    const result = await reviewCandidates(client, seriesID, payload);
    return { ...result, warnings: list(body.warnings), candidates: list(result?.candidates) };
  }
  if (!["pending", "accept", "reject", "hold"].includes(body.triage_pass)) throw realFail(422, "E_TRIAGE_STATE", "快筛状态无效");
  if (body.triage_pass === "hold") throw notSupported("Go 候选契约只有 triage_pass 与 verdict，没有独立 hold 状态；不能把 hold 伪装成 pending 或 rejected");
  const slotID = requireID(body.slot_id || body.slotId, "slot_id");
  const candidateID = requireID(body.candidate_id || body.candidateId, "candidate_id");
  let verdict = text(body.verdict);
  if (body.triage_pass === "reject") verdict = "rejected";
  if (body.selected === true) {
    if (body.triage_pass !== "accept") throw realFail(422, "E_TRIAGE_STATE", "只有快筛通过可选为主图");
    verdict = "selected";
  }
  if (!["", "selected", "backup", "rejected", "null"].includes(verdict)) throw realFail(422, "invalid_input", "verdict 无效");
  if (body.selected === false && ["", "backup"].includes(verdict)) {
    const [raw, candidates] = await Promise.all([rawSeriesDetail(client, seriesID), rawCandidates(client, seriesID, slotID)]);
    const prior = candidates.find((item) => item.id === candidateID);
    const slot = raw.slots.find((item) => item.id === slotID);
    if (prior && slot?.primary_image_id && slot.primary_image_id === prior.image_id) throw notSupported("Go review 不能清空已绑定主图；请使用 assemble，但当前 assemble 也没有清空接口");
    if (!verdict && prior?.verdict === "selected") verdict = "backup";
  }
  const review = {
    candidate_id: candidateID, slot_id: slotID, image_id: text(body.image_id) || undefined,
    triage_pass: body.triage_pass === "pending" ? undefined : body.triage_pass === "accept",
    verdict, null_note: text(body.null_note) || undefined,
    reject_reasons: verdict === "rejected" ? (list(body.reject_reasons).length ? list(body.reject_reasons) : ["晨审快筛淘汰"]) : undefined,
    rank: body.rank === undefined ? undefined : body.rank,
  };
  if (["selected", "backup"].includes(verdict)) {
    review.consistency = checkDimensions(body.consistency, CONSISTENCY_KEYS, "consistency");
    review.motion = checkDimensions(body.motion, MOTION_KEYS, "motion");
    for (const group of [review.consistency, review.motion]) {
      for (const item of group) if (item.status === "fail" && !item.reason) throw realFail(422, "E_REVIEW_CHECKS", `${item.key} 失败时必须填写原因`);
    }
  }
  const endpoint = `/api/zmf/series/${encodeURIComponent(seriesID)}/review`;
  let reviewed;
  if (body.triage_pass === "reject") {
    // Go requires triage_pass=true while applying any final verdict. Persist
    // rejection first, then restore the UI's failed-triage boolean without
    // clearing the verdict (an empty verdict means triage-only in Go).
    const rejected = await client("POST", endpoint, compact({ ...review, triage_pass: true }));
    reviewed = list(rejected?.candidates)[0];
    if (!reviewed) throw realFail(502, "invalid_response", "后端未返回淘汰候选");
    const failedTriage = await client("POST", endpoint, { candidate_id: candidateID, slot_id: slotID, triage_pass: false });
    reviewed = list(failedTriage?.candidates)[0];
  } else {
    const result = await client("POST", endpoint, compact(review));
    reviewed = list(result?.candidates)[0];
  }
  if (!reviewed) throw realFail(502, "invalid_response", "后端未返回评审候选");
  const [raw, candidates, allocations] = await Promise.all([rawSeriesDetail(client, seriesID), rawCandidates(client, seriesID, slotID), rawQuota(client, seriesID)]);
  const slot = raw.slots.find((item) => item.id === slotID);
  if (!slot) throw realFail(404, "not_found", "槽位不存在");
  const merged = candidates.some((item) => item.id === reviewed.id) ? candidates.map((item) => item.id === reviewed.id ? reviewed : item) : [...candidates, reviewed];
  const auto = body.selected === true && reviewed.verdict === "backup" && reviewed.risk
    ? { candidate_id: reviewed.id, to: "backup", reason: reviewed.risk } : null;
  return { candidate: toCandidateUI(reviewed, slot), slot: toSlotUI(slot, raw.series, merged, Object.fromEntries(allocations.map((item) => [item.slot_id, item]))), auto_degraded: auto };
}
async function assemble(client, seriesID, body) {
  if (body.action) {
    const action = text(body.action).toLowerCase();
    if (!["select", "primary", "swap"].includes(action)) throw realFail(422, "invalid_input", "action 必须是 select 或 swap");
    const payload = action === "swap"
      ? { action: "swap", slot_id: requireID(body.slot_id, "slot_id"), other_slot_id: requireID(body.other_slot_id, "other_slot_id") }
      : { action: "select", slot_id: requireID(body.slot_id, "slot_id"), candidate_id: requireID(body.candidate_id, "candidate_id") };
    const result = await client("POST", `/api/zmf/series/${encodeURIComponent(seriesID)}/assemble`, payload);
    return { ...result, ...await realSeriesDetail(client, seriesID) };
  }
  const current = await realSeriesDetail(client, seriesID);
  const ids = current.slots.map((slot) => slot.id);
  const order = body.slot_order === undefined ? ids : list(body.slot_order);
  if (order.length !== 15 || new Set(order).size !== 15 || order.some((id) => !ids.includes(id))) throw realFail(422, "E_SLOT_ORDER", "换序必须恰好包含 15 个不同槽位");
  const primaries = body.primary_by_slot || {};
  const backups = body.backup_by_slot || {};
  for (const slot of current.slots) {
    const primary = text(primaries[slot.id]);
    const backup = text(backups[slot.id]);
    if (!primary && slot.candidates.some((candidate) => candidate.selected)) throw notSupported("后端 assemble 不支持清空已选主图");
    if (primary && !slot.candidates.some((candidate) => candidate.id === primary)) throw realFail(422, "E_PRIMARY_CANDIDATE", "主选候选不属于该槽位");
    if (primary && backup && primary === backup) throw realFail(422, "E_BACKUP_CANDIDATE", "备选不能与主选相同");
    if (backup) {
      const existing = slot.candidates.find((candidate) => candidate.role === "backup");
      if (!existing || existing.id !== backup) throw notSupported("后端没有 assemble 备份绑定接口；请先通过晨审设置 backup 候选");
    }
  }
  const warnings = [];
  const working = [...ids];
  for (let index = 0; index < order.length; index++) {
    if (working[index] === order[index]) continue;
    const other = working.indexOf(order[index], index + 1);
    const result = await client("POST", `/api/zmf/series/${encodeURIComponent(seriesID)}/assemble`, { action: "swap", slot_id: working[index], other_slot_id: order[index] });
    [working[index], working[other]] = [working[other], working[index]];
    warnings.push(...list(result?.warnings));
  }
  for (const slot of current.slots) {
    const primary = text(primaries[slot.id]);
    if (!primary || slot.candidates.find((candidate) => candidate.id === primary)?.selected) continue;
    const result = await client("POST", `/api/zmf/series/${encodeURIComponent(seriesID)}/assemble`, { action: "select", slot_id: slot.id, candidate_id: primary });
    warnings.push(...list(result?.warnings));
  }
  return { ...await realSeriesDetail(client, seriesID), warnings };
}
async function portraitVariants(client, seriesID, body) {
  const raw = await rawSeriesDetail(client, seriesID);
  const primarySlots = raw.slots.filter((slot) => slot.primary_image_id);
  const requested = body.slot_ids === undefined ? primarySlots.map((slot) => slot.id) : list(body.slot_ids);
  if (primarySlots.some((slot) => !requested.includes(slot.id))) throw notSupported("后端竖版接口会处理全部已有主图，不支持只生成所选槽位子集");
  const specs = await Promise.all(primarySlots.map(async (slot) => [slot.id, (await client("GET", `/api/zmf/series/${encodeURIComponent(seriesID)}/slots/${encodeURIComponent(slot.id)}/spec`)).spec]));
  const result = await client("POST", `/api/zmf/series/${encodeURIComponent(seriesID)}/variants/portrait`, { source_specs: Object.fromEntries(specs) });
  return {
    warnings: list(result?.warnings),
    variants: list(result?.variants).map((variant) => {
      const composition = variant.spec?.composition || {};
      return {
        ...clone(variant), candidate_id: variant.image_id, image: variant.generated_image_id || "",
        width: variant.spec?.width ?? null, height: variant.spec?.height ?? null,
        subject_position: composition.subject_position || "",
        safe_area: composition.safe_areas ? { top_percent: composition.safe_areas.top * 100, bottom_percent: composition.safe_areas.bottom * 100 } : null,
      };
    }),
  };
}
function rejectSensitive(value, field = "items") {
  if (Array.isArray(value)) return value.forEach((item, index) => rejectSensitive(item, `${field}[${index}]`));
  if (!value || typeof value !== "object") return;
  for (const [key, child] of Object.entries(value)) {
    if (["authorization", "api_key", "apikey", "access_token", "refresh_token", "password", "secret", "headers", "x_handdraw_token"].includes(key.toLowerCase().replaceAll("-", "_"))) throw realFail(422, "SENSITIVE_INPUT", `${field} 禁止包含凭据或请求头`);
    rejectSensitive(child, `${field}.${key}`);
  }
}
function validLoopbackURL(value) {
  try {
    const url = new URL(value);
    const hostname = url.hostname.toLowerCase().replace(/^\[|\]$/g, "");
    return ["http:", "https:"].includes(url.protocol) && ["localhost", "127.0.0.1", "::1"].includes(hostname) && !url.username && !url.password && !url.search && !url.hash && !url.pathname.includes("..");
  } catch { return false; }
}
function validateGenerateRequest(request) {
  if (!request || typeof request !== "object" || Array.isArray(request)) throw realFail(422, "INVALID_GENERATE_REQUEST", "generate_request 必须是对象");
  const allowed = new Set(["spec", "catalog", "modelProfileHash", "outputMode", "denied", "mode", "title", "modelRef", "resolution", "quality", "refs", "items", "seed", "comfyUrl", "directPrompt", "prompt"]);
  if (Object.keys(request).some((key) => !allowed.has(key))) throw realFail(422, "INVALID_GENERATE_REQUEST", "generate_request 包含 Go 契约不支持的字段");
  if (list(request.items).length !== 1 || !request.items[0] || typeof request.items[0] !== "object" || Array.isArray(request.items[0])) throw realFail(422, "INVALID_GENERATE_REQUEST", "generate_request.items 必须恰好包含一个主题对象");
  if (request.directPrompt === true || text(request.prompt)) throw realFail(422, "PROMPT_BYPASS", "夜跑禁止 prompt/directPrompt 旁路");
  if (text(request.modelRef).toLowerCase().startsWith("site:")) throw realFail(422, "REMOTE_MODEL_DISABLED", "夜跑只允许本地生成");
  if (!Number.isSafeInteger(request.seed) || request.seed < 0) throw realFail(422, "INVALID_SEED", "seed 必须是非负安全整数");
  if (text(request.comfyUrl) && !validLoopbackURL(request.comfyUrl)) throw realFail(422, "INVALID_COMFY_URL", "comfyUrl 必须是本机回环地址");
  rejectSensitive(request.items, "generate_request.items");
  rejectSensitive(request.spec, "generate_request.spec");
  rejectSensitive(request.catalog, "generate_request.catalog");
}
async function validateNightItem(item, index) {
  const field = `items[${index}]`;
  if (!item || typeof item !== "object" || Array.isArray(item)) throw realFail(422, "INVALID_INPUT", `${field} 必须是对象`);
  const allowed = new Set(["id", "series_id", "slot_id", "decision_id", "quota", "seed", "spec_hash", "generate_request"]);
  if (Object.keys(item).some((key) => !allowed.has(key))) throw realFail(422, "INVALID_INPUT", `${field} 包含 Go ItemInput 不支持的字段`);
  requireID(item.series_id, `${field}.series_id`); requireID(item.slot_id, `${field}.slot_id`); requireID(item.decision_id, `${field}.decision_id`);
  if (!Number.isInteger(item.quota) || item.quota < 1) throw realFail(422, "INVALID_QUOTA", `${field}.quota 必须大于 0`);
  if (!Number.isSafeInteger(item.seed) || item.seed < 0) throw realFail(422, "INVALID_SEED", `${field}.seed 必须是非负安全整数`);
  if (!/^[a-f0-9]{64}$/i.test(text(item.spec_hash))) throw realFail(422, "INVALID_SPEC_HASH", `${field}.spec_hash 必须是 SHA-256`);
  validateGenerateRequest(item.generate_request);
  if (!item.generate_request.spec || typeof item.generate_request.spec !== "object" || Array.isArray(item.generate_request.spec)) throw realFail(422, "INVALID_GENERATE_REQUEST", `${field}.generate_request.spec 必须是可校验的真实 Spec 对象`);
  if (item.generate_request.seed !== item.seed) throw realFail(422, "INVALID_SEED", `${field} 的 seed 与 generate_request.seed 必须一致`);
  if (await sha256(item.generate_request.spec) !== text(item.spec_hash).toLowerCase()) throw realFail(422, "INVALID_SPEC_HASH", `${field}.spec_hash 与真实 spec 内容不一致`);
}
async function nightPlanCreate(client, body) {
  const budget = body.budget === undefined || body.budget === 0 ? 75 : body.budget;
  const quotaUnit = text(body.quota_unit) || "group";
  if (!["image", "group"].includes(quotaUnit)) throw realFail(422, "INVALID_QUOTA_UNIT", "quota_unit 必须是 image 或 group");
  const hardLimit = quotaUnit === "group" ? V2_GROUP_HARD_LIMIT : V2_IMAGE_HARD_LIMIT;
  const unitLabel = quotaUnit === "group" ? "组" : "张";
  if (!Number.isInteger(budget) || budget < 1 || budget > hardLimit) throw realFail(422, "BUDGET_LIMIT", `预算必须是 1–${hardLimit} ${unitLabel}的整数`);
  if (body.workflow_sha256 && !/^[a-f0-9]{64}$/i.test(text(body.workflow_sha256))) throw realFail(422, "INVALID_WORKFLOW_HASH", "workflow_sha256 必须是 SHA-256");
  let items;
  if (body.items !== undefined) {
    items = clone(body.items);
  } else {
    const seriesID = requireID(body.series_id, "series_id");
    const [raw, allocations] = await Promise.all([rawSeriesDetail(client, seriesID), rawQuota(client, seriesID)]);
    if (raw.slots.length !== 15) throw realFail(422, "INVALID_SLOT_COUNT", "自动计划要求系列恰好包含 15 个槽位");
    const bySlot = Object.fromEntries(allocations.map((item) => [item.slot_id, item]));
    if (raw.slots.some((slot) => !bySlot[slot.id] || bySlot[slot.id].quota < 1)) throw realFail(422, "INVALID_QUOTA", "15 槽中存在 0 配额或缺失配额，无法构造真实夜跑计划；请先完成晨审或调整配额");
    items = await Promise.all(raw.slots.map(async (slot) => {
      const allocation = bySlot[slot.id];
      const result = await client("GET", `/api/zmf/series/${encodeURIComponent(seriesID)}/slots/${encodeURIComponent(slot.id)}/spec`);
      if (!result?.spec) throw realFail(502, "invalid_response", "后端未返回槽位 Spec");
      const seed = stableSeed(`${seriesID}:${slot.id}:${allocation.decision}`);
      return {
        series_id: seriesID, slot_id: slot.id, decision_id: `${slot.id}:${allocation.decision}`,
        quota: allocation.quota, seed, spec_hash: await sha256(result.spec),
        generate_request: {
          spec: result.spec, seed, items: [{ theme: text(slot.role) || `镜头 ${slot.slot_no}`, ratio: "16:9" }],
        },
      };
    }));
  }
  if (!list(items).length) throw realFail(422, "EMPTY_PLAN", "计划必须至少包含一个项目");
  if (items.length > hardLimit) throw realFail(422, "BUDGET_LIMIT", `计划项目数超过硬上限 ${hardLimit}`);
  await Promise.all(items.map(validateNightItem));
  const total = items.reduce((sum, item) => sum + item.quota, 0);
  if (total > hardLimit || total > budget) throw realFail(422, "BUDGET_LIMIT", `总配额 ${total} 超过无人值守上限 ${hardLimit} ${unitLabel}或计划预算 ${budget}`);
  const decisions = new Set();
  const ids = new Set();
  for (const item of items) {
    if (item.id) {
      requireID(item.id, "items.id");
      if (ids.has(item.id)) throw realFail(422, "DUPLICATE_ITEM", "夜跑项目 ID 重复");
      ids.add(item.id);
    }
    const key = `${item.series_id}\0${item.slot_id}\0${item.decision_id}`;
    if (decisions.has(key)) throw realFail(422, "DUPLICATE_DECISION", "同一槽位 decision_id 重复");
    decisions.add(key);
  }
  // Omitted units retain the legacy adapter payload; the backend defaults those
  // requests to group. New UI creates explicitly opt into group settlement.
  const payload = compact({ id: text(body.id) || undefined, budget, quota_unit: body.quota_unit === undefined ? undefined : quotaUnit, workflow_sha256: text(body.workflow_sha256) || undefined, output_dir: text(body.output_dir) || undefined, items });
  const plan = await client("POST", "/api/zmf/nightrun/plans", payload);
  return { plan: toPlanUI(plan) };
}
function trialTaskPayload(body) {
  const input = body?.spec;
  if (!input || typeof input !== "object" || Array.isArray(input)) throw realFail(422, "invalid_spec", "spec 必须是对象");
  const hash = text(body.modelProfileHash);
  if (!hash) throw realFail(400, "missing_fields", "缺少 modelProfileHash");
  const mode = text(body.outputMode);
  if (!["natural", "bbox"].includes(mode)) throw realFail(400, "invalid_spec", "output_mode 必须是 natural 或 bbox");
  const seed = body.seed;
  if (!Number.isSafeInteger(seed) || seed < 0) throw realFail(400, "invalid_input", "seed 必须是非负整数");
  for (const key of ["prompt", "negativePrompt", "prompt_en", "promptFields", "h3_prompt"]) {
    if (key in (body || {})) throw realFail(422, "E_FREE_PROMPT", `统一生成入口不接受自由提示词字段 ${key}`);
  }
  return { spec: clone(input), modelProfileHash: hash, outputMode: mode, seed, generate: true };
}
function toNightItemUI(item) {
  if (!item?.id) throw realFail(502, "invalid_response", "后端未返回有效夜跑项目");
  return {
    ...clone(item), status: item.state, slot_no: item.generate_request?.spec?.slot_no ?? null,
    decision: text(item.decision_id).split(":").pop() || "", attempt: item.submit_attempts || 0,
    error_message: item.message || "",
  };
}
function toPlanUI(plan) {
  if (!plan?.id) throw realFail(502, "invalid_response", "后端未返回有效夜跑计划");
  const items = list(plan.items).map(toNightItemUI);
  // Historical image plans may predate quota_unit; only an explicit group
  // response uses the two-stage/360-group semantics.
  const quotaUnit = plan.quota_unit === "group" ? "group" : "image";
  return {
    ...clone(plan), quota_unit: quotaUnit, items, series_id: items[0]?.series_id || "", frozen: plan.status !== "planned",
    hard_limit: quotaUnit === "group" ? V2_GROUP_HARD_LIMIT : V2_IMAGE_HARD_LIMIT,
    main_budget: Math.floor(plan.budget * .7), backup_budget: plan.budget - Math.floor(plan.budget * .7),
  };
}
function toClipUI(clip) {
  if (!clip?.id) throw realFail(502, "invalid_response", "后端未返回有效 H3 片段");
  return {
    ...clone(clip), remote_task_id: clip.h3_task_id || "", duration_sec: clip.duration,
    video_url: clip.file_path || clip.download_url || "",
    verdict: clip.verdict === "pass" ? "accepted" : (clip.verdict === "reject" ? "rejected" : "pending"),
    verdict_note: clip.verdict_reason || "",
  };
}
function h3Resolution(value) {
  const resolution = text(value).toLowerCase();
  if (resolution === "768p") return "768P";
  if (resolution === "2k") return "2K";
  return text(value);
}
function validatePromptFields(fields) {
  if (fields !== undefined && (!fields || typeof fields !== "object" || Array.isArray(fields))) throw realFail(422, "E_H3_TEMPLATE", "prompt_fields 必须是对象");
  let total = 0;
  for (const [key, value] of Object.entries(fields || {})) {
    if (!H3_PROMPT_KEYS.includes(key)) throw realFail(422, "E_H3_TEMPLATE", `H3 不支持自由提示词字段 ${key}`);
    if (typeof value !== "string") throw realFail(422, "E_H3_TEMPLATE", `prompt_fields.${key} 必须是字符串`);
    const field = text(value);
    if (!field || /[\r\n]/.test(String(value)) || field.includes("{{") || field.includes("}}")) throw realFail(422, "E_H3_TEMPLATE", `prompt_fields.${key} 必须是非空单行文本`);
    if (H3_PROMPT_HEADINGS.some((heading) => field.toLowerCase().includes(heading))) throw realFail(422, "E_H3_TEMPLATE", `prompt_fields.${key} 不能注入提示词标题`);
    total += [...field].length;
  }
  if (total > 6800) throw realFail(422, "E_H3_TEMPLATE", "H3 prompt_fields 内容过长");
}
async function h3Create(client, body) {
  if (body.prompt !== undefined || body.prompt_template !== undefined || body.h3_prompt !== undefined) throw realFail(422, "E_H3_TEMPLATE", "H3 提示词只能由模板字段替换，不允许自由拼接");
  validatePromptFields(body.prompt_fields);
  const seriesID = requireID(body.series_id, "series_id");
  const slotID = requireID(body.slot_id, "slot_id");
  if (body.retry_of) {
    if (!text(body.image_url)) throw notSupported("H3 重试需要原始 image_url；Go Clip 不持久化该字段，无法从当前 UI 请求恢复");
    if (body.prompt_fields !== undefined) throw notSupported("H3 重试必须复用原片段提示词；当前接口不支持修改 prompt_fields");
    const previous = await client("GET", `/api/zmf/h3/clips/${encodeURIComponent(requireID(body.retry_of, "retry_of"))}`);
    if (!previous?.id) throw realFail(502, "invalid_response", "后端未返回待重试 H3 片段");
    const payload = { series_id: previous.series_id, slot_id: previous.slot_id, image_id: previous.image_id, image_url: text(body.image_url), orientation: previous.orientation, resolution: previous.resolution, duration: previous.duration, retry_of: previous.id, confirm: true };
    return { clip: toClipUI(await client("POST", "/api/zmf/h3/clips", payload)) };
  }
  if (!text(body.image_url)) throw notSupported("H3 创建需要可提交的 image_url；当前 Go 候选契约只有 image_id，UI 未提供图片 URL");
  const raw = await rawSeriesDetail(client, seriesID);
  const slot = raw.slots.find((item) => item.id === slotID);
  if (!slot) throw realFail(404, "not_found", "槽位不存在");
  const imageID = requireID(body.image_id || slot.primary_image_id, "image_id");
  const orientation = text(body.orientation) || "landscape";
  if (!["landscape", "portrait"].includes(orientation)) throw realFail(422, "invalid_input", "orientation 必须是 landscape 或 portrait");
  const resolution = h3Resolution(body.resolution || "768p");
  if (!["480P", "768P", "2K"].includes(resolution)) throw realFail(422, "E_H3_RESOLUTION", "分辨率仅支持 480P / 768P / 2K");
  const duration = body.duration === undefined ? 4 : body.duration;
  if (!Number.isInteger(duration) || duration < 4 || duration > 15) throw realFail(422, "invalid_input", "duration 必须是 4–15 的整数");
  const prompt = {
    first_frame_anchor: imageID, subject_lock: text(slot.role) || `镜头 ${slot.slot_no}`,
    visual_system: text(raw.series.style_id), motion_arc: text(list(slot.motion_elements)[0]) || "主体在四秒镜头内保持连续运动",
    camera_motion: text(slot.camera_move), negative_constraints: "人物身份漂移，系列风格漂移，画面闪烁，形变",
    overall_soundscape: "与镜头环境一致的环境声", non_diegetic_music: "无",
    ...clone(body.prompt_fields || {}),
    // Identity fields always come from the submitted resources, never free text.
    series_id: seriesID, slot_id: slotID, image_id: imageID, orientation,
  };
  const payload = compact({ id: text(body.id) || undefined, series_id: seriesID, slot_id: slotID, image_id: imageID, image_url: text(body.image_url), orientation, resolution, duration, prompt_fields: prompt, confirm: true });
  validatePromptFields(prompt);
  return { clip: toClipUI(await client("POST", "/api/zmf/h3/clips", payload)) };
}
async function h3Verdict(client, clipID, body) {
  const value = text(body.verdict).toLowerCase();
  const verdict = ["accepted", "pass"].includes(value) ? "pass" : (["rejected", "reject"].includes(value) ? "reject" : "");
  if (!verdict) throw realFail(422, "E_H3_VERDICT", "验收结果无效");
  const reason = verdict === "pass" ? "none" : (H3_REJECT_REASONS.has(body.verdict_reason) ? body.verdict_reason : "other");
  const clip = await client("POST", `/api/zmf/h3/clips/${encodeURIComponent(clipID)}/verdict`, { verdict, verdict_reason: reason });
  return { clip: toClipUI(clip) };
}
async function cutSheet(client, seriesID) {
  const [raw, manifest] = await Promise.all([rawSeriesDetail(client, seriesID), client("POST", `/api/zmf/series/${encodeURIComponent(seriesID)}/cut-sheet`, {})]);
  const clips = list(manifest?.clips).filter((clip) => clip.verdict === "pass").map(toClipUI);
  let cursor = 0;
  const shots = [...raw.slots].sort((a, b) => a.slot_no - b.slot_no).map((slot, index) => {
    const slotClips = clips.filter((item) => item.slot_id === slot.id);
    const clip = slotClips.find((item) => item.orientation === "landscape") || slotClips[0];
    const duration = clip?.duration || 4;
    const shot = { shot_no: index + 1, slot_id: slot.id, title: slot.role || `镜头 ${slot.slot_no}`, start_sec: cursor, end_sec: cursor + duration, duration_sec: duration, clip_id: clip?.id || null, status: clip ? "accepted" : "pending", prompt: clip?.h3_prompt || "" };
    cursor += duration;
    return shot;
  });
  return { cut_sheet: { series_id: seriesID, title: raw.series.name, fps: 24, total_duration_sec: cursor, generated_at: manifest?.generated_at || "", path: manifest?.path || "", shots }, clips };
}
function toPublishUI(publish) {
  if (!publish?.id) throw realFail(502, "invalid_response", "后端未返回有效发布记录");
  const platform = publish.platform === "wechat_channels" ? "weixin_channels" : publish.platform;
  return { ...clone(publish), platform, title: publish.note || "", url: publish.video_path || "", status: "published" };
}
async function publishList(client) {
  const [result, series] = await Promise.all([client("GET", "/api/zmf/publish"), realSeriesList(client)]);
  const records = list(result?.publish);
  return {
    items: records.map(toPublishUI),
    summary: series.items.map((item) => {
      const own = records.filter((record) => record.series_id === item.id);
      return { series_id: item.id, series_name: item.name, slot_count: item.slot_count, selected_count: item.selected_count, portrait_count: null, clip_count: null, portrait_pending: item.portrait_pending ?? 0, motion_ready: item.motion_ready ?? 0, published_platforms: [...new Set(own.map((record) => toPublishUI(record).platform))], published_count: own.length };
    }),
  };
}
function publishInput(body) {
  const allowed = new Set(["series_id", "platform", "published_at", "video_path", "views", "completion_rate", "likes", "dms", "sales", "note"]);
  if (Object.keys(body).some((key) => !allowed.has(key))) throw notSupported("发布输入包含 Go Publish 不支持的字段；title/url/status 无法无损保存");
  const payload = clone(body);
  if (payload.platform === "weixin_channels") payload.platform = "wechat_channels";
  return payload;
}
async function publishCreate(client, body) {
  if (body.status !== undefined || body.title !== undefined || body.url !== undefined) throw notSupported("Go 发布契约没有 title/url/status，且 video_path 不是发布链接；当前 UI 登记表单无法无损保存，请使用后端 Publish 契约");
  if (!text(body.video_path) || !text(body.published_at)) throw notSupported("手动登记必须提供真实 video_path 与 published_at；当前 UI 表单没有这两个字段");
  const result = await client("POST", "/api/zmf/publish", publishInput(body));
  return { item: toPublishUI(result?.publish), publish: result?.publish };
}

export function createV2RealStore(options = {}) {
  const client = options.client;
  if (typeof client !== "function") throw new TypeError("createV2RealStore requires a client function");
  const call = (method, path, body) => client(method, path, body);
  return {
    async request(method, path, body) {
      const m = text(method).toUpperCase();
      const route = text(path).split("?")[0];
      if (!route.startsWith("/api/zmf/")) return call(m, path, m === "GET" || m === "HEAD" ? undefined : body);
      body = m === "GET" || m === "HEAD" ? undefined : (body ?? {});
      if (m === "GET" && route === "/api/zmf/series") return realSeriesList(call);
      if (m === "POST" && route === "/api/zmf/series") return createSeries(call, body);
      if (seriesPath(route) && m === "GET") return realSeriesDetail(call, requireID(segment(route, 4), "id"));
      if (seriesPath(route) && m === "PATCH") {
        const allowed = ["name", "brief", "world", "style_id", "style", "color_id", "color", "lamp_id", "light", "lamp_lock", "scene_families", "scene_family", "costume_rule", "costume", "ref_image_path", "reference_images", "status", "budget_role"];
        if (Object.keys(body).some((key) => !allowed.includes(key))) throw notSupported("系列更新包含 Go Series 不支持的字段");
        const input = {};
        for (const [uiKey, goKey] of Object.entries({ name: "name", brief: "brief", world: "brief", style_id: "style_id", style: "style_id", color_id: "color_id", color: "color_id", lamp_id: "lamp_id", light: "lamp_id", costume_rule: "costume_rule", costume: "costume_rule", ref_image_path: "ref_image_path", status: "status", budget_role: "budget_role" })) {
          if (body[uiKey] !== undefined) input[goKey] = text(body[uiKey]);
        }
        if (body.lamp_lock !== undefined) input.lamp_lock = list(body.lamp_lock);
        if (body.scene_families !== undefined) input.scene_families = list(body.scene_families);
        if (body.scene_family !== undefined && body.scene_families === undefined) input.scene_families = [text(body.scene_family)];
        if (body.reference_images !== undefined && body.ref_image_path === undefined) input.ref_image_path = text(list(body.reference_images)[0]);
        const result = await call("PATCH", route, compact(input));
        return { series: toSeriesUI(result?.series) };
      }
      if (m === "GET" && route === "/api/zmf/review/queue") {
        const query = new URLSearchParams(String(path).split("?")[1] || "");
        const cohort = text(query.get("cohort")) || "main";
        if (!["main", "probe", "portrait"].includes(cohort)) throw realFail(422, "invalid_cohort", "cohort 必须是 main/probe/portrait");
        return realReviewQueue(call, text(query.get("series_id")), cohort);
      }
      if (m === "GET" && ["/api/zmf/review/summary", "/api/zmf/review/rerun-draft", "/api/zmf/review/sample"].includes(route)) return call(m, path);
      if (m === "POST" && ["/api/zmf/review/sample", "/api/zmf/review/export"].includes(route)) return call(m, path, body);
      let match = route.match(/^\/api\/zmf\/series\/([^/]+)\/summary$/);
      if (m === "GET" && match) return call(m, path, body);
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/quota$/);
      if (m === "GET" && match) {
        const id = requireID(segment(route, 4), "id");
        const result = await call(m, path, body);
        return { plan: { ...result?.plan, items: list(result?.plan?.items).filter((item) => item.series_id === id) } };
      }
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/slots\/([^/]+)$/);
      if (m === "PATCH" && match) return updateSlot(call, requireID(segment(route, 4), "series_id"), requireID(segment(route, 6), "slot_id"), body);
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/slots\/([^/]+)\/candidates$/);
      if (m === "GET" && match) {
        const seriesID = requireID(segment(route, 4), "series_id");
        const slotID = requireID(segment(route, 6), "slot_id");
        const [result, raw] = await Promise.all([call(m, path, body), rawSeriesDetail(call, seriesID)]);
        const slot = raw.slots.find((item) => item.id === slotID);
        if (!slot) throw realFail(404, "not_found", "槽位不存在");
        return { candidates: list(result?.candidates).map((candidate) => toCandidateUI(candidate, slot)) };
      }
      if (m === "POST" && match) return registerCandidate(call, requireID(segment(route, 4), "series_id"), requireID(segment(route, 6), "slot_id"), text(body.image_id || body.imageId));
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/slots\/([^/]+)\/spec$/);
      if (m === "GET" && match) return call(m, path, body);
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/review$/);
      if (m === "POST" && match) return reviewCandidates(call, requireID(segment(route, 4), "series_id"), body);
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/assemble$/);
      if (m === "POST" && match) return assemble(call, requireID(segment(route, 4), "series_id"), body);
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/variants\/portrait$/);
      if (m === "POST" && match) return portraitVariants(call, requireID(segment(route, 4), "series_id"), body);
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/today$/);
      if (m === "GET" && match) {
        requireID(segment(route, 4), "id");
        const result = await call(m, path, body);
        return { ...result, items: list(result?.today?.series), today: result?.today };
      }
      if (m === "GET" && route === "/api/zmf/today") {
        const result = await call(m, path, body);
        return { ...result, items: list(result?.today?.series), today: result?.today };
      }
      if (m === "GET" && route === "/api/zmf/publish") return publishList(call);
      if (m === "POST" && route === "/api/zmf/publish") return publishCreate(call, body);
      match = route.match(/^\/api\/zmf\/publish\/([^/]+)$/);
      if (match && ["GET", "PATCH", "DELETE"].includes(m)) {
        const result = await call(m, path, m === "PATCH" ? publishInput(body) : body);
        return result?.publish ? { item: toPublishUI(result.publish), publish: result.publish } : result;
      }
      match = route.match(/^\/api\/zmf\/nightrun\/plans\/([^/]+)\/summary$/);
      if (m === "GET" && match) return call(m, path);
      match = route.match(/^\/api\/zmf\/quota\/([^/]+)\/slots\/([^/]+)$/);
      if (m === "PATCH" && match) {
        try { return await call(m, path, body); }
        catch (error) { if (error && error.status === 409) error.code = "frozen"; throw error; }
      }
      if (m === "GET" && route === "/api/zmf/catalog/active-version") return call(m, path);
      if (m === "POST" && route === "/api/zmf/catalog/active-version") return call(m, path, body);
      // Ported catalog + style review + attribution segments + control plan.
      // These Go handlers exist on the local mux; forward them untouched.
      if (m === "GET" && route.startsWith("/api/zmf/legacy/")) return call(m, path);
      if (m === "GET" && route.startsWith("/api/zmf/catalog/")) return call(m, path);
      if (m === "GET" && route.startsWith("/api/zmf/reference/")) return call(m, path);
      if (m === "GET" && route === "/api/zmf/styles/review") return call(m, path);
      if (m === "POST" && /^\/api\/zmf\/styles\/[^/]+\/status$/.test(route)) return call(m, path, body);
      if (m === "GET" && route === "/api/zmf/attribution/segments") return call(m, path);
      if (m === "POST" && route === "/api/zmf/control-plan") return call(m, path, body);
      if (m === "GET" && route === "/api/zmf/attribution") return call(m, path);
      if (m === "POST" && route === "/api/zmf/compile") return call(m, path, body);
      if (m === "POST" && route === "/api/zmf/tasks") {
        // Only the compiled Spec reaches the unified entry; the server re-runs
        // Resolve → Validate → Compile → Apply. No prompt text is forwarded.
        const payload = trialTaskPayload(body);
        const result = await call(m, path, payload);
        return { ...result, taskId: result?.taskId || result?.task_id, runId: result?.runId || result?.run_id };
      }
      if (m === "POST" && route === "/api/zmf/nightrun/plans") return nightPlanCreate(call, body);
      match = route.match(/^\/api\/zmf\/nightrun\/plans\/([^/]+)\/(freeze|start|settle)$/);
      if (m === "POST" && match) {
        if (route.endsWith("/start")) {
          const result = await call(m, path, { confirm: true });
          return { plan: toPlanUI(result?.plan), idempotent: result?.already_started || false, already_started: result?.already_started || false };
        }
        return { plan: toPlanUI(await call(m, path)) };
      }
      match = route.match(/^\/api\/zmf\/nightrun\/plans\/([^/]+)$/);
      if (m === "GET" && match) return { plan: toPlanUI(await call(m, path)) };
      match = route.match(/^\/api\/zmf\/nightrun\/plans\/([^/]+)\/events$/);
      if (m === "GET" && match) {
        const result = await call(m, path);
        return { events: list(result) };
      }
      match = route.match(/^\/api\/zmf\/nightrun\/items\/([^/]+)\/(reconcile|retry)$/);
      if (m === "POST" && match) {
        const item = await call(m, path, route.endsWith("/retry") ? { reason: text(body.reason) || "v2-ui explicit retry" } : undefined);
        return { item: toNightItemUI(item) };
      }
      // Controller and queue routes pass through unchanged so the UI never
      // sees a shape the Go handlers did not produce. The plan list route is
      // not forwarded: no view reads it.
      if (m === "GET" && ["/api/zmf/nightrun/controller", "/api/zmf/queue"].includes(route)) return call(m, path);
      if (m === "POST" && route === "/api/zmf/nightrun/stop") return call(m, path, { confirm: true });
      if (m === "POST" && route === "/api/zmf/queue/resume") return call(m, path, {});
      match = route.match(/^\/api\/zmf\/queue\/tasks\/([^/]+)\/(refresh|fallback)$/);
      if (m === "POST" && match) return call(m, path, {});
      if (m === "POST" && route === "/api/zmf/h3/clips") return h3Create(call, body);
      match = route.match(/^\/api\/zmf\/h3\/clips\/([^/]+)\/verdict$/);
      if (m === "POST" && match) return h3Verdict(call, requireID(segment(route, 4), "clip_id"), body);
      match = route.match(/^\/api\/zmf\/h3\/clips\/([^/]+)\/refresh$/);
      if (m === "POST" && match) return { clip: toClipUI(await call(m, path)), message: "已查询远端状态" };
      match = route.match(/^\/api\/zmf\/h3\/clips\/([^/]+)$/);
      if (m === "GET" && match) return { clip: toClipUI(await call(m, path)) };
      match = route.match(/^\/api\/zmf\/series\/([^/]+)\/cut-sheet$/);
      if (m === "POST" && match) return cutSheet(call, requireID(segment(route, 4), "series_id"));
      throw notSupported(`真实后端当前接口不支持 ${m} ${route}`);
    },
  };
}

function safeStorage() {
  try { return globalThis.localStorage || null; } catch { return null; }
}

let selectedMode = null;

function currentMode() {
  if (selectedMode !== null) return selectedMode;
  try {
    if (globalThis.window && typeof window.ZMF_V2_MOCK === "boolean") return window.ZMF_V2_MOCK;
    const saved = safeStorage()?.getItem(V2_MODE_KEY);
    if (saved === "real" || saved === "mock") return saved === "mock";
  } catch {}
  return true;
}

export function getV2ApiMode() {
  return currentMode() ? "mock" : "real";
}

export function setV2ApiMode(mode) {
  const mock = mode !== "real";
  selectedMode = mock;
  try {
    if (globalThis.window) window.ZMF_V2_MOCK = mock;
    safeStorage()?.setItem(V2_MODE_KEY, mock ? "mock" : "real");
  } catch {}
  v2Api.setMode(mock ? "mock" : "real");
  return getV2ApiMode();
}

export function createV2Api(options = {}) {
  let mock = options.mock === undefined ? currentMode() : Boolean(options.mock);
  let mockStore = options.mockStore || null;
  const client = options.client || api;
  const realStore = options.realStore || createV2RealStore({ client });
  return {
    get mode() { return mock ? "mock" : "real"; },
    setMode(mode) { mock = mode !== "real"; return this.mode; },
    async request(method, path, body) {
      if (mock) {
        // Real mode must not seed or persist mock data as a side effect.
        mockStore ||= createV2MockStore({ storage: options.storage });
        return mockStore.request(method, path, body);
      }
      return realStore.request(method, path, body);
    },
    async catalogTrack(track) {
      return this.request("GET", `/api/zmf/catalog/${encodeURIComponent(track)}`);
    },
    async planSummary(planId) {
      return this.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(planId)}/summary`);
    },
    async patchSlotQuota(seriesId, slotNo, { need, reason } = {}) {
      try {
        return await this.request("PATCH", `/api/zmf/quota/${encodeURIComponent(seriesId)}/slots/${encodeURIComponent(slotNo)}`, {
          need: Number(need), reason: String(reason ?? "").trim(),
        });
      } catch (error) {
        if (error && error.status === 409) error.code = "frozen";
        throw error;
      }
    },
    async catalogActiveVersion() {
      return this.request("GET", "/api/zmf/catalog/active-version");
    },
    async setCatalogActiveVersion({ version, reason } = {}) {
      return this.request("POST", "/api/zmf/catalog/active-version", {
        version: String(version ?? ""), reason: String(reason ?? "").trim(),
      });
    },
  };
}

export const v2Api = createV2Api();
export const isUnknownStatus = (value) => String(value || "").toLowerCase() === "unknown";
export const statusLabel = (status) => {
  const key = status == null ? "" : String(status);
  return LABELS[key] ? t(key) : (key || "missing");
};
export const platformLabel = (platform) => ({ xiaohongshu: "小红书", douyin: "抖音", bilibili: "哔哩哔哩", weixin_channels: "微信视频号" }[platform] || platform);

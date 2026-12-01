import { api, el, localImg } from "../api.js";
import { art, empty, errorPanel, field, pageShell, section } from "./v2-ui.js";
import { t } from "../zmf-labels.js";
import { openAbSummaryModal } from "./v2-ab-summary.js";

export const REVIEW_ANNOTATION_REASONS = [
  "重复", "无效风景", "背景抢主体", "主体太小", "主体错误", "动作错误", "构图普通",
  "色彩失败", "国风不足", "风格漂移", "人物异常", "材质廉价", "缺视觉钩子", "留白不合格", "分辨率或画质不足", "平台安全风险",
];
export const DARKROOM_STORAGE_KEY = "zmf-review-darkroom";

export function reviewDarkroomDefault(storage) {
  if (!storage) return true;
  try { return storage.getItem(DARKROOM_STORAGE_KEY) !== "paper"; } catch { return true; }
}

export function reviewAnnotationDraft(reason = REVIEW_ANNOTATION_REASONS[0], note = "") {
  return { reason, note: String(note || "").trim(), x: null, y: null };
}

export function imagePoint(event, rect) {
  if (!rect || rect.width <= 0 || rect.height <= 0) return null;
  return { x: Math.min(1, Math.max(0, (event.clientX - rect.left) / rect.width)), y: Math.min(1, Math.max(0, (event.clientY - rect.top) / rect.height)) };
}

// Local-only counterpart of upstream's "本地图片丢失恢复卡": ZMF never
// refetches from the cloud, so a missing or unreadable file only disables
// annotation and offers a retry once the file has been restored by hand.
export function annotationAvailability({ source, run, broken } = {}) {
  if (!source) return { canAnnotate: false, code: "no_image", reason: "暂无本地大图，无法批注。" };
  if (broken) return { canAnnotate: false, code: "image_missing", reason: "本地图片已缺失或不可读，禁止批注。" };
  if (!run) return { canAnnotate: false, code: "no_mapping", reason: "该候选没有可验证的依据映射，禁止写入批注。" };
  return { canAnnotate: true, code: "", reason: "" };
}

export function timelineGroups(runs) {
  const groups = new Map();
  for (const run of Array.isArray(runs) ? runs : []) {
    const key = String(run.spec_hash || run.task_id || "unknown");
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(run);
  }
  return [...groups.entries()].map(([specHash, items]) => ({
    specHash,
    items: [...items].sort((a, b) => String(a.created_at).localeCompare(String(b.created_at)) || String(a.task_id).localeCompare(String(b.task_id))),
  }));
}

const PAGE_SIZE = 24;
export const REVIEW_COHORTS = [["main", "主线"], ["probe", "小样"], ["portrait", "竖版"]];
export const REVIEW_CONSISTENCY = [
  ["style", "画风"], ["dominant_color", "光色"], ["light_direction", "主光方向"],
  ["costume_color", "服饰色系"], ["era_artifacts", "时代器物"],
];
export const REVIEW_MOTION = [
  ["depth_separation", "前后景分离"], ["motion_elements", "运动元素"], ["background_texture", "背景纹理"],
  ["pose_motion", "姿态运动"], ["edge_safety", "边缘安全"],
];
const VERDICTS = { "1": "selected", "2": "backup", "3": "rejected", "4": "null" };
const VERDICT_LABEL = { selected: "入选", backup: "备选", rejected: "淘汰", null: "暂不归类" };

export function safeText(value, fallback = "—") {
  if (value === null || value === undefined) return fallback;
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") return String(value);
  return fallback;
}
function safeJSON(value) {
  if (value === null || value === undefined || value === "") return "";
  if (Array.isArray(value)) return value.map((item) => item == null ? "" : safeJSON(item)).join("\n");
  if (typeof value === "object") return JSON.stringify(value, (key, child) => child === null ? "" : child, 2);
  return safeText(value, "");
}
function imageOf(item) {
  const c = item?.candidate || {};
  const source = safeText(c.file || c.image_url || c.image, "");
  return source || (c.image_id ? localImg(c.image_id) : "");
}
function slotLabel(item) {
  return `${String(item?.slot?.slot_no ?? "").padStart(2, "0")} · ${safeText(item?.slot?.role, "未命名题目")}`;
}
function trim(value) { return safeText(value, "").trim(); }
function verdictLabel(verdict) { return VERDICT_LABEL[verdict] || t(verdict) || "待审"; }

// Pre-label responses already strip derivation identifiers on the server
// (blindZMFSpec). The blind review screen additionally refuses to print any
// residual token before the human verdict has been saved, so a polluted slot
// note or a hand-named series can never unmask the A/B arm.
export const BLIND_TOKENS = ["catalog_mode", "catalogMode", "recipe_id", "recipeId", "template_id", "templateId", "legacy_recipe", "ZR2-", "ST-SG-"];

export function blindText(value) {
  let out = safeText(value, "");
  for (const token of BLIND_TOKENS) out = out.split(token).join("•••");
  return out;
}

export function blindQueueLabel(item, index = 0) {
  const slotNo = String(item?.slot?.slot_no ?? "").padStart(2, "0");
  return `候选 ${index + 1} · 第 ${slotNo || "—"} 格 · ${blindText(item?.slot?.role) || "未命名题目"}`;
}

// The only pre-save metadata surface on this page. Unrevealed items render a
// blind notice; identifiers and the compiled prompt appear only after a
// successful human save (Tab), and always as read-only text.
export function reviewDetailModel(item, { revealed = false, revealedItem = null } = {}) {
  const source = revealedItem || item;
  if (!source) return { lines: [], constraints: "", prompt: "" };
  if (!revealed) {
    return {
      lines: [{ text: "盲审中：队列只用预标注响应渲染。保存人工判定后按 Tab 揭晓系列、格号与提示词（只读）。", muted: true }],
      constraints: "",
      prompt: "",
    };
  }
  const prompt = safeText(source.slot?.compiled_prompt || source.candidate?.compiled_prompt, "");
  const constraints = source.slot?.constraints != null && source.slot.constraints !== "" ? safeJSON(source.slot.constraints) : "";
  return {
    lines: [{ text: `系列：${safeText(source.series_name)}` }, { text: `第 ${slotLabel(source)} 格` }],
    constraints,
    prompt: prompt ? safeJSON(prompt) : "队列响应未包含提示词；此处留空，不伪造提示词。",
  };
}

export function buildReviewPayload(item, form = {}) {
  const candidateID = trim(item?.candidate?.id);
  if (!candidateID) throw new Error("候选数据不完整");
  // slot_id 只在队列响应里仍带有时回传；盲审响应已剥离该字段，服务端按
  // candidate_id 回填槽位，缺失不算错误。
  const slotID = trim(item?.slot?.id || item?.candidate?.slot_id);
  const base = { candidate_id: candidateID };
  if (slotID) base.slot_id = slotID;
  if (form.undo === true) return { ...base, triage_pass: item.candidate.triage_pass === true, undo: true };
  if (form.triage === true) return { ...base, triage_pass: true };
  const verdict = VERDICTS[String(form.key)] || form.verdict;
  if (!Object.values(VERDICTS).includes(verdict)) throw new Error("请选择 1/2/3/4 对应的人工判定");
  const payload = { ...base, triage_pass: true, verdict };
  if (verdict === "rejected") {
    payload.reject_reasons = (Array.isArray(form.reject_reasons) ? form.reject_reasons : []).map(trim).filter(Boolean);
    payload.unattributed = form.unattributed === true;
    if (!payload.reject_reasons.length && !payload.unattributed) throw new Error("淘汰必须填写原因，或显式标记暂不归因");
  }
  if (verdict === "null") {
    payload.null_note = trim(form.null_note);
    if (!payload.null_note) throw new Error("暂不归类必须填写备注");
  }
  if (["selected", "backup"].includes(verdict)) {
    for (const group of ["consistency", "motion"]) {
      const definitions = group === "consistency" ? REVIEW_CONSISTENCY : REVIEW_MOTION;
      const source = form[group] || {};
      payload[group] = definitions.map(([key, label]) => {
        const status = source[key]?.status;
        const reason = trim(source[key]?.reason);
        if (!["pass", "fail"].includes(status)) throw new Error(`${label}必须勾选通过或不通过`);
        if (status === "fail" && !reason) throw new Error(`${label}不通过时必须填写原因`);
        return { key, status, reason };
      });
    }
  }
  return payload;
}

export function keyAction(key, targetTag = "") {
  if (["INPUT", "TEXTAREA", "SELECT"].includes(targetTag)) return null;
  if (key === " " && targetTag === "BUTTON") return null;
  if (key === " ") return { action: "triage" };
  if (key === "0") return { action: "undo" };
  if (VERDICTS[key]) return { action: "verdict", key };
  if (key === "Tab") return { action: "details" };
  return null;
}

export function sanitizeSampleResponse(response) {
  return {
    samples: (Array.isArray(response?.samples) ? response.samples : []).map((sample) => ({
      candidate_id: safeText(sample?.candidate_id, ""),
      image_id: safeText(sample?.image_id, ""),
      image: safeText(sample?.image, ""),
    })),
    report: response?.report && typeof response.report === "object" ? Object.fromEntries(["batch_id", "sample_count", "overturned", "overturn_rate", "warning", "original_hidden"].filter((key) => key in response.report).map((key) => [key, response.report[key]])) : {},
  };
}

export function createReviewController(options = {}) {
  const request = options.request || api;
  const cohort = options.cohort || "main";
  const seriesId = options.seriesId || "";
  let queue = { cohort, items: [], triage: [], pending: 0 };
  let page = 0;
  let selectedId = "";
  let mode = "triage";
  let draftKey = "1";
  let detailsOpen = false;
  let draft = blankDraft();
  let sample = sanitizeSampleResponse({});
  let batchId = "";
  let notice = "";
  let warning = "";
  let draftItems = [];
  let summary = null;
  // Reveal is granted per candidate only after a successful human save.
  const revealed = new Set();
  // Revealed detail payloads come from the reveal endpoint, never from the
  // blind queue body.
  const revealedItems = new Map();

  function blankDraft() {
    return {
      reject_reasons: [], unattributed: false, null_note: "",
      consistency: Object.fromEntries(REVIEW_CONSISTENCY.map(([key]) => [key, { status: "", reason: "" }])),
      motion: Object.fromEntries(REVIEW_MOTION.map(([key]) => [key, { status: "", reason: "" }])),
    };
  }
  function allItems() { return mode === "triage" ? (queue.triage || []) : (queue.items || []); }
  function pageItems() {
    const items = allItems();
    const pages = Math.max(1, Math.ceil(items.length / PAGE_SIZE));
    page = Math.min(Math.max(0, page), pages - 1);
    return { items: items.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE), pages, page };
  }
  function selected() { return allItems().find((item) => item.candidate?.id === selectedId) || null; }
  async function load(nextMode = mode) {
    mode = nextMode;
    page = 0;
    const query = new URLSearchParams({ cohort, series_id: seriesId, blind: "true" });
    queue = await request("GET", `/api/zmf/review/queue?${query}`);
    const first = allItems()[0];
    if (!allItems().some((item) => item.candidate?.id === selectedId)) selectedId = first?.candidate?.id || "";
    return queue;
  }
  async function loadAuxiliary() {
    const query = new URLSearchParams({ series_id: seriesId });
    const [nextSummary, rerun] = await Promise.all([
      request("GET", `/api/zmf/review/summary?${query}`),
      request("GET", `/api/zmf/review/rerun-draft?${query}`),
    ]);
    summary = nextSummary;
    draftItems = Array.isArray(rerun?.items) ? rerun.items : [];
    // Draft reads must never freeze or start a plan.
    return { summary, draftItems, frozen: rerun?.frozen === true, started: rerun?.started === true };
  }
  async function save(form) {
    const item = selected();
    if (!item) throw new Error("当前队列没有候选");
    const payload = buildReviewPayload(item, form);
    const result = await request("POST", `/api/zmf/series/${encodeURIComponent(item.series_id)}/review`, payload);
    revealed.add(item.candidate.id);
    try {
      const detail = await request("GET", `/api/zmf/review/reveal/${encodeURIComponent(item.candidate.id)}`);
      if (detail && detail.candidate) revealedItems.set(item.candidate.id, detail);
    } catch {
      // 揭晓失败不回滚已保存的判定；详情继续保持盲态，下次进入再取。
    }
    warning = [...(Array.isArray(result?.warnings) ? result.warnings : []), ...(result?.auto_degraded ? [result.auto_degraded.reason] : [])].map((entry) => typeof entry === "string" ? entry : safeJSON(entry)).filter(Boolean).join("\n");
    notice = payload.undo ? "已撤销上一次审图" : payload.verdict ? `已保存：${verdictLabel(payload.verdict)}` : "初筛已通过";
    await load(mode);
    draft = blankDraft();
    draftKey = "1";
    return result;
  }
  async function loadSample() {
    batchId = trim(batchId);
    if (!batchId) throw new Error("请输入批次编号");
    sample = sanitizeSampleResponse(await request("GET", `/api/zmf/review/sample?${new URLSearchParams({ batch_id: batchId })}`));
    return sample;
  }
  async function saveSample(results) {
    const clean = (Array.isArray(results) ? results : []).map((result) => ({ candidate_id: trim(result.candidate_id), verdict: result.verdict }));
    if (!batchId || !clean.length) throw new Error("批次或抽样结果为空");
    const report = sanitizeSampleResponse({ report: await request("POST", "/api/zmf/review/sample", { batch_id: batchId, results: clean }) }).report;
    sample.report = report;
    return report;
  }
  async function exportBatch() {
    if (!batchId) throw new Error("请输入批次编号");
    const result = await request("POST", "/api/zmf/review/export", { batch_id: batchId });
    notice = result?.path ? `台账已导出：${result.path}` : "台账已导出";
    return result;
  }
  return {
    get state() { return { queue, page, selectedId, mode, draftKey, detailsOpen, draft, sample, batchId, notice, warning, draftItems, summary }; },
    load, loadAuxiliary, pageItems, selected, save, loadSample, saveSample, exportBatch,
    isRevealed(id) { return revealed.has(id); },
    revealedItem(id) { return revealedItems.get(id) || null; },
    setPage(value) { page = Math.max(0, Number(value) || 0); },
    setMode(value) { mode = value === "review" ? "review" : "triage"; page = 0; return load(mode); },
    select(id) { if (allItems().some((item) => item.candidate?.id === id)) selectedId = id; },
    choose(key) { if (VERDICTS[key]) { draftKey = key; draft = blankDraft(); } },
    setDraft(patch) { draft = { ...draft, ...patch }; },
    setBatchId(value) { batchId = trim(value); },
    notify(message) { notice = safeText(message, ""); },
    toggleDetails() { detailsOpen = !detailsOpen; return detailsOpen; },
    async keyboard(event) {
      const action = keyAction(event.key, event.target?.tagName);
      if (!action) return false;
      event.preventDefault();
      if (action.action === "triage") await save({ triage: true });
      else if (action.action === "undo") await save({ undo: true });
      else if (action.action === "details") { this.toggleDetails(); return true; }
      else { this.choose(action.key); return true; }
      return true;
    },
  };
}

function reasonChips(selected, onToggle) {
  return el("div", { class: "v2-check-grid" }, ...REVIEW_ANNOTATION_REASONS.map((reason) => {
    const on = selected.includes(reason);
    return el("button", {
      type: "button",
      class: "pill-btn" + (on ? " pill-accent" : ""),
      "aria-pressed": String(on),
      onClick: () => onToggle(reason),
    }, reason);
  }));
}

export async function renderReview(container, ctx, params = {}) {
  let darkroom = reviewDarkroomDefault(typeof sessionStorage === "undefined" ? null : sessionStorage);
  const root = pageShell(container, "审图", "看昨晚的图，标入选、备选、淘汰", [
    el("button", { type: "button", class: "btn", onClick: () => openAbSummaryModal() }, "对照小结 →"),
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("compare", { seriesId: params.seriesId }) }, "同题换画风 →"),
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("nodes", { seriesId: params.seriesId }) }, "批量编排 →"),
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("assemble", { seriesId: params.seriesId }) }, "去排 15 格 →"),
  ], {
    howto: [
      "初筛：粗看，像的就按空格，不用想理由。",
      "细审：同一格的图排一起，挑最好的按 1，备用按 2，其余按 3 并点一个原因。",
      "按了 1 或 2 会弹两道检查，照实勾。",
      "保存前你看不到它是旧配方还是新素材，这是故意的，保存后按 Tab 看。",
      "审完点右上「去看明晚跑什么」。",
    ],
    helpKey: "review",
  });
  root.classList.toggle("v2-darkroom", darkroom);
  const roomToggle = el("button", { type: "button", class: "btn", "aria-pressed": String(darkroom), onClick: () => {
    darkroom = !darkroom;
    root.classList.toggle("v2-darkroom", darkroom);
    roomToggle.setAttribute("aria-pressed", String(darkroom));
    roomToggle.textContent = darkroom ? "暗房 · 切到宣纸" : "宣纸 · 切到暗房";
    try { sessionStorage?.setItem(DARKROOM_STORAGE_KEY, darkroom ? "darkroom" : "paper"); } catch { /* storage is optional */ }
  } }, darkroom ? "暗房 · 切到宣纸" : "宣纸 · 切到暗房");
  root.querySelector(".v2-page-head > .row")?.prepend(roomToggle);
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取待审队列…"));
  root.appendChild(host);
  let cohort = REVIEW_COHORTS.some(([key]) => key === params.cohort) ? params.cohort : "main";
  let controller;
  let error = "";
  let sampleResults = new Map();
  let timeline = [];
  let annotationCache = new Map();
  let annotationDraft = reviewAnnotationDraft();
  let pickedRuns = [];
  let brokenImages = new Set();

  async function boot(nextCohort = cohort) {
    cohort = nextCohort;
    controller = createReviewController({ cohort, seriesId: params.seriesId || "" });
    error = "";
    sampleResults = new Map();
    try {
      await Promise.all([controller.load(), controller.loadAuxiliary()]);
      await loadTimeline();
      if (controller.selected()) void ensureAnnotations(controller.selected()).catch(() => {});
    } catch (cause) { error = cause?.message || "待审队列读取失败"; }
    if (root.isConnected) paint();
  }
  function showError(cause) {
    error = cause?.message || String(cause);
    paint();
    return null;
  }
  async function loadTimeline() {
    const selected = controller.selected();
    let slotID = selected?.slot?.id || "";
    if (!slotID && params.seriesId) {
      const detail = await api("GET", `/api/zmf/series/${encodeURIComponent(params.seriesId)}`);
      slotID = detail.slots?.[0]?.id || "";
    }
    if (!slotID) { timeline = []; pickedRuns = []; return; }
    const seriesID = params.seriesId || selected?.series_id || "";
    const query = new URLSearchParams({ series_id: seriesID, slot_id: slotID });
    const slotRuns = (await api("GET", `/api/zmf/review/timeline?${query}`)).runs || [];
    const currentRun = selected ? slotRuns.find((entry) => entry.image_id === selected.candidate.image_id) : null;
    if (currentRun?.spec_hash) {
      query.set("spec_hash", currentRun.spec_hash);
      timeline = (await api("GET", `/api/zmf/review/timeline?${query}`)).runs || [];
    } else {
      timeline = slotRuns;
    }
    pickedRuns = [];
  }
  function currentAnnotation(item) {
    if (!item) return { previous: "", annotations: [] };
    if (!annotationCache.has(item.candidate.id)) {
      const run = timeline.find((entry) => entry.image_id === item.candidate.image_id);
      annotationCache.set(item.candidate.id, { previous: "", annotations: [], loaded: false, run });
    }
    return annotationCache.get(item.candidate.id);
  }
  async function ensureAnnotations(item) {
    const entry = currentAnnotation(item);
    if (!entry || entry.loaded || entry.loading || !entry.run) return entry;
    entry.loading = true;
    try {
      const query = new URLSearchParams({ candidate_id: item.candidate.id });
      const detail = await api("GET", `/api/zmf/review/annotations?${query}`);
      entry.previous = detail.annotations_json || "[]";
      entry.annotations = Array.isArray(detail.annotations) ? detail.annotations : JSON.parse(entry.previous || "[]");
      entry.loaded = true;
      paint();
    } finally { entry.loading = false; }
    return entry;
  }
  async function saveAnnotations(item) {
    const entry = currentAnnotation(item);
    await ensureAnnotations(item);
    const availability = annotationAvailability({ source: imageOf(item), run: entry?.run, broken: brokenImages.has(item.candidate.id) });
    if (!availability.canAnnotate) throw new Error(availability.reason);
    if (!entry.loaded) throw new Error(availability.reason || "该候选尚无可验证批注映射");
    if (annotationDraft.x === null || annotationDraft.y === null) throw new Error("请先在大图上点选批注位置");
    const annotations = [...entry.annotations, { id: `annotation-${Date.now()}`, x: annotationDraft.x, y: annotationDraft.y, reason: annotationDraft.reason, note: annotationDraft.note }];
    const result = await api("PUT", "/api/zmf/review/annotations", { candidate_id: item.candidate.id, previous: entry.previous, annotations });
    if (result?.provider_called !== false) throw new Error("批注接口返回异常：不应调用模型");
    // Keep run so the next save on the same candidate stays enabled.
    annotationCache.set(item.candidate.id, { previous: result.annotations_json, annotations: result.annotations, loaded: true, run: entry.run });
    annotationDraft = reviewAnnotationDraft();
    controller.notify("批注已保存到依据记录（未调用模型）");
    paint();
  }
  function annotationPanel(item) {
    const entry = currentAnnotation(item);
    const source = imageOf(item);
    const broken = brokenImages.has(item.candidate.id);
    const availability = annotationAvailability({ source, run: entry?.run, broken });
    const update = (patch) => { annotationDraft = { ...annotationDraft, ...patch }; paint(); };
    const reasonChipsPanel = reasonChips([annotationDraft.reason], (reason) => update({ reason }));
    const hero = source ? art(source, "审图批注大图") : null;
    hero?.addEventListener("error", () => { brokenImages.add(item.candidate.id); annotationDraft = reviewAnnotationDraft(annotationDraft.reason, annotationDraft.note); paint(); });
    return el("section", { class: "card v2-review-details" },
      el("h3", null, "图上批注"),
      el("p", { class: "muted" }, "点击大图放置批注点；原因与自由备注只存入本地依据记录，不送任何模型。"),
      !source ? empty(availability.reason) : broken ? el("div", { class: "v2-broken-card", role: "alert", "data-zmf-broken": "image" },
        el("strong", null, "本地图片文件已缺失或损坏"),
        el("span", { class: "muted" }, "ZMF 不做云端重拉。请从备份或回收站恢复该文件后重试；恢复前禁止在该图上批注。"),
        el("button", { type: "button", class: "btn btn-sm", onClick: () => { brokenImages.delete(item.candidate.id); paint(); } }, "已恢复，重新加载")
      ) : el("div", { class: "v2-annotation-stage", role: "button", tabindex: "0", "aria-label": availability.canAnnotate ? "点击大图添加批注点" : availability.reason, onClick: (event) => {
        if (!availability.canAnnotate) return;
        const point = imagePoint(event, event.currentTarget.getBoundingClientRect());
        if (point) update(point);
      }, onKeydown: (event) => { if (event.key === "Enter" && availability.canAnnotate) update({ x: 0.5, y: 0.5 }); } },
        hero,
        ...(entry?.annotations || []).map((annotation, index) => el("span", { key: annotation.id, class: "v2-annotation-dot", title: `${annotation.reason} ${annotation.note || ""}`, style: { left: `${annotation.x * 100}%`, top: `${annotation.y * 100}%` }, "aria-label": `批注 ${index + 1}：${annotation.reason}` }, index + 1))
      ),
      el("div", { class: "v2-annotation-tools" },
        el("label", { class: "field" }, el("span", null, "16 类批注原因"), reasonChipsPanel),
        el("label", { class: "field" }, el("span", null, "自由备注（不送模型）"), el("input", { class: "input", maxlength: "500", value: annotationDraft.note, placeholder: "例如：左手轮廓破损", onInput: (event) => update({ note: event.target.value }) }))
      ),
      el("div", { class: "row" }, el("span", { class: "muted" }, annotationDraft.x === null ? "尚未选择位置" : `位置 ${(annotationDraft.x * 100).toFixed(1)}%, ${(annotationDraft.y * 100).toFixed(1)}%`), el("button", { type: "button", class: "btn", disabled: !availability.canAnnotate, onClick: () => run(() => saveAnnotations(item), "批注已保存") }, "保存批注点")),
      el("div", { class: "v2-annotation-list" }, ...(entry?.annotations || []).map((annotation, index) => el("span", { key: annotation.id, class: "v2-annotation-chip" }, `${index + 1}. ${annotation.reason}${annotation.note ? ` · ${annotation.note}` : ""}`))),
      !source || broken ? null : entry?.loaded ? null : el("p", { class: "muted" }, availability.canAnnotate ? "正在读取已存批注…" : availability.reason)
    );
  }
  function timelinePanel(item) {
    if (!item) return empty("选择候选后查看同格版本时间线。");
    const groups = timelineGroups(timeline.filter((run) => run.slot_id === item.slot.id || !run.slot_id));
    const runKey = (run) => `${run.task_id}:${run.pass}`;
    const cards = groups.flatMap((group) => group.items).map((run) => el("button", { type: "button", key: runKey(run), class: "v2-timeline-card" + (pickedRuns.includes(runKey(run)) ? " is-picked" : ""), "aria-pressed": String(pickedRuns.includes(runKey(run))), onClick: () => {
      if (pickedRuns.includes(runKey(run))) pickedRuns = pickedRuns.filter((id) => id !== runKey(run));
      else if (pickedRuns.length < 4) pickedRuns.push(runKey(run));
      paint();
    } }, run.image ? art(run.image, "重跑版本") : el("div", { class: "v2-image-missing" }, "暂无图片"), el("strong", null, run.created_at || "时间未知"), el("span", { class: "muted" }, `${blindText(run.scope)} · ${blindText(run.pass)}`), el("span", { class: "muted mono" }, blindText(run.task_id))));
    const picked = timeline.filter((run) => pickedRuns.includes(runKey(run)));
    return el("section", { class: "card v2-review-details" }, el("h3", null, "同格 · 同题版本时间线"), el("p", { class: "muted" }, "按重跑时间排列；点击最多 4 个版本并排对照，不改变任何判定。"),
      el("div", { class: "v2-timeline-grid" }, ...cards),
      picked.length ? el("div", { class: "v2-timeline-grid", style: { marginTop: "12px" } }, ...picked.map((run) => el("figure", { class: "v2-timeline-card" }, run.image ? art(run.image, "并排版本") : null, el("figcaption", null, el("strong", null, run.created_at), el("span", { class: "muted" }, `${blindText(run.task_id)} · ${blindText(run.spec_hash.slice(0, 12))}`))))) : null
    );
  }
  async function selectItem(id) {
    controller.select(id);
    paint();
    const item = controller.selected();
    if (item) await loadTimeline();
    if (root.isConnected) paint();
  }
  function quickCard(item, index) {
    const active = controller.state.selectedId === item.candidate?.id;
    return el("article", { class: "v2-candidate-card" + (active ? " is-active" : "") },
      el("button", { type: "button", class: "v2-candidate-art", onClick: () => run(() => controller.save({ triage: true }), "初筛已通过"), "aria-label": "留下这张" },
        imageOf(item) ? art(imageOf(item), "待初筛候选") : el("span", { class: "v2-image-missing" }, "暂无本地图片"),
        el("span", { class: "v2-card-index" }, String(index + 1).padStart(2, "0"))
      )
    );
  }
  function reasonGroup(definitions, group) {
    const state = controller.state;
    return el("fieldset", null, el("legend", null, group === "consistency" ? "一致性 5 项" : "可动性 5 项"),
      ...definitions.map(([key, label]) => {
        const value = state.draft[group][key];
        const pass = value.status === "pass";
        return el("div", { class: "v2-check-row" },
          el("label", { class: "field" }, el("span", null, label),
            el("label", { class: "v2-check" }, el("input", {
              type: "checkbox", checked: pass,
              "aria-label": label,
              onChange: (event) => updateDraft({ [group]: { ...state.draft[group], [key]: { ...value, status: event.target.checked ? "pass" : "fail" } } }),
            }), "通过")
          ),
          el("input", { class: "input", value: value.reason, placeholder: "不通过的原因（必填）", "aria-label": `${label}不通过原因`, onInput: (event) => updateDraft({ [group]: { ...state.draft[group], [key]: { ...value, reason: event.target.value } } }) })
        );
      })
    );
  }
  function updateDraft(patch) { controller.setDraft(patch); paint(); }
  function toggleReason(reason) {
    const current = controller.state.draft.reject_reasons || [];
    const next = current.includes(reason) ? current.filter((entry) => entry !== reason) : [...current, reason];
    updateDraft({ reject_reasons: next });
  }
  function verdictPanel(item) {
    const state = controller.state;
    const verdict = VERDICTS[state.draftKey];
    const actions = el("div", { class: "v2-verdict-actions", role: "group", "aria-label": "判定按钮" },
      ...Object.entries({ "1": "1 入选", "2": "2 备选", "3": "3 淘汰", "4": "4 暂不归类" }).map(([key, label]) => el("button", { type: "button", class: "pill-btn " + (state.draftKey === key ? "pill-accent" : ""), onClick: () => { controller.choose(key); paint(); } }, label)),
      el("button", { type: "button", class: "btn btn-sm", onClick: () => run(() => controller.save({ undo: true }), "已撤销") }, "0 撤销")
    );
    return el("div", { class: "v2-review-inspector" },
      el("div", { class: "v2-inspector-head" }, imageOf(item) ? art(imageOf(item), "候选大图") : el("div", { class: "v2-image-missing" }, "暂无本地图片"),
        el("div", null, el("strong", null, "当前候选"), el("span", { class: "muted" }, `当前判定：${verdictLabel(safeText(item.candidate.verdict, ""))}`), actions)),
      verdict === "rejected" ? el("div", { class: "col" },
        el("span", { class: "field" }, el("span", null, "淘汰原因（可多选）")),
        reasonChips(state.draft.reject_reasons || [], toggleReason),
        el("label", { class: "v2-check" }, el("input", { type: "checkbox", checked: state.draft.unattributed, onChange: (event) => updateDraft({ unattributed: event.target.checked }) }), "暂不归因（不填原因）")
      ) : null,
      verdict === "null" ? el("label", { class: "field" }, el("span", null, "备注（必填）"), el("textarea", { class: "input", rows: "3", value: state.draft.null_note, onInput: (event) => updateDraft({ null_note: event.target.value }) })) : null,
      ["selected", "backup"].includes(verdict) ? el("div", { class: "v2-ten-grid" }, reasonGroup(REVIEW_CONSISTENCY, "consistency"), reasonGroup(REVIEW_MOTION, "motion")) : null,
      el("button", { type: "button", class: "btn btn-primary", dataset: { primary: "1" }, onClick: () => run(() => controller.save({ key: state.draftKey, ...state.draft }), "人工判定已保存") }, "保存"),
      el("p", { class: "muted" }, "空格留下；1/2/3/4 选定判定；0 撤销。按 Tab 才展开系列、格号与提示词（只读）。")
    );
  }
  function details(item) {
    if (!controller.state.detailsOpen || !item) return null;
    const model = reviewDetailModel(item, { revealed: controller.isRevealed(item.candidate.id), revealedItem: controller.revealedItem(item.candidate.id) });
    return el("section", { class: "card v2-review-details" },
      el("h3", null, "详情"),
      ...model.lines.map((line) => el("p", { class: line.muted ? "muted" : "" }, line.text)),
      model.constraints ? el("pre", null, model.constraints) : null,
      // Read-only by construction: a <pre>, never an input. The compiled prompt
      // is shown only after a successful human save.
      model.prompt ? el("pre", { class: "v2-prompt-readonly", "aria-readonly": "true", "data-zmf-prompt": "readonly" }, model.prompt) : null
    );
  }
  function queueSummary() {
    const summary = controller.state.summary;
    if (!summary) return null;
    const verdicts = summary.verdicts || {};
    const ratios = summary.ratios || {};
    const rows = [["selected", "入选"], ["backup", "备选"], ["rejected", "淘汰"], ["null", "暂不归类"], ["pending", "待审"]];
    return el("div", { class: "v2-review-summary" },
      ...rows.map(([key, label]) => el("span", null, `${label} ${Number(verdicts[key]) || 0} · ${((Number(ratios[key]) || 0) * 100).toFixed(1)}%`)),
      el("span", null, `未归因 ${Number(summary.unattributed) || 0}`), el("span", null, `动态风险 ${Number(summary.motion_risk) || 0}`),
      el("span", null, `系列不匹配 ${Number(summary.series_mismatch) || 0}`),
      el("span", null, `缺主图 ${(summary.missing_selected || []).map((no) => String(no).padStart(2, "0")).join(" / ") || "无"}`),
      el("button", { type: "button", class: "btn btn-sm", onClick: () => openAbSummaryModal() }, "对照小结 →")
    );
  }
  function rerunPanel() {
    const items = controller.state.draftItems;
    return el("details", { class: "card v2-review-details" }, el("summary", null, `补跑草稿 · ${items.length} 项（只读，不冻结 / 不启动）`),
      items.length ? el("ul", null, ...items.map((item) => el("li", null, `${String(item.slot_no).padStart(2, "0")} · ${safeText(item.decision)} · ${Number(item.quota) || 0} 张 · ${safeText(item.reason, "等待人工确认")}`))) : el("p", { class: "muted" }, "当前没有补跑草稿。")
    );
  }
  function samplePanel() {
    const { sample, batchId } = controller.state;
    const report = sample.report || {};
    const rate = Number(report.overturn_rate);
    const warning = report.warning || (Number.isFinite(rate) ? (rate > 0.2 ? "red" : rate >= 0.1 ? "yellow" : "") : "");
    const input = el("input", { class: "input", value: batchId, placeholder: "输入批次编号", "aria-label": "批次编号", onInput: (event) => { controller.setBatchId(event.target.value); } });
    const cards = sample.samples.map((entry) => el("article", { class: "v2-sample-card" },
      entry.image ? art(entry.image, "盲审抽样图") : el("div", { class: "v2-image-missing" }, "暂无本地图片"),
      el("label", { class: "field" },
        el("span", null, "独立复核"),
        el("select", { class: "select", "aria-label": "独立复核", onChange: (event) => { sampleResults.set(entry.candidate_id, event.target.value); } },
          el("option", { value: "" }, "请选择"),
          el("option", { value: "rejected" }, "仍淘汰"),
          el("option", { value: "selected" }, "应入选"),
          el("option", { value: "backup" }, "应备选")
        )
      )
    ));
    const status = sample.samples.length ? el("span", { class: "v2-alert " + (warning === "red" ? "is-error" : warning === "yellow" ? "is-warn" : ""), role: "status" },
      `复核率 ${Number.isFinite(rate) ? (rate * 100).toFixed(1) : "—"}% · ${Number(report.overturned) || 0}/${Number(report.sample_count) || sample.samples.length} · ${warning === "red" ? "红色警示：淘汰批次需优先复核" : warning === "yellow" ? "黄色警示：淘汰质量需关注" : "正常范围"}`
    ) : null;
    return section("淘汰盲审抽样", "只显示抽样图，不显示原判定",
      el("div", { class: "row v2-sample-tools" },
        field("批次编号", input),
        el("button", { type: "button", class: "btn", onClick: () => run(() => controller.loadSample(), "抽样已载入") }, "载入抽样"),
        el("button", { type: "button", class: "btn", onClick: () => run(() => controller.exportBatch(), "导出完成") }, "导出批次台账")
      ),
      el("div", { class: "v2-sample-grid" }, ...cards),
      sample.samples.length ? el("button", { type: "button", class: "btn", onClick: () => run(() => controller.saveSample([...sampleResults].map(([candidate_id, verdict]) => ({ candidate_id, verdict }))), "抽样结果已保存") }, "保存盲审结果") : empty("输入批次后载入抽样图。"),
      status
    );
  }
  async function run(task, success) {
    error = "";
    try { const result = await task(); if (success) controller.notify(success); paint(); return result; }
    catch (cause) { return showError(cause); }
  }
  function paint() {
    if (!root.isConnected) return;
    if (error) { host.replaceChildren(errorPanel(new Error(error), () => boot())); return; }
    const { items, pages, page } = controller.pageItems();
    const item = controller.selected();
    const mode = controller.state.mode;
    const tabs = el("div", { class: "tabs v2-tabs", role: "tablist" },
      el("button", { type: "button", role: "tab", class: "v2-step-tab " + (mode === "triage" ? "is-active" : ""), dataset: { stepTab: "triage" }, onClick: () => run(() => controller.setMode("triage")) }, "① 初筛"),
      el("button", { type: "button", role: "tab", class: "v2-step-tab " + (mode === "review" ? "is-active" : ""), dataset: { stepTab: "review" }, onClick: () => run(() => controller.setMode("review")) }, "② 细审")
    );
    const cohorts = el("div", { class: "v2-filter-row", role: "group", "aria-label": "队列" }, ...REVIEW_COHORTS.map(([key, label]) => el("button", { type: "button", class: "pill-btn " + (cohort === key ? "pill-accent" : ""), onClick: () => boot(key) }, `${label}队列`)));
    const pager = el("div", { class: "row v2-pager" },
      el("button", { type: "button", class: "btn btn-sm", disabled: page === 0, onClick: () => { controller.setPage(page - 1); paint(); } }, "上一页"),
      el("span", null, `${page + 1} / ${pages} · 每页 24 图 · ${items.length} 图`),
      el("button", { type: "button", class: "btn btn-sm", disabled: page + 1 >= pages, onClick: () => { controller.setPage(page + 1); paint(); } }, "下一页"));
    const total = (controller.state.queue.triage || []).length + (controller.state.queue.items || []).length;
    const kept = (controller.state.queue.items || []).length;
    const progressBar = el("div", { class: "v2-progress", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(total ? Math.round(kept / total * 100) : 0) },
      el("span", { style: { width: `${total ? Math.round(kept / total * 100) : 0}%` } }),
      el("b", null, `已看 ${kept} / ${total}，留下 ${kept}`)
    );
    const reviewCard = (entry) => el("article", { class: "v2-candidate-card" + (entry.candidate.id === item?.candidate.id ? " is-active" : "") },
      el("button", { type: "button", class: "v2-candidate-art", onClick: () => run(() => selectItem(entry.candidate.id)) }, imageOf(entry) ? art(imageOf(entry), "候选图") : el("span", { class: "v2-image-missing" }, "暂无本地图片")),
      el("button", { type: "button", class: "btn btn-sm", onClick: () => run(() => selectItem(entry.candidate.id)) }, "选择")
    );
    let grid;
    if (mode === "triage") {
      grid = el("div", { class: "v2-review-candidates" }, ...items.map(quickCard));
    } else {
      // 细审：按格分组，同格候选并排。
      const bySlot = new Map();
      for (const entry of items) {
        // 盲审响应剥离了 slot_id 与 slot.id 不可用时，退回 slot_no 分组；
        // slot_no 只是 1–15 的格号，不携带系列或臂别身份。
        const key = entry.slot?.id || entry.slot?.slot_no || "none";
        if (!bySlot.has(key)) bySlot.set(key, []);
        bySlot.get(key).push(entry);
      }
      grid = el("div", { class: "v2-stack" }, ...[...bySlot.values()].map((list) => el("div", null,
        el("strong", { class: "muted" }, slotLabel(list[0])),
        el("div", { class: "v2-compare-grid" }, ...list.map(reviewCard))
      )));
    }
    const body = items.length ? grid : empty(
      mode === "triage" ? "该队列没有待初筛候选。" : "该队列没有已初筛通过候选。",
      { label: "回今天页", onClick: () => ctx.go("today") }
    );

    // 「你现在该做」一行：按步骤与数量动态生成。
    const headDiv = root.querySelector(".v2-page-head > div");
    if (headDiv) {
      let doing = headDiv.querySelector(".v2-doing");
      const doingText = mode === "triage" ? `第 1 步：初筛，${total} 张剩 ${kept} 张` : `第 2 步：细审，已留下 ${kept} 张`;
      if (!doing) {
        doing = el("p", { class: "v2-doing" }, doingText);
        headDiv.appendChild(doing);
      } else {
        doing.textContent = doingText;
      }
    }

    host.replaceChildren(...[
      el("div", { class: "row v2-toolbar" }, cohorts, tabs, el("button", { type: "button", class: "btn", onClick: () => { controller.toggleDetails(); paint(); } }, "Tab · 详情")),
      queueSummary(),
      controller.state.notice ? el("div", { class: "v2-alert is-ok", role: "status" }, safeText(controller.state.notice)) : null,
      controller.state.warning ? el("div", { class: "v2-alert is-warn", role: "alert" }, `服务端未满足约束 / 提醒：\n${safeText(controller.state.warning)}`) : null,
      mode === "triage" ? el("div", { class: "v2-review-work" }, body, progressBar, pager) : el("div", { class: "v2-review-work" }, el("div", null, pager, body), item ? verdictPanel(item) : empty("请选择候选。")),
      mode === "review" && item ? annotationPanel(item) : null,
      mode === "review" ? timelinePanel(item) : null,
      details(item), controller.state.detailsOpen ? rerunPanel() : null, samplePanel()
    ].filter(Boolean));
  }
  root.addEventListener("keydown", async (event) => {
    if (!controller || event.target?.closest?.("input, textarea, select")) return;
    try { await controller.keyboard(event); paint(); } catch (cause) { showError(cause); }
  });
  await boot();
}

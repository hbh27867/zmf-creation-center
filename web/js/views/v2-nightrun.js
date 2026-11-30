import { api, el } from "../api.js";
import { statusLabel, V2_GROUP_HARD_LIMIT, v2Api } from "../v2-api.js";
import { empty, errorPanel, field, formatTime, modalForm, pageShell, planCounts, progress, runButton, section, seriesPicker, statusBadge } from "./v2-ui.js";
import { taskFeedback } from "./v2-task-feedback.js";

const STATUS_ORDER = ["planned", "compiled", "submitting", "submitted", "running", "succeeded", "failed", "unknown"];

// ── 对照模式面板（A/B 草稿）──────────────────────────────────────────────
// 只调用 POST /api/zmf/control-plan。后端 422 原样显示，前端不补文案。
// 本面板不创建、不冻结、不启动任何夜跑计划；「写入夜跑计划」只登记
// adopted=false 的草稿（本地草稿簿），adopted=true 的草稿一律跳过。
export const CONTROL_PLAN_PATH = "/api/zmf/control-plan";

export function normalizeControlDrafts(drafts) {
  return (Array.isArray(drafts) ? drafts : []).map((draft) => ({ ...draft, adopted: draft?.adopted === true }));
}

export function groupControlDrafts(drafts) {
  const bySlot = new Map();
  for (const draft of normalizeControlDrafts(drafts)) {
    const slot = Number(draft.slot) || 0;
    if (!bySlot.has(slot)) bySlot.set(slot, { slot, A: [], B: [] });
    const row = bySlot.get(slot);
    const arm = String(draft.arm || "").toUpperCase();
    (row[arm] ||= []).push(draft);
  }
  return [...bySlot.values()].sort((a, b) => a.slot - b.slot);
}

export function writableDrafts(drafts) {
  return normalizeControlDrafts(drafts).filter((draft) => draft.adopted === false);
}

export function createControlPlanController(options = {}) {
  const request = options.request;
  const hashFile = options.hashFile;
  const storage = options.storage || (typeof localStorage === "undefined" ? null : localStorage);
  const state = {
    seriesId: options.seriesId || "", seedBase: Number(options.seedBase) || 1000, recipeIds: [],
    referenceSha: "", drafts: [], plan: null, error: "", status: 0, notice: "", written: 0,
  };
  async function setReference(file) {
    state.referenceSha = file ? await hashFile(file) : "";
    return state.referenceSha;
  }
  async function generate() {
    state.error = ""; state.status = 0; state.notice = "";
    try {
      const plan = await request("POST", CONTROL_PLAN_PATH, {
        series_id: state.seriesId,
        reference_sha256: state.referenceSha,
        control_recipe_ids: [...state.recipeIds],
        seed_base: state.seedBase,
      });
      state.plan = plan;
      state.drafts = normalizeControlDrafts(plan?.drafts);
      const arms = state.drafts.reduce((acc, draft) => ({ ...acc, [draft.arm]: (acc[draft.arm] || 0) + 1 }), {});
      state.notice = `已生成 ${state.drafts.length} 条草稿（A ${arms.A || 0} / B ${arms.B || 0}）；尚未写入或启动任何计划。`;
      return plan;
    } catch (error) {
      // 原样保留后端文案与状态码：422 不做任何兜底翻译。
      state.error = error?.message || String(error);
      state.status = Number(error?.status) || 0;
      state.drafts = []; state.plan = null;
      return null;
    }
  }
  function writeDrafts() {
    const drafts = writableDrafts(state.drafts);
    state.written = drafts.length;
    if (drafts.length) {
      try { storage?.setItem(`zmf-control-plan-drafts-${state.seriesId}`, JSON.stringify(drafts)); } catch { /* 草稿簿可选 */ }
      state.notice = `已写入 ${drafts.length} 条 adopted=false 草稿到本地草稿簿；未创建、未冻结、未启动任何夜跑计划。`;
    } else {
      state.notice = "没有 adopted=false 的草稿可写入。";
    }
    return drafts;
  }
  return {
    get state() { return state; },
    setSeries(id) { state.seriesId = String(id || ""); },
    setSeed(value) { state.seedBase = Number(value) || 0; },
    toggleRecipe(id, checked) {
      const value = String(id || "");
      state.recipeIds = checked ? [...new Set([...state.recipeIds, value])] : state.recipeIds.filter((entry) => entry !== value);
    },
    setReference, generate, writeDrafts,
  };
}

async function sha256OfFile(file) {
  const buffer = await file.arrayBuffer();
  if (!globalThis.crypto?.subtle) throw new Error("当前环境无法计算参考图 SHA-256，不能提交对照计划。");
  const digest = await globalThis.crypto.subtle.digest("SHA-256", buffer);
  return [...new Uint8Array(digest)].map((byte) => byte.toString(16).padStart(2, "0")).join("");
}

// v2-api 适配层尚未登记 control-plan / legacy 路由；501/404 时直连 api，
// 422 等业务错误照常上抛，不做兜底。
async function controlRequest(method, path, body) {
  try { return await v2Api.request(method, path, body); }
  catch (error) {
    if (error?.status === 501 || error?.status === 404) return api(method, path, body);
    throw error;
  }
}

function lastPlanId() {
  try { return localStorage.getItem("zmf-v2-last-plan") || (v2Api.mode === "mock" ? "night-2" : ""); } catch { return v2Api.mode === "mock" ? "night-2" : ""; }
}
function savePlanId(id) { try { localStorage.setItem("zmf-v2-last-plan", id); } catch {} }

export async function renderNightrun(container, ctx, params = {}) {
  const root = pageShell(container, "夜跑台账", "只执行已冻结计划。submitting 重启后转 unknown；unknown 禁止自动重试，必须人工对账。", [
    runButton("＋ 新建夜跑计划", () => openCreate(ctx), { primary: true, busyText: "准备计划…", successText: "表单已就绪", toast: "选择系列与预算创建计划", resetMs: 100 }),
  ]);
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);
  const planInput = el("input", { class: "input mono", value: params.planId || lastPlanId(), placeholder: "night-…", "aria-label": "夜跑计划 ID" });
  const loadButton = runButton("载入计划", async () => {
    if (!planInput.value.trim()) throw new Error("请输入计划 ID");
    const plan = await loadPlan(planInput.value.trim());
    return { status: plan.status, plan };
  }, { busyText: "载入中…", successText: "计划已载入", toast: "夜跑计划已载入" });
  const stage = el("div");
  let queueTasks = new Map();
  let latestAggregates = null;
  const control = createControlPlanController({ request: controlRequest, hashFile: sha256OfFile });
  const controlHost = el("div", { class: "v2-stack" });
  let controlSeries = [];
  let controlRecipes = [];
  let controlRecipesError = "正在读取旧配方 card_id…";
  host.append(el("section", { class: "card v2-plan-loader" }, el("div", { class: "row" }, field("计划 ID", planInput), loadButton, el("span", { class: "muted" }, "运行中每 8 秒刷新心跳；切页后自动停止。"))), controlHost, stage);
  let timer = null;

  function paintControl() {
    const state = control.state;
    const seriesSelect = controlSeries.length ? seriesPicker(controlSeries, state.seriesId, (id) => control.setSeries(id)) : el("span", { class: "muted" }, "暂无系列，请先创建世界观。");
    const seedInput = el("input", { class: "input", type: "number", min: "0", step: "1", value: String(state.seedBase), "aria-label": "seed_base", onInput: (event) => control.setSeed(event.target.value) });
    const refInput = el("input", { class: "input", type: "file", accept: "image/*", "aria-label": "参考图", onChange: async (event) => {
      try { await control.setReference(event.target.files?.[0] || null); }
      catch (error) { state.error = error?.message || String(error); state.status = 0; }
      paintControl();
    } });
    const recipes = controlRecipes.length
      ? el("div", { class: "v2-recipe-grid", style: { maxHeight: "180px", overflow: "auto" } }, ...controlRecipes.map((cardId) => el("label", { class: "v2-check" },
        el("input", { type: "checkbox", value: cardId, checked: state.recipeIds.includes(cardId), onChange: (event) => control.toggleRecipe(cardId, event.target.checked) }), ` ${cardId}`)))
      : el("span", { class: "muted" }, controlRecipesError);
    const draftRow = (draft) => el("span", { class: "badge mono", dataset: { arm: draft.arm } }, `${String(draft.arm || "").toUpperCase()} · #${Number(draft.index) + 1} · seed ${draft.seed}`);
    const groups = groupControlDrafts(state.drafts);
    const drafts = groups.length ? el("div", { class: "v2-stack" }, ...groups.map((group) => el("div", { class: "v2-control-slot", dataset: { slot: group.slot } },
      el("div", { class: "row" }, el("strong", null, `槽位 ${String(group.slot).padStart(2, "0")}`), el("span", { class: "badge" }, `A ${group.A.length} 条`), el("span", { class: "badge badge-accent" }, `B ${group.B.length} 条`)),
      el("div", { class: "row" }, ...group.A.map(draftRow), ...group.B.map(draftRow))
    ))) : empty("选择系列、参考图与 control_recipe_ids 后生成 A/B 草稿。每槽 A 3 条、B 3 条。");
    controlHost.replaceChildren(section("对照模式面板（A/B 草稿）", "POST /api/zmf/control-plan · 422 原样显示 · 不启动任何计划",
      el("div", { class: "v2-control-form" },
        field("系列", seriesSelect),
        field("参考图", refInput, state.referenceSha ? `reference_sha256 ${state.referenceSha.slice(0, 16)}…` : "本地计算 SHA-256 后提交，不上传图片"),
        field("seed_base", seedInput),
        field("control_recipe_ids（多选，默认空）", recipes, "来源 GET /api/zmf/legacy/recipe 的 card_id 列表")
      ),
      el("div", { class: "row" },
        el("button", { type: "button", class: "btn btn-primary", onClick: async () => { await control.generate(); paintControl(); } }, "生成对照草稿"),
        el("button", { type: "button", class: "btn", onClick: () => { control.writeDrafts(); paintControl(); } }, "写入夜跑计划"),
        el("span", { class: "muted" }, "写入只登记 adopted=false 的草稿；不创建、不冻结、不启动夜跑。")
      ),
      state.error ? el("div", { class: "v2-alert is-error", role: "alert" }, state.error) : null,
      state.notice ? el("div", { class: "v2-alert is-ok", role: "status" }, state.notice) : null,
      state.plan ? el("span", { class: "muted mono" }, `series ${state.plan.series_id} · template ${String(state.plan.workflow_template_sha256 || "").slice(0, 16)}… · A ${state.plan.arms?.legacy_recipe ?? "—"} / B ${state.plan.arms?.v3 ?? "—"}`) : null,
      drafts
    ));
  }

  async function bootControl() {
    try {
      const list = await v2Api.request("GET", "/api/zmf/series");
      controlSeries = list.items || [];
      if (!control.state.seriesId) control.setSeries(controlSeries[0]?.id || "");
    } catch { controlSeries = []; }
    try {
      const result = await controlRequest("GET", "/api/zmf/legacy/recipe");
      controlRecipes = (result.items || []).map((item) => String(item?.cardId || item?.card_id || "")).filter(Boolean);
      controlRecipesError = controlRecipes.length ? "" : "旧配方列表为空。";
    } catch (error) {
      controlRecipes = [];
      controlRecipesError = `旧配方列表读取失败：${error?.message || error}`;
    }
    paintControl();
  }
  paintControl();
  void bootControl().catch(() => {});

  async function loadPlan(id, silent = false) {
    try {
      const result = await v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(id)}`);
      if (!root.isConnected) return null;
      savePlanId(id);
      planInput.value = id;
      latestAggregates = result.aggregates || null;
      try {
        const queue = await v2Api.request("GET", "/api/zmf/queue");
        queueTasks = new Map((queue.tasks || []).map((task) => [task.id, task]));
      } catch { queueTasks = new Map(); }
      if (!root.isConnected) return null;
      paint(result.plan);
      if (!silent) toast("计划已载入");
      return result.plan;
    } catch (error) {
      if (!root.isConnected) return null;
      stage.replaceChildren(errorPanel(error, () => loadPlan(id)));
      if (!silent) throw error;
      return null;
    }
  }

  async function action(path, body = {}) {
    const result = await v2Api.request("POST", path, body);
    const id = result.plan?.id || result.item?.plan_id || planInput.value.trim();
    if (id) await loadPlan(id, true);
    return { status: result.plan?.status || result.item?.status || "succeeded", ...result };
  }

  const monitorHost = el("div", { class: "v2-stack" }, el("span", { class: "muted" }, "尚未读取控制器状态。"));
  const summaryHost = el("div", { class: "v2-stack" });

  async function loadMonitor() {
    try {
      const status = await v2Api.request("GET", "/api/zmf/nightrun/controller");
      const queue = status.comfyui || {};
      monitorHost.replaceChildren(
        el("div", { class: "row" }, statusBadge(status.status), el("span", { class: "mono" }, `pid ${status.pid || "—"}`), el("span", { class: "muted" }, status.exited ? "进程已退出（创建时间参与身份校验）" : `进程创建 ${formatTime(status.process_created_at)}`), status.stop_requested ? el("span", { class: "badge badge-warn" }, "stop_requested 已写入") : null),
        el("div", { class: "v2-count-grid" }, el("span", null, el("b", null, String(queue.running ?? "—")), "ComfyUI running"), el("span", null, el("b", null, String(queue.pending ?? "—")), "ComfyUI pending"), el("span", null, el("b", null, queue.reachable ? "可达" : "不可达"), "/queue")),
        el("div", null, el("strong", null, `全局锁 ${(status.locks || []).length}`), ...(status.locks || []).map((lock) => el("div", { class: "mono" }, `${lock.scope} · ${lock.owner}`))),
        el("pre", { class: "v2-log-tail", "aria-label": "日志尾，最多 6000 字节" }, status.log_tail || "暂无日志尾"),
        el("span", { class: "muted" }, `日志尾 ${status.log_tail_bytes || 0} / 6000 字节`)
      );
    } catch (error) { monitorHost.replaceChildren(el("div", { class: "v2-alert is-warn" }, `实时监控不可用：${error.message}`)); }
  }

  function paintSummary(plan) {
    const aggregates = new Map();
    const fallback = [];
    for (const item of plan.items || []) {
      const key = `${item.series_id}\u0000${item.slot_id}`;
      let row = aggregates.get(key);
      if (!row) {
        row = { series_id: item.series_id, slot_id: item.slot_id, planned_outputs: 0, ledger_rows: 0, done_outputs: 0, accepted_outputs: 0, submitting_rows: 0, selected: 0 };
        aggregates.set(key, row); fallback.push(row);
      }
      row.planned_outputs += Number(item.quota || 0) * (plan.quota_unit === "group" ? 2 : 1);
      row.ledger_rows += Number(item.candidate_count || 0);
      if (item.status === "succeeded") { row.done_outputs += Number(item.quota || 0) * (plan.quota_unit === "group" ? 2 : 1); row.accepted_outputs += Number(item.candidate_count == null ? item.quota || 0 : item.candidate_count); }
      if (item.status === "submitting") row.submitting_rows++;
    }
    const rows = latestAggregates || fallback;
    summaryHost.replaceChildren(el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
      el("thead", null, el("tr", null, ...["series × slot", "计划输出", "台账行", "已落盘", "已验收", "提交中", "selected"].map((label) => el("th", null, label)))),
      el("tbody", null, ...rows.map((row) => el("tr", null,
        el("td", { class: "mono" }, `${row.series_id} × ${row.slot_id}`),
        ...["planned_outputs", "ledger_rows", "done_outputs", "accepted_outputs", "submitting_rows", "selected"].map((key) => el("td", null, String(row[key] || 0)))
      )))
    )));
  }

  function paint(plan) {
    paintSummary(plan);
    const counts = planCounts(plan);
    const groupPlan = plan.quota_unit === "group";
    const unit = groupPlan ? "组" : "张";
    const hardLimit = groupPlan ? V2_GROUP_HARD_LIMIT : 406;
    const totalQuota = plan.items.reduce((sum, item) => sum + Number(item.quota || 0), 0);
    const unknown = plan.items.filter((i) => i.status === "unknown");
    const failed = plan.items.filter((i) => i.status === "failed");
    const active = plan.items.find((i) => ["submitting", "submitted", "running"].includes(i.status));
    const heartbeatAge = plan.last_heartbeat_at ? Math.max(0, Math.round((Date.now() - new Date(plan.last_heartbeat_at).getTime()) / 1000)) : null;
    const stale = plan.status === "running" && (heartbeatAge === null || heartbeatAge > 900);
    const checks = [
      ["计划已冻结", plan.frozen], ["Spec 已编译", plan.items.every((i) => i.spec_hash)], ["ComfyUI 健康", plan.comfyui_healthy],
      ["磁盘 ≥ 5 GB", Number(plan.disk_free_bytes) >= 5 * 1024 ** 3], [`预算 ≤ ${hardLimit} ${unit}`, Number(plan.budget) <= hardLimit], [`总配额 ≤ ${hardLimit} ${unit}`, totalQuota <= hardLimit], ["总配额 ≤ 预算", totalQuota <= Number(plan.budget)],
      ["无 unknown 阻塞", unknown.length === 0], ["不调用付费 H3", true], ["不自动发布", true],
    ];
    const items = el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table v2-night-table" },
      el("thead", null, el("tr", null, ...["槽位", "状态", groupPlan ? "候选组数" : "候选数", `配额（${unit}）`, "attempt", "task ID", "操作", "任务反馈"].map((h) => el("th", null, h)))),
      el("tbody", null, ...plan.items.sort((a, b) => a.slot_no - b.slot_no).map((item) => el("tr", { dataset: { status: item.status } },
        el("td", null, String(item.slot_no).padStart(2, "0")),
        el("td", null, statusBadge(item.status)),
        el("td", { title: groupPlan ? "每组 moss_base + krea2_refine 两张阶段图，仅二采计入候选" : "旧 image 计划候选数" }, groupPlan ? `${Number(item.quota || 0)} 组` : (item.candidate_count == null ? "—" : String(item.candidate_count))),
        el("td", null, `${String(item.quota)} ${unit}`),
        el("td", null, String(item.attempt)),
        el("td", { class: "mono" }, item.task_id || "—"),
        el("td", null,
          item.status === "unknown" ? runButton("对账", () => action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/reconcile`), { small: true, busyText: "对账中…", successText: "对账完成", toast: "候选已回写，未自动 selected" }) : null,
          item.status === "failed" ? runButton("显式重试", () => action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/retry`), { small: true, busyText: "重试中…", successText: "已重编译", toast: "failed 项已显式重试" }) : null,
          !["unknown", "failed"].includes(item.status) ? el("span", { class: "muted" }, "—") : null
        ),
        el("td", null, taskFeedback({ ...item, kind: "nightrun", ...queueTasks.get(item.id) }, {
          onRefresh: item.status === "unknown" ? () => action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/reconcile`) : ["submitted", "running"].includes(item.status) ? () => v2Api.request("POST", `/api/zmf/queue/tasks/${encodeURIComponent(item.id)}/refresh?kind=nightrun`, {}).then(() => loadPlan(plan.id, true)) : null,
          onFallback: (fallback) => toast(`已切换现有备选图：${fallback.output_path || (fallback.output_paths || []).join("、")}`),
        }))
      )))
    ));

    const eventHost = el("div", { class: "v2-event-list" });
    const refreshEvents = runButton("刷新事件", async () => {
      const result = await v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/events`);
      paintEvents(result.events || []);
      return { status: "succeeded" };
    }, { small: true, busyText: "读取事件…", successText: "事件已刷新", toast: "结构化事件已刷新" });
    function paintEvents(events) {
      eventHost.replaceChildren(...(events.length ? events : [empty("暂无事件。")]).map((event) => el("article", { class: "v2-event" },
        el("div", { class: "row" }, statusBadge(event.status), el("time", { class: "muted mono" }, formatTime(event.ts))),
        el("strong", null, `${event.stage} · ${event.slot_id || event.item_id || event.plan_id}`),
        el("span", null, event.message || "—"),
        el("div", { class: "row" }, el("span", { class: "badge mono" }, event.task_id || "no-task"), el("span", { class: "badge mono" }, event.spec_hash || "no-spec"), event.error_code ? el("span", { class: "badge badge-err" }, event.error_code) : null)
      )));
    }

    stage.replaceChildren(...[
      section(plan.name || "夜跑计划", plan.id,
        el("div", { class: "v2-night-summary" },
          el("div", { class: "v2-night-status" }, statusBadge(plan.status), stale ? el("span", { class: "badge badge-err" }, "心跳 stale") : el("span", { class: "badge badge-ok" }, `心跳 ${heartbeatAge ?? "—"}s 前`)),
          progress(counts),
          el("div", { class: "v2-count-grid" }, ...STATUS_ORDER.map((status) => el("span", { class: status === "unknown" && counts[status] ? "is-unknown" : "" }, el("b", null, String(counts[status] || 0)), statusLabel(status)))),
          el("div", { class: "v2-two-col" },
            el("dl", { class: "v2-meta-list" },
              meta("启动时间", formatTime(plan.started_at)), meta("最近心跳", formatTime(plan.last_heartbeat_at)), meta("当前 task", active?.task_id || "—"), meta("预计剩余", `${plan.estimated_remaining_minutes ?? "—"} 分钟`), meta("队列深度", String(plan.queue_depth ?? 0)), meta("磁盘剩余", Number.isFinite(plan.disk_free_bytes) && plan.disk_free_bytes >= 0 ? `${(plan.disk_free_bytes / 1024 ** 3).toFixed(1)} GB` : "—")
            ),
            el("div", { class: "v2-budget-box" },
              el("strong", null, `预算 ${plan.budget} / ${plan.hard_limit ?? hardLimit} ${unit}`),
              el("div", { class: "v2-budget-bar" }, el("span", { style: { width: "70%" } }, `主攻 ${plan.main_budget} ${unit}`), el("span", { style: { width: "30%" } }, `备用 ${plan.backup_budget} ${unit}`)),
              el("span", { class: "muted" }, groupPlan ? `70% / 30% 分配；一组两图（moss_base + krea2_refine），仅二采为候选，候选组数 ${totalQuota}。历史 ledger 不回填。` : "70% / 30% 分配；旧 image 计划保留按张计数与 406 硬上限。历史 ledger 不回填。"),
            )
          )
        ),
        el("div", { class: "row" },
          runButton(plan.frozen ? "重新冻结（验证 409）" : "冻结计划", () => action(`/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/freeze`), { primary: !plan.frozen, busyText: "冻结中…", successText: "计划已冻结", errorText: "409 · 已冻结", toast: "计划、决策与 Spec 已冻结" }),
          runButton(plan.status === "running" ? "重复启动（幂等）" : "启动夜跑", () => {
            if (!window.confirm("确认启动已冻结夜跑计划？将派发本地生成任务，unknown 不会自动重提。")) throw new Error("已取消启动");
            return action(`/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/start`, { confirm: true });
          }, { busyText: "启动中…", successText: "启动请求完成", toast: "同一计划重复启动不会生成第二批任务" }),
          plan.status === "running" ? runButton("停止夜跑", async () => {
            if (!window.confirm("确认写入 stop_requested？当前已提交任务仍按 task_id 查询，不重复提交。")) throw new Error("已取消停止");
            await v2Api.request("POST", "/api/zmf/nightrun/stop", { confirm: true });
            await loadMonitor();
            return { status: "stop_requested" };
          }, { small: true, busyText: "写入停止请求…", successText: "已请求停止" }) : null,
          refreshEvents
        )
      ),
      unknown.length ? section("unknown · 先对账再继续", `${unknown.length} ${unit}状态不明`, el("div", { class: "v2-alert is-warn" }, "状态不明不得显示成功，也不得自动重提。确认远端 task ID 或请求标识后再对账。"), ...unknown.map((item) => el("div", { class: "row", style: { justifyContent: "space-between" } }, el("span", { class: "mono" }, `${item.slot_no} · ${item.task_id || "no-task"} · ${item.error_code}`), runButton(`对账槽位 ${item.slot_no}`, () => action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/reconcile`), { small: true, busyText: "对账中…", successText: "对账完成", toast: "只回写候选，不写 selected" })))) : null,
      failed.length ? section("failed · 显式重试", `${failed.length} ${unit}确认失败`, ...failed.map((item) => el("div", { class: "row", style: { justifyContent: "space-between" } }, el("span", null, `槽位 ${item.slot_no} · ${item.error_code} · attempt ${item.attempt}`), runButton("显式重试", () => action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/retry`), { small: true, busyText: "重试中…", successText: "已重编译", toast: "已保留失败记录并显式重试" })))) : null,
      section("当晚小结", "按 series × slot 聚合；不回填历史人工台账", summaryHost),
      section("实时监控", "controller 身份 · 全局锁 · ComfyUI /queue · 日志尾 6000 字节", monitorHost),
      section("无人值守前置检查", `${checks.filter(([, ok]) => ok).length}/${checks.length} 通过`, el("div", { class: "v2-preflight" }, ...checks.map(([label, ok]) => el("span", { class: ok ? "is-ok" : "is-block" }, `${ok ? "✓" : "!"} ${label}`)))),
      section(groupPlan ? "组状态与候选组数" : "槽位状态与候选数", groupPlan ? "每组输出 moss_base + krea2_refine 两张阶段图，仅 krea2_refine 计入候选；夜跑不会自动写人工 selected" : "旧 image 计划保留原候选数语义；夜跑不会自动写人工 selected", items),
      section("结构化事件", "JSONL 最小字段 · 不记录密钥", eventHost)
      ].filter(Boolean));
    v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/events`).then((result) => paintEvents(result.events || [])).catch(() => {});
    loadMonitor();
  }

  const initial = planInput.value.trim();
  if (initial) await loadPlan(initial, true);
  clearInterval(timer);
  timer = setInterval(() => {
    if (!root.isConnected) { clearInterval(timer); return; }
    const id = planInput.value.trim();
    if (id) loadPlan(id, true);
  }, 8000);
}

function meta(label, value) { return el("div", null, el("dt", null, label), el("dd", null, value)); }

async function openCreate(ctx) {
  const list = await v2Api.request("GET", "/api/zmf/series");
  const series = list.items || [];
  if (!series.length) throw new Error("请先创建世界观");
  const select = seriesPicker(series, series[0].id, () => {});
  const name = el("input", { class: "input", value: `${series[0].name} · 夜跑计划` });
  const budget = el("input", { class: "input", type: "number", min: "1", max: String(V2_GROUP_HARD_LIMIT), value: "75", required: true });
  const budgetNote = el("span", { class: "muted" }, "正在计算 S1–S6 总配额…");
  let totalQuota = 0;
  async function syncBudget() {
    const quota = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(select.value)}/quota`);
    totalQuota = (quota.plan?.items || []).reduce((sum, item) => sum + Number(item.quota || 0), 0);
    budget.min = String(Math.max(1, totalQuota));
    budget.value = String(Math.max(totalQuota, Number(budget.value) || 0));
    budgetNote.textContent = `当前 S1–S6 总配额 ${totalQuota} 组；预算不得低于它，总配额硬上限 ${V2_GROUP_HARD_LIMIT} 组。一组输出 moss_base + krea2_refine 两张阶段图，仅二采为候选。`;
    name.value = `${series.find((item) => item.id === select.value)?.name || "世界观"} · 夜跑计划`;
  }
  select.addEventListener("change", () => syncBudget().catch(() => { budgetNote.textContent = "配额读取失败，请重新选择系列。"; }));
  await syncBudget();
  await modalForm("新建夜跑计划", [
    field("系列", select), field("计划名称", name), field("预算（组）", budget, budgetNote),
    el("div", { class: "v2-alert is-warn" }, "创建后不会立即执行。必须先冻结，再启动；每组两图仅二采为候选，不调用付费 H3、不自动发布。"),
  ], "创建计划", async () => {
    const amount = Number(budget.value);
    if (!Number.isInteger(amount) || amount < 1 || amount > V2_GROUP_HARD_LIMIT) throw new Error(`预算必须是 1–${V2_GROUP_HARD_LIMIT} 组的整数`);
    if (totalQuota > V2_GROUP_HARD_LIMIT || totalQuota > amount) throw new Error(`总配额 ${totalQuota} 组超过硬上限 ${V2_GROUP_HARD_LIMIT} 组或计划预算 ${amount} 组`);
    const result = await v2Api.request("POST", "/api/zmf/nightrun/plans", { series_id: select.value, name: name.value.trim(), budget: amount, quota_unit: "group" });
    savePlanId(result.plan.id);
    ctx.go("nightrun", { planId: result.plan.id });
    return { status: "succeeded", plan: result.plan };
  }, { successText: "计划已创建", toast: "计划已创建，等待冻结" });
}

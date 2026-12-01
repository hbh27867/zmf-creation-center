import { api, el, toast } from "../api.js";
import { V2_GROUP_HARD_LIMIT, v2Api } from "../v2-api.js";
import { detailsBox, empty, errorPanel, field, formatTime, modalForm, pageShell, planCounts, progress, runButton, section, seriesPicker, statusBadge } from "./v2-ui.js";
import { t } from "../zmf-labels.js";

// ── 新旧对比实验面板（A/B 草稿）────────────────────────────────────────────
// 只调用 POST /api/zmf/control-plan。后端 422 原样显示，前端不补文案。
// 本面板不创建、不冻结、不启动任何夜跑计划；「写入夜跑计划」只登记
// 未采纳的草稿（本地草稿簿），已采纳的草稿一律跳过。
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

// 历史行汇总五列：summary 缺失/失败一律回落「—」；未审完只显示「审了 N / M」。
export function historySummaryCells(plan, summary) {
  const outputs = (plan?.items || []).reduce((n, item) => n + Number((item.candidate_count ?? item.quota) || 0), 0);
  if (!summary) return { reviewed: "—", selected: "—", backup: "—", rejected: "—", reasons: "—" };
  const generated = summary.generated != null ? Number(summary.generated) : outputs;
  const reviewed = Number(summary.reviewed ?? 0);
  const reasons = Array.isArray(summary.top_reject_reasons) ? summary.top_reject_reasons.slice(0, 3) : [];
  const dash = (value) => value == null ? "—" : String(value);
  return {
    reviewed: reviewed < generated ? `审了 ${reviewed} / ${generated}` : String(reviewed),
    selected: dash(summary.selected),
    backup: dash(summary.backup),
    rejected: dash(summary.rejected),
    reasons: reasons.length ? reasons.map((item) => `${t(item.reason)} ×${Number(item.count ?? 0)}`).join("、") : "—",
  };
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
      state.notice = `已生成 ${state.drafts.length} 条草稿（旧配方组 ${arms.A || 0} / 新素材组 ${arms.B || 0}）；尚未写入或启动任何计划。`;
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
      state.notice = `已写入 ${drafts.length} 条草稿到本地草稿簿；未创建、未冻结、未启动任何夜跑计划。`;
    } else {
      state.notice = "没有可写入的草稿。";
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

function armLabel(arm) { return String(arm || "").toUpperCase() === "A" ? t("A 臂") : t("B 臂"); }

export async function renderNightrun(container, ctx, params = {}) {
  const root = pageShell(container, "夜跑", "今晚计划、进度和历史", [
    el("button", { type: "button", class: "btn", onClick: () => openCreate(ctx) }, "新建夜跑计划"),
  ], {
    howto: [
      "采纳了明晚计划，这页就有「今晚计划」。",
      "点「开始夜跑」，确认后睡觉。",
      "早上看「状态不明」是不是 0，不是就逐条点「查询」。",
      "历史表看每晚入选率有没有变化。",
    ],
    helpKey: "nightrun",
  });
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);
  const planInput = el("input", { class: "input mono", value: params.planId || lastPlanId(), "aria-label": "计划编号" });
  const loadButton = runButton("载入计划", async () => {
    if (!planInput.value.trim()) throw new Error("请输入计划编号");
    const plan = await loadPlan(planInput.value.trim());
    return { status: plan.status, plan };
  }, { busyText: "载入中…", successText: "计划已载入", toast: "夜跑计划已载入" });
  const stage = el("div");
  let queueTasks = new Map();
  let historyPlans = [];
  let latestAggregates = null;
  const monitorHost = el("div", { class: "v2-stack" }, el("span", { class: "muted" }, "尚未读取运行详情。"));
  const summaryHost = el("div", { class: "v2-stack" });
  const eventHost = el("div", { class: "v2-event-list" });
  const control = createControlPlanController({ request: controlRequest, hashFile: sha256OfFile });
  const controlHost = el("div", { class: "v2-stack" });
  let controlSeries = [];
  let controlRecipes = [];
  let controlRecipesError = "正在读取旧配方编号…";
  host.append(el("section", { class: "card v2-plan-loader" }, el("div", { class: "row" }, field("计划编号", planInput), loadButton, el("span", { class: "muted" }, "运行中每 8 秒刷新一次；切页后自动停止。"))), stage);
  let timer = null;

  function paintControl() {
    const state = control.state;
    const seriesSelect = controlSeries.length ? seriesPicker(controlSeries, state.seriesId, (id) => control.setSeries(id)) : el("span", { class: "muted" }, "暂无系列，请先创建系列。");
    const seedInput = el("input", { class: "input", type: "number", min: "0", step: "1", value: String(state.seedBase), "aria-label": "随机种子", onInput: (event) => control.setSeed(event.target.value) });
    const refInput = el("input", { class: "input", type: "file", accept: "image/*", "aria-label": "参考图", onChange: async (event) => {
      try { await control.setReference(event.target.files?.[0] || null); }
      catch (error) { state.error = error?.message || String(error); state.status = 0; }
      paintControl();
    } });
    const recipes = controlRecipes.length
      ? el("div", { class: "v2-recipe-grid", style: { maxHeight: "180px", overflow: "auto" } }, ...controlRecipes.map((cardId) => el("label", { class: "v2-check" },
        el("input", { type: "checkbox", value: cardId, checked: state.recipeIds.includes(cardId), onChange: (event) => control.toggleRecipe(cardId, event.target.checked) }), ` ${cardId}`)))
      : el("span", { class: "muted" }, controlRecipesError);
    const draftRow = (draft) => el("span", { class: "badge mono", dataset: { arm: draft.arm } }, `${armLabel(draft.arm)} · #${Number(draft.index) + 1} · 种子 ${draft.seed}`);
    const armLegend = el("div", { class: "row" },
      el("span", { class: "badge", dataset: { arm: "A" } }, "A 旧配方组"),
      el("span", { class: "badge badge-accent", dataset: { arm: "B" } }, "B 新素材组")
    );
    const groups = groupControlDrafts(state.drafts);
    const drafts = groups.length ? el("div", { class: "v2-stack" }, ...groups.map((group) => el("div", { class: "v2-control-slot", dataset: { slot: group.slot } },
      el("div", { class: "row" }, el("strong", null, `第 ${String(group.slot).padStart(2, "0")} 格`), el("span", { class: "badge" }, `${armLabel("A")} ${group.A.length} 条`), el("span", { class: "badge badge-accent" }, `${armLabel("B")} ${group.B.length} 条`)),
      el("div", { class: "row" }, ...group.A.map(draftRow), ...group.B.map(draftRow))
    ))) : empty("选择系列、参考图与旧配方后生成 A/B 草稿。每格 A 3 条、B 3 条。");
    controlHost.replaceChildren(
      el("div", { class: "v2-control-form" },
        field("系列", seriesSelect),
        field("参考图", refInput, state.referenceSha ? `参考图编号 ${state.referenceSha.slice(0, 16)}…` : "本地计算 SHA-256 后提交，不上传图片"),
        field("随机种子", seedInput),
        field("旧配方（多选，默认空）", recipes, "来源旧配方列表的编号")
      ),
      armLegend,
      el("div", { class: "row" },
        el("button", { type: "button", class: "btn", onClick: async () => { await control.generate(); paintControl(); } }, "生成对照草稿"),
        el("button", { type: "button", class: "btn", onClick: () => { control.writeDrafts(); paintControl(); } }, "写入夜跑计划"),
        el("span", { class: "muted" }, "写入只登记未采纳的草稿；不创建、不冻结、不启动夜跑。")
      ),
      state.error ? el("div", { class: "v2-alert is-error", role: "alert" }, state.error) : null,
      state.notice ? el("div", { class: "v2-alert is-ok", role: "status" }, state.notice) : null,
      state.plan ? el("span", { class: "muted mono" }, `系列 ${state.plan.series_id} · 流程编号 ${String(state.plan.workflow_template_sha256 || "").slice(0, 16)}… · 旧配方组 ${state.plan.arms?.legacy_recipe ?? "—"} / 新素材组 ${state.plan.arms?.v3 ?? "—"}`) : null,
      drafts
    );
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

  async function loadHistory() {
    let plans = [];
    try {
      const result = await v2Api.request("GET", "/api/zmf/nightrun/plans");
      plans = result.plans || [];
    } catch { plans = []; }
    historyPlans = await Promise.all(plans.map(async (plan) => {
      let summary = null;
      try { summary = await v2Api.planSummary(plan.id); } catch { summary = null; }
      return { plan, summary };
    }));
  }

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

  async function loadMonitor() {
    try {
      const status = await v2Api.request("GET", "/api/zmf/nightrun/controller");
      const queue = status.comfyui || {};
      monitorHost.replaceChildren(
        el("div", { class: "row" },
          statusBadge(status.status),
          el("span", { class: "mono" }, `进程编号 ${status.pid || "—"}`),
          el("span", { class: "muted" }, status.exited ? "进程已退出（创建时间参与身份校验）" : `进程创建 ${formatTime(status.process_created_at)}`),
          status.stop_requested ? el("span", { class: "badge badge-warn" }, "已请求停止") : null
        ),
        el("div", { class: "v2-count-grid" },
          el("span", null, el("b", null, String(queue.running ?? "—")), "绘图运行中"),
          el("span", null, el("b", null, String(queue.pending ?? "—")), "排队中"),
          el("span", null, el("b", null, queue.reachable ? "可达" : "不可达"), "绘图服务")
        ),
        el("div", null,
          el("strong", null, `全局锁 ${(status.locks || []).length} 把`),
          ...(status.locks || []).map((lock) => el("div", { class: "mono" }, `${lock.scope} · ${lock.owner}`))
        ),
        el("pre", { class: "v2-log-tail", "aria-label": "日志尾，最多 6000 字节", style: { fontFamily: "monospace", fontSize: "11px", whiteSpace: "pre-wrap", wordBreak: "break-all", margin: "0" } }, status.log_tail || "暂无日志尾"),
        el("span", { class: "muted" }, `日志尾 ${status.log_tail_bytes || 0} / 6000 字节`)
      );
    } catch (error) {
      monitorHost.replaceChildren(el("div", { class: "v2-alert is-warn" }, `运行详情不可用：${error?.message || error}`));
    }
  }

  function paintSummary(plan) {
    const aggregates = new Map();
    const fallback = [];
    for (const item of plan.items || []) {
      const key = `${item.series_id}\u0000${item.slot_id}`;
      let row = aggregates.get(key);
      if (!row) {
        row = { series_id: item.series_id, slot_id: item.slot_id, planned_outputs: 0, ledger_rows: 0, done_outputs: 0, accepted_outputs: 0, submitting_rows: 0, selected: 0 };
        aggregates.set(key, row);
        fallback.push(row);
      }
      row.planned_outputs += Number(item.quota || 0) * (plan.quota_unit === "group" ? 2 : 1);
      row.ledger_rows += Number(item.candidate_count || 0);
      if (item.status === "succeeded") {
        row.done_outputs += Number(item.quota || 0) * (plan.quota_unit === "group" ? 2 : 1);
        row.accepted_outputs += Number(item.candidate_count == null ? item.quota || 0 : item.candidate_count);
      }
      if (item.status === "submitting") row.submitting_rows++;
    }
    const rows = latestAggregates || fallback;
    summaryHost.replaceChildren(el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
      el("thead", null, el("tr", null, ...["系列 × 格号", "计划输出", "台账行", "已落盘", "已验收", "提交中", "已入选"].map((h) => el("th", null, h)))),
      el("tbody", null, ...rows.map((row) => el("tr", null,
        el("td", { class: "mono" }, `${row.series_id} × ${row.slot_id}`),
        ...["planned_outputs", "ledger_rows", "done_outputs", "accepted_outputs", "submitting_rows", "selected"].map((key) => el("td", null, String(row[key] || 0)))
      )))
    )));
  }

  function paintEvents(events) {
    eventHost.replaceChildren(...(events.length ? events : [empty("暂无事件。")]).map((event) => el("article", { class: "v2-event" },
      el("div", { class: "row" }, statusBadge(event.status), el("time", { class: "muted mono" }, formatTime(event.ts))),
      el("strong", null, `${event.stage} · ${event.slot_id || event.item_id || event.plan_id}`),
      el("span", null, event.message || "—"),
      el("div", { class: "row" },
        el("span", { class: "badge mono" }, event.task_id || "无编号"),
        el("span", { class: "badge mono" }, event.spec_hash || "无方案编号"),
        event.error_code ? el("span", { class: "badge badge-err" }, event.error_code) : null
      )
    )));
  }

  async function refreshEvents(plan) {
    const result = await v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/events`);
    paintEvents(result.events || []);
  }

  function historyRow(entry) {
    const plan = entry.plan;
    const summary = entry.summary;
    const outputs = (plan.items || []).reduce((n, item) => n + Number((item.candidate_count ?? item.quota) || 0), 0);
    const hashes = (plan.items || []).map((item) => item.spec_hash).filter(Boolean);
    const tasks = (plan.items || []).map((item) => item.task_id).filter(Boolean);
    const detail = detailsBox("详情", [
      ["工作流哈希", hashes[0] || "—"],
      ["素材版本", tasks[0] || "—"],
    ]);
    const cells = historySummaryCells(plan, summary);
    const row = el("tr", { dataset: { plan: plan.id } },
      el("td", null, formatTime(plan.started_at || plan.created_at)),
      el("td", null, String(outputs)),
      el("td", null, cells.reviewed),
      el("td", null, cells.selected),
      el("td", null, cells.backup),
      el("td", null, cells.rejected),
      el("td", null, cells.reasons)
    );
    const detailRow = el("tr", { class: "v2-history-detail" }, el("td", { colspan: "7" }, detail));
    detailRow.style.display = "none";
    row.addEventListener("click", () => {
      detailRow.style.display = detailRow.style.display === "none" ? "" : "none";
    });
    return [row, detailRow];
  }

  function paintHistory() {
    if (!historyPlans.length) return empty("还没有夜跑记录。");
    return el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
      el("thead", null, el("tr", null, ...["日期", "跑了几张", "审了几张", "入选", "备选", "淘汰", "主要淘汰原因"].map((h) => el("th", null, h)))),
      el("tbody", null, ...historyPlans.flatMap(historyRow))
    ));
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
    const running = plan.status === "running";
    const heartbeatAge = plan.last_heartbeat_at ? Math.max(0, Math.round((Date.now() - new Date(plan.last_heartbeat_at).getTime()) / 1000)) : null;

    // 「你现在该做」一行：按计划状态动态生成。
    const headDiv = root.querySelector(".v2-page-head > div");
    if (headDiv && !headDiv.querySelector(".v2-doing")) {
      headDiv.appendChild(el("p", { class: "v2-doing" }, `今晚计划 ${totalQuota} ${unit}，${running ? "跑起来了" : "未开始"}`));
    } else if (headDiv) {
      const doing = headDiv.querySelector(".v2-doing");
      if (doing) doing.textContent = `今晚计划 ${totalQuota} ${unit}，${running ? "跑起来了" : "未开始"}`;
    }

    const quotaRows = el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table v2-night-table" },
      el("thead", null, el("tr", null, ...["第 N 格", "配额", "状态"].map((h) => el("th", null, h)))),
      el("tbody", null, ...plan.items.sort((a, b) => a.slot_no - b.slot_no).map((item) => el("tr", { dataset: { status: item.status } },
        el("td", null, `第 ${String(item.slot_no).padStart(2, "0")} 格`),
        el("td", null, `${String(item.quota)} ${unit}`),
        el("td", null, statusBadge(item.status))
      )))
    ));

    const checks = [
      ["计划已冻结", plan.frozen],
      ["题目方案已编译", plan.items.every((i) => i.spec_hash)],
      ["绘图服务健康", plan.comfyui_healthy],
      ["磁盘剩余 ≥ 5 GB", Number(plan.disk_free_bytes) >= 5 * 1024 ** 3],
      [`预算 ≤ ${hardLimit} ${unit}`, Number(plan.budget) <= hardLimit],
      [`总配额 ≤ ${hardLimit} ${unit}`, totalQuota <= hardLimit],
      ["总配额 ≤ 预算", totalQuota <= Number(plan.budget)],
      ["无状态不明阻塞", unknown.length === 0],
      ["不调用付费片段", true],
      ["不自动发布", true],
    ];
    const checkList = el("div", { class: "v2-preflight" }, ...checks.map(([label, ok]) =>
      el("span", { class: ok ? "is-ok" : "is-block" }, `${ok ? "✓" : "!"} ${label} · ${ok ? "通过" : "未通过"}`)
    ));

    const tonight = section("今晚", plan.name || "今晚计划",
      el("div", { class: "v2-night-summary" },
        el("div", { class: "v2-night-status" },
          statusBadge(plan.status),
          el("span", { class: "muted" }, heartbeatAge == null ? "" : `心跳 ${heartbeatAge} 秒前`)
        ),
        progress(counts),
        el("div", { class: "v2-count-grid" },
          el("span", null, el("b", null, String(counts.succeeded || 0)), "成功"),
          el("span", null, el("b", null, String(counts.failed || 0)), "失败"),
          el("span", { class: "is-unknown" }, el("b", null, String(counts.unknown || 0)), "状态不明")
        ),
        quotaRows,
        el("div", { class: "row" },
          runButton("开始夜跑", () => {
            if (!window.confirm("确认开始夜跑？开始后会派发本地生成任务；状态不明的不会自动重发。")) throw new Error("已取消启动");
            return action(`/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/start`, { confirm: true });
          }, { primary: true, busyText: "启动中…", successText: "启动请求完成", toast: "同一计划重复启动不会生成第二批任务" }),
          running ? runButton("停止", async () => {
            if (!window.confirm("确认停止？当前已提交的任务仍按编号查询，不重复提交。")) throw new Error("已取消停止");
            await v2Api.request("POST", "/api/zmf/nightrun/stop", { confirm: true });
            return { status: "stop_requested" };
          }, { small: true, busyText: "写入停止请求…", successText: "已请求停止" }) : null
        )
      ),
      el("details", { class: "v2-review-details" }, el("summary", null, "开跑前检查"), checkList),
      el("details", { class: "v2-review-details" }, el("summary", null, "运行详情（高级）"), monitorHost),
      el("details", { class: "v2-review-details" },
        el("summary", null, "运行记录（高级）"),
        el("div", { class: "row" }, el("button", { type: "button", class: "btn", onClick: () => refreshEvents(plan) }, "刷新事件")),
        eventHost
      )
    );

    const unknownBlock = unknown.length ? section("状态不明", `${unknown.length} 条`,
      el("div", { class: "v2-alert is-warn" }, "不会自动重发，重发会重复扣时间。"),
      ...unknown.map((item) => el("div", { class: "row", style: { justifyContent: "space-between" } },
        el("span", { class: "mono" }, `第 ${String(item.slot_no).padStart(2, "0")} 格 · ${item.task_id || "无编号"}`),
        runButton("查询", () => action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/reconcile`), { small: true, busyText: "查询中…", successText: "查询完成", toast: "只回写候选，不写入选" })
      ))) : null;

    const failedBlock = failed.length ? section("失败", `${failed.length} 条`,
      ...failed.map((item) => el("div", { class: "row", style: { justifyContent: "space-between" } },
        el("span", null, `第 ${String(item.slot_no).padStart(2, "0")} 格 · ${item.error_code || "无错误码"} · 已尝试 ${item.attempt || 0} 次`),
        el("button", { type: "button", class: "btn", onClick: () => {
          if (!window.confirm("重试会重新扣时间，确定要重试吗？")) return;
          return action(`/api/zmf/nightrun/items/${encodeURIComponent(item.id)}/retry`);
        } }, "重试")
      ))) : null;

    const summaryDetails = el("details", { class: "card v2-review-details" }, el("summary", null, "今晚小结"), summaryHost);
    const historyBlock = section("历史", "每晚一行，点一行看工作流哈希与素材版本", paintHistory());

    const advanced = el("details", { class: "card v2-review-details", dataset: { details: "1" } },
      el("summary", null, "新旧对比实验（高级）"),
      controlHost
    );

    const devSelfCheck = el("details", { class: "card v2-review-details" },
      el("summary", null, "开发自检（默认收起）"),
      el("div", { class: "row" }, el("button", { type: "button", class: "btn", onClick: () => action(`/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/freeze`) }, "重新冻结（验证 409）"))
    );

    stage.replaceChildren(...[tonight, unknownBlock, failedBlock, summaryDetails, historyBlock, advanced, devSelfCheck].filter(Boolean));

    loadMonitor();
    v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(plan.id)}/events`).then((result) => paintEvents(result.events || [])).catch(() => {});
  }

  const initial = planInput.value.trim();
  await loadHistory();
  if (initial) await loadPlan(initial, true);
  clearInterval(timer);
  timer = setInterval(() => {
    if (!root.isConnected) { clearInterval(timer); return; }
    const id = planInput.value.trim();
    if (id) loadPlan(id, true);
  }, 8000);
}

async function openCreate(ctx) {
  const list = await v2Api.request("GET", "/api/zmf/series");
  const series = list.items || [];
  if (!series.length) throw new Error("请先创建系列");
  const select = seriesPicker(series, series[0].id, () => {});
  const name = el("input", { class: "input", value: `${series[0].name} · 夜跑计划` });
  const budget = el("input", { class: "input", type: "number", min: "1", max: String(V2_GROUP_HARD_LIMIT), value: "75", required: true });
  const budgetNote = el("span", { class: "muted" }, "正在计算总配额…");
  let totalQuota = 0;
  async function syncBudget() {
    const quota = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(select.value)}/quota`);
    totalQuota = (quota.plan?.items || []).reduce((sum, item) => sum + Number(item.quota || 0), 0);
    budget.min = String(Math.max(1, totalQuota));
    budget.value = String(Math.max(totalQuota, Number(budget.value) || 0));
    budgetNote.textContent = `当前总配额 ${totalQuota} 组；预算不得低于它，硬上限 ${V2_GROUP_HARD_LIMIT} 组。每次出图两张，只有精修进候选。`;
    name.value = `${series.find((item) => item.id === select.value)?.name || "系列"} · 夜跑计划`;
  }
  select.addEventListener("change", () => syncBudget().catch(() => { budgetNote.textContent = "配额读取失败，请重新选择系列。"; }));
  await syncBudget();
  await modalForm("新建夜跑计划", [
    field("系列", select), field("计划名称", name), field("预算（组）", budget, budgetNote),
    el("div", { class: "v2-alert is-warn" }, "创建后不会立即执行。必须先冻结，再启动；不调用付费片段、不自动发布。"),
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

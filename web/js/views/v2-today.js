import { el } from "../api.js";
import { v2Api } from "../v2-api.js";
import { empty, errorPanel, pageShell } from "./v2-ui.js";

// 待审数按批次汇总：批次来自 review/queue 的 candidate.batch_id。三队列都只
// 返回未终审候选，所以 triage + items 之和即该批次待审数。
export function pendingByBatch(queues = {}) {
  const rows = new Map();
  for (const [cohort, queue] of Object.entries(queues || {})) {
    for (const item of [...(queue?.triage || []), ...(queue?.items || [])]) {
      const batch = String(item?.candidate?.batch_id || item?.candidate?.batch || "未分批");
      if (!rows.has(batch)) rows.set(batch, { batch, main: 0, probe: 0, portrait: 0, total: 0 });
      const row = rows.get(batch);
      row[cohort] = (row[cohort] || 0) + 1;
      row.total += 1;
    }
  }
  return [...rows.values()].sort((a, b) => a.batch.localeCompare(b.batch));
}

function navButton(label, ctx, view, primary = false) {
  return el("button", {
    type: "button",
    class: "btn " + (primary ? "btn-primary" : "btn"),
    dataset: primary ? { primary: "1" } : {},
    onClick: () => ctx.go(view),
  }, label);
}

function bigcard(title, value, hint, onClick) {
  return el("button", { type: "button", class: "v2-bigcard", onClick },
    el("span", { class: "muted" }, title),
    el("strong", null, value),
    el("small", null, hint)
  );
}

export async function renderToday(container, ctx) {
  const root = pageShell(container, "今天", "早上先看这页", [], {
    howto: [
      "你每天早上先看这页。",
      "「待审」有数字就点进去审图。",
      "审完回来，「明晚计划」会变成「未采纳」，点进去采纳。",
      "「状态不明」不是 0 时，去夜跑页点「查询」，不要重跑。",
    ],
    helpKey: "today",
  });
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);

  try {
    const [seriesRes, todayRes, mainQueue, probeQueue, portraitQueue] = await Promise.all([
      v2Api.request("GET", "/api/zmf/series"),
      v2Api.request("GET", "/api/zmf/today").catch(() => null),
      v2Api.request("GET", "/api/zmf/review/queue?cohort=main").catch(() => null),
      v2Api.request("GET", "/api/zmf/review/queue?cohort=probe").catch(() => null),
      v2Api.request("GET", "/api/zmf/review/queue?cohort=portrait").catch(() => null),
    ]);
    if (!root.isConnected) return;

    const series = seriesRes.items || [];
    const totalSlots = series.reduce((n, s) => n + Number(s.slot_count || 0), 0);
    const selected = series.reduce((n, s) => n + Number(s.selected_count || 0), 0);
    const pendingTotal = [mainQueue, probeQueue, portraitQueue].reduce(
      (n, q) => n + ((q?.triage || []).length) + ((q?.items || []).length), 0
    );

    // 「你现在该做」一行：待审数来自三队列未终审候选。
    const headDiv = root.querySelector(".v2-page-head > div");
    if (headDiv) {
      headDiv.appendChild(el("p", { class: "v2-doing" }, `你现在该做：审图，有 ${pendingTotal} 张待审`));
    }

    if (!series.length && pendingTotal === 0) {
      host.appendChild(empty("还没有系列。先去『系列设定』建一个", {
        label: "去系列设定",
        onClick: () => ctx.go("world"),
      }));
      return;
    }

    const batchRows = pendingByBatch({ main: mainQueue, probe: probeQueue, portrait: portraitQueue });
    const batchText = batchRows.length
      ? `按批次：${batchRows.map((r) => `${r.batch} ${r.total} 张`).join("、")}`
      : "按批次汇总待审";

    const unknownPlan = await loadLastPlan();
    if (!root.isConnected) return;
    const unknownCount = (unknownPlan?.items || []).filter((i) => i.status === "unknown").length;
    const adopted = unknownPlan?.frozen === true || unknownPlan?.status === "frozen";

    // 三张大数字卡，点卡片直接跳转。
    host.appendChild(el("div", { class: "v2-biggrid" },
      bigcard("待审", String(pendingTotal), batchText, () => ctx.go("review")),
      bigcard("状态不明", String(unknownCount), "只查询，不重发", () => ctx.go("nightrun")),
      bigcard("明晚计划", adopted ? "已采纳" : "未采纳", `${selected} 格够了，${Math.max(totalSlots - selected, 0)} 格要补`, () => ctx.go("quota"))
    ));

    const actions = el("div", { class: "row v2-today-actions" },
      navButton("开始审图", ctx, "review", true),
      navButton("新建系列", ctx, "world"),
      navButton("查看夜跑", ctx, "nightrun")
    );
    const mainPending = Number(todayRes?.today?.pending_cohorts?.main)
      || ((mainQueue?.triage || []).length + (mainQueue?.items || []).length);
    if (mainPending > 0) {
      actions.appendChild(el("span", { class: "v2-alert is-warn", role: "status" }, `上一批还有 ${mainPending} 张未审`));
    }
    host.appendChild(actions);
  } catch (error) {
    host.replaceChildren(errorPanel(error, () => renderToday(container, ctx)));
  }
}

async function loadLastPlan() {
  let id = "";
  try { id = localStorage.getItem("zmf-v2-last-plan") || ""; } catch {}
  if (!id && v2Api.mode === "mock") id = "night-2";
  if (!id) return null;
  try { return (await v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(id)}`)).plan; } catch { return null; }
}

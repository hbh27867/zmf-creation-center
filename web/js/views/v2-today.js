import { el } from "../api.js";
import { v2Api } from "../v2-api.js";
import { art, empty, errorPanel, pageShell, section, statusBadge } from "./v2-ui.js";
import { openAbSummaryModal } from "./v2-ab-summary.js";

function navButton(label, ctx, view, primary = false) {
  return el("button", { type: "button", class: "btn " + (primary ? "btn-primary" : ""), onClick: () => ctx.go(view) }, label);
}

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

export async function renderToday(container, ctx) {
  const root = pageShell(container, "今日", "先处理状态不明，再晨审、组装与动态化。所有自动结果都不等于人工主选。", [navButton("新建世界观", ctx, "world", true)]);
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);
  try {
    const [seriesRes, publishRes, todayRes, mainQueue, probeQueue, portraitQueue] = await Promise.all([
      v2Api.request("GET", "/api/zmf/series"),
      v2Api.request("GET", "/api/zmf/publish"),
      v2Api.request("GET", "/api/zmf/today"),
      v2Api.request("GET", "/api/zmf/review/queue?cohort=main").catch(() => null),
      v2Api.request("GET", "/api/zmf/review/queue?cohort=probe").catch(() => null),
      v2Api.request("GET", "/api/zmf/review/queue?cohort=portrait").catch(() => null),
    ]);
    if (!root.isConnected) return;
    const series = seriesRes.items || [];
    const totalSlots = series.reduce((n, s) => n + Number(s.slot_count || 0), 0);
    const selected = series.reduce((n, s) => n + Number(s.selected_count || 0), 0);
    const pending = series.reduce((n, s) => n + Number(s.review_pending || 0), 0);
    const published = (publishRes.items || []).filter((p) => p.status === "published").length;
    const stats = el("div", { class: "v2-stat-grid" },
      stat("活跃世界观", series.length, "最多同时夜跑 2 个"),
      stat("镜头槽位", `${selected}/${totalSlots}`, "人工主选 / 总槽位"),
      stat("待晨审候选", pending, "自动结果需人工确认"),
      stat("发布登记", published, "四平台手动记录")
    );
    host.appendChild(stats);
    const cohorts = todayRes?.today?.pending_cohorts || {};
    host.appendChild(section("三队列待审", "按队列进入晨审，快筛通过后再做四态终审",
      el("div", { class: "v2-cohort-grid" },
        ...[["main", "主线"], ["probe", "小样"], ["portrait", "竖版"]].map(([key, label]) => el("button", { type: "button", class: "v2-cohort-card", onClick: () => ctx.go("review", { cohort: key }) },
          el("strong", null, `${label}队列`), el("span", null, `${Number(cohorts[key]) || 0} 张待审`), el("small", null, "进入晨审 →")))
      )
    ));

    const batchRows = pendingByBatch({ main: mainQueue, probe: probeQueue, portrait: portraitQueue });
    host.appendChild(section("待审按批次", "批次来自 review/queue 的 candidate.batch_id；只统计未终审候选",
      batchRows.length ? el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
        el("thead", null, el("tr", null, ...["批次", "主线", "小样", "竖版", "合计"].map((label) => el("th", null, label)))),
        el("tbody", null, ...batchRows.map((row) => el("tr", null,
          el("td", { class: "mono" }, row.batch), el("td", null, String(row.main)), el("td", null, String(row.probe)), el("td", null, String(row.portrait)), el("td", null, String(row.total))
        )))
      )) : empty(mainQueue || probeQueue || portraitQueue ? "当前没有待审候选。" : "待审批次读取失败，请到晨审台查看。")
    ));

    const first = series[0];
    const mainPending = Number(cohorts.main) || 0;
    let firstDetail = null;
    if (first) firstDetail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(first.id)}`);
    if (!root.isConnected) return;
    const slots = firstDetail?.slots || [];
    const candidates = slots.flatMap((slot) => slot.candidates.map((candidate) => ({ candidate, slot })));
    const focus = candidates.find(({ candidate }) => candidate.motion_risk || candidate.series_mismatch) || candidates[0];
    const unknownPlan = await loadLastPlan();
    if (!root.isConnected) return;

    host.appendChild(section("今天从这里继续", first?.name || "尚无系列",
      el("div", { class: "v2-today-layout" },
        focus ? el("figure", { class: "v2-focus-art" },
          art(focus.candidate.image, focus.slot.title),
          el("figcaption", null,
            el("span", { class: "v2-slot-no" }, String(focus.slot.slot_no).padStart(2, "0")),
            el("div", null, el("strong", null, focus.slot.title), el("span", { class: "muted" }, focus.candidate.motion_risk ? "存在动态风险，建议先复查可动性" : "从候选快筛进入九维晨审")),
            statusBadge(focus.candidate.triage_pass)
          )
        ) : empty("创建世界观后，这里会显示最需要处理的候选。"),
        el("div", { class: "v2-today-actions" },
          actionCard("01", "世界观工作台", "15 槽位、字段锁与参考图", "world", ctx),
          actionCard("02", "晨审台", "series → slot，快筛与九维", "review", ctx),
          actionCard("03", "系列组装台", "主备选、换序、横竖双版", "assemble", ctx),
          actionCard("04", "动态化台", "768P / 2K、验收与 cut_sheet", "motion", ctx)
        )
      )
    ));

    host.appendChild(section("夜跑与发布", unknownPlan ? unknownPlan.name : "尚未选择夜跑计划",
      el("div", { class: "v2-two-col" },
        el("div", { class: "v2-note-card" },
          el("div", { class: "row" }, statusBadge(unknownPlan?.status || "unknown"), el("span", { class: "muted mono" }, unknownPlan?.id || "no-plan")),
          el("strong", null, unknownPlan ? `未知任务 ${unknownPlan.items.filter((i) => i.status === "unknown").length} 个` : "夜跑计划尚未载入"),
          el("p", { class: "muted" }, unknownPlan ? `最近心跳：${unknownPlan.last_heartbeat_at ? new Date(unknownPlan.last_heartbeat_at).toLocaleTimeString("zh-CN", { hour12: false }) : "—"}。unknown 只允许对账，禁止自动重试。` : "到夜跑台账填写计划 ID 或创建计划。"),
          el("div", { class: "row" }, navButton("开始夜跑", ctx, "nightrun"), mainPending ? el("span", { class: "v2-alert is-warn", role: "status" }, `上一批还有 ${mainPending} 张未审`) : el("span", { class: "v2-alert", role: "status" }, "上一批无未审图片。")),
          el("div", { class: "row" }, navButton("打开夜跑台账", ctx, "nightrun"), el("button", { type: "button", class: "btn", onClick: () => openAbSummaryModal() }, "对照小结 →"))
        ),
        el("div", { class: "v2-note-card" },
          el("strong", null, "四平台发布记录"),
          el("p", { class: "muted" }, "小红书、抖音、哔哩哔哩、微信视频号均为手动登记；本页不会自动发布。"),
          el("div", { class: "row" }, ...(publishRes.summary || []).map((s) => el("span", { class: "badge" }, `${s.series_name} · ${s.published_count} 条`))),
          navButton("打开发布记录", ctx, "publish")
        )
      )
    ));

    host.appendChild(section("候选速览", "图片优先 · 点击进入晨审",
      candidates.length ? el("div", { class: "v2-filmstrip" }, ...candidates.slice(0, 12).map(({ candidate, slot }) =>
        el("button", { type: "button", class: "v2-mini-shot", onClick: () => ctx.go("review", { seriesId: first.id, slotId: slot.id, candidateId: candidate.id }) },
          art(candidate.image, slot.title),
          el("span", null, `${String(slot.slot_no).padStart(2, "0")} · ${slot.title}`),
          statusBadge(candidate.triage_pass)
        )
      )) : empty("暂无候选图。")
    ));
  } catch (error) {
    host.replaceChildren(errorPanel(error, () => renderToday(container, ctx)));
  }
}

function stat(label, value, hint) {
  return el("article", { class: "card v2-stat" }, el("span", { class: "muted" }, label), el("strong", null, value), el("small", null, hint));
}

function actionCard(no, title, text, view, ctx) {
  return el("button", { type: "button", class: "v2-action-card", onClick: () => ctx.go(view) },
    el("span", { class: "v2-step-no" }, no), el("span", null, el("strong", null, title), el("small", null, text)), el("span", { class: "v2-arrow" }, "→")
  );
}

async function loadLastPlan() {
  let id = "";
  try { id = localStorage.getItem("zmf-v2-last-plan") || ""; } catch {}
  if (!id && v2Api.mode === "mock") id = "night-2";
  if (!id) return null;
  try { return (await v2Api.request("GET", `/api/zmf/nightrun/plans/${encodeURIComponent(id)}`)).plan; } catch { return null; }
}

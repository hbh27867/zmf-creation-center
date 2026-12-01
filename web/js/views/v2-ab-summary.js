import { api, closeModal, el, showModal } from "../api.js";
import { detailsBox, empty, errorPanel, pageShell, section } from "./v2-ui.js";

// A/B 对照小结。数据只来自源实现 GET /api/zmf/attribution/segments：
// { segments: { "<mode>|<template_hash>": { verdicts, reject_reasons } }, merged: false }
// 分段分母永不合并；本页只给出数字，不给结论。
export const AB_MODE_LABELS = { legacy_recipe: "旧配方", v3: "新素材" };
const AB_MODE_GROUPS = { legacy_recipe: "旧配方组", v3: "新素材组" };

// 判定列：内部仍用原 key 取数，正面只显示中文表头；data-verdict 保留原 key 供测试。
const VERDICT_COLUMNS = [
  { key: "selected", label: "入选" },
  { key: "backup", label: "备选" },
  { key: "rejected", label: "淘汰" },
  { key: "null", label: "无结果" },
  { key: "total", label: "合计" },
];

export function buildAbSummary(response) {
  const raw = response && typeof response.segments === "object" && response.segments ? response.segments : {};
  const segments = Object.entries(raw).map(([key, value]) => {
    const [mode, hash = ""] = String(key).split("|");
    const verdicts = value?.verdicts && typeof value.verdicts === "object" ? value.verdicts : {};
    const rejectReasons = value?.reject_reasons && typeof value.reject_reasons === "object" ? value.reject_reasons : {};
    return {
      key, mode, hash: hash || "pre_template_hash",
      verdicts: {
        selected: Number(verdicts.selected) || 0,
        backup: Number(verdicts.backup) || 0,
        rejected: Number(verdicts.rejected) || 0,
        null: Number(verdicts.null) || 0,
        total: Number(verdicts.total) || 0,
      },
      rejectReasons: Object.fromEntries(Object.entries(rejectReasons).map(([reason, count]) => [reason, Number(count) || 0])),
      filled: Number(verdicts.selected) || 0,
    };
  }).sort((a, b) => a.mode.localeCompare(b.mode) || a.hash.localeCompare(b.hash));
  const armHashes = (mode) => [...new Set(segments.filter((row) => row.mode === mode).map((row) => row.hash))].sort();
  const legacyHashes = armHashes("legacy_recipe");
  const v3Hashes = armHashes("v3");
  const conflict = legacyHashes.length > 0 && v3Hashes.length > 0 && legacyHashes.join("|") !== v3Hashes.join("|");
  return {
    merged: response?.merged === true,
    segments, legacyHashes, v3Hashes, conflict,
    badges: [...legacyHashes.map((hash) => ({ mode: "legacy_recipe", hash, conflict })), ...v3Hashes.map((hash) => ({ mode: "v3", hash, conflict }))],
  };
}

export function abHashClass(conflict) {
  return "mono v2-ab-hash" + (conflict ? " is-conflict" : "");
}

function armTable(summary, mode) {
  const rows = summary.segments.filter((row) => row.mode === mode);
  if (!rows.length) return empty(`${AB_MODE_LABELS[mode] || mode} 暂无分段。`);
  return el("div", { class: "v2-stack" }, ...rows.map((row) => el("div", { class: "v2-table-wrap" },
    el("table", { class: "v2-table", dataset: { arm: mode, templateHash: row.hash } },
      el("thead", null, el("tr", null, ...VERDICT_COLUMNS.map((col) => el("th", { "data-verdict": col.key }, col.label)))),
      el("tbody", null,
        el("tr", null, ...VERDICT_COLUMNS.map((col) => el("td", null, String(row.verdicts[col.key])))),
        el("tr", null, ...VERDICT_COLUMNS.map((col) => el("td", { class: "muted" }, `${row.verdicts.total ? ((row.verdicts[col.key] / row.verdicts.total) * 100).toFixed(1) : "0.0"}%`))),
        el("tr", null, el("td", { colspan: "6" }, `已填格数 ${row.filled}（按入选计，备选不算已填）`))
      )
    ),
    detailsBox("详情", [["模板哈希", row.hash]]),
    el("div", { class: "v2-ab-reasons" },
      el("strong", null, "淘汰原因计数"),
      Object.keys(row.rejectReasons).length
        ? el("div", { class: "row" }, ...Object.entries(row.rejectReasons).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([reason, count]) => el("span", { class: "badge", dataset: { reason } }, `${reason} ${count}`)))
        : el("span", { class: "muted" }, "无淘汰原因计数。")
    )
  )));
}

export function abSummaryNodes(summary) {
  return [
    section("A/B 对照数字 · 旧配方 与 新素材", summary.merged ? "服务端声明 merged=true（不符合分段约定）" : "两臂分母独立，不合并、不做结论",
      summary.merged ? el("div", { class: "v2-alert is-error", role: "alert" }, "归因接口返回 merged=true，页面拒绝展示合并后的单一分母。") : null,
      el("div", { class: "v2-two-col" },
        el("div", null, el("h3", null, AB_MODE_GROUPS["legacy_recipe"]), armTable(summary, "legacy_recipe")),
        el("div", null, el("h3", null, AB_MODE_GROUPS["v3"]), armTable(summary, "v3"))
      )
    ),
    section("两臂模板哈希", summary.conflict ? "两臂模板哈希不一致（标红元素）" : "两臂模板哈希一致或仅一臂有数据",
      el("div", { class: "v2-ab-hashes" },
        ...summary.badges.map((badge) => el("span", { class: abHashClass(badge.conflict), dataset: { arm: badge.mode, templateHash: badge.hash } }, `${AB_MODE_LABELS[badge.mode] || badge.mode} · ${badge.hash}`))
      ),
      summary.badges.length === 0 ? empty("还没有已分段的记录。") : null
    )
  ];
}

async function loadSummary(host, onRetry) {
  try {
    const data = await api("GET", "/api/zmf/attribution/segments");
    host.replaceChildren(...abSummaryNodes(buildAbSummary(data)));
  } catch (error) {
    host.replaceChildren(errorPanel(error, onRetry));
  }
}

export async function renderAbSummary(container, ctx) {
  const root = pageShell(container, "对照小结", "A/B 两臂分段统计。只显示数字，不写结论；分母永不合并。", [
    el("button", { type: "button", class: "btn", onClick: () => ctx?.go?.("review") }, "回到晨审台 →"),
  ]);
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取归因分段…"));
  root.appendChild(host);
  await loadSummary(host, () => renderAbSummary(container, ctx));
}

// app.js 路由表本轮不可改，入口用模态承载同一份小结内容。
export async function openAbSummaryModal() {
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取归因分段…"));
  showModal("对照小结（A/B）", host, [el("button", { type: "button", class: "btn", onClick: closeModal }, "关闭")], { className: "modal-v2" });
  await loadSummary(host, () => openAbSummaryModal());
}

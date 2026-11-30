import { api, clear, closeModal, el, showModal, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { downloadBlob, safeFilePart } from "./v2-library-export.js";

// The palette is navigation + read-only actions only. It is never a generation entry point.
const ACTIONS = Object.freeze([
  { id: "go:atlas", label: "跳转到图鉴", keywords: "图鉴 画册 atlas", view: "atlas" },
  { id: "go:world", label: "跳转到世界观工作台", keywords: "世界观 world", view: "world" },
  { id: "go:create", label: "跳转到新建壁纸", keywords: "新建 壁纸 spec 三栏", view: "create" },
  { id: "go:works", label: "跳转到壁纸成品库", keywords: "作品 成品 library", view: "works" },
  { id: "go:review", label: "跳转到晨审台", keywords: "晨审 review", view: "review" },
  { id: "go:compare", label: "跳转到风格对比", keywords: "对比 compare 风格 换风格", view: "compare" },
  { id: "go:nodes", label: "跳转到节点规划", keywords: "节点 画布 编排 nodes graph", view: "nodes" },
  { id: "go:nightrun", label: "跳转到夜跑台账", keywords: "夜跑 nightrun", view: "nightrun" },
  { id: "nightrun:start", label: "开始夜跑（需确认）", keywords: "夜跑 启动 开始" },
  { id: "nightrun:stop", label: "停止夜跑", keywords: "夜跑 停止" },
  { id: "spec:trial", label: "试跑当前 Spec", keywords: "试跑 编译 测试 spec" },
  { id: "export:today", label: "导出今日台账", keywords: "导出 今日 台账 csv" },
  { id: "export:cut-sheet", label: "导出 cut_sheet", keywords: "导出 分镜 cut_sheet json" },
]);
const GENERATION_WORDS = /生成|出图|生图|绘图|快速/;
function lastPlanId() { try { return localStorage.getItem("zmf-v2-last-plan") || (v2Api.mode === "mock" ? "night-2" : ""); } catch { return v2Api.mode === "mock" ? "night-2" : ""; } }
export function resolveResourceRoute(query) {
  const value = String(query || "").trim().toUpperCase();
  if (/^C-\d+$/.test(value)) return { view: "atlas", params: { tab: "colors", q: value } };
  if (/^ZL-[\w-]+$/.test(value)) return { view: "atlas", params: { tab: "layouts", q: value } };
  if (/^ZM-[\w-]+$/.test(value)) return { view: "atlas", params: { tab: "styles", q: value } };
  if (/^S-[\w-]+$/.test(value)) return { view: "world", params: { seriesId: query.trim() } };
  return null;
}
// Search resources by name / traits when they are preloaded; results navigate, nothing else.
export function searchResourceNames(query, resources = {}) {
  const q = String(query || "").trim().toLowerCase();
  if (!q) return [];
  const out = [];
  for (const [tab, items] of Object.entries(resources || {})) {
    for (const item of Array.isArray(items) ? items : []) {
      const code = String(item?.number || item?.id || item?.code || "").trim();
      const name = String(item?.nameZh || item?.name_zh || item?.name || item?.generation_name || "").trim();
      const haystack = `${code} ${name} ${item?.traits || ""} ${item?.traitsEn || ""} ${(item?.tags || []).join(" ")}`.toLowerCase();
      if (haystack.includes(q) && code) out.push({ id: `resource:${tab}:${code}`, label: `${code} · ${name || code}`, hint: "资源", route: { view: "atlas", params: { tab, q: code } } });
    }
  }
  return out.slice(0, 6);
}
export function searchCommands(query, resources = null) {
  const q = String(query || "").trim().toLowerCase();
  if (GENERATION_WORDS.test(q)) return [];
  if (!q) return ACTIONS;
  const route = resolveResourceRoute(q);
  if (route) return [{ id: `route:${q}`, label: `直达 ${q.trim()}`, hint: "直达", route }];
  const resourcesFound = resources ? searchResourceNames(q, resources) : [];
  return [...resourcesFound, ...ACTIONS.filter((action) => `${action.label} ${action.keywords}`.toLowerCase().includes(q))];
}
export function publishCommandContext(ctx, view, params = {}) {
  if (typeof window === "undefined") return;
  window.__zmfCommandContext = { ctx, view, params };
  document.dispatchEvent(new CustomEvent("zmf:command-context", { detail: { ctx, view, params } }));
}
async function runAction(action) {
  if (action.route) return action.route;
  if (action.view) {
    const { ctx } = window.__zmfCommandContext || {};
    if (!ctx) throw new Error("页面上下文尚未就绪");
    ctx.go(action.view); return;
  }
  if (action.id === "nightrun:start") {
    const id = lastPlanId();
    if (!id) throw new Error("请先在夜跑台账载入计划");
    if (!window.confirm(`确认开始夜跑计划 ${id}？这会提交真实任务。`)) return;
    await v2Api.request("POST", `/api/zmf/nightrun/plans/${encodeURIComponent(id)}/start`, { confirm: true });
    toast("夜跑启动请求已发送"); return;
  }
  if (action.id === "nightrun:stop") {
    if (!window.confirm("确认停止夜跑？正在提交的任务只按 task_id 对账，不会自动重试。")) return;
    await v2Api.request("POST", "/api/zmf/nightrun/stop", { confirm: true });
    toast("夜跑停止请求已发送"); return;
  }
  if (action.id === "spec:trial") {
    document.dispatchEvent(new CustomEvent("zmf:trial-current-spec"));
    return;
  }
  if (action.id === "export:today") return exportTodayLedger();
  if (action.id === "export:cut-sheet") return exportCutSheet();
}
function csvCell(value) { const text = String(value ?? ""); return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text; }
async function exportTodayLedger() {
  const result = await v2Api.request("GET", "/api/zmf/today");
  const rows = result.today?.candidates || result.today?.items || result.items || [];
  const header = ["series_id", "slot_no", "candidate_id", "verdict", "orientation", "image"];
  const csv = [header.join(","), ...rows.map((row) => [row.series_id || row.series?.id, row.slot?.slot_no || row.slot_no, row.candidate?.id || row.candidate_id || row.id, row.candidate?.verdict || row.verdict || "", row.candidate?.orientation || row.orientation || "", row.candidate?.file || row.candidate?.image || row.image || ""].map(csvCell).join(","))].join("\r\n");
  downloadBlob(new Blob(["\ufeff" + csv], { type: "text/csv;charset=utf-8" }), `today_ledger_${new Date().toISOString().slice(0, 10)}.csv`);
  toast("今日台账已导出");
}
async function exportCutSheet() {
  const list = await v2Api.request("GET", "/api/zmf/series");
  const id = window.__zmfCommandContext?.params?.seriesId || list.items?.[0]?.id;
  if (!id) throw new Error("没有可导出的世界观");
  const result = await v2Api.request("POST", `/api/zmf/series/${encodeURIComponent(id)}/cut-sheet`, {});
  if (result.path) return toast(`cut_sheet 已导出到：${result.path}`);
  downloadBlob(new Blob([JSON.stringify(result.cut_sheet || result, null, 2)], { type: "application/json" }), `${safeFilePart(id)}_cut_sheet.json`);
  toast("cut_sheet 已导出");
}
let resourcesPromise = null;
async function ensureResources() {
  if (!resourcesPromise) {
    resourcesPromise = Promise.all([
      api("GET", "/api/resources/styles").catch(() => ({ items: [] })),
      api("GET", "/api/mine/styles").catch(() => ({ items: [] })),
      api("GET", "/api/resources/layouts").catch(() => ({ items: [] })),
      api("GET", "/api/resources/colors").catch(() => ({ items: [] })),
    ]).then(([styles, mine, layouts, colors]) => ({ styles: [...(mine.items || []), ...(styles.items || [])], layouts: layouts.items || [], colors: colors.items || [] }))
      .finally(() => { setTimeout(() => { resourcesPromise = null; }, 60000); });
  }
  return resourcesPromise;
}
export function openPalette() {
  let resources = null;
  const input = el("input", { class: "input", type: "search", placeholder: "输入 C-40、ZL-004、ZM-R2-L、S-xxx 直达，或搜索资源 / 命令…", "aria-label": "命令面板搜索" });
  const list = el("div", { role: "listbox", "aria-label": "命令结果", class: "v2-palette-list" });
  const dialog = showModal("命令面板 · Ctrl+K", el("div", null, input, list), [el("button", { type: "button", class: "btn", onclick: closeModal }, "关闭")], { className: "modal-v2" });
  let active = 0, matches = [];
  function paint() {
    matches = searchCommands(input.value, resources); active = 0; clear(list);
    if (!matches.length) {
      if (GENERATION_WORDS.test(input.value.trim())) return list.appendChild(el("div", { class: "v2-empty" }, "没有匹配命令。命令面板不提供生成入口；出图请到新建壁纸页编译后提交。"));
      return list.appendChild(el("div", { class: "v2-empty" }, "无匹配命令。"));
    }
    matches.forEach((action, index) => list.appendChild(el("button", { type: "button", role: "option", "aria-selected": String(index === active), class: "btn v2-palette-row", onclick: () => { void execute(action); } },
      el("span", null, action.label), action.hint ? el("span", { class: "badge" }, action.hint) : null)));
  }
  async function execute(action) {
    closeModal();
    try {
      const route = await runAction(action);
      if (route) window.__zmfCommandContext?.ctx?.go(route.view, route.params);
    } catch (error) { toast(error.message); }
  }
  input.addEventListener("input", paint);
  input.addEventListener("keydown", async (event) => {
    if (event.key === "Escape") return closeModal();
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault(); if (!matches.length) return;
      active = (active + (event.key === "ArrowDown" ? 1 : -1) + matches.length) % matches.length;
      [...list.children].forEach((node, index) => node.setAttribute("aria-selected", String(index === active)));
      list.children[active]?.scrollIntoView({ block: "nearest" });
    }
    if (event.key === "Enter" && matches[active]) { event.preventDefault(); await execute(matches[active]); }
  });
  paint();
  if (!input.value) ensureResources().then((loaded) => { resources = loaded; if (input.value.trim()) paint(); }).catch(() => {});
  setTimeout(() => input.focus(), 0); return dialog;
}
export function initPalette() {
  if (typeof window === "undefined" || window.__zmfPaletteInstalled) return;
  window.__zmfPaletteInstalled = true;
  document.addEventListener("keydown", (event) => {
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") { event.preventDefault(); openPalette(); }
  });
  const trigger = document.getElementById("btn-cmd");
  if (trigger && !trigger.dataset.zmfPalette) { trigger.dataset.zmfPalette = "1"; trigger.addEventListener("click", openPalette); }
}

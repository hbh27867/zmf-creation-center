import { api, el } from "../api.js";
import { v2Api } from "../v2-api.js";
import { detailsBox, empty, errorPanel, field, pageShell, section } from "./v2-ui.js";

export const NODE_TYPES = [
  ["recipe", "配方"], ["rotation", "主体轮换"], ["quota", "每格张数"], ["compile", "生成提示词"], ["nightrun", "写入夜跑计划"],
];
const NODE_DESC = {
  recipe: "定这一批用哪个系列的出图单配方。",
  rotation: "轮换主体，决定每格画谁、做什么动作。",
  quota: "每格生成几张，按主体轮换铺开。",
  compile: "把出图单翻译成模型能读的提示词，只读不可改。",
  nightrun: "写进明晚计划草稿，不会自动开跑。",
};
const NODE_ORDER = Object.fromEntries(NODE_TYPES.map(([key], index) => [key, index + 1]));
const NODE_PARAMS = { recipe: ["recipe_id", "series_id"], rotation: ["subject_ids"], quota: ["quota"], compile: ["spec_ids"], nightrun: ["series_id", "draft_id"] };
export const MAX_NODE_ID_LENGTH = 80;
export const MAX_NODE_LIST_ITEMS = 200;

// Mirrors zmfseries.isFreeTextKey: snake_case, camelCase and bare forms.
export function isFreeTextKey(key) {
  const lower = String(key ?? "").trim().toLowerCase();
  return lower.includes("text") || lower.includes("prompt");
}

export function validateGraphJSON(graph) {
  if (!graph || typeof graph !== "object" || Array.isArray(graph)) throw new Error("graph_json 必须是对象");
  const visit = (value, path = "graph_json") => {
    if (!value || typeof value !== "object") return;
    for (const [key, child] of Object.entries(value)) {
      if (isFreeTextKey(key)) throw new Error(`${path} 禁止自由文本字段 ${key}`);
      visit(child, `${path}.${key}`);
    }
  };
  visit(graph);
  const nodes = Array.isArray(graph.nodes) ? graph.nodes : [];
  const ids = new Set();
  for (const node of nodes) {
    if (!node || typeof node.id !== "string" || !node.id.trim()) throw new Error("节点 ID 不能为空");
    if (node.id.length > MAX_NODE_ID_LENGTH) throw new Error("节点 ID 不能超过 80 字符");
    if (ids.has(node.id)) throw new Error("节点 ID 不能重复");
    if (!NODE_ORDER[node.type]) throw new Error("节点类型不在白名单");
    ids.add(node.id);
    const allowed = NODE_PARAMS[node.type];
    const params = node.params && typeof node.params === "object" && !Array.isArray(node.params) ? node.params : null;
    if (!params) throw new Error(`节点 ${node.id} 的 params 必须是对象`);
    for (const key of Object.keys(params)) if (!allowed.includes(key)) throw new Error(`节点 ${node.id} 不接受参数 ${key}`);
    for (const key of ["recipe_id", "series_id", "draft_id"]) {
      if (!(key in params)) continue;
      if (typeof params[key] !== "string" || !params[key].trim() || params[key].length > MAX_NODE_ID_LENGTH) throw new Error(`节点 ${node.id} 的 ${key} 必须是 1–80 字符的 ID`);
    }
    if (node.type === "quota" && (!Number.isInteger(params.quota) || params.quota < 0 || params.quota > 360)) throw new Error("配额必须是 0–360 的整数");
    if (node.type === "rotation" && !Array.isArray(params.subject_ids)) throw new Error("主体轮换必须使用 subject_ids 数组");
    for (const key of ["subject_ids", "spec_ids"]) {
      const list = params[key];
      if (list === undefined) continue;
      if (!Array.isArray(list) || list.some((id) => typeof id !== "string" || !id.trim() || id.length > MAX_NODE_ID_LENGTH)) throw new Error(`${key} 必须是非空 ID 字符串数组`);
      if (list.length > MAX_NODE_LIST_ITEMS) throw new Error(`${key} 最多 200 项`);
    }
  }
  const edges = Array.isArray(graph.edges) ? graph.edges : [];
  const seen = new Set();
  for (const edge of edges) {
    const from = nodes.find((node) => node.id === edge.from);
    const to = nodes.find((node) => node.id === edge.to);
    if (!from || !to || edge.type !== "flow" || NODE_ORDER[to.type] <= NODE_ORDER[from.type] || from.type === to.type) throw new Error("仅允许 flow 沿白名单顺序连接不同节点");
    const key = `${edge.from}\u0000${edge.to}`;
    if (seen.has(key)) throw new Error("同两个节点之间只能连一条线");
    seen.add(key);
  }
  return graph;
}

// Human-readable counts for one edge, taken from the server preview so the UI
// never recomputes what the backend decided.
export function describeEdge(edge, preview) {
  const row = (preview?.edges || []).find((item) => item.from === edge.from && item.to === edge.to);
  if (!row) return `${edge.from} → ${edge.to} · flow · 数量待预览`;
  return `${edge.from} → ${edge.to} · flow · Spec ${row.spec_count} / 去重 ${row.unique_count} · 输出 ${row.output_count}${row.materialized ? "" : " · 估算"}`;
}

function initialGraph(seriesID) {
  return { nodes: [
    { id: "recipe", type: "recipe", params: { series_id: seriesID }, x: 0, y: 0 },
    { id: "rotation", type: "rotation", params: { subject_ids: [] }, x: 0, y: 1 },
    { id: "quota", type: "quota", params: { quota: 5 }, x: 0, y: 2 },
    { id: "compile", type: "compile", params: { spec_ids: [] }, x: 0, y: 3 },
    { id: "nightrun", type: "nightrun", params: { series_id: seriesID }, x: 0, y: 4 },
  ], edges: [
    { from: "recipe", to: "rotation", type: "flow" }, { from: "rotation", to: "quota", type: "flow" },
    { from: "quota", to: "compile", type: "flow" }, { from: "compile", to: "nightrun", type: "flow" },
  ] };
}

export async function renderNodes(container, ctx, params = {}) {
  const root = pageShell(container, "批量编排", "用流程图批量生成出图单，写入明晚计划草稿", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("review", { seriesId: params.seriesId }) }, "去审图"),
  ], {
    howto: [
      "默认五步已连好，一般只改「主体轮换」里的主体和「每格张数」。",
      "先点「预览数量」看会生成多少张、去重后多少。",
      "点「写入草稿」只是写进明晚计划，不会开跑。",
    ],
    helpKey: "nodes",
  });
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);
  let series = [];
  let graph;
  let preview = null;
  let draft = null;
  let error = "";
  let busy = false;
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    series = list.items || list.series || [];
    if (!series.length) {
      host.replaceChildren(empty("还没有系列。先去『系列设定』建一个", {
        label: "去系列设定",
        onClick: () => ctx.go("world"),
      }));
      return;
    }
    const seriesID = params.seriesId || series[0].id;
    graph = initialGraph(seriesID);
    const picker = el("select", { class: "select", "aria-label": "系列" }, ...series.map((item) => el("option", { value: item.id, selected: item.id === seriesID }, item.name || item.id)));
    const typePicker = el("select", { class: "select", "aria-label": "新增步骤类型" }, ...NODE_TYPES.map(([key, label]) => el("option", { value: key }, label)));
    const fromPicker = el("select", { class: "select select-sm", "aria-label": "连线起点" });
    const toPicker = el("select", { class: "select select-sm", "aria-label": "连线终点" });
    const board = el("div", { class: "v2-node-board" });
    const sidebar = el("div", { class: "v2-node-sidebar" });
    async function specsFor(selectedID) {
      const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(selectedID)}`);
      const specs = [];
      for (const slot of detail.slots || []) {
        const result = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(selectedID)}/slots/${encodeURIComponent(slot.id)}/spec`);
        if (result.spec) specs.push(result.spec);
      }
      return specs;
    }
    async function callPreview() {
      busy = true; error = ""; paint();
      try {
        const specs = await specsFor(picker.value);
        // Compile references are positional: spec-N names the Nth submitted Spec.
        graph.nodes.filter((node) => node.type === "compile").forEach((node) => { node.params.spec_ids = specs.map((_, index) => `spec-${index + 1}`); });
        const result = await api("POST", "/api/zmf/nodes/preview", { graph_json: validateGraphJSON(graph), specs });
        preview = result.preview;
        draft = (await api("GET", `/api/zmf/nodes/plan?${new URLSearchParams({ series_id: picker.value })}`)).draft;
      } catch (cause) { error = cause?.message || String(cause); }
      finally { busy = false; paint(); }
    }
    async function writePlan() {
      busy = true; error = ""; paint();
      try {
        const specs = await specsFor(picker.value);
        graph.nodes.filter((node) => node.type === "compile").forEach((node) => { node.params.spec_ids = specs.map((_, index) => `spec-${index + 1}`); });
        const result = await api("POST", "/api/zmf/nodes/plan", { graph_json: validateGraphJSON(graph), specs, series_id: picker.value });
        draft = result.draft;
        preview = draft.preview;
      } catch (cause) { error = cause?.message || String(cause); }
      finally { busy = false; paint(); }
    }
    function paint() {
      if (!root.isConnected) return;
      fromPicker.replaceChildren(...graph.nodes.map((node) => el("option", { value: node.id }, node.id)));
      toPicker.replaceChildren(...graph.nodes.map((node) => el("option", { value: node.id }, node.id)));
      board.replaceChildren(...graph.nodes.map((node) => {
        const input = (key, label, value, type = "text") => field(label, el("input", { class: "input input-sm", type, value: String(value ?? ""), maxlength: MAX_NODE_ID_LENGTH, "aria-label": `${node.id}-${key}`, onInput: (event) => { node.params[key] = type === "number" ? Number(event.target.value) : event.target.value; } }));
        const params = node.type === "recipe" ? [input("series_id", "系列", picker.value)]
          : node.type === "rotation" ? [field("主体编号（逗号分隔）", el("input", { class: "input input-sm", "aria-label": `${node.id}-subject_ids`, value: (node.params.subject_ids || []).join(", "), onInput: (event) => { node.params.subject_ids = event.target.value.split(",").map((value) => value.trim()).filter(Boolean); } }))]
          : node.type === "quota" ? [input("quota", "每格张数", node.params.quota, "number")]
          : node.type === "compile" ? [el("span", { class: "muted" }, `出图单引用：${(node.params.spec_ids || []).length} 条（预览时读取当前系列）`)]
          : [input("series_id", "系列", picker.value)];
        const label = NODE_TYPES.find(([key]) => key === node.type)?.[1];
        const desc = NODE_DESC[node.type] || "";
        return el("article", { class: "v2-node", dataset: { nodeType: node.type } },
          el("header", null,
            el("div", null, el("strong", null, label), el("span", { class: "muted" }, desc)),
            el("button", { type: "button", class: "btn btn-sm", onClick: () => { graph.nodes = graph.nodes.filter((entry) => entry.id !== node.id); graph.edges = graph.edges.filter((edge) => edge.from !== node.id && edge.to !== node.id); paint(); } }, "移除")),
          el("div", { class: "v2-node-fields" }, ...params));
      }), ...graph.edges.map((edge, index) => el("div", { class: "v2-node-edge" }, el("span", null, describeEdge(edge, preview)), el("button", { type: "button", class: "btn btn-sm", onClick: () => { graph.edges.splice(index, 1); paint(); } }, "断开"))));
      const previewButton = el("button", { type: "button", class: "btn btn-primary", disabled: busy, onClick: () => run(callPreview) }, busy ? "处理中…" : "预览数量");
      previewButton.dataset.primary = "1";
      sidebar.replaceChildren(
        section("添加步骤与连线", "参数只接受编号，不接受自由文本",
          el("div", { class: "row" }, field("步骤类型", typePicker), el("button", { type: "button", class: "btn btn-sm", onClick: () => { const type = typePicker.value; if (graph.nodes.length >= 30) return; const id = `${type}-${graph.nodes.filter((node) => node.type === type).length + 1}`; graph.nodes.push({ id, type, params: type === "quota" ? { quota: 1 } : type === "rotation" ? { subject_ids: [] } : type === "compile" ? { spec_ids: [] } : { series_id: picker.value }, x: 0, y: graph.nodes.length }); paint(); } }, "添加步骤")),
          el("div", { class: "row" }, field("起点", fromPicker), field("终点", toPicker), el("button", { type: "button", class: "btn btn-sm", onClick: () => { const edge = { from: fromPicker.value, to: toPicker.value, type: "flow" }; graph.edges.push(edge); try { validateGraphJSON(graph); } catch (cause) { graph.edges.pop(); error = cause.message; paint(); } } }, "连接"))
        ),
        section("预览数量", "只统计数量，不出图", ...[["将生成出图单数", preview?.spec_count ?? "—"], ["去重后出图单数", preview?.unique_count ?? "—"], ["重复出图单数", preview?.duplicate_count ?? "—"], ["每格张数", preview?.quota ?? "—"], ["预计输出", preview?.output_count ?? "—"], ["去重输出", preview?.unique_outputs ?? "—"]].map(([label, value]) => el("div", { class: "v2-kv" }, el("span", null, label), el("strong", null, value))), ...(preview?.warnings || []).map((warning) => el("p", { class: "v2-alert is-warn" }, warning))),
        previewButton,
        el("button", { type: "button", class: "btn", disabled: busy || !preview || Boolean(draft), onClick: () => run(writePlan) }, "写入草稿（不开跑）"),
        draft ? el("div", null,
          el("p", { class: "v2-alert is-ok" }, "草稿已写入明晚计划，未冻结、未启动"),
          detailsBox("详情", [["草稿编号", draft.id]]))
          : el("p", { class: "muted" }, "尚未写入草稿；预览与写入都不会启动夜跑。")
      );
      host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("系列", picker)), error ? errorPanel(new Error(error)) : null, el("div", { class: "v2-node-page" }, board, sidebar));
    }
    async function run(task) { try { await task(); } catch (cause) { error = cause?.message || String(cause); paint(); } }
    picker.addEventListener("change", () => { const id = picker.value; graph = initialGraph(id); preview = null; draft = null; paint(); });
    paint();
  } catch (cause) { host.replaceChildren(errorPanel(cause, () => renderNodes(container, ctx, params))); }
}

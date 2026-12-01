import assert from "node:assert/strict";
import test from "node:test";

// 段3 汇总自检（方案七.3 b/c/d）：遍历 12 个改造页，断言
//   b. 每页 .btn-primary 数量 ≤ 1；
//   c. 渲染文本不含英文/技术禁词；
//   d. 审图页保存前不外露盲审 token。
// 写法沿用 plain-final.test.js 的极简 StubNode/StubText 桩，不装 jsdom、不加依赖。
// 动态化台 v2-motion.js、自由画布 canvas.js、palette.js 不在改造范围，不在本文件渲染。
class StubNode {
  constructor(tag) {
    this.tagName = String(tag).toUpperCase();
    this.children = [];
    this.attrs = {};
    this.dataset = {};
    this.style = {};
    this.listeners = {};
    this.className = "";
    this.value = "";
    this.disabled = false;
    this.textContent = "";
    this.parentNode = null;
    this.isConnected = true;
    this.classList = {
      add: (c) => { const set = new Set(String(this.className || "").split(/\s+/).filter(Boolean)); set.add(c); this.className = [...set].join(" "); },
      remove: (c) => { const set = new Set(String(this.className || "").split(/\s+/).filter(Boolean)); set.delete(c); this.className = [...set].join(" "); },
      toggle: (c, force) => { const has = this.classList.contains(c); const next = force === undefined ? !has : force; next ? this.classList.add(c) : this.classList.remove(c); return next; },
      contains: (c) => String(this.className || "").split(/\s+/).includes(c),
    };
  }
  get firstChild() { return this.children[0] || null; }
  appendChild(child) { this.children.push(child); child.parentNode = this; return child; }
  removeChild(child) { const index = this.children.indexOf(child); if (index >= 0) this.children.splice(index, 1); return child; }
  append(...nodes) { for (const node of nodes) if (node !== null && node !== undefined && node !== false) this.appendChild(typeof node === "string" ? new StubText(node) : node); }
  replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
  addEventListener(type, handler) { (this.listeners[type] ||= []).push(handler); }
  dispatchEvent() { return true; }
  setAttribute(name, value) { this.attrs[name] = String(value); if (name === "class") this.className = String(value); }
  getAttribute(name) { return this.attrs[name] ?? null; }
  removeAttribute(name) { delete this.attrs[name]; }
  matches(selector) { return nodeMatches(this, selector); }
  querySelector(selector) { return walk(this).slice(1).find((node) => nodeMatches(node, selector)) || null; }
  querySelectorAll(selector) { return walk(this).slice(1).filter((node) => nodeMatches(node, selector)); }
}
class StubText extends StubNode {
  constructor(text) { super("#text"); this.textContent = String(text); this.nodeType = 3; }
}

function nodeMatches(node, selector) {
  const sel = String(selector || "").trim().replace(/:checked$/, "");
  if (!sel) return false;
  if (sel.startsWith(".")) return nodeMatchesClass(node, sel.slice(1));
  const tag = sel.split(/\s+/).pop();
  return node.tagName === tag.toUpperCase();
}
function nodeMatchesClass(node, cls) { return String(node.className || "").split(/\s+/).includes(cls); }

globalThis.Node = StubNode;
globalThis.document = {
  body: new StubNode("body"),
  head: new StubNode("head"),
  documentElement: new StubNode("html"),
  visibilityState: "visible",
  readyState: "complete",
  cookie: "",
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: () => null,
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener: () => {},
  dispatchEvent: () => true,
};
globalThis.window = { addEventListener: () => {}, removeEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.sessionStorage = { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.setInterval = () => 0;
globalThis.clearInterval = () => {};

const { v2Api } = await import("../v2-api.js");

// 统一空夹具：只保证渲染链不抛错，不伪造素材数据。
function fixture(method, path) {
  const route = String(path).split("?")[0];
  if (route === "/api/zmf/series") return { items: [] };
  if (route === "/api/zmf/today") return { today: { date: "", active_series: 0, total_slots: 0, filled_slots: 0, pending_review: 0 } };
  if (route === "/api/zmf/review/queue") return { cohort: "main", items: [], triage: [], pending: 0 };
  if (route === "/api/zmf/review/summary") return { verdicts: {}, ratios: {}, unattributed: 0, motion_risk: 0, series_mismatch: 0, missing_selected: [] };
  if (route === "/api/zmf/review/rerun-draft") return { items: [], frozen: false, started: false };
  if (route === "/api/zmf/review/timeline") return { runs: [] };
  if (route === "/api/zmf/queue") return { items: [] };
  if (route === "/api/zmf/nightrun/plans") return { plans: [] };
  if (route === "/api/zmf/publish") return { items: [], summary: [] };
  if (route === "/api/zmf/styles/review") return { items: [] };
  if (route.startsWith("/api/zmf/series/")) return { series: {}, slots: [] };
  if (route.startsWith("/api/zmf/catalog/")) return { items: [] };
  return { items: [] };
}
v2Api.request = async (method, path) => fixture(method, path);
globalThis.fetch = async (input) => {
  const body = fixture("GET", String(input));
  return { ok: true, status: 200, text: async () => JSON.stringify(body), json: async () => body };
};

const { renderToday } = await import("./v2-today.js");
const { renderReview } = await import("./v2-review.js");
const { renderQuota } = await import("./v2-quota.js");
const { renderNightrun } = await import("./v2-nightrun.js");
const { renderWorld } = await import("./v2-world.js");
const { renderWorkbench } = await import("./v2-workbench.js");
const { renderV2Atlas } = await import("./v2-atlas.js");
const { renderAssemble } = await import("./v2-assemble.js");
const { renderLibrary } = await import("./v2-library.js");
const { renderPublish } = await import("./v2-publish.js");
const { renderCompare } = await import("./v2-compare.js");
const { renderNodes } = await import("./v2-nodes.js");

// [视图 id, 渲染函数, 方案页名]
const VIEWS = [
  ["today", renderToday, "今天"],
  ["review", renderReview, "审图"],
  ["quota", renderQuota, "明晚跑什么"],
  ["nightrun", renderNightrun, "夜跑"],
  ["world", renderWorld, "系列设定"],
  ["create", renderWorkbench, "单张试跑"],
  ["atlas", renderV2Atlas, "素材库"],
  ["assemble", renderAssemble, "排 15 格"],
  ["works", renderLibrary, "成品库"],
  ["publish", renderPublish, "发布登记"],
  ["compare", renderCompare, "同题换画风"],
  ["nodes", renderNodes, "批量编排"],
];

function walk(node, out = []) {
  if (!node) return out;
  out.push(node);
  for (const child of node.children || []) walk(child, out);
  return out;
}
function textOf(host) { return walk(host).map((node) => node.textContent || "").join("\n"); }

async function renderView(renderFn) {
  const host = new StubNode("div");
  await renderFn(host, { go() {} }, {});
  return host;
}

// 方案七.3 c：显示层禁词。
const FORBIDDEN_DISPLAY = ["MOCK 合同模式", "REAL API", "FTS5", "krea2_refine", "moss_base", "catalog_mode"];
// 方案七.3 d / 红线：审图页保存前不得外露的盲审 token。
const BLIND_TOKENS = ["catalog_mode", "recipe_id", "template_id", "legacy_recipe", "ZR2-", "ST-SG-"];

test("b：12 个改造页渲染后 .btn-primary 数量 ≤ 1", async () => {
  for (const [id, renderFn] of VIEWS) {
    const host = await renderView(renderFn);
    const primaries = host.querySelectorAll(".btn-primary");
    assert.ok(primaries.length <= 1, `「${id}」主按钮数量为 ${primaries.length}`);
  }
});

test("c：12 个改造页渲染文本不含英文状态词与技术禁词", async () => {
  for (const [id, renderFn] of VIEWS) {
    const host = await renderView(renderFn);
    const text = textOf(host);
    for (const token of FORBIDDEN_DISPLAY) {
      assert.equal(text.includes(token), false, `「${id}」页面出现禁词：${token}`);
    }
  }
});

test("d：审图页保存前 DOM 文本不外露盲审 token", async () => {
  const host = await renderView(renderReview);
  const text = textOf(host);
  for (const token of BLIND_TOKENS) {
    assert.equal(text.includes(token), false, `审图页保存前外露盲审 token：${token}`);
  }
});

test("结构：12 页页壳根节点带 data-plain-view，怎么用面板在位", async () => {
  for (const [id, renderFn] of VIEWS) {
    const host = await renderView(renderFn);
    const root = host.querySelector(".v2-page");
    assert.ok(root, `「${id}」缺少 .v2-page 根节点`);
    assert.equal(root.dataset.plainView, id, `「${id}」data-plain-view 应为 ${id}`);
    const howto = walk(host).find((node) => node.dataset && node.dataset.howto === "1");
    assert.ok(howto, `「${id}」缺少「这页怎么用」面板（data-howto）`);
  }
});

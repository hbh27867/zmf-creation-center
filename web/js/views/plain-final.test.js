import assert from "node:assert/strict";
import test from "node:test";

// 无 jsdom / 无新依赖：沿用 v2-atlas-catalog.test.js 的极简 DOM 桩，
// 只实现 el() / pageShell 渲染链触碰过的表面。视图在全局桩就位后再动态导入。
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

const { v2Api } = await import("../v2-api.js");

const SERIES = { id: "s1", name: "三国", slot_count: 15 };
const DETAIL = {
  series: { id: "s1", name: "三国" },
  slots: [
    { id: "slot-1", order: 1, slot_no: 1, title: "长安初雪", camera: "推镜", candidates: [
      { id: "c1", image: "", selected: true, role: "primary", triage_pass: "accept", style: "青绿", color: "黛青" },
      { id: "c2", role: "backup" },
    ] },
    { id: "slot-2", order: 2, slot_no: 2, title: "灞桥折柳", camera: "跟镜", candidates: [] },
  ],
};
function fixture(path) {
  if (path === "/api/zmf/series") return { items: [SERIES] };
  if (path === "/api/zmf/publish") return { items: [], summary: [] };
  if (path === "/api/zmf/styles/review") return { items: [] };
  if (path.startsWith("/api/zmf/series/")) {
    if (path.endsWith("/spec")) return { spec: null };
    return DETAIL;
  }
  return { items: [] };
}
v2Api.request = async (method, path) => fixture(path);

const { renderAssemble } = await import("./v2-assemble.js");
const { renderLibrary } = await import("./v2-library.js");
const { renderPublish } = await import("./v2-publish.js");
const { renderCompare } = await import("./v2-compare.js");
const { renderNodes } = await import("./v2-nodes.js");

const VIEWS = [
  ["assemble", renderAssemble, "排 15 格"],
  ["works", renderLibrary, "成品库"],
  ["publish", renderPublish, "发布登记"],
  ["compare", renderCompare, "同题换画风"],
  ["nodes", renderNodes, "批量编排"],
];

function walk(node, out = []) {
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

test("成品/高级 五页主按钮不超过 1 个", async () => {
  for (const [, renderFn] of VIEWS) {
    const host = await renderView(renderFn);
    const primaries = host.querySelectorAll(".btn-primary");
    assert.ok(primaries.length <= 1, `主按钮数量为 ${primaries.length}`);
  }
});

const FORBIDDEN = ["MOCK 合同模式", "REAL API", "FTS5", "krea2_refine", "moss_base", "catalog_mode"];
test("成品/高级 五页无英文状态词与技术禁词", async () => {
  for (const [, renderFn] of VIEWS) {
    const host = await renderView(renderFn);
    const text = textOf(host);
    for (const token of FORBIDDEN) assert.equal(text.includes(token), false, `页面出现禁词：${token}`);
  }
});

test("成品/高级 页头 data-plain-view 与视图一致", async () => {
  const expected = { assemble: "assemble", works: "works", publish: "publish", compare: "compare", nodes: "nodes" };
  for (const [key, renderFn] of VIEWS) {
    const host = await renderView(renderFn);
    const root = host.querySelector(".v2-page");
    assert.ok(root, `缺少 .v2-page 根节点：${key}`);
    assert.equal(root.dataset.plainView, expected[key]);
  }
});

test("排 15 格关键白话文案在位", async () => {
  const host = await renderView(renderAssemble);
  const text = textOf(host);
  for (const word of ["排 15 格", "把入选图排成一套，定主图和备用", "生成竖版", "横竖并排看", "保存排序"]) {
    assert.ok(text.includes(word), `缺少文案：${word}`);
  }
});

test("成品库关键白话文案在位", async () => {
  const host = await renderView(renderLibrary);
  const text = textOf(host);
  for (const word of ["成品库", "所有入选和备选的图", "出图单详情", "打开文件夹", "去审图", "导出到"]) {
    assert.ok(text.includes(word), `缺少文案：${word}`);
  }
});

test("发布登记关键白话文案在位", async () => {
  const host = await renderView(renderPublish);
  const text = textOf(host);
  for (const word of ["发布登记", "只记录你已经发过的，这里不会帮你发", "保存登记", "历史登记"]) {
    assert.ok(text.includes(word), `缺少文案：${word}`);
  }
});

test("同题换画风关键白话文案在位", async () => {
  const host = await renderView(renderCompare);
  const text = textOf(host);
  for (const word of ["同题换画风", "同一格内容换 2 到 4 种画风，只看提示词差别，不出图", "生成对比", "不出图"]) {
    assert.ok(text.includes(word), `缺少文案：${word}`);
  }
});

test("批量编排关键白话文案在位", async () => {
  const host = await renderView(renderNodes);
  const text = textOf(host);
  for (const word of ["批量编排", "用流程图批量生成出图单，写入明晚计划草稿", "预览数量", "写入草稿（不开跑）", "每格张数"]) {
    assert.ok(text.includes(word), `缺少文案：${word}`);
  }
});

import assert from "node:assert/strict";
import test from "node:test";

// world2 回归：图片失败回退首字占位 / 本页唯一主按钮 / 角色名不进题目框。
// 沿用极简 StubNode 桩，不装 jsdom。
const SLOT_ROLES = [
  "开场钩子", "世界观定场", "主镜 A", "细节镜", "主镜 B", "过渡", "主镜 C", "节奏钩子",
  "主镜 D", "细节镜", "主镜 E", "过渡", "主镜 F", "收尾镜", "落版",
];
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
      add: (c) => { const s = new Set(String(this.className || "").split(/\s+/).filter(Boolean)); s.add(c); this.className = [...s].join(" "); },
      remove: (c) => { const s = new Set(String(this.className || "").split(/\s+/).filter(Boolean)); s.delete(c); this.className = [...s].join(" "); },
      toggle: (c, f) => { const n = f === undefined ? !this.classList.contains(c) : f; n ? this.classList.add(c) : this.classList.remove(c); return n; },
      contains: (c) => String(this.className || "").split(/\s+/).includes(c),
    };
  }
  get firstChild() { return this.children[0] || null; }
  appendChild(child) { this.children.push(child); child.parentNode = this; return child; }
  removeChild(child) { const i = this.children.indexOf(child); if (i >= 0) this.children.splice(i, 1); return child; }
  append(...nodes) { for (const n of nodes) if (n !== null && n !== undefined && n !== false) this.appendChild(typeof n === "string" ? new StubText(n) : n); }
  replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
  addEventListener(type, handler) { (this.listeners[type] ||= []).push(handler); }
  dispatchEvent() { return true; }
  setAttribute(name, value) { this.attrs[name] = String(value); if (name === "class") this.className = String(value); }
  getAttribute(name) { return this.attrs[name] ?? null; }
  querySelector(sel) { return walk(this).slice(1).find((n) => matches(n, sel)) || null; }
  querySelectorAll(sel) { return walk(this).slice(1).filter((n) => matches(n, sel)); }
}
class StubText extends StubNode {
  constructor(text) { super("#text"); this.textContent = String(text); this.nodeType = 3; }
}
function walk(node, out = []) {
  if (!node) return out;
  out.push(node);
  for (const child of node.children || []) walk(child, out);
  return out;
}
function matches(node, sel) {
  const s = String(sel || "").trim();
  if (!s) return false;
  if (s.startsWith(".")) return String(node.className || "").split(/\s+/).includes(s.slice(1));
  return node.tagName === s.split(/\s+/).pop().toUpperCase();
}
function subtreeText(node) { return walk(node).map((n) => n.textContent || "").join("").trim(); }

globalThis.Node = StubNode;
globalThis.document = {
  body: new StubNode("body"),
  documentElement: new StubNode("html"),
  visibilityState: "visible",
  cookie: "",
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: () => null,
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener: () => {},
  dispatchEvent: () => true,
};
globalThis.window = { addEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }) };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.fetch = async () => ({ ok: true, status: 200, text: async () => "{}", json: async () => ({ items: [] }) });

const { v2Api } = await import("../v2-api.js");
const { renderWorld } = await import("./v2-world.js");

const series = {
  id: "series-test", name: "端到端验收 · 雨隐长安", world: "",
  style: "", light: "", scene_family: "", costume: "", locks: {},
  reference_images: ["/missing/ref.webp"],
};
const slots = SLOT_ROLES.map((role, i) => ({
  id: `slot-${i + 1}`, slot_no: i + 1, order: i + 1,
  title: i === 1 ? "茶烟·东市" : "",
  role,
  candidates: i === 0 ? [{ selected: true, role: "primary" }] : [],
  reference_images: [],
}));

v2Api.request = async (method, path) => {
  if (path === "/api/zmf/series") return { items: [series] };
  if (path === `/api/zmf/series/${series.id}`) return { series, slots };
  return { items: [] };
};

test("系列设定：本页 btn-primary 恰好 1 个", async () => {
  const container = new StubNode("div");
  await renderWorld(container, { go() {} }, {});
  const primaries = walk(container).filter((n) => String(n.className || "").split(/\s+/).includes("btn-primary"));
  assert.equal(primaries.length, 1);
  assert.ok(subtreeText(primaries[0]).includes("保存固定设定"));
});

test("角色名不进题目输入框；空题目输入框为空", async () => {
  const container = new StubNode("div");
  await renderWorld(container, { go() {} }, {});
  const inputs = walk(container).filter((n) => n.tagName === "INPUT" && n.dataset?.field === undefined && n.attrs?.["aria-label"]?.startsWith("题目"));
  assert.equal(inputs.length, 15);
  for (const input of inputs) {
    assert.ok(!SLOT_ROLES.includes(input.value), `角色名不应出现在题目框：${input.value}`);
  }
  const emptyTitle = inputs.filter((n) => n.value === "");
  assert.ok(emptyTitle.length >= 14);
});

test("参考图加载失败：隐藏 broken img，回退首字占位块", async () => {
  const container = new StubNode("div");
  await renderWorld(container, { go() {} }, {});
  const figures = walk(container).filter((n) => n.tagName === "FIGURE" && walk(n).some((c) => c.tagName === "IMG"));
  assert.ok(figures.length >= 1, "至少有一张参考图 img");
  const img = walk(figures[0]).find((c) => c.tagName === "IMG");
  for (const h of img.listeners.error || []) h();
  const remainingImg = walk(figures[0]).filter((c) => c.tagName === "IMG");
  assert.equal(remainingImg.length, 0, "失败后 img 被移除");
  assert.ok(walk(figures[0]).some((c) => String(c.className || "").includes("v2-slot-placeholder")), "出现占位块");
});

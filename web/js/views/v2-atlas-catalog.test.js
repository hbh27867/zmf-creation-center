import assert from "node:assert/strict";
import test from "node:test";

// No JSDOM in this tree (no package.json / node_modules) and no new dependencies
// are allowed, so DOM assertions use a tiny stub implementing exactly the surface
// api.js `el()` / `clear()` touch. The view module is imported after the globals
// exist, and the renderer under test is the one the page ships.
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
  }
  get firstChild() { return this.children[0] || null; }
  appendChild(child) { this.children.push(child); child.parentNode = this; return child; }
  removeChild(child) { const index = this.children.indexOf(child); if (index >= 0) this.children.splice(index, 1); return child; }
  append(...nodes) { for (const node of nodes) if (node !== null && node !== undefined) this.appendChild(typeof node === "string" ? new StubText(node) : node); }
  addEventListener(type, handler) { (this.listeners[type] ||= []).push(handler); }
  setAttribute(name, value) { this.attrs[name] = String(value); }
  getAttribute(name) { return this.attrs[name] ?? null; }
  querySelector() { return null; }
  querySelectorAll() { return []; }
  toggle() {}
}
class StubText extends StubNode {
  constructor(text) { super("#text"); this.textContent = String(text); this.nodeType = 3; }
}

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
};
globalThis.window = { addEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }) };

const { renderLegacyTab, renderReferenceTab, renderV3Tab } = await import("./v2-atlas.js");

function walk(node, out = []) {
  if (!node) return out;
  out.push(node);
  for (const child of node.children || []) walk(child, out);
  return out;
}
function findAll(host, predicate) { return walk(host).filter(predicate); }
function byRole(host, role) { return findAll(host, (node) => node.dataset?.role === role); }
function textOf(host) { return walk(host).map((node) => node.textContent || "").join(" | "); }

const styleCard = {
  id: "ZM-A", generation_name: "绢本青绿", status: "probe",
  traits_before: "绢本设色 青绿山水", traits_after: "青绿山水 工笔线条",
  style_avoid: ["赛博霓虹"], curation_notes: ["留白加严"],
  sources: 2, selected_n: 3, total_n: 10, blockers: ["sources=1 不足 2"],
  catalog_map: [{ legacy_card_id: "ZM-R2-J", action: "cleaned", reason: "去否定句" }],
};

test("参考库标签页渲染后 DOM 中 button 元素数为 0，且只发只读 GET", async () => {
  const feeds = {
    "/api/zmf/reference/styles": { items: [
      { number: "R-001", nameZh: "参考画风", traits: "旧 handraw 参考", not_for_production: true, reference_library: true },
      { number: "ZM-A", nameZh: "生产画风", traits: "青绿", source: "official" },
    ] },
    "/api/zmf/reference/layouts": { items: [
      { id: "R-002", name: "参考图型", keywords: ["旧参考图型"], not_for_production: true, reference_library: true },
    ] },
    "/api/zmf/reference/colors": { items: [] },
    "/api/zmf/reference/tones": { items: [] },
  };
  const calls = [];
  const request = async (method, path) => {
    calls.push({ method, path });
    assert.equal(method, "GET");
    return feeds[path] || { items: [] };
  };
  const host = new StubNode("div");
  const items = await renderReferenceTab(host, request);

  assert.deepEqual(items.map((item) => item.card_id), ["R-001", "R-002"]);
  assert.equal(findAll(host, (node) => node.tagName === "BUTTON").length, 0);
  assert.equal(calls.length, 4);
  assert.ok(calls.every((call) => call.method === "GET"));
  assert.ok(textOf(host).includes("参考，不可用于生产"));
  assert.ok(!textOf(host).includes("ZM-A"));
});

test("legacy 七轨分组渲染 card_id / track / source_version", async () => {
  const host = new StubNode("div");
  const request = async (method, path) => {
    assert.equal(method, "GET");
    if (path === "/api/zmf/legacy/style") {
      return { items: [{ cardId: "ZM-R2-J", track: "style", sourceVersion: "v1", payload: {} }], total: 1 };
    }
    if (path === "/api/zmf/legacy/recipe") throw new Error("recipe 轨道读取失败");
    return { items: [], total: 0 };
  };
  const groups = await renderLegacyTab(host, request);
  assert.equal(groups.length, 7);
  assert.deepEqual(groups.map((group) => group.track), ["style", "color", "layout", "scene", "recipe", "lamp", "compguide"]);
  assert.equal(groups[0].items[0].card_id, "ZM-R2-J");
  assert.equal(groups[0].items[0].source_version, "v1");
  assert.equal(byRole(host, "legacy-grid").length, 1);
  assert.ok(textOf(host).includes("ZM-R2-J"));
  assert.ok(textOf(host).includes("v1"));
  assert.ok(textOf(host).includes("recipe 轨道读取失败"));
});

test("v3 六轨：风格轨读 review，其余五轨读 catalog 只读接口；加载零写请求", async () => {
  const host = new StubNode("div");
  const calls = [];
  const request = async (method, path) => {
    calls.push({ method, path });
    if (method !== "GET") throw new Error("加载阶段不允许写请求");
    if (path === "/api/zmf/styles/review") return { items: [styleCard], total: 1, production: 0, probe: 1 };
    const track = path.split("/").pop();
    if (path.startsWith("/api/zmf/catalog/")) {
      return { items: track === "subject" ? [{ card_id: "SBJ-01", track: "subject", status: "probe", selected_n: 1, total_n: 2 }] : [], total: track === "subject" ? 1 : 0 };
    }
    return { items: [] };
  };
  const groups = await renderV3Tab(host, request);
  assert.deepEqual(groups.map((group) => group.track), ["subject", "style", "lamp", "layout", "scene_family", "series_template"]);
  assert.equal(groups[1].items.length, 1);
  assert.equal(groups[1].items[0].card_id, "ZM-A");
  assert.equal(groups[1].items[0].selected_n, 3);
  assert.equal(groups[1].items[0].total_n, 10);
  assert.equal(groups[0].items.length, 1);
  assert.equal(groups[0].items[0].card_id, "SBJ-01");
  assert.equal(calls.filter((call) => call.method !== "GET").length, 0);
  const text = textOf(host);
  assert.ok(!text.includes("后端暂无该轨只读接口"));
  assert.ok(text.includes("入选 3/10"));
});

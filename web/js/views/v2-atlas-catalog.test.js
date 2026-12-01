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

const { buildVersionBanner, renderLegacyTab, renderReferenceTab, renderV3Tab } = await import("./v2-atlas.js");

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
  assert.ok(text.includes("入选 3 / 跑过 10"));
});

test("版本未启用：横幅给出版本下拉、理由输入与启用按钮；已启用只显示灰色小字", () => {
  const host = new StubNode("div");
  host.appendChild(buildVersionBanner({ version: null, available: [{ version: "v3-3", cards: 65 }] }, {}));
  const text = textOf(host);
  assert.ok(text.includes("素材库还没有启用版本，启用后才能出图"));
  assert.ok(text.includes("v3-3（65 张）"));
  const buttons = findAll(host, (node) => node.tagName === "BUTTON");
  assert.equal(buttons.length, 1);
  assert.ok(textOf(buttons[0]).includes("启用这个版本"));
  assert.ok(buttons[0].className.includes("btn-primary"));

  const current = buildVersionBanner({ version: "v3-3", available: [{ version: "v3-3", cards: 65 }] }, {});
  assert.ok(textOf(current).includes("当前启用：v3-3（65 张）"));
  assert.equal(findAll(current, (node) => node.tagName === "BUTTON").length, 0);
});

test("光色/构图/场景/主体四轨各渲染出卡片；读取失败的轨只显示读不到空状态", async () => {
  const host = new StubNode("div");
  const cards = {
    lamp: { card_id: "ZM-C-37", track: "lamp", status: "production", selected_n: 1, total_n: 3, generation_name: "晨昏柔光" },
    layout: { card_id: "ZM-U-L-001", track: "layout", status: "probe", selected_n: 0, total_n: 2, generation_name: "主体居中" },
    scene_family: { card_id: "ZM-SF-01", track: "scene_family", status: "production", selected_n: 2, total_n: 4, generation_name: "青瓦长街" },
    subject: { card_id: "ZM-SBJ-01", track: "subject", status: "production", selected_n: 1, total_n: 3, generation_name: "夜行旅人" },
  };
  const request = async (method, path) => {
    if (path === "/api/zmf/styles/review") return { items: [], total: 0 };
    const track = path.split("/").pop();
    if (path.startsWith("/api/zmf/catalog/")) {
      if (cards[track]) return { items: [cards[track]], total: 1 };
      throw new Error("该轨读取失败");
    }
    return { items: [] };
  };
  const groups = await renderV3Tab(host, request);
  for (const track of ["lamp", "layout", "scene_family", "subject"]) {
    const group = groups.find((entry) => entry.track === track);
    assert.ok(group, `缺少 ${track} 分组`);
    assert.equal(group.items.length, 1, `${track} 轨应有 1 张卡`);
  }
  const text = textOf(host);
  assert.ok(text.includes("该类素材暂时读不到，稍后再试"));
});

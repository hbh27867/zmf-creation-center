import assert from "node:assert/strict";
import test from "node:test";

// 准备组（系列设定 / 单张试跑 / 素材库）白话重排的回归测试。
// 与既有 catalog 测试同一口径：不装 jsdom，用最小 StubNode/StubText 桩做 DOM 断言。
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

const atlas = await import("./v2-atlas.js");
const world = await import("./v2-world.js");
const { t } = await import("../zmf-labels.js");

function walk(node, out = []) {
  if (!node) return out;
  out.push(node);
  for (const child of node.children || []) walk(child, out);
  return out;
}
function findAll(host, predicate) { return walk(host).filter(predicate); }
function byRole(host, role) { return findAll(host, (node) => node.dataset?.role === role); }
function textOf(host) { return walk(host).map((node) => node.textContent || "").join(" | "); }
function subtreeText(node) { return walk(node).map((n) => n.textContent || "").join("").trim(); }
function buttonLabels(host) { return findAll(host, (node) => node.tagName === "BUTTON").map(subtreeText); }

const styleCard = {
  id: "ZM-A", generation_name: "绢本青绿", status: "review_pending",
  traits_before: "绢本设色 青绿山水", traits_after: "青绿山水 工笔线条",
  style_avoid: ["赛博霓虹"], curation_notes: ["留白加严"],
  sources: 2, selected_n: 3, total_n: 10, blockers: ["sources=1 不足 2"],
  catalog_map: [{ legacy_card_id: "ZM-R2-J", action: "cleaned", reason: "去否定句" }],
};

test("素材库 · 精选素材：卡片正面只留图 / 名字 / 入选跑过 / 状态，悬停按钮为「用到当前系列」「详情」", async () => {
  const host = new StubNode("div");
  const request = async (method, path) => {
    if (method !== "GET") throw new Error("加载阶段不允许写请求");
    if (path === "/api/zmf/styles/review") return { items: [styleCard], total: 1, production: 0, probe: 0, pending: 1 };
    const track = path.split("/").pop();
    if (path.startsWith("/api/zmf/catalog/")) {
      return { items: track === "subject" ? [{ card_id: "SBJ-01", track: "subject", status: "probe" }] : [], total: 0 };
    }
    return { items: [] };
  };
  const groups = await atlas.renderV3Tab(host, request);
  let text = textOf(host);
  assert.ok(groups.length >= 1);
  // 有跑过数据：入选 3 / 跑过 10。
  assert.ok(text.includes("入选 3 / 跑过 10"));
  const labels = buttonLabels(host);
  assert.ok(labels.includes("用到当前系列"));
  assert.ok(labels.includes("详情"));
  // 切到主体类：该卡还没跑过。
  const subjectBtn = findAll(host, (node) => node.dataset?.category === "subject")[0];
  for (const handler of subjectBtn.listeners.click || []) handler();
  text = textOf(host);
  assert.ok(text.includes("还没跑过"));
  // 旧文案不得残留。
  assert.ok(!text.includes("锁入当前世界观"));
  assert.ok(!labels.includes("锁入当前世界观"));
});

test("素材库 · 复核面板：理由占位「为什么可用（至少 4 字）」，按钮为「标为可用」「标为试验」", async () => {
  const host = new StubNode("div");
  await atlas.renderReviewPanel(host, [styleCard], { request: async () => ({ sent: false }) });
  const labels = buttonLabels(host);
  assert.ok(labels.includes("标为可用"));
  assert.ok(labels.includes("标为试验"));
  const reason = byRole(host, "review-reason")[0];
  assert.ok(reason, "复核理由输入框存在");
  assert.ok(reason.attrs.placeholder.startsWith("为什么可用"));
  const text = textOf(host);
  assert.ok(!text.includes("设为 production"));
  assert.ok(!text.includes("设为 probe"));
});

test("素材库 · 只看不用：整页 0 个 button，参考徽标仍是「参考，不可用于生产」", async () => {
  const feeds = {
    "/api/zmf/reference/styles": { items: [
      { number: "R-001", nameZh: "参考画风", traits: "旧 handraw 参考", not_for_production: true, reference_library: true },
    ] },
    "/api/zmf/reference/layouts": { items: [] },
    "/api/zmf/reference/colors": { items: [] },
    "/api/zmf/reference/tones": { items: [] },
  };
  const request = async (method, path) => feeds[path] || { items: [] };
  const host = new StubNode("div");
  await atlas.renderReferenceTab(host, request);
  assert.equal(findAll(host, (node) => node.tagName === "BUTTON").length, 0);
  assert.ok(textOf(host).includes("参考，不可用于生产"));
});

test("素材库 · 全部旧素材：编号 / 来源版本折进「详情」折叠区", async () => {
  const host = new StubNode("div");
  const request = async (method, path) => {
    if (path === "/api/zmf/legacy/style") return { items: [{ cardId: "ZM-R2-J", track: "style", sourceVersion: "v1", payload: {} }], total: 1 };
    return { items: [], total: 0 };
  };
  await atlas.renderLegacyTab(host, request);
  const text = textOf(host);
  assert.ok(text.includes("ZM-R2-J"));
  assert.ok(text.includes("v1"));
  assert.ok(text.includes("详情"));
});

test("词典：准备组用到的状态词均回退为中文", () => {
  assert.equal(t("production"), "可用");
  assert.equal(t("review_pending"), "待确认");
  assert.equal(t("probe"), "试验");
  assert.equal(t("selected"), "入选");
  assert.equal(t("backup"), "备选");
});

test("系列设定：创建表单下拉取值仍闭合（画风 / 光色 / 场景）", async () => {
  const loader = async () => ([
    { id: "ZM-A", number: "ZM-A", generation_name: "青绿山水", status: "production", scene_family: "SF-SG-01" },
    { id: "ZM-B", number: "ZM-B", generation_name: "工笔人物", status: "review_pending", scene_family: "SF-SG-02" },
  ]);
  const options = await world.worldCreateOptions(loader);
  for (const option of options.styles) assert.ok(/^ZM-/.test(option.value));
  for (const option of options.lamps) assert.match(option.value, /^C-37|C-38|C-39|C-40|C-41|C-42$/);
  for (const option of options.sceneFamilies) assert.ok(option.value);
});

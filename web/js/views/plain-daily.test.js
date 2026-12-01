// 段2-A「每天组」三页结构级自检：主按钮数量、关键白话文案、禁词与盲审 token。
// 写法沿用既有测试：纯函数断言 + 极简 document 桩，不引入 jsdom。
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));

class StubText {
  constructor(text) { this.nodeType = 3; this.textContent = String(text ?? ""); this.children = []; this.parent = null; }
}

class StubNode {
  constructor(tag) {
    this.nodeType = 1;
    this.tagName = String(tag || "div").toUpperCase();
    this.children = [];
    this.dataset = {};
    this.style = {};
    this.attrs = {};
    this.className = "";
    this.textContent = "";
    this.disabled = false;
    this.value = "";
    this.checked = false;
    this.parent = null;
    this.listeners = {};
    this.isConnected = true;
    this.classList = {
      add: (...cs) => { this.className = [...new Set([...this.className.split(/\s+/).filter(Boolean), ...cs])].join(" "); },
      remove: (...cs) => { this.className = this.className.split(/\s+/).filter((x) => !cs.includes(x)).join(" "); },
      toggle: (c, force) => { const has = this.className.split(/\s+/).includes(c); const on = force === undefined ? !has : force; on ? this.classList.add(c) : this.classList.remove(c); },
    };
  }
  appendChild(child) { child.parent = this; this.children.push(child); return child; }
  prepend(child) { child.parent = this; this.children.unshift(child); return child; }
  append(...nodes) { for (const n of nodes) if (n != null) this.appendChild(n); }
  removeChild(child) { this.children = this.children.filter((c) => c !== child); }
  remove() { if (this.parent) this.parent.removeChild(this); }
  replaceChildren(...nodes) { this.children = []; for (const n of nodes) if (n != null) this.appendChild(n); }
  addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); }
  removeEventListener() {}
  setAttribute(k, v) {
    this.attrs[k] = String(v);
    if (k === "value") this.value = String(v);
    if (k === "checked") this.checked = v === "" || v === "true";
  }
  getAttribute(k) { return this.attrs[k] ?? null; }
  closest() { return null; }
  getBoundingClientRect() { return { left: 0, top: 0, width: 0, height: 0 }; }
  querySelector() { return null; }
  querySelectorAll() { return []; }
  get firstChild() { return this.children[0] || null; }
  get childNodes() { return this.children; }
  focus() {}
  click() {}
}

const storage = new Map();
const memoryStorage = {
  getItem: (k) => (storage.has(k) ? storage.get(k) : null),
  setItem: (k, v) => storage.set(k, String(v)),
  removeItem: (k) => storage.delete(k),
};

const reviewItem = {
  candidate: { id: "cand-1", image_id: "img-1", verdict: "", triage_pass: true },
  slot: { id: "slot-1", slot_no: 3, role: "朱雀街", constraints: "", compiled_prompt: "" },
  series_id: "series-1",
  series_name: "长安系列",
};

globalThis.Node = StubNode;
globalThis.window = { addEventListener() {}, removeEventListener() {}, __zmfV2QueueInstalled: true };
globalThis.document = {
  cookie: "",
  readyState: "complete",
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: () => null,
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener() {},
  body: new StubNode("body"),
  documentElement: new StubNode("html"),
};
globalThis.localStorage = memoryStorage;
globalThis.sessionStorage = memoryStorage;
// 测试环境不保留页面轮询定时器，避免挂住测试进程。
globalThis.setInterval = () => 0;
globalThis.clearInterval = () => {};
// 审图控制器默认走原始 api()；节点环境没有 fetch，这里按路由返回固定夹具。
globalThis.fetch = async (input) => {
  const route = String(input).split("?")[0];
  const fixture = {
    "/api/zmf/review/queue": { cohort: "main", items: [reviewItem], triage: [reviewItem], pending: 0 },
    "/api/zmf/review/summary": { verdicts: {}, ratios: {}, unattributed: 0, motion_risk: 0, series_mismatch: 0, missing_selected: [] },
    "/api/zmf/review/rerun-draft": { items: [] },
    "/api/zmf/review/timeline": { runs: [] },
  }[route];
  const body = fixture ?? {};
  return { ok: true, status: 200, text: async () => JSON.stringify(body), json: async () => body };
};

function textOf(node, acc = []) {
  if (!node) return acc.join("");
  if (node.nodeType === 3) { acc.push(node.textContent); return acc.join(""); }
  if (typeof node.textContent === "string" && node.children.length === 0) acc.push(node.textContent);
  for (const c of node.children || []) textOf(c, acc);
  return acc.join("");
}

function walk(node, fn) {
  if (!node) return;
  fn(node);
  for (const c of node.children || []) walk(c, fn);
}

function countPrimary(root) {
  let n = 0;
  walk(root, (x) => { if (x.className && String(x.className).includes("btn-primary")) n += 1; });
  return n;
}

function collectDataset(root, key) {
  const out = [];
  walk(root, (x) => { if (x.dataset && x.dataset[key] !== undefined) out.push(x.dataset[key]); });
  return out;
}

function buttonsOf(root) {
  const out = [];
  walk(root, (x) => { if (x.tagName === "BUTTON") out.push(x); });
  return out;
}

// 显示层禁词；catalog_mode 等同时属于盲审 token 常量（BLIND_TOKENS），不在源码扫描范围内。
const FORBIDDEN_DISPLAY = ["MOCK 合同模式", "REAL API", "FTS5", "krea2_refine", "moss_base"];
const BLIND_TOKENS = ["catalog_mode", "recipe_id", "template_id", "legacy_recipe", "ZR2-", "ST-SG-"];

const ctx = { go() {} };
const { renderQuota } = await import("./v2-quota.js");
const { renderNightrun } = await import("./v2-nightrun.js");
const { renderReview } = await import("./v2-review.js");

function newRoot() { return new StubNode("div"); }

test("quota：页头白话、采纳按钮与总数在位，主按钮不超过 1 个，无禁词", async () => {
  const root = newRoot();
  await renderQuota(root, ctx, {});
  const text = textOf(root);
  assert.match(text, /明晚跑什么/);
  assert.match(text, /采纳明晚计划/);
  assert.match(text, /明晚共跑/);
  for (const word of FORBIDDEN_DISPLAY) assert.ok(!text.includes(word), `不应出现禁词：${word}`);
  assert.ok(countPrimary(root) <= 1, `主按钮数量应为 0 或 1，实际 ${countPrimary(root)}`);
});

test("nightrun：三块纵排、未知说明、旧配方组/新素材组与 data-arm 在位，高级面板折叠", async () => {
  const root = newRoot();
  await renderNightrun(root, ctx, {});
  const text = textOf(root);
  assert.match(text, /夜跑/);
  assert.match(text, /开始夜跑/);
  assert.match(text, /状态不明/);
  assert.match(text, /不会自动重发，重发会重复扣时间/);
  assert.match(text, /旧配方组/);
  assert.match(text, /新素材组/);
  assert.match(text, /新旧对比实验（高级）/);
  const arms = collectDataset(root, "arm");
  assert.ok(arms.includes("A"));
  assert.ok(arms.includes("B"));
  for (const word of FORBIDDEN_DISPLAY) assert.ok(!text.includes(word), `不应出现禁词：${word}`);
  assert.ok(countPrimary(root) <= 1, `主按钮数量应为 0 或 1，实际 ${countPrimary(root)}`);
});

test("review：两个步骤标签与 data-step-tab 在位，四态中文，盲审 token 不外露", async () => {
  const root = newRoot();
  await renderReview(root, ctx, {});
  const text = textOf(root);
  assert.match(text, /审图/);
  assert.match(text, /① 初筛/);
  assert.match(text, /② 细审/);
  assert.match(text, /入选/);
  assert.match(text, /备选/);
  assert.match(text, /淘汰/);
  assert.match(text, /暂不归类/);
  const tabs = collectDataset(root, "stepTab");
  assert.ok(tabs.includes("triage"));
  assert.ok(tabs.includes("review"));
  for (const token of BLIND_TOKENS) assert.ok(!text.includes(token), `保存前不应外露盲审 token：${token}`);
  for (const word of FORBIDDEN_DISPLAY) assert.ok(!text.includes(word), `不应出现禁词：${word}`);
  assert.ok(countPrimary(root) <= 1, `主按钮数量应为 0 或 1，实际 ${countPrimary(root)}`);
});

test("源码扫描：三页显示文案不含禁词字面量", () => {
  for (const file of ["v2-quota.js", "v2-nightrun.js", "v2-review.js"]) {
    const source = fs.readFileSync(path.join(here, file), "utf8");
    for (const word of FORBIDDEN_DISPLAY) assert.ok(!source.includes(word), `${file} 源码不应出现禁词：${word}`);
  }
});

test("nightrun：四个高级折叠在位；失败项可重试、状态不明只查询；主按钮 ≤1", async () => {
  const root = newRoot();
  await renderNightrun(root, ctx, {});
  const text = textOf(root);
  for (const title of ["开跑前检查", "运行详情", "运行记录", "今晚小结"]) {
    assert.ok(text.includes(title), `缺少折叠标题：${title}`);
  }
  const labels = buttonsOf(root).map((btn) => textOf(btn));
  assert.ok(labels.includes("重试"), "失败项应有「重试」按钮");
  assert.ok(labels.includes("查询"), "状态不明项应有「查询」按钮");

  // 状态不明块内不得出现重试/重发入口（红线）。
  let unknownSection = null;
  walk(root, (x) => {
    if (x.tagName === "DIV" && textOf(x).includes("状态不明") && textOf(x).includes("查询")) {
      if (!unknownSection || textOf(x).length < textOf(unknownSection).length) unknownSection = x;
    }
  });
  assert.ok(unknownSection, "应存在状态不明区块");
  assert.ok(!textOf(unknownSection).includes("重试"), "状态不明块内不得有重试入口");

  const source = fs.readFileSync(path.join(here, "v2-nightrun.js"), "utf8");
  assert.ok(source.includes("重试会重新扣时间，确定要重试吗"), "重试二次确认文案需写清扣时间");
  assert.ok(source.includes("/items/") && source.includes("/retry"), "重试接口路径应保留");
  assert.ok(source.includes("/reconcile"), "对账（查询）接口路径应保留");
  assert.ok(countPrimary(root) <= 1, `主按钮数量应为 0 或 1，实际 ${countPrimary(root)}`);
});

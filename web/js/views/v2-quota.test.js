// 段2-A 配额页：改数成功总数重算 + 角标；冻结提示 + 跳夜跑；主按钮仍为 1。
// 写法沿用既有测试：纯函数断言 + 极简 document 桩，不引入 jsdom。
import { test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import path from "node:path";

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
    this.open = false;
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
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === "value") this.value = String(v); if (k === "checked") this.checked = v === "" || v === "true"; }
  getAttribute(k) { return this.attrs[k] ?? null; }
  closest() { return null; }
  getBoundingClientRect() { return { left: 0, top: 0, width: 0, height: 0 }; }
  querySelector() { return null; }
  querySelectorAll() { return []; }
  get firstChild() { return this.children[0] || null; }
  get childNodes() { return this.children; }
  focus() {}
  click() {}
  showModal() { this.open = true; }
  close() { this.open = false; }
}

const storage = new Map();
const memoryStorage = {
  getItem: (k) => (storage.has(k) ? storage.get(k) : null),
  setItem: (k, v) => storage.set(k, String(v)),
  removeItem: (k) => storage.delete(k),
};

const dialog = new StubNode("dialog");
const modalTitle = new StubNode("span");
const modalBody = new StubNode("div");
const modalFoot = new StubNode("div");
const modalNodes = { "app-dialog": dialog, "app-dialog-title": modalTitle, "app-dialog-body": modalBody, "app-dialog-foot": modalFoot };

globalThis.Node = StubNode;
globalThis.window = { addEventListener() {}, removeEventListener() {}, __zmfV2QueueInstalled: true };
globalThis.document = {
  cookie: "",
  readyState: "complete",
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: (id) => modalNodes[id] || null,
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener() {},
  body: new StubNode("body"),
  documentElement: new StubNode("html"),
};
globalThis.localStorage = memoryStorage;
globalThis.sessionStorage = memoryStorage;
globalThis.setInterval = () => 0;
globalThis.clearInterval = () => {};
globalThis.fetch = async () => ({ ok: true, status: 200, text: async () => "{}", json: async () => ({}) });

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

const slotsFixture = [
  { slot_no: 1, order: 1, title: "朱雀街", quota: { decision: "S2", quota: 2 }, candidates: [] },
  { slot_no: 2, order: 2, title: "永宁门", quota: { decision: "S1", quota: 0 }, candidates: [] },
];
const seriesFixture = [{ id: "series-1", name: "长安系列", slot_count: 2 }];

let patchHandler = async () => ({ ok: true });
const v2ApiModule = await import("../v2-api.js");
v2ApiModule.v2Api.request = async (method, path) => {
  const route = path.split("?")[0];
  if (route === "/api/zmf/series") return { items: seriesFixture };
  if (route === "/api/zmf/series/series-1") return { series: seriesFixture[0], slots: slotsFixture };
  if (route.startsWith("/api/zmf/review/summary")) return { batch_warnings: {} };
  return {};
};
v2ApiModule.v2Api.patchSlotQuota = (...args) => patchHandler(...args);

const { renderQuota, applySlotPatch } = await import("./v2-quota.js");

const goCalls = [];
const ctx = { go: (route) => goCalls.push(route) };

function inputsOf(node) {
  const out = [];
  walk(node, (x) => { if (x.tagName === "INPUT") out.push(x); });
  return out;
}

function buttonsOf(node) {
  const out = [];
  walk(node, (x) => { if (x.tagName === "BUTTON") out.push(x); });
  return out;
}

test("applySlotPatch：改数后副本更新，总数重算", () => {
  const { slots, total } = applySlotPatch(
    [{ slot_no: 1, quota: { quota: 2 } }, { slot_no: 2, quota: { quota: 0 } }],
    1, 4,
  );
  assert.equal(total, 4);
  assert.equal(slots[0].quota.quota, 4);
  assert.equal(slots[1].quota.quota, 0);
});

test("改数成功：卡片数字更新、总数重算、角标「已手动改」，主按钮仍为 1", async () => {
  const calls = [];
  patchHandler = async (seriesId, slotNo, body) => { calls.push({ seriesId, slotNo, body }); return { ok: true }; };
  const root = new StubNode("div");
  await renderQuota(root, ctx, {});

  const needNode = (() => { let found = null; walk(root, (x) => { if (!found && x.classList && String(x.className).includes("is-clickable")) found = x; }); return found; })();
  assert.ok(needNode, "补图数字应可点");
  needNode.listeners.click[0]();

  const [needInput, reasonInput] = inputsOf(modalBody);
  needInput.value = "4";
  reasonInput.value = "补足首镜候选数量";
  const submit = buttonsOf(modalFoot).find((btn) => textOf(btn).includes("改为这个数"));
  assert.ok(submit, "弹层应有「改为这个数」按钮");
  submit.listeners.click[0]();
  await new Promise((resolve) => setTimeout(resolve, 0));

  assert.equal(calls.length, 1);
  assert.equal(calls[0].seriesId, "series-1");
  assert.equal(calls[0].slotNo, 1);
  assert.equal(calls[0].body.need, 4);
  assert.equal(calls[0].body.reason, "补足首镜候选数量");
  const text = textOf(root);
  assert.ok(text.includes("明晚共跑 4 张"), `总数应重算为 4，实际：${text}`);
  assert.ok(text.includes("已手动改"), "应有「已手动改」角标");
  assert.equal(countPrimary(root), 1, "页面主按钮仍只能有 1 个");
});

test("冻结：弹层显示冻结提示并给跳夜跑按钮，不重试", async () => {
  patchHandler = async () => { throw Object.assign(new Error("plan_frozen"), { status: 409, code: "frozen" }); };
  const root = new StubNode("div");
  await renderQuota(root, ctx, {});

  const needNode = (() => { let found = null; walk(root, (x) => { if (!found && x.classList && String(x.className).includes("is-clickable")) found = x; }); return found; })();
  needNode.listeners.click[0]();

  const [, reasonInput] = inputsOf(modalBody);
  reasonInput.value = "补足首镜候选数量";
  const submit = buttonsOf(modalFoot).find((btn) => textOf(btn).includes("改为这个数"));
  submit.listeners.click[0]();
  await new Promise((resolve) => setTimeout(resolve, 0));

  const bodyText = textOf(modalBody);
  assert.ok(bodyText.includes("计划已冻结，先去夜跑页取消冻结"), `冻结提示缺失：${bodyText}`);
  const jump = buttonsOf(modalBody).find((btn) => textOf(btn).includes("去夜跑页"));
  assert.ok(jump, "应有跳夜跑页按钮");
  jump.listeners.click[0]();
  assert.deepEqual(goCalls, ["nightrun"]);
});

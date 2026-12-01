import assert from "node:assert/strict";
import test from "node:test";

// atlas2 回归：五类侧栏切换 / 卡片正面无编号 / 点卡片开弹窗且网格无输入框 /
// 整理后描述不足 12 字出现降级提示。沿用极简 StubNode 桩，不装 jsdom。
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

const dialog = new StubNode("dialog");
dialog.open = false;
dialog.showModal = () => { dialog.open = true; };
dialog.close = () => { dialog.open = false; };
const dialogBody = new StubNode("div");
const dialogFoot = new StubNode("div");
const dialogTitle = new StubNode("div");
globalThis.Node = StubNode;
globalThis.document = {
  body: new StubNode("body"),
  documentElement: new StubNode("html"),
  visibilityState: "visible",
  cookie: "",
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: (id) => (id === "app-dialog" ? dialog : id === "app-dialog-body" ? dialogBody : id === "app-dialog-foot" ? dialogFoot : id === "app-dialog-title" ? dialogTitle : null),
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener: () => {},
  dispatchEvent: () => true,
};
globalThis.window = { addEventListener: () => {}, matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }) };

const { renderV3Tab } = await import("./v2-atlas.js");

const styleCard = {
  id: "ZM-A", generation_name: "绢本青绿", status: "review_pending",
  traits_before: "绢本设色 青绿山水", traits_after: "青绿山水 工笔线条",
  style_avoid: ["赛博霓虹"], curation_notes: ["留白加严"],
  sources: 2, selected_n: 3, total_n: 10,
};
const subjectCard = { card_id: "SBJ-01", track: "subject", status: "probe", name: "夜行旅人" };
const lampCard = { card_id: "ZM-C-37", track: "lamp", status: "production", payload: { name_zh: "晨昏柔光", hex: ["#eadfc8", "#405b59"] } };

function request(method, path) {
  if (path === "/api/zmf/styles/review") return { items: [styleCard], total: 1 };
  const track = path.split("/").pop();
  if (track === "subject") return { items: [subjectCard] };
  if (track === "lamp") return { items: [lampCard] };
  return { items: [] };
}

function byDataset(host, key, value) { return walk(host).filter((n) => value === undefined ? n.dataset?.[key] !== undefined : n.dataset?.[key] === value); }
function gridOf(host) { return byDataset(host, "role", "v3-grid")[0]; }

test("左栏五类可点；切换后网格只渲染当前类", async () => {
  const host = new StubNode("div");
  await renderV3Tab(host, request);
  const cats = byDataset(host, "category");
  assert.equal(cats.length, 5);
  const grid = gridOf(host);
  // 默认画风类：只出 style 卡。
  assert.ok(walk(grid).every((n) => !n.dataset?.track || n.dataset.track === "style"));

  const subjectBtn = cats.find((b) => b.dataset.category === "subject");
  for (const h of subjectBtn.listeners.click || []) h();
  const subjectRows = walk(grid).filter((n) => n.dataset?.v3Card);
  assert.equal(subjectRows.length, 1);
  assert.equal(subjectRows[0].dataset.track, "subject");

  const lampBtn = cats.find((b) => b.dataset.category === "lamp");
  for (const h of lampBtn.listeners.click || []) h();
  const lampRows = walk(grid).filter((n) => n.dataset?.v3Card);
  assert.equal(lampRows.length, 1);
  assert.equal(lampRows[0].dataset.track, "lamp");
});

test("卡片正面 DOM 不含 SUB-SG- / ZM-R / C-3 / C-4 编号前缀", async () => {
  const host = new StubNode("div");
  await renderV3Tab(host, request);
  const grid = gridOf(host);
  const text = walk(grid).map((n) => n.textContent || "").join(" ");
  for (const prefix of ["SUB-SG-", "ZM-R", "C-3", "C-4"]) {
    assert.ok(!text.includes(prefix), `正面不应出现 ${prefix}`);
  }
});

test("点卡片开居中弹窗；网格内没有 textarea 或 input", async () => {
  const host = new StubNode("div");
  await renderV3Tab(host, request);
  const grid = gridOf(host);
  const formControls = walk(grid).filter((n) => ["INPUT", "TEXTAREA"].includes(n.tagName));
  assert.equal(formControls.length, 0);

  const detail = byDataset(host, "role", "v3-detail")[0];
  assert.ok(detail, "详情按钮存在");
  for (const h of detail.listeners.click || []) await h();
  const bodyText = walk(dialogBody).map((n) => n.textContent || "").join(" ");
  assert.ok(bodyText.includes("原始描述"));
  assert.ok(bodyText.includes("整理后描述"));
  assert.ok(byDataset(dialogBody, "role", "review-reason").length, "弹窗内有复核理由输入");
});

test("整理后描述不足 12 字：弹窗出现黄色提示，标为可用降级普通按钮", async () => {
  const thin = { ...styleCard, traits_after: "短" };
  const host = new StubNode("div");
  await renderV3Tab(host, async (method, path) => path === "/api/zmf/styles/review" ? { items: [thin] } : { items: [] });
  const detail = byDataset(host, "role", "v3-detail")[0];
  for (const h of detail.listeners.click || []) await h();
  const bodyText = walk(dialogBody).map((n) => n.textContent || "").join(" ");
  assert.ok(bodyText.includes("整理后几乎没剩内容，不建议标为可用"));
  const production = byDataset(dialogBody, "role", "review-status-production")[0];
  assert.ok(production, "标为可用按钮仍在");
  assert.ok(!production.className.includes("btn-primary"), "整理后过短：标为可用不是主按钮");
});

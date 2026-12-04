import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

// P8 任务四的自检：T-P8-09 / T-P8-10。
// 不装 jsdom：只给两个视图模块一份极简 document 桩，导航注册表按源码解析。

class StubNode {
  constructor(tag) {
    this.tagName = String(tag).toUpperCase();
    this.children = [];
    this.attrs = {};
    this.dataset = {};
    this.style = {};
    this.listeners = {};
    this.className = "";
    this.textContent = "";
    this.parentNode = null;
  }
  get firstChild() { return this.children[0] || null; }
  appendChild(child) { this.children.push(child); child.parentNode = this; return child; }
  removeChild(child) { const index = this.children.indexOf(child); if (index >= 0) this.children.splice(index, 1); return child; }
  append(...nodes) { for (const node of nodes) if (node !== null && node !== undefined && node !== false) this.appendChild(typeof node === "string" ? new StubText(node) : node); }
  replaceChildren(...nodes) { this.children = []; this.append(...nodes); }
  addEventListener(type, handler) { (this.listeners[type] ||= []).push(handler); }
  removeEventListener(type, handler) {
    const list = this.listeners[type] || [];
    const index = list.indexOf(handler);
    if (index >= 0) list.splice(index, 1);
  }
  dispatchEvent() { return true; }
  setAttribute(name, value) { this.attrs[name] = String(value); if (name === "class") this.className = String(value); }
  getAttribute(name) { return this.attrs[name] ?? null; }
  removeAttribute(name) { delete this.attrs[name]; }
}

class StubText extends StubNode {
  constructor(text) { super("#text"); this.textContent = String(text); this.nodeType = 3; }
}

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

const { GACHA_NAV } = await import("./views/gacha.js");
const { GACHA_REVIEW_NAV } = await import("./views/gacha-review.js");
const { LABELS, t } = await import("./zmf-labels.js");

const appSource = readFileSync(fileURLToPath(new URL("./app.js", import.meta.url)), "utf8");

// navGroups 把 NAV_GROUPS 切成「组头一行 + 组体」两块，组头只认两格缩进，
// 组内条目是四格缩进，所以不会互相串。
function navGroups() {
  const start = appSource.indexOf("const NAV_GROUPS = [");
  assert.ok(start >= 0, "app.js 必须有 NAV_GROUPS 注册表");
  const end = appSource.indexOf("\n];", start);
  const block = appSource.slice(start, end);
  const groups = [];
  let current = null;
  for (const line of block.split("\n")) {
    if (/^ {2}\{ id: "/.test(line)) {
      current = { header: line, body: [] };
      groups.push(current);
    } else if (current) {
      current.body.push(line);
    }
  }
  return groups.map((group) => ({
    id: (group.header.match(/id: "([^"]+)"/) || [])[1] || "",
    collapsed: group.header.includes("collapsed: true") || group.body.join("\n").includes("collapsed: true"),
    text: group.header + "\n" + group.body.join("\n"),
  }));
}

function topLevelGachaIds() {
  const ids = [];
  for (const group of navGroups()) {
    if (group.collapsed) continue;
    if (group.text.includes("items: GACHA_NAV")) ids.push(...GACHA_NAV.map((item) => item.id));
    if (group.text.includes("items: GACHA_REVIEW_NAV")) ids.push(...GACHA_REVIEW_NAV.map((item) => item.id));
  }
  return ids;
}

function collapsedGachaIds() {
  const ids = [];
  for (const group of navGroups()) {
    if (!group.collapsed) continue;
    if (group.text.includes("items: GACHA_NAV")) ids.push(...GACHA_NAV.map((item) => item.id));
    if (group.text.includes("items: GACHA_REVIEW_NAV")) ids.push(...GACHA_REVIEW_NAV.map((item) => item.id));
  }
  return ids;
}

// T-P8-09：抽卡 / 看图 / 卡池与审图页都在顶层非折叠区，且都不在「高级」折叠里。
test("TestNavigationHasThreeGachaPagesAtTop：抽卡三页与审图页都在顶层非折叠导航", () => {
  const top = topLevelGachaIds();
  for (const id of ["gacha", "look", "pool", "gacha-review"]) {
    assert.ok(top.includes(id), `顶层导航缺 ${id}，实际 ${top.join(",")}`);
  }
  const collapsed = collapsedGachaIds();
  for (const id of ["gacha", "look", "pool", "gacha-review"]) {
    assert.equal(collapsed.includes(id), false, `${id} 不得被折叠进「高级」`);
  }
  assert.ok(appSource.includes('"gacha-review": renderReviewPage'), "VIEWS 必须注册审图页");
});

// T-P8-10：导航文案全部来自词典，注册处不出现硬编码中文。
test("TestNavigationLabelsFromDictionary：导航文案全部走 t() 词典", () => {
  assert.deepEqual(GACHA_NAV.map((item) => item.label), ["抽卡", "看图", "卡池"]);
  assert.deepEqual(GACHA_REVIEW_NAV.map((item) => item.label), ["审图"]);

  for (const key of ["nav_gacha_draw", "nav_gacha_review", "nav_gacha_pool", "nav_gacha_judge"]) {
    assert.ok(LABELS[key], `词典缺导航键 ${key}`);
  }
  assert.equal(t("nav_gacha_draw"), "抽卡");
  assert.equal(t("nav_gacha_review"), "看图");
  assert.equal(t("nav_gacha_pool"), "卡池");
  assert.equal(t("nav_gacha_judge"), "审图");

  for (const file of ["./views/gacha.js", "./views/gacha-review.js"]) {
    const source = readFileSync(fileURLToPath(new URL(file, import.meta.url)), "utf8");
    const navBlock = source.slice(source.indexOf("NAV = ["), source.indexOf("];", source.indexOf("NAV = [")));
    assert.ok(navBlock.includes('t("nav_gacha_'), `${file} 的导航条目必须走 t()`);
    assert.equal(/label: "/.test(navBlock), false, `${file} 的导航条目不得硬编码中文文案`);
  }
});

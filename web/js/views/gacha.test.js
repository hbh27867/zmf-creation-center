import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

// P6 抽卡三页自检。沿用 plain-all.test.js 的极简 StubNode/StubText 桩，
// 不装 jsdom、不加依赖。断言的是渲染结果与文案，不是实现细节。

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

function walk(node) {
  const out = [node];
  for (const child of node.children || []) out.push(...walk(child));
  return out;
}

function nodeMatches(node, selector) {
  const sel = String(selector || "").trim().replace(/:checked$/, "");
  if (!sel) return false;
  if (sel.startsWith(".")) return String(node.className || "").split(/\s+/).includes(sel.slice(1));
  return node.tagName === sel.toUpperCase();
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

const { GACHA_NAV, renderGacha, renderLook, renderPool, splitCards, sourceLine } = await import("./gacha.js");
const { LABELS } = await import("../zmf-labels.js");

function textOf(node) {
  if (!node) return "";
  let out = String(node.textContent || "");
  for (const child of node.children || []) out += " " + textOf(child);
  return out.replace(/\s+/g, " ").trim();
}

// 数据字段：来源渲染行与系列/景别是这张图自带的内容，不是页面文案，
// 允许出现英文（例如 render_line 里的 "Style: ..."）。
const DATA_CLASSES = ["gacha-card-line", "gacha-source-line", "gacha-card-meta"];

function inDataField(node) {
  for (let parent = node.parentNode; parent; parent = parent.parentNode) {
    const classes = String(parent.className || "").split(/\s+/);
    if (DATA_CLASSES.some((name) => classes.includes(name))) return true;
  }
  return false;
}

// 页面文案节点：所有非空文本节点，排除数据字段。
function copyTexts(page) {
  return walk(page)
    .filter((node) => node.nodeType === 3 && !inDataField(node))
    .map((node) => String(node.textContent || "").trim())
    .filter(Boolean);
}

function primaries(node) {
  return walk(node).filter((item) => String(item.className || "").split(/\s+/).includes("btn-primary"));
}

const FIXTURE = [
  { card_id: "c1", viewed: true, series_name: "雨夜", shot: "中景", render_line: "Style: cinematic film-still; Subject: 女剑客 at top" },
  { card_id: "c2", viewed: false, series_name: "雨夜", shot: "近景", render_line: "Style: cinematic film-still; Subject: 老船工 at bottom" },
];

test("导航恰好三个入口：抽卡 / 看图 / 卡池，且已接进 app.js", () => {
  assert.equal(GACHA_NAV.length, 3);
  assert.deepEqual(GACHA_NAV.map((item) => item.id), ["gacha", "look", "pool"]);
  assert.deepEqual(GACHA_NAV.map((item) => item.label), ["抽卡", "看图", "卡池"]);

  const appPath = fileURLToPath(new URL("../app.js", import.meta.url));
  const source = readFileSync(appPath, "utf8");
  assert.match(source, /items:\s*GACHA_NAV/, "导航分组必须引用 GACHA_NAV");
  assert.match(source, /gacha:\s*renderGachaPage/, "VIEWS 必须注册抽卡页");
  assert.match(source, /look:\s*renderLookPage/, "VIEWS 必须注册看图页");
  assert.match(source, /pool:\s*renderPoolPage/, "VIEWS 必须注册卡池页");
});

test("抽卡页文案全中文，且每页只有一个主按钮", () => {
  const page = renderGacha({ cards: [] });
  const text = textOf(page);
  assert.match(text, /抽卡/);
  assert.match(text, /还没有卡/);
  assert.match(text, /抽一批/);
  assert.doesNotMatch(text, /[A-Za-z]{3,}/, `页面出现英文：${text}`);
  assert.equal(primaries(page).length, 1, "抽卡页 btn-primary 必须恰好 1 个");
});

test("空卡池给出空状态提示，不渲染卡片", () => {
  const page = renderGacha({ cards: [] });
  const text = textOf(page);
  assert.match(text, /先抽一批，看看有没有喜欢的/);
  assert.equal(page.querySelectorAll(".gacha-card").length, 0);
  assert.equal(primaries(page).length, 1);
});

test("看图页显示这张的来源行，并标明只读", () => {
  const page = renderLook({ card: FIXTURE[0] });
  const text = textOf(page);
  assert.match(text, /这张的来源/);
  assert.ok(text.includes(sourceLine(FIXTURE[0])), "必须原样显示来源渲染行");
  assert.match(text, /只读，不能改/);
  assert.equal(primaries(page).length, 1);
});

test("卡池里没看过的卡保持模糊，且不泄露内容", () => {
  const page = renderPool({ cards: FIXTURE });
  const blurred = page.querySelectorAll(".is-blurred");
  assert.equal(blurred.length, 1, "恰好一张未看过");
  const hiddenText = textOf(blurred[0]);
  assert.match(hiddenText, /点开看看/);
  assert.ok(!hiddenText.includes("老船工"), `模糊卡泄露了内容：${hiddenText}`);
  assert.equal(splitCards(FIXTURE).hidden.length, 1);
  assert.equal(primaries(page).length, 1);
});

test("三页渲染结果都不出现技术编号", () => {
  // 固定编号：内部字段名 / 批次前缀。
  // 生成参数：CFG、步数、种子、采样器、去噪这些是出图参数，绝不能进界面。
  // 中文技术词同样要拦：只拦英文 token 时「采样步数 20」能整句穿过。
  const banned = [
    "catalog_mode", "recipe_id", "template_id", "ZR2-", "ST-SG-", "legacy_recipe",
    "cfg", "steps", "seed", "sampler", "denoise", "prompt_id", "idem_key",
    "采样器", "采样步数", "步数", "提示词权重", "重绘幅度", "迭代步数",
  ];
  const pages = [renderGacha({ cards: FIXTURE }), renderLook({ card: FIXTURE[0] }), renderPool({ cards: FIXTURE })];
  for (const page of pages) {
    const text = textOf(page);
    const low = text.toLowerCase();
    for (const token of banned) {
      assert.ok(!low.includes(token.toLowerCase()), `页面出现技术编号 ${token}：${text}`);
    }
    // 兜底：正文（数据字段除外）不得出现连续 3 个以上英文字母，
    // 这样未列入禁词表的英文参数名（如 CFG 7.5 之外的任意缩写）也会被抓到。
    for (const piece of copyTexts(page)) {
      assert.doesNotMatch(piece, /[A-Za-z]{3,}/, `页面正文出现英文技术词：${piece}`);
    }
  }
});

// 文案必须走词典：空夹具下三页只剩静态文案，每一条都必须是 LABELS 的中文值
// （允许带 {n} 占位符的模板，如「共 {n} 张，看过 {m} 张」）。
// 这条测试专门守「页面里硬编码一句中文」——那种改动不会触发任何现有断言。
test("三页文案全部来自词典，没有硬编码", () => {
  const templates = Object.values(LABELS).map((entry) => entry.zh).filter(Boolean);
  const fromDictionary = (text) => {
    if (templates.includes(text)) return true;
    return templates.some((template) => {
      if (!template.includes("{")) return false;
      const escaped = template.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      return new RegExp("^" + escaped.replace(/\\\{\w+\\\}/g, ".+?") + "$").test(text);
    });
  };
  const pages = [renderGacha({ cards: [] }), renderLook({ card: null }), renderPool({ cards: [] })];
  for (const page of pages) {
    const texts = copyTexts(page);
    assert.ok(texts.length > 0, "空夹具下页面应当仍有文案");
    for (const text of texts) {
      assert.ok(fromDictionary(text), `页面文案没有走词典：${text}`);
    }
  }
});

// T-P8-30：arcDetected=true 时点「开始抽卡」→ DOM 里有横幅且规划请求 0 次；
// 点确认按钮后变成 1 次。
test("TestArcWarningBlocksPlanUntilAck：Arc 未确认时先出横幅，确认后才发规划请求", async () => {
  const { bindDrawActions, setArcDetected } = await import("./gacha.js");
  const calls = [];
  const client = {
    request: async (method, path, body) => {
      calls.push({ method, path, body });
      return {};
    },
  };
  const storage = { getItem: () => null, setItem() {}, removeItem() {} };

  const page = renderGacha({ cards: [] });
  setArcDetected(true);
  try {
    bindDrawActions(page, { client, storage });
    const button = page.querySelector(".btn-primary");
    assert.ok(button, "抽卡页必须有主按钮");
    const planCalls = () => calls.filter((call) => call.path === "/api/zmf/gacha/plan").length;

    button.listeners.click[0]();
    assert.ok(page.querySelector(".gacha-arc-banner"), "Arc 未确认时必须出页内横幅");
    assert.equal(planCalls(), 0, "确认之前不得发出规划请求");

    const ack = page.querySelector(".gacha-arc-ack");
    assert.ok(ack, "横幅必须带确认按钮");
    ack.listeners.click[0]();
    assert.equal(planCalls(), 1, "确认之后才发一次规划请求");
  } finally {
    setArcDetected(false);
  }
});

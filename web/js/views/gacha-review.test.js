import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

// P7-B 审图页自检。沿用 gacha.test.js 的极简 StubNode/StubText 桩，不装 jsdom。
// T-P7-11 断言的是「判定只走 /review/judge」这条接线纪律，因此读源码原文比对，
// 而不是断言渲染结果——渲染结果证明不了页面有没有偷偷调卡池写接口。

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
  removeEventListener(type, handler) {
    const list = this.listeners[type] || [];
    const index = list.indexOf(handler);
    if (index >= 0) list.splice(index, 1);
  }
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

const { REVIEW_ACTIONS, bindReviewKeys, createReviewSession, renderReview, summaryLine } = await import("./gacha-review.js");

function textOf(node) {
  if (!node) return "";
  let out = String(node.textContent || "");
  for (const child of node.children || []) out += " " + textOf(child);
  return out.replace(/\s+/g, " ").trim();
}

function primaries(node) {
  return walk(node).filter((item) => String(item.className || "").split(/\s+/).includes("btn-primary"));
}

const FIXTURE = [
  { image_id: "i1", task_id: "t1", render_line: "Style: 绢本设色; Subject: 女剑客 at top" },
  { image_id: "i2", task_id: "t2", render_line: "Style: 绢本设色; Subject: 老船工 at bottom" },
];

// fakeClient 记录每次调用，按接口返回最小可用载荷。
function fakeClient() {
  const calls = [];
  const client = {
    calls,
    async request(method, path, body) {
      calls.push({ method, path, body });
      if (path === "/api/zmf/review/session/start") {
        return { session_id: "rev-test", source: body.source, started_at: "2026-12-04T00:00:00Z" };
      }
      if (path === "/api/zmf/review/judge") {
        return { event_id: calls.length, verdict: body.verdict, summary: { liked: 1, active_cards: 1, like_rate: 1 } };
      }
      if (path === "/api/zmf/review/undo") {
        return { undone_event_id: 1, card_action: "removed", summary: { liked: 0, active_cards: 0, like_rate: null } };
      }
      if (path === "/api/zmf/review/session/end") {
        return { queued: 1, report: { pending: 1, extracted: 1 }, summary: { liked: 1, active_cards: 1, like_rate: 1 } };
      }
      if (method === "GET" && path.endsWith("/summary")) {
        return { viewed: 2, liked: 1, rejected: 0, skipped: 1, like_rate: 1, active_cards: 1 };
      }
      throw new Error(`未预期的调用 ${method} ${path}`);
    },
  };
  return client;
}

// TestReviewViewUsesJudgeNotPoolLike 是 T-P7-11。
test("TestReviewViewUsesJudgeNotPoolLike：审图页只用 /review/judge，不直接写卡池", () => {
  const source = readFileSync(fileURLToPath(new URL("./gacha-review.js", import.meta.url)), "utf8");
  assert.equal(
    source.includes("/api/zmf/pool/like"),
    false,
    "审图页不能直接调用 /api/zmf/pool/like，喜欢必须走 /review/judge",
  );
  assert.ok(
    source.includes("/api/zmf/review/judge"),
    "审图页必须调用 /api/zmf/review/judge",
  );
  assert.ok(
    source.includes("/api/zmf/review/undo"),
    "退格撤回必须调用 /api/zmf/review/undo",
  );
  assert.ok(
    source.includes("/api/zmf/review/session/start"),
    "进入页面必须调用 /api/zmf/review/session/start",
  );
  assert.ok(
    source.includes("/api/zmf/review/session/end"),
    "退出或审完必须调用 /api/zmf/review/session/end",
  );
});

test("判定按钮只有三个，且每页只有一个主按钮", () => {
  assert.deepEqual(REVIEW_ACTIONS.map((item) => item.verdict), ["like", "reject", "skip"]);
  assert.deepEqual(REVIEW_ACTIONS.map((item) => item.label), ["喜欢", "不要", "跳过"]);

  const page = renderReview({ queue: FIXTURE });
  assert.equal(primaries(page).length, 1, "审图页 btn-primary 必须恰好 1 个");
  const text = textOf(page);
  assert.match(text, /喜欢/);
  assert.match(text, /不要/);
  assert.match(text, /跳过/);
  assert.match(text, /按退格撤回上一张/);
});

test("审完给出这批的统计，且文案全中文", () => {
  const page = renderReview({ queue: [], summary: { liked: 3, active_cards: 7, like_rate: 0.75 } });
  const text = textOf(page);
  assert.match(text, /这一批审完了/);
  assert.match(text, /这批喜欢了 3 张，卡池现在 7 张/);
  assert.doesNotMatch(text, /[A-Za-z]{3,}/, `页面出现英文：${text}`);
  assert.equal(summaryLine({ liked: 2, active_cards: 5 }), "这批喜欢了 2 张，卡池现在 5 张");
});

test("判定走 judge、退格把图放回队头、退出时结束会话", async () => {
  const client = fakeClient();
  const session = createReviewSession(client);

  await session.start({ items: FIXTURE });
  assert.equal(session.sessionId, "rev-test");
  assert.equal(session.queue.length, 2);

  await session.judge("like");
  assert.equal(session.queue.length, 1, "判完一张队列应少一张");
  const judgeCall = client.calls.find((call) => call.path === "/api/zmf/review/judge");
  assert.equal(judgeCall.body.verdict, "like");
  assert.equal(judgeCall.body.image_id, "i1");
  assert.equal(judgeCall.body.session_id, "rev-test");

  await session.undo();
  assert.equal(session.queue.length, 2, "撤回后队列应恢复");
  assert.equal(session.current().image_id, "i1", "被撤回的图必须回到队头");
  const undoCall = client.calls.find((call) => call.path === "/api/zmf/review/undo");
  assert.deepEqual(undoCall.body, { session_id: "rev-test" });

  await session.end();
  assert.equal(session.ended, true);
  const summary = await session.refresh();
  assert.equal(summary.liked, 1);
  assert.ok(
    client.calls.some((call) => call.method === "GET" && call.path === "/api/zmf/review/session/rev-test/summary"),
    "统计要经 summary 接口取回",
  );
  assert.equal(
    client.calls.some((call) => String(call.path).includes("/api/zmf/pool/")),
    false,
    "控制器不得调用任何卡池写接口",
  );
});

test("退格键接到撤回上，其他按键不拦", () => {
  const client = fakeClient();
  const session = createReviewSession(client);
  const host = new StubNode("section");
  const unbind = bindReviewKeys(host, session);
  const handler = host.listeners.keydown[0];
  assert.equal(typeof handler, "function");

  let prevented = 0;
  handler({ key: "Backspace", preventDefault: () => { prevented += 1; } });
  assert.equal(prevented, 1, "退格要拦掉浏览器默认后退");
  handler({ key: "Enter", preventDefault: () => { prevented += 1; } });
  assert.equal(prevented, 1, "其他按键不能被拦");

  unbind();
  assert.equal((host.listeners.keydown || []).length, 0, "解绑后不应残留监听");
});

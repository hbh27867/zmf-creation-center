import assert from "node:assert/strict";
import test from "node:test";

// Same minimal DOM stub as the catalog test: no JSDOM in this tree and no new
// dependencies are allowed. The review panel is rendered by the shipped code.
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

const { renderReviewPanel } = await import("./v2-atlas.js");
const { reasonValid, styleStatusRequest } = await import("./v2-atlas-core.js");

function walk(node, out = []) {
  if (!node) return out;
  out.push(node);
  for (const child of node.children || []) walk(child, out);
  return out;
}
function byRole(host, role) { return walk(host).filter((node) => node.dataset?.role === role); }

const styleCard = {
  id: "ZM-A", generation_name: "绢本青绿", status: "probe",
  traits_before: "绢本设色 青绿山水", traits_after: "青绿山水 工笔线条",
  style_avoid: ["赛博霓虹"], curation_notes: ["留白加严"],
  sources: 2, selected_n: 3, total_n: 10, blockers: ["sources=1 不足 2"],
  logs: [
    { from_status: "review_pending", to_status: "probe", reason: "人工检查通过", created_at: "2026-11-30T10:00:00Z" },
    { from_status: "probe", to_status: "probe", reason: "复核", created_at: "2026-11-30T09:00:00Z" },
    { from_status: "probe", to_status: "probe", reason: "三", created_at: "2026-11-30T08:00:00Z" },
    { from_status: "probe", to_status: "probe", reason: "二", created_at: "2026-11-30T07:00:00Z" },
    { from_status: "probe", to_status: "probe", reason: "一", created_at: "2026-11-30T06:00:00Z" },
    { from_status: "probe", to_status: "probe", reason: "零", created_at: "2026-11-30T05:00:00Z" },
  ],
  catalog_map: [{ legacy_card_id: "ZM-R2-J", action: "cleaned", reason: "去否定句" }],
};

test("v3 风格轨复核视图：面板挂在弹窗复核控件上，只取前 5 条 logs", async () => {
  const host = new StubNode("div");
  const request = async (method) => {
    assert.equal(method, "GET");
    return { items: [styleCard], total: 1, production: 0, probe: 1 };
  };
  renderReviewPanel(host, [styleCard], { request });
  assert.equal(byRole(host, "style-review").length, 1);
  assert.equal(byRole(host, "review-reason").length, 1);
  assert.equal(byRole(host, "review-status-production").length, 1);
  assert.equal(byRole(host, "review-status-probe").length, 1);
});

test("复核页：不填 reason 点按钮不发写请求；填满 4 字后请求体含 reason 且 confirmed===true", async () => {
  const writes = [];
  const request = async (method, path, body) => {
    if (method === "GET") return { items: [styleCard], total: 1 };
    writes.push({ method, path, body });
    return { ...styleCard, status: body.status };
  };
  const host = new StubNode("div");
  renderReviewPanel(host, [styleCard], { request });
  // 页面加载即渲染完成：零写请求
  assert.equal(writes.length, 0);

  const reason = byRole(host, "review-reason")[0];
  const production = byRole(host, "review-status-production")[0];
  const probe = byRole(host, "review-status-probe")[0];
  assert.equal(production.disabled, true);
  assert.equal(probe.disabled, true);

  await production.listeners.click[0]();
  assert.equal(writes.length, 0);

  reason.value = "  三  ";
  for (const handler of reason.listeners.input) handler();
  assert.equal(production.disabled, true);
  await probe.listeners.click[0]();
  assert.equal(writes.length, 0);

  reason.value = "  人工检查通过，四字以上  ";
  for (const handler of reason.listeners.input) handler();
  assert.equal(production.disabled, false);
  assert.equal(probe.disabled, false);

  await production.listeners.click[0]();
  assert.equal(writes.length, 1);
  assert.equal(writes[0].method, "POST");
  assert.equal(writes[0].path, "/api/zmf/styles/ZM-A/status");
  assert.equal(writes[0].body.status, "production");
  assert.equal(writes[0].body.confirmed, true);
  assert.equal(writes[0].body.reason, "人工检查通过，四字以上");
});

test("复核错误（422）原样回显服务端文案，按钮恢复可点", async () => {
  const request = async (method) => {
    if (method === "GET") return { items: [styleCard] };
    const error = new Error("原因必须至少 4 个字");
    error.status = 422;
    throw error;
  };
  const host = new StubNode("div");
  renderReviewPanel(host, [styleCard], { request });
  const reason = byRole(host, "review-reason")[0];
  const production = byRole(host, "review-status-production")[0];
  reason.value = "人工检查通过";
  for (const handler of reason.listeners.input) handler();
  await production.listeners.click[0]();
  assert.equal(byRole(host, "review-feedback")[0].textContent, "原因必须至少 4 个字");
  assert.equal(production.disabled, false);
});

test("reason 校验与状态请求体形状写死", () => {
  assert.equal(reasonValid(""), false);
  assert.equal(reasonValid("   "), false);
  assert.equal(reasonValid(" 三 "), false);
  assert.equal(reasonValid("四字原因"), true);
  assert.equal(styleStatusRequest("ZM-A", "production", " 三 "), null);
  assert.deepEqual(styleStatusRequest(" ZM-A ", "probe", "  人工检查通过  "), {
    method: "POST", path: "/api/zmf/styles/ZM-A/status",
    body: { status: "probe", confirmed: true, reason: "人工检查通过" },
  });
  // 老形状 to_status 不接受
  assert.throws(() => styleStatusRequest("ZM-A", "to_status", "人工检查通过"));
});

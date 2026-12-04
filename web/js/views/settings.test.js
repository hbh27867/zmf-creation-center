import assert from "node:assert/strict";
import test from "node:test";

// P8 任务五的自检：T-P8-16。
// 不装 jsdom：只给 settings-cloud.js 一份极简 document 桩。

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
    this.checked = false;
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
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: () => null,
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener: () => {},
  dispatchEvent: () => true,
};
globalThis.window = { addEventListener: () => {}, removeEventListener: () => {} };
globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
globalThis.sessionStorage = { getItem: () => null, setItem() {}, removeItem() {} };

const { cloudConfigPayload, renderCloudSection } = await import("./settings-cloud.js");

// T-P8-16：API Key 框保持 placeholder 状态时保存 → 请求体中无 api_key 字段。
test("TestSettingsFormNeverSendsPlaceholder：未输入密钥时保存不带 api_key 字段", async () => {
  const calls = [];
  const client = async (method, path, body) => {
    calls.push({ method, path, body });
    if (method === "GET") {
      return { base_url: "https://cloud.example", model: "stub-model", timeout_sec: 60, allow_image_upload: false, api_key_set: true };
    }
    return {
      base_url: body.base_url,
      model: body.model,
      timeout_sec: body.timeout_sec,
      allow_image_upload: body.allow_image_upload,
      api_key_set: true,
    };
  };

  const section = renderCloudSection({ client });
  await section.load();
  assert.equal(section.keyInput.getAttribute("placeholder"), "••••••", "已设置密钥时只显示占位符");
  assert.equal(section.keyInput.value, "", "密钥永不回显到输入框");

  await section.save();
  const post = calls.find((call) => call.method === "POST");
  assert.ok(post, "必须发出保存请求");
  assert.equal(
    Object.prototype.hasOwnProperty.call(post.body, "api_key"),
    false,
    `未输入密钥时请求体不得带 api_key：${JSON.stringify(post.body)}`,
  );

  // 纯函数一侧同样守住这条规则：空值不带字段，有值才带。
  assert.equal(Object.prototype.hasOwnProperty.call(cloudConfigPayload({ api_key: "" }), "api_key"), false);
  assert.equal(cloudConfigPayload({ api_key: "typed" }).api_key, "typed");
});

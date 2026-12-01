import assert from "node:assert/strict";
import test from "node:test";

// 词典测试：纯数据断言为主；info() 产出的 span 用极简 document 桩断言，
// 不引入 jsdom（与 v2-atlas-catalog.test.js 同一写法）。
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
  appendChild(child) { this.children.push(child); child.parentNode = this; if (child.nodeType === 3) this.textContent += child.textContent; return child; }
  setAttribute(name, value) { this.attrs[name] = String(value); }
  getAttribute(name) { return this.attrs[name] ?? null; }
}
class StubText extends StubNode {
  constructor(text) { super("#text"); this.textContent = String(text); this.nodeType = 3; }
}

globalThis.Node = StubNode;
globalThis.document = {
  body: new StubNode("body"),
  createElement: (tag) => new StubNode(tag),
  createTextNode: (text) => new StubText(text),
  getElementById: () => null,
  querySelector: () => null,
  querySelectorAll: () => [],
  addEventListener: () => {},
};
globalThis.window = { addEventListener: () => {} };

const { LABELS, t, hint, info } = await import("./zmf-labels.js");
const { statusLabel } = await import("./v2-api.js");

// 方案第四节逐条录入：键 → 统一中文。
const SECTION4 = [
  ["世界观", "系列"], ["系列", "系列"], ["series", "系列"],
  ["槽位", "第 N 格"], ["slot", "第 N 格"], ["slot_no", "第 N 格"],
  ["Spec", "出图单"], ["WallpaperSpec", "出图单"],
  ["编译", "生成提示词"], ["compile", "生成提示词"],
  ["candidate", "候选图"], ["候选", "候选图"],
  ["selected", "入选"], ["backup", "备选"], ["rejected", "淘汰"],
  ["triage_pass", "初筛通过"], ["快筛", "初筛通过"],
  ["unknown", "状态不明"], ["状态不明", "状态不明"],
  ["moss_base", "初稿"], ["krea2_refine", "精修"],
  ["style", "画风"], ["画风", "画风"],
  ["lamp", "光色"], ["色光", "光色"], ["color", "光色"], ["灯锁", "光色"],
  ["layout", "构图"], ["构图", "构图"],
  ["scene_family", "场景"], ["场景族", "场景"],
  ["subject", "主体"], ["主体", "主体"],
  ["legacy_recipe", "旧配方"], ["catalog_mode", "旧配方 / 新素材"],
  ["production", "可用"], ["review_pending", "待确认"],
  ["probe", "试验"], ["retired", "停用"],
  ["legacy", "全部旧素材"], ["v3", "精选素材"], ["参考库", "只看不用"],
  ["adopted", "已采纳"],
  ["clip", "片段"], ["cut_sheet", "分镜表"],
  ["FTS5", "搜索"],
  ["MOCK", "演示数据"],
  ["对照模式", "新旧对比实验"], ["A 臂", "旧配方组"], ["B 臂", "新素材组"],
  ["节点", "步骤 / 流程"], ["graph_json", "步骤 / 流程"],
  ["锁入当前世界观", "用到当前系列"],
  ["Token 占比", "提示词各部分占比"],
  ["配额单", "明晚跑什么"],
];

const EXTRA_STATUS = [
  ["planned", "待生成提示词"], ["compiled", "提示词已生成"],
  ["submitting", "提交中"], ["submitted", "已提交"],
  ["running", "运行中"], ["succeeded", "成功"], ["failed", "失败"],
  ["frozen", "已冻结"], ["pending", "待审"],
  ["accept", "入选"], ["reject", "淘汰"], ["hold", "加审"],
  ["accepted", "已验收"], ["draft", "草稿"], ["published", "已登记"],
];

// 段3 整合补键：五轨别名词 + 封面/收尾/方图（只加，不改原有断言）。
const INTEGRATION_KEYS = [
  ["composition", "构图"], ["light", "光色"], ["environment", "场景"],
  ["background", "场景 / 背景"], ["封面", "封面"], ["收尾", "收尾"], ["方图", "方图"],
];

test("第四节词典逐条在册，中文与方案一致", () => {
  for (const [key, zh] of SECTION4) {
    assert.ok(LABELS[key], `缺少词典键：${key}`);
    assert.equal(LABELS[key].zh, zh, `词典 ${key} 中文不符：${LABELS[key].zh}`);
  }
});

test("流程状态词在册，中文与方案一致", () => {
  for (const [key, zh] of EXTRA_STATUS) {
    assert.ok(LABELS[key], `缺少状态键：${key}`);
    assert.equal(LABELS[key].zh, zh, `状态 ${key} 中文不符：${LABELS[key].zh}`);
  }
});

test("段3 整合补键在册，中文与口径一致", () => {
  for (const [key, zh] of INTEGRATION_KEYS) {
    assert.ok(LABELS[key], `缺少整合补键：${key}`);
    assert.equal(LABELS[key].zh, zh, `词典 ${key} 中文不符：${LABELS[key].zh}`);
  }
});

// FIX2 接线补键：素材库版本横幅 + 配额改数（只加，不改原有断言）。
const NEW_UI_KEYS = [
  ["素材库未启用版本", "素材库还没有启用版本，启用后才能出图"],
  ["当前启用版本", "当前启用"],
  ["该类素材暂时读不到", "该类素材暂时读不到，稍后再试"],
  ["启用这个版本", "启用这个版本"],
  ["已手动改", "已手动改"],
  ["改为这个数", "改为这个数"],
  ["计划已冻结", "计划已冻结，先去夜跑页取消冻结"],
  ["去夜跑页", "去夜跑页"],
];

test("FIX2 接线补键在册，中文与口径一致", () => {
  for (const [key, zh] of NEW_UI_KEYS) {
    assert.ok(LABELS[key], `缺少 FIX2 补键：${key}`);
    assert.equal(LABELS[key].zh, zh, `词典 ${key} 中文不符：${LABELS[key].zh}`);
  }
});

test("S1–S6 中文决定与方案完全一致", () => {
  assert.equal(LABELS.S1.zh, "这格够了");
  assert.equal(LABELS.S2.zh, "缺备用，补 2 张");
  assert.equal(LABELS.S3.zh, "候选不够或还没审，补 3 张");
  assert.equal(LABELS.S4.zh, "12 张全淘汰，题目要改");
  assert.equal(LABELS.S5.zh, "跑偏了，画风光色要重定");
  assert.equal(LABELS.S6.zh, "入选了但不适合做动态");
});

test("t() 命中返回中文；未知键回退原键本身，不抛错、不返回 undefined", () => {
  assert.equal(t("selected"), "入选");
  assert.equal(t("backup"), "备选");
  const missing = "some_unknown_status";
  assert.equal(t(missing), missing);
  assert.notEqual(t(missing), undefined);
  assert.equal(t(null), "");
});

test("hint() 返回说明，无说明返回空串", () => {
  assert.equal(hint("selected"), "你认定可以做主图");
  assert.equal(hint("planned"), "");
  assert.equal(hint("nope"), "");
});

test("info() 产出 ⓘ 且 title 带悬停说明", () => {
  const node = info("selected");
  assert.equal(node.textContent, "ⓘ");
  assert.equal(node.getAttribute("title"), "你认定可以做主图");
  assert.equal(node.getAttribute("data-label"), "selected");
});

test("statusLabel 经词典输出纯中文，与 t() 一致", () => {
  for (const key of ["selected", "backup", "rejected", "unknown", "probe", "production", "review_pending", "retired"]) {
    assert.equal(statusLabel(key), t(key), `statusLabel(${key}) 未走词典`);
    assert.equal(statusLabel(key).includes(" · "), false, `statusLabel(${key}) 仍含英文分隔格式`);
  }
});

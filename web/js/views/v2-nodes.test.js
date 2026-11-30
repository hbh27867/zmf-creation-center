import assert from "node:assert/strict";
import test from "node:test";
import { describeEdge, isFreeTextKey, validateGraphJSON } from "./v2-nodes.js";

const graph = () => ({ nodes: [
  { id: "r", type: "recipe", params: { series_id: "S" } },
  { id: "q", type: "quota", params: { quota: 2 } },
], edges: [{ from: "r", to: "q", type: "flow" }] });

test("节点图拒绝任意层级 text/prompt 字段（含驼峰）", () => {
  for (const key of ["text", "prompt", "meta_text", "scene_prompt", "promptText", "freeText"]) {
    const value = graph();
    value.nodes[1].params[key] = "free";
    assert.throws(() => validateGraphJSON(value), /禁止自由文本/);
  }
  assert.throws(() => validateGraphJSON({ ...graph(), prompt: "free" }), /禁止自由文本/);
  assert.throws(() => validateGraphJSON({ ...graph(), nodes: [], nested: [{ notes: [{ captionText: "free" }] }] }), /禁止自由文本/);
  assert.equal(isFreeTextKey("quota"), false);
  assert.equal(isFreeTextKey("Series_ID"), false);
});

test("节点图校验白名单、参数、flow 与方向", () => {
  assert.equal(validateGraphJSON(graph()).nodes.length, 2);
  const badType = graph(); badType.nodes[0].type = "free_canvas";
  assert.throws(() => validateGraphJSON(badType), /白名单/);
  const badParam = graph(); badParam.nodes[0].params.text = "free";
  assert.throws(() => validateGraphJSON(badParam), /禁止自由文本/);
  const reverse = graph(); reverse.edges[0] = { from: "q", to: "r", type: "flow" };
  assert.throws(() => validateGraphJSON(reverse), /flow/);
  const wrongEdge = graph(); wrongEdge.edges[0].type = "prompt";
  assert.throws(() => validateGraphJSON(wrongEdge), /flow/);
});

test("重复连线、超长 ID、非法配额与列表被拒", () => {
  const dup = graph(); dup.edges.push({ from: "r", to: "q", type: "flow" });
  assert.throws(() => validateGraphJSON(dup), /只能连一条线/);
  const longID = graph(); longID.nodes[0].params.series_id = "S".repeat(81);
  assert.throws(() => validateGraphJSON(longID), /80 字符/);
  const sentence = graph(); sentence.nodes.push({ id: "rot", type: "rotation", params: { subject_ids: ["雪".repeat(81)] } });
  assert.throws(() => validateGraphJSON(sentence), /ID 字符串数组/);
  const quota = graph(); quota.nodes[1].params.quota = 2.5;
  assert.throws(() => validateGraphJSON(quota), /配额/);
  const quotaHigh = graph(); quotaHigh.nodes[1].params.quota = 361;
  assert.throws(() => validateGraphJSON(quotaHigh), /配额/);
  const badList = graph(); badList.nodes.push({ id: "c", type: "compile", params: { spec_ids: ["ok", ""] } });
  assert.throws(() => validateGraphJSON(badList), /ID 字符串数组/);
  assert.throws(() => validateGraphJSON(null), /对象/);
});

test("连线说明直接读服务端预览，未预览时标注待预览", () => {
  const edge = { from: "r", to: "q" };
  assert.equal(describeEdge(edge, null), "r → q · flow · 数量待预览");
  const preview = { edges: [{ from: "r", to: "q", spec_count: 3, unique_count: 2, output_count: 6, materialized: false }, { from: "c", to: "n", spec_count: 3, unique_count: 2, output_count: 6, materialized: true }] };
  assert.equal(describeEdge(edge, preview), "r → q · flow · Spec 3 / 去重 2 · 输出 6 · 估算");
  assert.equal(describeEdge({ from: "c", to: "n" }, preview), "c → n · flow · Spec 3 / 去重 2 · 输出 6");
});

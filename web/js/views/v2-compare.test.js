import assert from "node:assert/strict";
import test from "node:test";
import { compareSummary, runStyleCompare, validateStyleSelection } from "./v2-compare.js";

const compiled = { prompt: "compiled", prompt_chars: 8 };
const result = { mock_only: true, generated: false, scope: "probe", items: [
  { style_id: "A", scope: "probe", status: "mock", provider_called: false, compiled },
  { style_id: "B", scope: "probe", status: "mock", provider_called: false, compiled },
] };

test("同 Spec 对比只接受 2–4 个去重 style_id", () => {
  assert.deepEqual(validateStyleSelection([" A ", "B", "A"]), ["A", "B"]);
  for (const values of [[], ["A"], ["A", "A"], ["A", "B", "C", "D", "E"]]) assert.throws(() => validateStyleSelection(values));
});

test("对比仅 POST 编译接口，并验证 probe/mock 不调用 provider", async () => {
  const calls = [];
  const spec = { style_id: "source", hero_subject: "same" };
  const items = await runStyleCompare(async (...args) => { calls.push(args); return result; }, spec, ["A", "B"]);
  assert.equal(items.length, 2);
  assert.deepEqual(calls, [["POST", "/api/zmf/compare", { spec, style_ids: ["A", "B"] }]]);
  assert.equal(calls.some(([, path]) => path !== "/api/zmf/compare"), false);
});

test("非 mock、production 或调用 provider 的对比结果被拒绝", async () => {
  const client = async () => ({ ...result, mock_only: false });
  await assert.rejects(runStyleCompare(client, {}, ["A", "B"]), /probe\/mock/);
  const production = async () => ({ ...result, items: result.items.map((item) => ({ ...item, scope: "production" })) });
  await assert.rejects(runStyleCompare(production, {}, ["A", "B"]), /合同/);
  const provider = async () => ({ ...result, items: result.items.map((item) => ({ ...item, provider_called: true })) });
  await assert.rejects(runStyleCompare(provider, {}, ["A", "B"]), /合同/);
});

test("并排摘要以第一个风格为基准，只读展示字数差与占比", () => {
  const items = [
    { style_id: "A", compiled: { prompt_chars: 100, ratios: { subject: 0.3, background: 0.25 } } },
    { style_id: "B", compiled: { prompt_chars: 120, ratios: { subject: 0.2, background: "x" } } },
    { style_id: "C" },
  ];
  const summary = compareSummary(items);
  assert.deepEqual(summary.map((row) => row.style_id), ["A", "B", "C"]);
  assert.deepEqual(summary.map((row) => row.delta_chars), [0, 20, -100]);
  assert.deepEqual(summary[0].ratios, { subject: 0.3, background: 0.25 });
  assert.deepEqual(summary[1].ratios, { subject: 0.2, background: 0 });
  assert.deepEqual(summary[2].ratios, {});
  assert.deepEqual(compareSummary([]), []);
});

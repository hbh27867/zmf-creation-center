import test from "node:test";
import assert from "node:assert/strict";
import { createV2MockStore } from "./v2-api.js";

const SPEC = { hero_subject: "白衣剑客", hero_action: "立于城楼", hero_relation: "none", visual_hook: "灯火", layout_id: "ZL-004", style_id: "ZM-R2-L", color_id: "C-40", supporting_environment: ["远山"], seed: 7 };
const HASH = "a".repeat(64);

test("mock compile returns a five-segment audit and never a free prompt", async () => {
  const api = createV2MockStore();
  const compiled = await api.request("POST", "/api/zmf/compile", { spec: SPEC, modelProfileHash: HASH, outputMode: "natural" });
  assert.equal(compiled.output_mode, "natural");
  assert.equal(compiled.spec.model_profile_hash, HASH);
  assert.deepEqual(Object.keys(compiled.segment_chars).sort(), ["composition", "environment", "light", "style", "subject"]);
  assert.equal(compiled.segment_chars.subject, [..."白衣剑客，立于城楼"].length);
  assert.ok(Math.abs(Object.values(compiled.ratios).reduce((a, b) => a + b, 0) - 1) < 1e-9);
  assert.equal(compiled.mock, true);
  await assert.rejects(api.request("POST", "/api/zmf/compile", { spec: SPEC, modelProfileHash: HASH, outputMode: "bbox-x" }), (error) => error.status === 400);
  await assert.rejects(api.request("POST", "/api/zmf/compile", { spec: SPEC, outputMode: "natural" }), (error) => error.status === 400);
});

test("mock tasks require generate=true and a non-negative seed, and return a queued task", async () => {
  const api = createV2MockStore();
  await assert.rejects(api.request("POST", "/api/zmf/tasks", { spec: SPEC, modelProfileHash: HASH, outputMode: "natural", seed: 1 }), (error) => error.status === 409);
  await assert.rejects(api.request("POST", "/api/zmf/tasks", { spec: SPEC, modelProfileHash: HASH, outputMode: "natural", seed: -1, generate: true }), (error) => error.status === 400);
  const task = await api.request("POST", "/api/zmf/tasks", { spec: SPEC, modelProfileHash: HASH, outputMode: "natural", seed: 42, generate: true });
  assert.equal(task.status, "queued");
  assert.ok(task.taskId && task.runId);
  assert.equal(task.compiled.spec.seed, 42);
});

test("mock attribution is an empty segment list, not a missing route", async () => {
  const result = await createV2MockStore().request("GET", "/api/zmf/attribution");
  assert.deepEqual(result, { segments: [] });
});

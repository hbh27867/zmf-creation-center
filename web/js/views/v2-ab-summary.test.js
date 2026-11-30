import assert from "node:assert/strict";
import test from "node:test";
import { abHashClass, buildAbSummary } from "./v2-ab-summary.js";

const response = (legacyHash, v3Hash) => ({
  merged: false,
  segments: {
    [`legacy_recipe|${legacyHash}`]: { verdicts: { selected: 3, backup: 2, rejected: 4, null: 1, total: 10 }, reject_reasons: { "重复": 3, "主体太小": 1 } },
    [`v3|${v3Hash}`]: { verdicts: { selected: 5, backup: 1, rejected: 2, null: 0, total: 8 }, reject_reasons: { "背景抢主体": 2 } },
  },
});

test("A/B 分段保留各自分母并给出 selected/backup/rejected/null/total 与已填槽位", () => {
  const summary = buildAbSummary(response("hash-same", "hash-same"));
  assert.equal(summary.merged, false);
  assert.equal(summary.conflict, false);
  const legacy = summary.segments.find((row) => row.mode === "legacy_recipe");
  const v3 = summary.segments.find((row) => row.mode === "v3");
  assert.deepEqual(legacy.verdicts, { selected: 3, backup: 2, rejected: 4, null: 1, total: 10 });
  assert.equal(legacy.filled, 3);
  assert.equal(legacy.rejectReasons["重复"], 3);
  assert.equal(v3.verdicts.total, 8);
  assert.equal(v3.filled, 5);
});

test("两臂 workflow_template_sha256 不一致时对应元素带标红 class", () => {
  const summary = buildAbSummary(response("hash-legacy", "hash-v3"));
  assert.equal(summary.conflict, true);
  assert.deepEqual(summary.legacyHashes, ["hash-legacy"]);
  assert.deepEqual(summary.v3Hashes, ["hash-v3"]);
  assert.equal(summary.badges.length, 2);
  for (const badge of summary.badges) {
    assert.equal(badge.conflict, true);
    assert.match(abHashClass(badge.conflict), /is-conflict/);
  }
  assert.equal(abHashClass(false).includes("is-conflict"), false);
});

test("哈希一致时不加标红 class", () => {
  const summary = buildAbSummary(response("hash-same", "hash-same"));
  assert.equal(summary.badges.every((badge) => badge.conflict === false), true);
  assert.equal(summary.badges.every((badge) => !abHashClass(badge.conflict).includes("is-conflict")), true);
});

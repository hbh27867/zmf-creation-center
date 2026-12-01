import assert from "node:assert/strict";
import test from "node:test";
import {
  PLATFORMS,
  V2_MOCK_KEY,
  createV2Api,
  createV2MockStore,
  isUnknownStatus,
  mockArt,
} from "./v2-api.js";

class MemoryStorage {
  values = new Map();
  getItem(key) { return this.values.get(key) ?? null; }
  setItem(key, value) { this.values.set(key, String(value)); }
  removeItem(key) { this.values.delete(key); }
}

function setup() {
  const storage = new MemoryStorage();
  const store = createV2MockStore({ storage });
  const calls = [];
  const client = async (method, path, body) => {
    calls.push({ method, path, body });
    return { from: "real" };
  };
  const api = createV2Api({ mockStore: store, client });
  return { storage, store, api, calls };
}

async function detail(api, id = "series-1") {
  return api.request("GET", `/api/zmf/series/${id}`);
}

function reviewBody(candidate, patch = {}) {
  return {
    slot_id: candidate.slot_id,
    candidate_id: candidate.id,
    triage_pass: candidate.triage_pass,
    series_check: candidate.series_check,
    motion_check: candidate.motion_check,
    consistency: candidate.consistency,
    motion: candidate.motion,
    ...patch,
  };
}

async function rejectsWith(promise, status, code) {
  await assert.rejects(promise, (error) => {
    assert.equal(error.status, status);
    if (code) assert.equal(error.code, code);
    return true;
  });
}

test("mock/real 开关集中且 real 请求直达现有客户端", async () => {
  const { api, calls } = setup();
  assert.equal(api.mode, "mock");
  assert.equal((await api.request("GET", "/api/zmf/series")).items.length, 2);
  assert.equal(calls.length, 0);
  assert.equal(api.setMode("real"), "real");
  assert.deepEqual(await api.request("POST", "/custom", { a: 1 }), { from: "real" });
  assert.deepEqual(calls, [{ method: "POST", path: "/custom", body: { a: 1 } }]);
  assert.equal(api.setMode("mock"), "mock");
});

test("创建世界观恰好生成 1–15 槽位，参考图进入每个 Spec 并可持久化", async () => {
  const { api, storage } = setup();
  const reference_images = ["data:image/png;base64,one", "data:image/png;base64,two"];
  const created = await api.request("POST", "/api/zmf/series", {
    name: "测试系列", world: "雨夜书房", style: "绢本", color: "黛青", light: "柔光",
    scene_family: "城镇", costume: "圆领袍", locks: { style: true }, reference_images,
  });
  assert.equal(created.slots.length, 15);
  assert.deepEqual(created.slots.map((s) => s.slot_no), Array.from({ length: 15 }, (_, i) => i + 1));
  assert.equal(new Set(created.slots.map((s) => s.id)).size, 15);
  assert.ok(created.slots.every((s) => JSON.stringify(s.reference_images) === JSON.stringify(reference_images)));
  const reloaded = createV2MockStore({ storage });
  const list = await reloaded.request("GET", "/api/zmf/series");
  assert.equal(list.items.length, 3);
  assert.equal(list.items.find((s) => s.name === "测试系列").slot_count, 15);
  assert.ok(storage.getItem(V2_MOCK_KEY));
});

test("锁字段拒绝槽位覆盖，未锁字段可编辑", async () => {
  const { api } = setup();
  const { slots } = await detail(api);
  const slot = slots[0];
  await rejectsWith(api.request("PATCH", `/api/zmf/series/series-1/slots/${slot.id}`, { style: "覆盖" }), 422, "E_FIELD_LOCKED");
  const updated = await api.request("PATCH", `/api/zmf/series/series-1/slots/${slot.id}`, { scene_family: "测试场景", reference_images: ["data:image/png;base64,ref"] });
  assert.equal(updated.slot.scene_family, "测试场景");
  assert.deepEqual(updated.slot.reference_images, ["data:image/png;base64,ref"]);
});

test("晨审拒绝非法四态与不完整九维", async () => {
  const { api } = setup();
  const { slots } = await detail(api);
  const candidate = slots[0].candidates[0];
  const path = "/api/zmf/series/series-1/review";
  await rejectsWith(api.request("POST", path, reviewBody(candidate, { triage_pass: "done" })), 422, "E_TRIAGE_STATE");
  await rejectsWith(api.request("POST", path, reviewBody(candidate, { consistency: { style: "pass" } })), 422, "E_REVIEW_CHECKS");
  await rejectsWith(api.request("POST", path, reviewBody(candidate, { motion_check: "maybe" })), 422, "E_REVIEW_CHECKS");
});

test("人工主选在可动性失败时自动降级为 backup", async () => {
  const { api } = setup();
  const { slots } = await detail(api);
  const candidate = slots[0].candidates[0];
  assert.equal(candidate.selected, true);
  const result = await api.request("POST", "/api/zmf/series/series-1/review", reviewBody(candidate, { motion_check: "fail" }));
  assert.equal(result.auto_degraded.reason, "motion_risk");
  assert.equal(result.candidate.selected, false);
  assert.equal(result.candidate.role, "backup");
  assert.equal(result.candidate.motion_risk, true);
  assert.ok(result.slot.candidates.every((c) => !c.selected));
});

test("人工主选在系列一致性失败时自动降级", async () => {
  const { api } = setup();
  const { slots } = await detail(api);
  const candidate = slots[0].candidates[0];
  const result = await api.request("POST", "/api/zmf/series/series-1/review", reviewBody(candidate, { series_check: "fail" }));
  assert.equal(result.auto_degraded.reason, "series_mismatch");
  assert.equal(result.candidate.selected, false);
  assert.equal(result.candidate.series_mismatch, true);
});

test("九项全过且快筛通过时才接受人工主选", async () => {
  const { api } = setup();
  const { slots } = await detail(api);
  const candidate = slots[0].candidates[1];
  const result = await api.request("POST", "/api/zmf/series/series-1/review", reviewBody(candidate, {
    triage_pass: "accept", series_check: "pass", motion_check: "pass", selected: true,
  }));
  assert.equal(result.candidate.selected, true);
  assert.equal(result.slot.candidates.filter((c) => c.selected).length, 1);
});

test("配额正确给出 S1、S2、S4、S5、S6", async () => {
  const { api, storage } = setup();
  let current = await detail(api);
  assert.equal(current.slots[0].quota.decision, "S1");
  assert.equal(current.slots[3].quota.decision, "S5");
  assert.equal(current.slots[5].quota.decision, "S3");

  const backup = current.slots[0].candidates.find((c) => c.role === "backup");
  await api.request("POST", "/api/zmf/series/series-1/review", reviewBody(backup, { triage_pass: "reject" }));
  current = await detail(api);
  assert.equal(current.slots[0].quota.decision, "S2");
  assert.equal(current.slots[0].quota.quota, 2);

  const created = await api.request("POST", "/api/zmf/series", { name: "动险系列" });
  current = await detail(api, created.series.id);
  assert.equal(current.slots[3].quota.decision, "S5");

  let state = JSON.parse(storage.getItem(V2_MOCK_KEY));
  const motionSlot = state.slots.find((s) => s.series_id === "series-1" && s.slot_no === 4);
  motionSlot.candidates = [{ ...motionSlot.candidates[0], selected: false, role: "candidate", series_mismatch: false, motion_risk: true }];
  storage.setItem(V2_MOCK_KEY, JSON.stringify(state));
  const s6Store = createV2MockStore({ storage });
  const s6 = await s6Store.request("GET", "/api/zmf/series/series-1");
  assert.equal(s6.slots[3].quota.decision, "S6");

  state = JSON.parse(storage.getItem(V2_MOCK_KEY));
  const slot = state.slots.find((s) => s.series_id === "series-1" && s.slot_no === 4);
  slot.candidates = Array.from({ length: 12 }, (_, i) => ({
    ...slot.candidates[0], id: `quota-test-${i}`, selected: false, role: "candidate",
    motion_risk: false, series_mismatch: false,
  }));
  storage.setItem(V2_MOCK_KEY, JSON.stringify(state));
  const s4Store = createV2MockStore({ storage });
  const s4 = await s4Store.request("GET", "/api/zmf/series/series-1");
  assert.equal(s4.slots[3].quota.decision, "S4");
  assert.equal(s4.slots[3].quota.quota, 0);
});

test("组装换序保持 15 格，主备选不可相同", async () => {
  const { api } = setup();
  const current = await detail(api);
  const order = [...current.slots].reverse().map((s) => s.id);
  const primary = current.slots[0].candidates[1];
  const backup = current.slots[0].candidates[2];
  const payload = {
    slot_order: order,
    primary_by_slot: { [current.slots[0].id]: primary.id },
    backup_by_slot: { [current.slots[0].id]: backup.id },
  };
  const result = await api.request("POST", "/api/zmf/series/series-1/assemble", payload);
  assert.deepEqual(result.slots.map((s) => s.id), order);
  assert.equal(result.slots[0].slot_no, 1);
  assert.equal(result.slots[14].slot_no, 15);
  assert.equal(result.slots[14].candidates.find((c) => c.id === primary.id).selected, true);
  assert.equal(result.slots[14].candidates.find((c) => c.id === backup.id).role, "backup");
  await rejectsWith(api.request("POST", "/api/zmf/series/series-1/assemble", { ...payload, slot_order: order.slice(1) }), 422, "E_SLOT_ORDER");
  await rejectsWith(api.request("POST", "/api/zmf/series/series-1/assemble", { ...payload, backup_by_slot: { [current.slots[0].id]: primary.id } }), 422, "E_BACKUP_CANDIDATE");
});

test("批量竖版输出 720×1280 与上 15% / 下 20% 安全区", async () => {
  const { api } = setup();
  const current = await detail(api);
  const result = await api.request("POST", "/api/zmf/series/series-1/variants/portrait", { slot_ids: current.slots.map((s) => s.id) });
  assert.equal(result.variants.length, 15);
  for (const variant of result.variants) {
    assert.equal(variant.orientation, "portrait");
    assert.equal(variant.width, 720);
    assert.equal(variant.height, 1280);
    assert.equal(variant.subject_position, "center_upper");
    assert.deepEqual(variant.safe_area, { top_percent: 15, bottom_percent: 20 });
    assert.ok(variant.image.startsWith("data:image/svg+xml"));
  }
  assert.ok(mockArt(4, true).includes("height%3D%221280%22"));
});

test("夜跑必须先冻结，重复冻结 409，重复启动幂等", async () => {
  const { api } = setup();
  await rejectsWith(api.request("POST", "/api/zmf/nightrun/plans/night-1/start"), 409);
  const frozen = await api.request("POST", "/api/zmf/nightrun/plans/night-1/freeze");
  assert.equal(frozen.plan.frozen, true);
  assert.equal(frozen.plan.status, "frozen");
  assert.ok(frozen.plan.items.every((i) => i.status === "compiled" && i.spec_hash));
  await rejectsWith(api.request("POST", "/api/zmf/nightrun/plans/night-1/freeze"), 409);
  const started = await api.request("POST", "/api/zmf/nightrun/plans/night-1/start");
  assert.equal(started.plan.status, "running");
  const repeated = await api.request("POST", "/api/zmf/nightrun/plans/night-1/start");
  assert.equal(repeated.idempotent, true);
  assert.equal(repeated.plan.items.length, 15);
});

test("夜跑预算边界与 70/30 分配", async () => {
  const { api } = setup();
  await rejectsWith(api.request("POST", "/api/zmf/nightrun/plans", { series_id: "series-1", budget: 407 }), 422, "E_BUDGET");
  const result = await api.request("POST", "/api/zmf/nightrun/plans", { series_id: "series-1", name: "边界计划", budget: 75 });
  assert.equal(result.plan.main_budget, 52);
  assert.equal(result.plan.backup_budget, 23);
  assert.equal(result.plan.main_budget + result.plan.backup_budget, 75);
  assert.equal(result.plan.items.length, 15);
});

test("unknown 禁止重试，对账只回写候选且不自动 selected", async () => {
  const { api } = setup();
  const item = (await api.request("GET", "/api/zmf/nightrun/plans/night-2")).plan.items.find((i) => i.status === "unknown");
  const before = (await detail(api, "series-2")).slots.find((s) => s.id === item.slot_id);
  await rejectsWith(api.request("POST", `/api/zmf/nightrun/items/${item.id}/retry`), 409);
  const result = await api.request("POST", `/api/zmf/nightrun/items/${item.id}/reconcile`);
  assert.equal(result.item.status, "succeeded");
  const after = (await detail(api, "series-2")).slots.find((s) => s.id === item.slot_id);
  assert.equal(after.candidates.length, before.candidates.length + 1);
  const written = after.candidates.find((c) => c.source_run_id === item.id);
  assert.equal(written.selected, false);
  assert.equal(written.triage_pass, "pending");
});

test("confirmed failed 才允许显式重试并保留 attempt", async () => {
  const { api } = setup();
  const item = (await api.request("GET", "/api/zmf/nightrun/plans/night-2")).plan.items.find((i) => i.status === "failed");
  const result = await api.request("POST", `/api/zmf/nightrun/items/${item.id}/retry`);
  assert.equal(result.item.status, "compiled");
  assert.equal(result.item.attempt, item.attempt + 1);
  await rejectsWith(api.request("POST", `/api/zmf/nightrun/items/${item.id}/retry`), 409);
});

test("H3 仅支持 768P/2K、禁自由 prompt、unknown 只查询", async () => {
  const { api } = setup();
  const { slots } = await detail(api);
  const base = { series_id: "series-1", slot_id: slots[0].id, resolution: "1080p" };
  await rejectsWith(api.request("POST", "/api/zmf/h3/clips", base), 422, "E_H3_RESOLUTION");
  await rejectsWith(api.request("POST", "/api/zmf/h3/clips", { ...base, resolution: "2k", prompt: "自由拼接" }), 422, "E_H3_TEMPLATE");
  await rejectsWith(api.request("POST", "/api/zmf/h3/clips", { series_id: "series-1", slot_id: slots[0].id, resolution: "2k", retry_of: "clip-4" }), 409);
  const refreshed = await api.request("POST", "/api/zmf/h3/clips/clip-4/refresh");
  assert.equal(refreshed.clip.status, "unknown");
  await rejectsWith(api.request("POST", "/api/zmf/h3/clips/clip-2/verdict", { verdict: "accepted" }), 409);
  const accepted = await api.request("POST", "/api/zmf/h3/clips/clip-1/verdict", { verdict: "accepted" });
  assert.equal(accepted.clip.verdict, "accepted");
});

test("cut_sheet 恰好 15 镜头、60 秒且仅关联已验收片段", async () => {
  const { api } = setup();
  await api.request("POST", "/api/zmf/h3/clips/clip-1/verdict", { verdict: "accepted" });
  const result = await api.request("POST", "/api/zmf/series/series-1/cut-sheet");
  assert.equal(result.cut_sheet.shots.length, 15);
  assert.equal(result.cut_sheet.total_duration_sec, 60);
  assert.equal(result.cut_sheet.fps, 24);
  assert.equal(result.cut_sheet.shots[0].start_sec, 0);
  assert.equal(result.cut_sheet.shots[14].end_sec, 60);
  assert.equal(result.cut_sheet.shots.filter((s) => s.status === "accepted").length, 1);
  assert.equal(result.cut_sheet.shots[0].clip_id, "clip-1");
});

test("FIX2：真实适配器四组接口 URL / method / 请求体正确", async () => {
  const { api, calls } = setup();
  api.setMode("real");
  await api.catalogTrack("lamp");
  await api.planSummary("plan-xxx");
  await api.patchSlotQuota("series-1", 3, { need: 2, reason: "补足首镜候选数量" });
  await api.catalogActiveVersion();
  await api.setCatalogActiveVersion({ version: "v3-test", reason: "夜间评审后启用当前清洗版本" });

  const trackCall = calls.find((call) => call.path === "/api/zmf/catalog/lamp");
  assert.equal(trackCall.method, "GET");
  const summaryCall = calls.find((call) => call.path === "/api/zmf/nightrun/plans/plan-xxx/summary");
  assert.equal(summaryCall.method, "GET");
  const quotaCall = calls.find((call) => /^\/api\/zmf\/quota\//.test(call.path));
  assert.equal(quotaCall.method, "PATCH");
  assert.equal(quotaCall.path, "/api/zmf/quota/series-1/slots/3");
  assert.deepEqual(quotaCall.body, { need: 2, reason: "补足首镜候选数量" });
  const activeGet = calls.find((call) => call.method === "GET" && call.path === "/api/zmf/catalog/active-version");
  assert.ok(activeGet, "active-version GET 已发出");
  const activePost = calls.find((call) => call.method === "POST" && call.path === "/api/zmf/catalog/active-version");
  assert.deepEqual(activePost.body, { version: "v3-test", reason: "夜间评审后启用当前清洗版本" });
});

test("FIX2：配额冻结 409 映射为 code=frozen", async () => {
  const thrown = Object.assign(new Error("plan_frozen"), { status: 409, code: "plan_frozen" });
  const store = createV2MockStore({ storage: new MemoryStorage() });
  const api = createV2Api({ mockStore: store, client: async () => { throw thrown; } });
  api.setMode("real");
  await assert.rejects(api.patchSlotQuota("series-x", 1, { need: 2, reason: "补足首镜候选数量" }), (error) => {
    assert.equal(error.status, 409);
    assert.equal(error.code, "frozen");
    return true;
  });
});

test("FIX2：mock 计划汇总固定数字，冻结计划改配额抛 frozen，版本启用链路闭环", async () => {
  const { api } = setup();
  const summary = await api.planSummary("night-2");
  assert.equal(summary.selected, 3);
  assert.equal(summary.backup, 1);
  assert.equal(summary.rejected, 2);
  assert.deepEqual(summary.top_reject_reasons.map((entry) => entry.reason), ["主体太小", "构图普通"]);

  await rejectsWith(api.patchSlotQuota("series-2", 1, { need: 2, reason: "补足首镜候选数量" }), 409, "frozen");

  const active = await api.catalogActiveVersion();
  assert.equal(active.version, null);
  assert.equal(active.available.length, 3);
  const posted = await api.setCatalogActiveVersion({ version: "v3-test", reason: "夜间评审后启用当前清洗版本" });
  assert.equal(posted.active_version, "v3-test");
  assert.equal((await api.catalogActiveVersion()).version, "v3-test");

  await rejectsWith(api.catalogTrack("bogus-track"), 404, "unknown_v3_track");
});

test("四平台手动登记与 series 汇总一致", async () => {
  const { api } = setup();
  for (const platform of PLATFORMS) {
    await api.request("POST", "/api/zmf/publish", { series_id: "series-1", platform, title: `${platform} 登记`, status: "published" });
  }
  await api.request("POST", "/api/zmf/publish", { series_id: "series-1", platform: "douyin", title: "状态不明", status: "unknown" });
  const result = await api.request("GET", "/api/zmf/publish");
  const summary = result.summary.find((s) => s.series_id === "series-1");
  assert.equal(summary.published_count, 6);
  assert.deepEqual(new Set(summary.published_platforms), new Set(PLATFORMS));
  assert.equal(result.items[0].status, "unknown");
  assert.equal(isUnknownStatus(result.items[0].status), true);
  await rejectsWith(api.request("POST", "/api/zmf/publish", { series_id: "series-1", platform: "other", title: "非法平台" }), 422, "E_PLATFORM");
});

import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import { createV2MockStore, createV2RealStore, V2_GROUP_HARD_LIMIT, V2_IMAGE_HARD_LIMIT, V2_MOCK_KEY } from "./v2-api.js";

const canonical = (value) => Array.isArray(value) ? `[${value.map(canonical).join(",")}]` : (value && typeof value === "object" ? `{${Object.keys(value).sort().map((key) => `${JSON.stringify(key)}:${canonical(value[key])}`).join(",")}}` : JSON.stringify(value));
const specHash = (value) => createHash("sha256").update(canonical(value), "utf8").digest("hex");

function nightItem(overrides = {}) {
  const spec = { series_id: "series_groups", slot_id: "slot_1", slot_no: 1 };
  return {
    series_id: "series_groups", slot_id: "slot_1", decision_id: "decision_1", quota: 1,
    seed: 7, spec_hash: specHash(spec),
    generate_request: { spec, seed: 7, items: [{ theme: "镜头 1" }] },
    ...overrides,
  };
}

function realClient() {
  const calls = [];
  const client = async (method, path, body) => {
    calls.push({ method, path, body });
    if (method === "POST" && path === "/api/zmf/nightrun/plans") {
      const expanded = body.quota_unit === "group"
        ? body.items.flatMap((item) => Array.from({ length: item.quota }, (_, index) => ({ ...item, quota: 1, id: `${item.slot_id}-${index}` })))
        : body.items;
      return {
        id: "night_groups", status: "planned", budget: body.budget, quota_unit: body.quota_unit,
        items: expanded.map((item) => ({ ...item, id: item.id || `item-${item.slot_id}`, plan_id: "night_groups", state: "planned", submit_attempts: 0, candidate_count: body.quota_unit === "group" ? 1 : item.quota })),
      };
    }
    throw new Error(`Unexpected call ${method} ${path}`);
  };
  return { calls, client, store: createV2RealStore({ client }) };
}

async function rejectsWith(promise, status, code) {
  await assert.rejects(promise, (error) => {
    assert.equal(error.status, status);
    if (code) assert.equal(error.code, code);
    return true;
  });
}

class MemoryStorage {
  values = new Map();
  getItem(key) { return this.values.get(key) ?? null; }
  setItem(key, value) { this.values.set(key, String(value)); }
}

test("group plans accept the 360 budget/total boundary and send quota_unit group", async () => {
  const { calls, store } = realClient();
  const result = await store.request("POST", "/api/zmf/nightrun/plans", {
    budget: V2_GROUP_HARD_LIMIT, quota_unit: "group", items: [nightItem({ quota: 360 })],
  });
  const post = calls[0];
  assert.equal(post.body.budget, 360);
  assert.equal(post.body.quota_unit, "group");
  assert.equal(post.body.items[0].quota, 360, "the backend expands the original slot quota");
  assert.equal(result.plan.quota_unit, "group");
  assert.equal(result.plan.hard_limit, 360);
  assert.equal(result.plan.items.length, 360);
  assert.ok(result.plan.items.every((item) => item.quota === 1 && item.candidate_count === 1));

  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 361, quota_unit: "group", items: [nightItem()] }), 422, "BUDGET_LIMIT");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 360, quota_unit: "group", items: [nightItem({ quota: 361 })] }), 422, "BUDGET_LIMIT");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 100, quota_unit: "group", items: [nightItem({ quota: 101 })] }), 422, "BUDGET_LIMIT");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, quota_unit: "image-group", items: [nightItem()] }), 422, "INVALID_QUOTA_UNIT");
  assert.equal(calls.length, 1, "boundary failures must not reach transport");
});

test("automatic group plans preserve each original slot quota for backend expansion", async () => {
  const calls = [];
  const slots = Array.from({ length: 15 }, (_, index) => ({ id: `slot_${index + 1}`, series_id: "series_groups", slot_no: index + 1, role: `镜头 ${index + 1}` }));
  const client = async (method, path, body) => {
    calls.push({ method, path, body });
    if (method === "GET" && path === "/api/zmf/series/series_groups") return { series: { id: "series_groups" }, slots };
    if (method === "GET" && path === "/api/zmf/series/series_groups/quota") return { plan: { items: slots.map((slot, index) => ({ series_id: "series_groups", slot_id: slot.id, decision: "filling", quota: index === 0 ? 2 : 1 })) } };
    if (method === "GET" && path.endsWith("/spec")) return { spec: { series_id: "series_groups", slot_id: path.split("/").at(-2), slot_no: 1 } };
    if (method === "POST" && path === "/api/zmf/nightrun/plans") return { id: "night_auto", status: "planned", budget: body.budget, quota_unit: "group", items: body.items.map((item) => ({ ...item, id: `item-${item.slot_id}`, state: "planned" })) };
    throw new Error(`Unexpected call ${method} ${path}`);
  };
  const store = createV2RealStore({ client });
  await store.request("POST", "/api/zmf/nightrun/plans", { series_id: "series_groups", budget: 20, quota_unit: "group" });
  const post = calls.find((call) => call.path === "/api/zmf/nightrun/plans");
  assert.equal(post.body.quota_unit, "group");
  assert.equal(post.body.items.length, 15);
  assert.equal(post.body.items[0].quota, 2);
  assert.ok(post.body.items.slice(1).every((item) => item.quota === 1));
  assert.equal(post.body.items.reduce((sum, item) => sum + item.quota, 0), 16);
});

test("historical image plans retain the 406 limit and old candidate semantics", async () => {
  const { store } = realClient();
  const created = await store.request("POST", "/api/zmf/nightrun/plans", {
    budget: V2_IMAGE_HARD_LIMIT, quota_unit: "image", items: [nightItem({ quota: 406 })],
  });
  assert.equal(created.plan.quota_unit, "image");
  assert.equal(created.plan.hard_limit, 406);
  assert.equal(created.plan.items.length, 1);
  assert.equal(created.plan.items[0].quota, 406);
  assert.equal(created.plan.items[0].candidate_count, 406);

  const historical = createV2RealStore({ client: async () => ({ id: "night_old", status: "frozen", budget: 406, items: [{ ...nightItem({ quota: 406 }), id: "old-item", state: "frozen", candidate_count: 406 }] }) });
  const loaded = await historical.request("GET", "/api/zmf/nightrun/plans/night_old");
  assert.equal(loaded.plan.quota_unit, "image", "missing units on old responses mean image");
  assert.equal(loaded.plan.hard_limit, 406);
  assert.equal(loaded.plan.items[0].candidate_count, 406);
});

test("two dual-stage mock groups show four stage images but only two candidates", async () => {
  const storage = new MemoryStorage();
  createV2MockStore({ storage });
  const state = JSON.parse(storage.getItem(V2_MOCK_KEY));
  const first = state.slots.find((slot) => slot.series_id === "series-1");
  const slot = state.slots.find((item) => item.series_id === "series-1" && item.slot_no === 2);
  slot.candidates = [
    { ...first.candidates[0], id: "group-primary", slot_id: slot.id, selected: true, role: "primary" },
    { ...first.candidates[1], id: "group-extra", slot_id: slot.id, selected: false, role: "candidate", series_mismatch: false, motion_risk: false },
  ];
  storage.setItem(V2_MOCK_KEY, JSON.stringify(state));
  const store = createV2MockStore({ storage });
  const result = await store.request("POST", "/api/zmf/nightrun/plans", { series_id: "series-1", budget: 75, quota_unit: "group" });
  const groups = result.plan.items.filter((item) => item.slot_id === slot.id);
  assert.equal(result.plan.quota_unit, "group");
  assert.equal(result.plan.hard_limit, 360);
  assert.equal(groups.length, 2);
  assert.ok(groups.every((item) => item.quota === 1 && item.candidate_count === 1 && item.image_count === 2));
  assert.deepEqual(groups.flatMap((item) => item.stage_images.map((image) => image.stage)), ["moss_base", "krea2_refine", "moss_base", "krea2_refine"]);
  assert.equal(groups.flatMap((item) => item.stage_images).length, 4);
  assert.equal(groups.reduce((sum, item) => sum + item.candidate_count, 0), 2);
  assert.ok(groups.flatMap((item) => item.stage_images).every(({ image }) => image.startsWith("data:image/svg+xml")));

  const upper = await store.request("POST", "/api/zmf/nightrun/plans", { series_id: "series-1", budget: 360, quota_unit: "group" });
  assert.equal(upper.plan.budget, 360);
  assert.ok(upper.plan.items.reduce((sum, item) => sum + item.quota, 0) <= 360);
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { series_id: "series-1", budget: 361, quota_unit: "group" }), 422, "E_BUDGET");
});

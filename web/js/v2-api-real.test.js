import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import test from "node:test";
import { createV2Api, createV2RealStore, getV2ApiMode, setV2ApiMode, v2Api } from "./v2-api.js";

const NOW = "2026-11-04T08:00:00Z";
const clone = (value) => value == null ? value : JSON.parse(JSON.stringify(value));
const canonical = (value) => Array.isArray(value) ? `[${value.map(canonical).join(",")}]` : (value && typeof value === "object" ? `{${Object.keys(value).sort().map((key) => `${JSON.stringify(key)}:${canonical(value[key])}`).join(",")}}` : JSON.stringify(value));
const specHash = (value) => createHash("sha256").update(canonical(value), "utf8").digest("hex");
const series = {
  id: "series_real", name: "真实系列", brief: "雨夜长安", style_id: "style-song",
  color_id: "color-ink", lamp_id: "lamp-warm", lamp_lock: ["主光", "环境", "暗部"],
  scene_families: ["长安"], costume_rule: "圆领袍", ref_image_path: "/img/logo.svg",
  status: "active", created_at: NOW, updated_at: NOW,
};
const slots = Array.from({ length: 15 }, (_, index) => ({
  id: `slot_${index + 1}`, series_id: series.id, slot_no: index + 1, role: `镜头 ${index + 1}`,
  camera_move: "缓推", motion_elements: ["衣袂"], constraints: index === 0 ? { action_tension: true } : {},
  updated_at: NOW,
}));
const checks = (status = "pass") => ({
  status,
  items: [
    ["style", "dominant_color", "light_direction", "costume_color", "era_artifacts"],
    ["depth_separation", "motion_elements", "background_texture", "pose_motion", "edge_safety"],
  ].flat().map((key) => ({ key, status, reason: status === "fail" ? "测试失败" : "" })),
});
function fixture(options = {}) {
  const state = {
    series: clone(series), slots: clone(slots),
    candidates: options.candidates === false ? [] : [
      { id: "cand_primary", slot_id: "slot_1", image_id: "img_primary", triage_pass: true, verdict: "selected", series_check: checks(), motion_check: checks(), rank: 0, created_at: NOW, updated_at: NOW },
      { id: "cand_backup", slot_id: "slot_1", image_id: "img_backup", triage_pass: true, verdict: "backup", series_check: checks(), motion_check: checks(), rank: 1, created_at: NOW, updated_at: NOW },
    ],
    quota: options.quota === undefined ? 5 : options.quota,
    plans: [], clips: [], publishes: [], events: [],
  };
  state.slots[0].primary_image_id = options.candidates === false ? "" : "img_primary";
  const calls = [];
  const client = async (method, path, body) => {
    calls.push({ method, path, body: clone(body) });
    const route = path.split("?")[0];
    if (method === "GET" && route === "/api/zmf/series") return { series: [clone(state.series)] };
    if (method === "POST" && route === "/api/zmf/series") return { series: { ...clone(body), id: "series_created", created_at: NOW, updated_at: NOW }, slots: clone(state.slots).map((slot) => ({ ...slot, series_id: "series_created" })) };
    if (method === "GET" && route === `/api/zmf/series/${state.series.id}`) return { series: clone(state.series), slots: clone(state.slots) };
    if (method === "PATCH" && route === `/api/zmf/series/${state.series.id}`) return { series: { ...clone(state.series), ...clone(body) } };
    if (method === "GET" && route.endsWith("/summary")) return { summary: { total_slots: 15, selected_images: state.slots.filter((slot) => slot.primary_image_id).length, pending_review: 0 } };
    if (method === "GET" && route.endsWith("/quota")) return { plan: { budget: 75, items: state.slots.map((slot) => ({ series_id: state.series.id, slot_id: slot.id, slot_no: slot.slot_no, decision: "filling", requested_quota: state.quota, quota: state.quota })) } };
    if (method === "PATCH" && /\/slots\/[^/]+$/.test(route)) {
      const id = route.split("/").at(-1);
      Object.assign(state.slots.find((slot) => slot.id === id), clone(body));
      return { slot: clone(state.slots.find((slot) => slot.id === id)) };
    }
    if (method === "GET" && route.endsWith("/candidates")) {
      const id = route.split("/").at(-2);
      return { candidates: clone(state.candidates.filter((candidate) => candidate.slot_id === id)) };
    }
    if (method === "POST" && route.endsWith("/candidates")) {
      const slotID = route.split("/").at(-2);
      const candidate = { id: "cand_new", slot_id: slotID, image_id: body.image_id, triage_pass: false, verdict: "", rank: -1, created_at: NOW, updated_at: NOW };
      state.candidates.push(candidate);
      return { candidate: clone(candidate) };
    }
    if (method === "GET" && route.endsWith("/spec")) {
      const id = route.split("/").at(-2);
      const slot = state.slots.find((item) => item.id === id);
      return { spec: { series_id: state.series.id, slot_id: id, slot_no: slot.slot_no, orientation: "landscape", style_id: state.series.style_id, camera_move: slot.camera_move }, orientation: "landscape" };
    }
    if (method === "POST" && route.endsWith("/review")) {
      const review = clone(body);
      const candidate = state.candidates.find((item) => item.id === review.candidate_id) || { id: review.candidate_id, slot_id: review.slot_id, image_id: review.image_id, created_at: NOW };
      Object.assign(candidate, review, { updated_at: NOW });
      if (review.verdict && !candidate.triage_pass) throw Object.assign(new Error("triage_required"), { status: 422, code: "triage_required" });
      if (review.verdict === "selected" || review.verdict === "backup") {
        candidate.series_check = { status: review.consistency.some((item) => item.status === "fail") ? "fail" : "pass", items: review.consistency };
        candidate.motion_check = { status: review.motion.some((item) => item.status === "fail") ? "fail" : "pass", items: review.motion };
        candidate.risk = candidate.series_check.status === "fail" ? "series_mismatch" : (candidate.motion_check.status === "fail" ? "motion_risk" : "");
        if (candidate.risk && review.verdict === "selected") candidate.verdict = "backup";
      }
      if (!state.candidates.some((item) => item.id === candidate.id)) state.candidates.push(candidate);
      return { candidates: [clone(candidate)] };
    }
    if (method === "POST" && route.endsWith("/assemble")) {
      if (body.action === "swap") {
        const first = state.slots.find((slot) => slot.id === body.slot_id);
        const second = state.slots.find((slot) => slot.id === body.other_slot_id);
        [first.slot_no, second.slot_no] = [second.slot_no, first.slot_no];
        return { slots: clone(state.slots), warnings: [] };
      }
      const slot = state.slots.find((item) => item.id === body.slot_id);
      slot.primary_image_id = state.candidates.find((candidate) => candidate.id === body.candidate_id).image_id;
      return { slot: clone(slot), warnings: [] };
    }
    if (method === "POST" && route.endsWith("/variants/portrait")) return { variants: state.slots.filter((slot) => slot.primary_image_id).map((slot) => ({ id: `variant_${slot.id}`, series_id: state.series.id, slot_id: slot.id, image_id: slot.primary_image_id, orientation: "portrait", status: "planned", spec: { composition: { subject_position: "center_upper", safe_areas: { top: 0.15, bottom: 0.20 } } } })), warnings: [] };
    if (method === "GET" && route === "/api/zmf/today") return { today: { date: "2026-11-04", active_series: 1, total_slots: 15, filled_slots: 1, series: [{ series: clone(state.series), total_slots: 15 }] } };
    if (method === "GET" && route === `/api/zmf/series/${state.series.id}/today`) return { today: { date: "2026-11-04", active_series: 1, total_slots: 15, filled_slots: 1, series: [{ series: clone(state.series), total_slots: 15 }] } };
    if (method === "GET" && route === "/api/zmf/publish") return { publish: clone(state.publishes) };
    if (method === "POST" && route === "/api/zmf/publish") {
      const publish = { ...clone(body), id: "publish_1", created_at: NOW, updated_at: NOW };
      state.publishes.push(publish);
      return { publish };
    }
    if (method === "POST" && route === "/api/zmf/nightrun/plans") {
      const plan = { id: body.id || "nightplan_1", revision: 1, status: "planned", budget: body.budget, created_at: NOW, updated_at: NOW, last_progress_at: NOW, items: body.items.map((item) => ({ ...clone(item), id: item.id || `item_${item.slot_id}`, plan_id: "nightplan_1", state: "planned", version: 1, submit_attempts: 0 })) };
      state.plans.push(plan);
      return clone(plan);
    }
    if (method === "POST" && /\/nightrun\/plans\/[^/]+\/(freeze|start)$/.test(route)) {
      const plan = state.plans[0];
      if (route.endsWith("/freeze")) { plan.status = "frozen"; plan.frozen_at = NOW; }
      else { plan.status = "running"; plan.started_at = NOW; }
      return route.endsWith("/start") ? { plan: clone(plan), already_started: false } : clone(plan);
    }
    if (method === "GET" && /\/nightrun\/plans\/[^/]+$/.test(route)) return clone(state.plans[0]);
    if (method === "GET" && route.endsWith("/events")) return clone(state.events);
    if (method === "POST" && route.endsWith("/reconcile")) {
      const item = state.plans[0].items.find((entry) => entry.id === route.split("/").at(-2));
      item.state = "succeeded";
      return clone(item);
    }
    if (method === "POST" && route.endsWith("/retry")) {
      const item = state.plans[0].items.find((entry) => entry.id === route.split("/").at(-2));
      item.state = "compiled";
      return clone(item);
    }
    if (method === "POST" && route === "/api/zmf/h3/clips") {
      const clip = { ...clone(body), id: body.id || "clip_1", h3_task_id: "task_1", status: "submitted", verdict: "pending", verdict_reason: "none", retry_count: body.retry_of ? 1 : 0, cost_usd: 0, file_path: "", created_at: NOW };
      state.clips.push(clip);
      return clone(clip);
    }
    if (method === "GET" && /\/h3\/clips\/[^/]+$/.test(route)) return clone(state.clips.find((clip) => clip.id === route.split("/").at(-1)) || { id: "clip_old", series_id: series.id, slot_id: "slot_1", image_id: "img_primary", orientation: "landscape", resolution: "768P", duration: 4, status: "failed", h3_task_id: "task_old", verdict: "pending", verdict_reason: "none", retry_count: 0, created_at: NOW });
    if (method === "POST" && route.endsWith("/refresh")) return { ...clone(state.clips[0]), status: "running" };
    if (method === "POST" && route.endsWith("/verdict")) return { ...clone(state.clips[0]), verdict: body.verdict, verdict_reason: body.verdict_reason };
    if (method === "POST" && route.endsWith("/cut-sheet")) return { series_id: state.series.id, generated_at: NOW, path: "/real/cut_sheet.json", clips: [{ id: "clip_pass", series_id: state.series.id, slot_id: "slot_1", image_id: "img_primary", orientation: "landscape", h3_prompt: "真实模板提示词", duration: 6, status: "succeeded", verdict: "pass", verdict_reason: "none", file_path: "/real/clip.mp4", created_at: NOW }] };
    throw new Error(`Unexpected fake call ${method} ${path}`);
  };
  return { state, calls, client, store: createV2RealStore({ client }) };
}

function reviewBody(patch = {}) {
  return {
    slot_id: "slot_1", candidate_id: "cand_primary", triage_pass: "accept",
    consistency: { style: "pass", palette: "pass", light: "pass", character: "pass", scene: "pass" },
    motion: { camera: "pass", action: "pass", trajectory: "pass", rhythm: "pass", continuity: "pass" },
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

test("real series create sends all Go locks, defaults required fields, and returns UI aliases", async () => {
  const { store, calls } = fixture();
  const result = await store.request("POST", "/api/zmf/series", { name: "新系列", world: "暮春长安" });
  const create = calls.find((call) => call.method === "POST" && call.path === "/api/zmf/series");
  assert.deepEqual(create.body, {
    name: "新系列", brief: "暮春长安", style_id: "宋式山水 · 绢本设色", color_id: "黛青 / 朱砂 / 米金",
    lamp_id: "晨昏柔光，局部暖灯", scene_families: ["长安城乡"], costume_rule: "圆领袍、披帛、木簪", ref_image_path: "/img/logo.svg",
  });
  assert.equal(result.series.world, "暮春长安");
  assert.equal(result.series.style, create.body.style_id);
  assert.equal(result.slots.length, 15);
  assert.ok(result.slots.every((slot) => slot.candidates.length === 0 && !slot.title.includes("晨启")));
  const explicit = await store.request("POST", "/api/zmf/series", { name: "显式契约", brief: "brief", style_id: "s", color_id: "c", lamp_id: "l", scene_families: ["scene"], costume_rule: "costume", ref_image_path: "images/ref.png" });
  assert.equal(explicit.series.reference_images[0], "images/ref.png");
  const beforeUpload = calls.length;
  await rejectsWith(store.request("POST", "/api/zmf/series", { name: "上传参考图", reference_images: ["data:image/png;base64,AA=="] }), 501, "not_supported");
  await rejectsWith(store.request("POST", "/api/zmf/series", { name: "多参考图", reference_images: ["images/a.png", "images/b.png"] }), 501, "not_supported");
  assert.equal(calls.length, beforeUpload, "real mode has no reference upload endpoint");
  await store.request("POST", "/api/zmf/series", { name: "空场景默认值", scene_families: [] });
  assert.deepEqual(calls.filter((call) => call.method === "POST" && call.path === "/api/zmf/series").at(-1).body.scene_families, ["长安城乡"]);
});

test("real list uses backend summaries and empty data stays empty", async () => {
  const { store, state, calls } = fixture();
  const result = await store.request("GET", "/api/zmf/series");
  assert.equal(result.items[0].slot_count, 15);
  assert.equal(result.items[0].selected_count, 1);
  assert.ok(calls.some((call) => call.path === `/api/zmf/series/${series.id}/summary`));
  state.series = null;
  const emptyClient = async (method, path) => {
    assert.equal(method, "GET");
    assert.equal(path, "/api/zmf/series");
    return { series: [] };
  };
  assert.deepEqual(await createV2RealStore({ client: emptyClient }).request("GET", "/api/zmf/series"), { items: [] });
});

test("real detail maps slots/candidates and never fabricates candidate images", async () => {
  const { store } = fixture();
  const detail = await store.request("GET", `/api/zmf/series/${series.id}`);
  assert.equal(detail.series.brief, series.brief);
  assert.equal(detail.slots[0].title, "镜头 1");
  assert.equal(detail.slots[0].camera, "缓推");
  assert.equal(detail.slots[0].quota.decision, "S3");
  assert.equal(detail.slots[0].quota.quota, 5);
  const primary = detail.slots[0].candidates.find((candidate) => candidate.id === "cand_primary");
  assert.equal(primary.selected, true);
  assert.equal(primary.triage_pass, "accept");
  assert.equal(primary.image, "");
  assert.equal(primary.consistency.style, "pass");
  assert.equal(primary.motion.continuity, "pass");
  assert.equal(primary.reviewer_type, undefined);
});

test("real candidate registration posts only a source image and leaves review undecided", async () => {
  const { store, calls } = fixture();
  const result = await store.request("POST", `/api/zmf/series/${series.id}/slots/slot_1/candidates`, { image_id: "img_generated" });
  assert.deepEqual(calls[0], { method: "POST", path: `/api/zmf/series/${series.id}/slots/slot_1/candidates`, body: { image_id: "img_generated" } });
  assert.equal(result.candidate.id, "cand_new");
  assert.equal(result.candidate.triage_pass, "pending");
  assert.equal(result.candidate.selected, false);
  assert.equal(result.candidate.image, "");
});

test("real slot PATCH translates supported fields and rejects unsupported UI fields", async () => {
  const { store, calls } = fixture();
  const result = await store.request("PATCH", `/api/zmf/series/${series.id}/slots/slot_1`, { title: "开场", scene_family: "城内", camera: "横移", action: "转身" });
  assert.deepEqual(calls[0].body, { role: "开场", scene: "城内", camera_move: "横移", motion_elements: ["转身"] });
  assert.equal(result.slot.title, "开场");
  assert.equal(result.slot.candidates.length, 2, "slot updates must not discard real candidates");
  await rejectsWith(store.request("PATCH", `/api/zmf/series/${series.id}/slots/slot_1`, { reference_images: ["data:image/png;base64,x"] }), 501, "not_supported");
  await rejectsWith(store.request("PATCH", `/api/zmf/series/${series.id}/slots/slot_1`, { light: "覆盖灯锁" }), 501, "not_supported");
});

test("real review maps five UI keys to Go arrays and triage to bool plus verdict", async () => {
  const { store, calls } = fixture();
  const accepted = await store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ selected: true }));
  const body = calls.find((call) => call.path.endsWith("/review")).body;
  assert.equal(body.triage_pass, true);
  assert.equal(body.verdict, "selected");
  assert.deepEqual(body.consistency.map((item) => item.key), ["style", "dominant_color", "light_direction", "costume_color", "era_artifacts"]);
  assert.deepEqual(body.motion.map((item) => item.key), ["depth_separation", "motion_elements", "pose_motion", "background_texture", "edge_safety"]);
  assert.equal(accepted.candidate.consistency.palette, "pass");
  assert.equal(accepted.candidate.motion.rhythm, "pass");
  assert.equal("reviewer_type" in body, false);

  await store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ triage_pass: "reject" }));
  const reviewCalls = calls.filter((call) => call.path.endsWith("/review"));
  assert.equal(reviewCalls[1].body.triage_pass, true, "Go requires passing triage before a final verdict");
  assert.equal(reviewCalls[1].body.verdict, "rejected");
  assert.deepEqual(reviewCalls[1].body.reject_reasons, ["晨审快筛淘汰"]);
  assert.deepEqual(reviewCalls[2].body, { candidate_id: "cand_primary", slot_id: "slot_1", triage_pass: false });
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ triage_pass: "hold" })), 501, "not_supported");
  assert.equal(calls.filter((call) => call.path.endsWith("/review")).length, 3, "hold must not make a lossy write");
});

test("real review rejects unknown dimensions and fail without reason before transport", async () => {
  const { store, calls } = fixture();
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ selected: true, consistency: { style: "unknown" } })), 422, "E_REVIEW_CHECKS");
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ selected: true, motion: { camera: "fail", action: "pass", trajectory: "pass", rhythm: "pass", continuity: "pass" } })), 422, "E_REVIEW_CHECKS");
  assert.equal(calls.length, 0);
});

test("real review cannot silently ignore clearing a bound primary", async () => {
  const { store, calls } = fixture();
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ selected: false })), 501, "not_supported");
  assert.equal(calls.some((call) => call.method === "POST"), false);
});

test("real review surfaces backend automatic selected-to-backup degradation", async () => {
  const { store } = fixture();
  const result = await store.request("POST", `/api/zmf/series/${series.id}/review`, reviewBody({ selected: true, series_check: "fail", consistency: { style: "fail", palette: "pass", light: "pass", character: "pass", scene: "pass", style_reason: "风格漂移" } }));
  assert.equal(result.candidate.verdict, "backup");
  assert.deepEqual(result.auto_degraded, { candidate_id: "cand_primary", to: "backup", reason: "series_mismatch" });
});

test("real assemble implements reorder with swaps and primary select, but cannot invent backup binding", async () => {
  const { store, calls } = fixture();
  const order = [...slots].reverse().map((slot) => slot.id);
  const result = await store.request("POST", `/api/zmf/series/${series.id}/assemble`, { slot_order: order, primary_by_slot: { slot_1: "cand_backup" } });
  const mutations = calls.filter((call) => call.path.endsWith("/assemble"));
  assert.ok(mutations.some((call) => call.body.action === "swap"));
  assert.ok(mutations.some((call) => call.body.action === "select" && call.body.candidate_id === "cand_backup"));
  assert.deepEqual(result.slots.map((slot) => slot.id), order);
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/assemble`, { slot_order: slots.map((slot) => slot.id), backup_by_slot: { slot_1: "cand_primary" } }), 501, "not_supported");
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/assemble`, { slot_order: slots.map((slot) => slot.id), primary_by_slot: {}, backup_by_slot: {} }), 501, "not_supported");
});

test("real portrait sends real source specs and reports planned specs, not generated images", async () => {
  const { store, calls } = fixture();
  const result = await store.request("POST", `/api/zmf/series/${series.id}/variants/portrait`, {});
  const post = calls.find((call) => call.method === "POST" && call.path.endsWith("/variants/portrait"));
  assert.equal(post.body.source_specs.slot_1.orientation, "landscape");
  assert.equal(result.variants.length, 1);
  assert.equal(result.variants[0].status, "planned");
  assert.equal(result.variants[0].image, "");
  assert.deepEqual(result.variants[0].safe_area, { top_percent: 15, bottom_percent: 20 });
});

test("real quota and today preserve backend-owned empty aggregates", async () => {
  const { store } = fixture({ candidates: false, quota: 0 });
  const quota = await store.request("GET", `/api/zmf/series/${series.id}/quota`);
  assert.equal(quota.plan.items.length, 15);
  assert.equal(quota.plan.items[0].quota, 0);
  const today = await store.request("GET", "/api/zmf/today");
  assert.equal(today.today.active_series, 1);
  assert.equal(today.items.length, 1);
  assert.equal((await store.request("GET", `/api/zmf/series/${series.id}/today`)).items.length, 1);
  const empty = createV2RealStore({ client: async () => ({ today: { active_series: 0, total_slots: 0, series: [] } }) });
  assert.deepEqual((await empty.request("GET", "/api/zmf/today")).items, []);
});

test("real publish list uses Go records; unsupported UI form and backend-shaped create are distinct", async () => {
  const { store, state, calls } = fixture();
  state.publishes.push({ id: "pub_1", series_id: series.id, platform: "bilibili", published_at: NOW, video_path: "/videos/one.mp4", views: 10, likes: 2, dms: 0, sales: 1, completion_rate: 50, note: "手动登记", created_at: NOW, updated_at: NOW });
  const listed = await store.request("GET", "/api/zmf/publish");
  assert.equal(listed.items[0].status, "published");
  assert.equal(listed.items[0].url, "/videos/one.mp4");
  assert.equal(listed.summary[0].published_count, 1);
  assert.equal(listed.summary[0].clip_count, null, "no H3 list endpoint exists");
  await rejectsWith(store.request("POST", "/api/zmf/publish", { series_id: series.id, platform: "bilibili", title: "UI 标题", url: "https://example.com", status: "published" }), 501, "not_supported");
  await rejectsWith(store.request("POST", "/api/zmf/publish", { series_id: series.id, platform: "bilibili", published_at: NOW, video_path: "/videos/two.mp4", token: "ignored-by-go" }), 501, "not_supported");
  const created = await store.request("POST", "/api/zmf/publish", { series_id: series.id, platform: "bilibili", published_at: NOW, video_path: "/videos/two.mp4" });
  assert.equal(created.item.id, "publish_1");
  assert.equal(created.item.platform, "bilibili");
  assert.deepEqual(calls.filter((call) => call.method === "POST" && call.path === "/api/zmf/publish").at(-1).body, { series_id: series.id, platform: "bilibili", published_at: NOW, video_path: "/videos/two.mp4" });
  await store.request("POST", "/api/zmf/publish", { series_id: series.id, platform: "weixin_channels", published_at: NOW, video_path: "/videos/three.mp4" });
  assert.equal(calls.filter((call) => call.method === "POST" && call.path === "/api/zmf/publish").at(-1).body.platform, "wechat_channels");
  const wechat = await store.request("GET", "/api/zmf/publish");
  assert.equal(wechat.items.at(-1).platform, "weixin_channels");
});

test("real nightrun auto-builds 15 single-theme items with real seeds, quotas, specs, and SHA-256", async () => {
  const { store, calls } = fixture();
  const result = await store.request("POST", "/api/zmf/nightrun/plans", { series_id: series.id, name: "UI 名称不会透传", budget: 75 });
  const post = calls.find((call) => call.method === "POST" && call.path === "/api/zmf/nightrun/plans");
  assert.deepEqual(Object.keys(post.body).sort(), ["budget", "items"]);
  assert.equal(post.body.items.length, 15);
  assert.equal(post.body.items.reduce((sum, item) => sum + item.quota, 0), 75);
  for (const item of post.body.items) {
    assert.ok(Number.isSafeInteger(item.seed) && item.seed >= 0);
    assert.equal(item.generate_request.seed, item.seed);
    assert.equal(item.generate_request.items.length, 1);
    assert.match(item.generate_request.items[0].theme, /^镜头 /);
    assert.match(item.spec_hash, /^[a-f0-9]{64}$/);
    assert.equal(item.spec_hash, specHash(item.generate_request.spec));
    assert.equal(item.generate_request.spec.slot_id, item.slot_id);
    assert.equal("prompt" in item.generate_request, false);
    assert.equal("directPrompt" in item.generate_request, false);
  }
  assert.equal(result.plan.items.length, 15);
  assert.equal(result.plan.items[0].status, "planned");
  assert.equal(result.plan.frozen, false);
  assert.equal(result.plan.name, undefined, "Go Plan has no name field");
});

test("real nightrun rejects zero quota instead of inventing a fifteenth item", async () => {
  const { store, calls } = fixture({ candidates: false, quota: 0 });
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { series_id: series.id, budget: 75 }), 422, "INVALID_QUOTA");
  assert.equal(calls.some((call) => call.method === "POST"), false);
});

test("real nightrun validates explicit GenerateRequest, seed, quota, and spec hash before transport", async () => {
  const { store, calls } = fixture();
  const spec = { slot_id: "slot_1" };
  const item = { series_id: series.id, slot_id: "slot_1", decision_id: "decision_1", quota: 1, seed: 7, spec_hash: "a".repeat(64), generate_request: { spec, seed: 7, items: [{ theme: "镜头" }] } };
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, quota: 0 }] }), 422, "INVALID_QUOTA");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, seed: -1, generate_request: { ...item.generate_request, seed: -1 } }] }), 422, "INVALID_SEED");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, spec_hash: "not-a-hash" }] }), 422, "INVALID_SPEC_HASH");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, generate_request: { ...item.generate_request, prompt: "bypass" } }] }), 422, "PROMPT_BYPASS");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, generate_request: { ...item.generate_request, items: [{ theme: "one" }, { theme: "two" }] } }] }), 422, "INVALID_GENERATE_REQUEST");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, spec_hash: "a".repeat(64) }] }), 422, "INVALID_SPEC_HASH");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, generate_request: { seed: 7, items: [{ theme: "镜头" }] } }] }), 422, "INVALID_GENERATE_REQUEST");
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, generate_request: { ...item.generate_request, unknown: true } }] }), 422, "INVALID_GENERATE_REQUEST");
  assert.equal(calls.length, 0);
});

test("real nightrun accepts bracketed IPv6 loopback but rejects remote ComfyUI", async () => {
  const { store, calls } = fixture();
  const spec = { slot_id: "slot_1", nested: { b: 2, a: 1 } };
  const item = { series_id: series.id, slot_id: "slot_1", decision_id: "decision_1", quota: 1, seed: 7, spec_hash: specHash(spec), generate_request: { spec, seed: 7, items: [{ theme: "镜头" }], comfyUrl: "http://[::1]:8188/api" } };
  await store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [item] });
  assert.equal(calls.find((call) => call.method === "POST" && call.path === "/api/zmf/nightrun/plans").body.items[0].generate_request.comfyUrl, "http://[::1]:8188/api");
  const before = calls.length;
  await rejectsWith(store.request("POST", "/api/zmf/nightrun/plans", { budget: 75, items: [{ ...item, generate_request: { ...item.generate_request, comfyUrl: "https://example.com/api" } }] }), 422, "INVALID_COMFY_URL");
  assert.equal(calls.length, before);
});

test("real nightrun freeze/start/get/events/reconcile/retry use exact Go routes and bodies", async () => {
  const { store, calls } = fixture();
  await store.request("POST", "/api/zmf/nightrun/plans", { series_id: series.id, budget: 75 });
  const frozen = await store.request("POST", "/api/zmf/nightrun/plans/nightplan_1/freeze", {});
  assert.equal(frozen.plan.frozen, true);
  assert.equal(frozen.plan.hard_limit, 406);
  const started = await store.request("POST", "/api/zmf/nightrun/plans/nightplan_1/start", {});
  assert.equal(started.idempotent, false);
  assert.equal(started.plan.status, "running");
  assert.equal((await store.request("GET", "/api/zmf/nightrun/plans/nightplan_1")).plan.items[0].slot_no, 1);
  assert.deepEqual((await store.request("GET", "/api/zmf/nightrun/plans/nightplan_1/events")).events, []);
  const reconciled = await store.request("POST", "/api/zmf/nightrun/items/item_slot_1/reconcile", {});
  assert.equal(reconciled.item.status, "succeeded");
  assert.equal(reconciled.item.slot_no, 1);
  assert.equal(reconciled.item.attempt, 0);
  const retried = await store.request("POST", "/api/zmf/nightrun/items/item_slot_1/retry", {});
  assert.equal(retried.item.status, "compiled");
  assert.deepEqual(calls.find((call) => call.path.endsWith("/freeze")), { method: "POST", path: "/api/zmf/nightrun/plans/nightplan_1/freeze", body: undefined });
  assert.deepEqual(calls.find((call) => call.path.endsWith("/retry")).body, { reason: "v2-ui explicit retry" });
  assert.equal(calls.filter((call) => call.path.endsWith("/reconcile")).length, 1);
});

test("real H3 create refuses missing image URL and free prompt, then sends only prompt_fields", async () => {
  const { store, calls } = fixture();
  await rejectsWith(store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", resolution: "2k" }), 501, "not_supported");
  await rejectsWith(store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", resolution: "2k", image_url: "https://example.com/frame.png", prompt: "自由提示词" }), 422, "E_H3_TEMPLATE");
  await rejectsWith(store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", resolution: "2k", image_url: "https://example.com/frame.png", prompt_fields: { subject_lock: "integrated_multimodal_description: injected" } }), 422, "E_H3_TEMPLATE");
  await rejectsWith(store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", resolution: "2k", image_url: "https://example.com/frame.png", prompt_fields: { subject_lock: 42 } }), 422, "E_H3_TEMPLATE");
  const result = await store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", resolution: "2k", image_url: "https://example.com/frame.png", prompt_fields: { series_id: "spoof", subject_lock: "主体" } });
  const body = calls.find((call) => call.method === "POST" && call.path === "/api/zmf/h3/clips").body;
  assert.equal(body.image_id, "img_primary");
  assert.equal(body.resolution, "2K");
  assert.equal(body.duration, 4);
  assert.deepEqual(Object.keys(body.prompt_fields).sort(), ["camera_motion", "first_frame_anchor", "image_id", "motion_arc", "negative_constraints", "non_diegetic_music", "orientation", "overall_soundscape", "series_id", "slot_id", "subject_lock", "visual_system"].sort());
  assert.equal(body.prompt_fields.series_id, series.id);
  assert.equal(body.prompt_fields.slot_id, "slot_1");
  assert.equal(body.prompt_fields.image_id, "img_primary");
  assert.equal("prompt" in body, false);
  assert.equal(result.clip.remote_task_id, "task_1");
  assert.equal(result.clip.duration_sec, 4);
  assert.equal(result.clip.verdict, "pending");
});

test("real H3 retry requires image URL; get/refresh and verdict preserve Go vocabulary", async () => {
  const { store, calls } = fixture();
  await rejectsWith(store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", retry_of: "clip_old", resolution: "768p" }), 501, "not_supported");
  await rejectsWith(store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", retry_of: "clip_old", image_url: "https://example.com/frame.png", prompt_fields: { subject_lock: "change" } }), 501, "not_supported");
  const retried = await store.request("POST", "/api/zmf/h3/clips", { series_id: series.id, slot_id: "slot_1", retry_of: "clip_old", image_url: "https://example.com/frame.png" });
  assert.equal(retried.clip.retry_count, 1);
  assert.equal(calls.find((call) => call.method === "POST" && call.path === "/api/zmf/h3/clips").body.retry_of, "clip_old");
  const refreshed = await store.request("POST", "/api/zmf/h3/clips/clip_1/refresh", {});
  assert.equal(refreshed.clip.status, "running");
  const accepted = await store.request("POST", "/api/zmf/h3/clips/clip_1/verdict", { verdict: "accepted", note: "不自由透传" });
  assert.equal(accepted.clip.verdict, "accepted");
  assert.deepEqual(calls.find((call) => call.path.endsWith("/verdict")).body, { verdict: "pass", verdict_reason: "none" });
  const rejected = await store.request("POST", "/api/zmf/h3/clips/clip_1/verdict", { verdict: "rejected", verdict_reason: "motion_fail" });
  assert.equal(rejected.clip.verdict, "rejected");
  assert.deepEqual(calls.filter((call) => call.path.endsWith("/verdict"))[1].body, { verdict: "reject", verdict_reason: "motion_fail" });
});

test("real cut-sheet aligns only Go pass clips to slots and preserves actual duration", async () => {
  const { store, calls } = fixture();
  const result = await store.request("POST", `/api/zmf/series/${series.id}/cut-sheet`, {});
  assert.equal(result.cut_sheet.shots.length, 15);
  assert.equal(result.cut_sheet.shots[0].clip_id, "clip_pass");
  assert.equal(result.cut_sheet.shots[0].duration_sec, 6);
  assert.equal(result.cut_sheet.shots[0].end_sec, 6);
  assert.equal(result.cut_sheet.shots[1].status, "pending");
  assert.equal(result.cut_sheet.total_duration_sec, 62);
  assert.equal(result.cut_sheet.generated_at, NOW);
  assert.equal(calls.find((call) => call.path.endsWith("/cut-sheet")).body instanceof Object, true);
});

test("createV2Api real branch uses the adapter and does not seed mock storage", async () => {
  let writes = 0;
  const storage = { getItem() { return null; }, setItem() { writes++; } };
  const { client: fixtureClient } = fixture();
  const passthrough = [];
  const client = async (method, path, body) => {
    if (path === "/custom") { passthrough.push({ method, path, body }); return { passthrough: true }; }
    return fixtureClient(method, path, body);
  };
  const api = createV2Api({ mock: false, storage, client });
  const result = await api.request("GET", "/api/zmf/series");
  assert.equal(result.items.length, 1);
  assert.equal(writes, 0);
  assert.deepEqual(await api.request("POST", "/custom", { a: 1 }), { passthrough: true });
  assert.deepEqual(passthrough, [{ method: "POST", path: "/custom", body: { a: 1 } }]);
});

test("shared real API sends no request body for GET", async () => {
  const calls = [];
  const api = createV2Api({
    mock: false,
    client: async (method, path, body) => {
      calls.push({ method, path, body });
      return { today: { date: NOW, active_series: 0, total_slots: 0, filled_slots: 0, fill_rate: 0, pending_review: 0, pending_portrait: 0, ready_for_motion: 0, today_publications: 0, publish: {}, series: [] } };
    },
  });
  await api.request("GET", "/api/zmf/today");
  assert.deepEqual(calls, [{ method: "GET", path: "/api/zmf/today", body: undefined }]);
});

test("boot mode switch updates the shared v2 API singleton", () => {
  const original = getV2ApiMode();
  try {
    assert.equal(setV2ApiMode("real"), "real");
    assert.equal(getV2ApiMode(), "real");
    assert.equal(v2Api.mode, "real");
    assert.equal(setV2ApiMode("mock"), "mock");
    assert.equal(v2Api.mode, "mock");
  } finally {
    setV2ApiMode(original);
  }
});

test("unsupported real v2 routes fail explicitly with 501, never mock fallback", async () => {
  const { store } = fixture();
  await rejectsWith(store.request("GET", "/api/zmf/nightrun/plans"), 501, "not_supported");
  await rejectsWith(store.request("POST", `/api/zmf/series/${series.id}/publish`, {}), 501, "not_supported");
});

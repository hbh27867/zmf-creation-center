import assert from "node:assert/strict";
import test from "node:test";
import { BLIND_TOKENS, DARKROOM_STORAGE_KEY, REVIEW_ANNOTATION_REASONS, annotationAvailability, blindText, createReviewController, imagePoint, reviewAnnotationDraft, reviewDarkroomDefault, reviewDetailModel, timelineGroups } from "./v2-review.js";

test("晨审台默认暗房，仅明确宣纸偏好时关闭", () => {
  assert.equal(reviewDarkroomDefault(null), true);
  assert.equal(reviewDarkroomDefault({ getItem: () => "darkroom" }), true);
  assert.equal(reviewDarkroomDefault({ getItem: (key) => key === DARKROOM_STORAGE_KEY ? "paper" : null }), false);
  assert.equal(reviewDarkroomDefault({ getItem: () => { throw new Error("blocked"); } }), true);
});

test("批注使用 16 类原因，自由备注保持元数据草稿", () => {
  assert.equal(REVIEW_ANNOTATION_REASONS.length, 16);
  assert.equal(REVIEW_ANNOTATION_REASONS.at(-1), "平台安全风险");
  assert.deepEqual(reviewAnnotationDraft("重复", " 备注 "), { reason: "重复", note: "备注", x: null, y: null });
});

test("大图点选坐标归一化并钳制到 0–1", () => {
  assert.deepEqual(imagePoint({ clientX: 50, clientY: 25 }, { left: 0, top: 0, width: 100, height: 100 }), { x: 0.5, y: 0.25 });
  assert.deepEqual(imagePoint({ clientX: 150, clientY: -10 }, { left: 0, top: 0, width: 100, height: 100 }), { x: 1, y: 0 });
  assert.equal(imagePoint({}, { width: 0, height: 10 }), null);
});

test("批注可用性：无图、图片丢失、无 evidence 映射都禁止写入（本地恢复卡不触发云端重拉）", () => {
  assert.deepEqual(annotationAvailability({ source: "/files/a.png", run: { task_id: "t" }, broken: false }), { canAnnotate: true, code: "", reason: "" });
  assert.equal(annotationAvailability({ source: "", run: { task_id: "t" } }).code, "no_image");
  assert.equal(annotationAvailability({ source: "/files/a.png", run: { task_id: "t" }, broken: true }).code, "image_missing");
  const missing = annotationAvailability({ source: "/files/a.png", run: undefined, broken: false });
  assert.equal(missing.canAnnotate, false);
  assert.equal(missing.code, "no_mapping");
  assert.equal(annotationAvailability().canAnnotate, false);
});

test("同 Spec 时间线按重跑时间排列，不同 Spec 分组", () => {
  const groups = timelineGroups([
    { task_id: "b", spec_hash: "same", created_at: "2026-02-01" },
    { task_id: "a", spec_hash: "same", created_at: "2026-01-01" },
    { task_id: "c", spec_hash: "other", created_at: "2026-01-15" },
  ]);
  assert.equal(groups.length, 2);
  assert.deepEqual(groups.find((group) => group.specHash === "same").items.map((run) => run.task_id), ["a", "b"]);
});

function pollutedBlindItem() {
  return {
    series_id: "ST-SG-01",
    series_name: "ST-SG-01 长安",
    slot: {
      id: "ST-SG-01-slot-3", slot_no: 3, role: "ZR2-主镜",
      constraints: { catalog_mode: "legacy_recipe", recipe_id: "ZR2-0001", template_id: "ST-SG-tpl" },
      compiled_prompt: "legacy_recipe prompt for ZR2-0001",
    },
    candidate: { id: "cand-1", compiled_prompt: "catalog_mode=legacy_recipe" },
  };
}

test("保存前盲审渲染文本不含 catalog_mode / legacy_recipe / ZR2- / ST-SG-", () => {
  const item = pollutedBlindItem();
  const model = reviewDetailModel(item, { revealed: false });
  const rendered = [...model.lines.map((line) => line.text), model.constraints, model.prompt].join("\n");
  for (const token of BLIND_TOKENS) assert.equal(rendered.includes(token), false, `pre-save text leaks ${token}: ${rendered}`);
  for (const token of ["catalog_mode", "legacy_recipe", "ZR2-", "ST-SG-"]) assert.equal(rendered.includes(token), false);
  const scrubbed = blindText("ST-SG-01 ZR2-1 legacy_recipe recipe_id");
  for (const token of ["ST-SG-", "ZR2-", "legacy_recipe", "recipe_id"]) assert.equal(scrubbed.includes(token), false, `blindText keeps ${token}: ${scrubbed}`);
});

test("保存成功后按 Tab 才揭晓元数据与只读编译提示词", () => {
  const item = pollutedBlindItem();
  const revealed = reviewDetailModel(item, { revealed: true });
  assert.match(revealed.lines[0].text, /ST-SG-01/);
  assert.match(revealed.lines[1].text, /03/);
  assert.match(revealed.prompt, /legacy_recipe prompt/);
  assert.match(revealed.constraints, /catalog_mode/);
});

test("队列请求固定带 blind=true，保存后走 reveal 接口揭晓", async () => {
  const calls = [];
  const request = async (method, path, body) => {
    calls.push({ method, path, body });
    if (method === "GET" && path.startsWith("/api/zmf/review/queue")) {
      return { cohort: "main", items: [], triage: [{ candidate: { id: "cand-1", triage_pass: true, verdict: "" }, series_id: "series-1", series_name: "长安", slot: { id: "slot-1", slot_no: 1, role: "主镜" } }], pending: 1 };
    }
    if (method === "GET" && path.startsWith("/api/zmf/review/reveal/")) {
      return { candidate: { id: "cand-1", slot_id: "slot-1", batch_id: "batch-9" }, series_id: "series-1", series_name: "长安", slot: { id: "slot-1", slot_no: 1, role: "主镜" } };
    }
    return {};
  };
  const controller = createReviewController({ request, cohort: "main" });
  await controller.load();
  const queueCall = calls.find((c) => c.method === "GET" && c.path.startsWith("/api/zmf/review/queue"));
  assert.match(queueCall.path, /blind=true/);
  await controller.save({ triage: true });
  const revealCall = calls.find((c) => c.method === "GET" && c.path.startsWith("/api/zmf/review/reveal/"));
  assert.ok(revealCall, "保存后应调用 reveal 接口");
  assert.equal(controller.revealedItem("cand-1")?.candidate?.slot_id, "slot-1");
});

test("淘汰不选原因且未勾暂不归因时，不发出任何保存请求", async () => {
  const calls = [];
  const request = async (method, path, body) => {
    calls.push({ method, path, body });
    if (method === "GET" && path.startsWith("/api/zmf/review/queue")) {
      return { cohort: "main", items: [], triage: [{ candidate: { id: "cand-1", triage_pass: false, verdict: "" }, series_id: "series-1", series_name: "长安", slot: { id: "slot-1", slot_no: 1, role: "主镜" } }], pending: 1 };
    }
    return {};
  };
  const controller = createReviewController({ request, cohort: "main" });
  await controller.load();
  const postsBefore = calls.filter((call) => call.method === "POST").length;
  await assert.rejects(() => controller.save({ key: "3", reject_reasons: [""], unattributed: false }), /淘汰必须填写原因/);
  assert.equal(calls.filter((call) => call.method === "POST").length, postsBefore);
  assert.equal(postsBefore, 0);
  assert.equal(calls.filter((call) => call.method === "POST").length, 0);
});

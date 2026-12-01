import assert from "node:assert/strict";
import test from "node:test";
import { createControlPlanController, groupControlDrafts, historySummaryCells, writableDrafts } from "./v2-nightrun.js";

function draftsFixture() {
  const drafts = [];
  for (let slot = 1; slot <= 2; slot++) {
    for (let index = 0; index < 3; index++) {
      drafts.push({ arm: "A", slot, index, seed: 1000 + slot * 10 + index, catalog_mode: "legacy_recipe" });
      drafts.push({ arm: "B", slot, index, seed: 1000 + slot * 10 + index, catalog_mode: "v3" });
    }
  }
  return drafts;
}

test("对照草稿按槽位分组，A 3 条 / B 3 条", () => {
  const groups = groupControlDrafts(draftsFixture());
  assert.equal(groups.length, 2);
  for (const group of groups) {
    assert.equal(group.A.length, 3);
    assert.equal(group.B.length, 3);
  }
});

test("写入夜跑计划只登记 adopted=false 的草稿", () => {
  const drafts = draftsFixture();
  drafts[0].adopted = true;
  assert.equal(writableDrafts(drafts).length, drafts.length - 1);
  assert.equal(writableDrafts([{ arm: "A", adopted: true }]).length, 0);
});

test("control_recipe_ids 为空点生成时原样显示后端 422 文案", async () => {
  const message = "A 臂需要人工选择 control_recipe_ids，不允许自动猜测";
  const calls = [];
  const request = async (method, path, body) => {
    calls.push({ method, path, body });
    throw Object.assign(new Error(message), { status: 422 });
  };
  const controller = createControlPlanController({ request, storage: null });
  controller.setSeries("ST-SG-01");
  const result = await controller.generate();
  assert.equal(result, null);
  assert.equal(calls.length, 1);
  assert.equal(calls[0].method, "POST");
  assert.equal(calls[0].path, "/api/zmf/control-plan");
  assert.deepEqual(calls[0].body.control_recipe_ids, []);
  assert.equal(controller.state.error, message);
  assert.equal(controller.state.status, 422);
  assert.equal(controller.state.drafts.length, 0);
});

test("生成成功后草稿带 adopted=false，写入不发起任何计划请求", async () => {
  const drafts = draftsFixture();
  const calls = [];
  const request = async (method, path, body) => {
    calls.push({ method, path, body });
    return { series_id: "ST-SG-01", arms: { legacy_recipe: 6, v3: 6 }, drafts };
  };
  const controller = createControlPlanController({ request, storage: null });
  controller.setSeries("ST-SG-01");
  controller.toggleRecipe("ZM-R2-001", true);
  const plan = await controller.generate();
  assert.equal(plan.drafts.length, 12);
  assert.deepEqual(calls[0].body.control_recipe_ids, ["ZM-R2-001"]);
  assert.equal(controller.state.drafts.every((draft) => draft.adopted === false), true);
  const written = controller.writeDrafts();
  assert.equal(written.length, 12);
  assert.equal(calls.length, 1);
  assert.equal(calls.some((call) => /nightrun\/plans/.test(call.path)), false);
  assert.equal(calls.some((call) => /\/start|\/freeze/.test(call.path)), false);
});

test("历史行汇总：正常五列有值，未审完显示「审了 N / M」，原因只取前 3 个", () => {
  const plan = { items: [{ candidate_count: 10 }, { candidate_count: 10 }] };
  const summary = { generated: 20, reviewed: 20, selected: 5, backup: 2, rejected: 8, top_reject_reasons: [
    { reason: "主体太小", count: 3 }, { reason: "构图普通", count: 2 }, { reason: "光线平淡", count: 1 }, { reason: "表情僵硬", count: 1 },
  ] };
  const cells = historySummaryCells(plan, summary);
  assert.equal(cells.reviewed, "20");
  assert.equal(cells.selected, "5");
  assert.equal(cells.backup, "2");
  assert.equal(cells.rejected, "8");
  assert.equal(cells.reasons, "主体太小 ×3、构图普通 ×2、光线平淡 ×1");

  const partial = historySummaryCells(plan, { generated: 20, reviewed: 7, selected: 2, backup: 1, rejected: 0, top_reject_reasons: [] });
  assert.equal(partial.reviewed, "审了 7 / 20");
  assert.equal(partial.reasons, "—");
});

test("历史行汇总：summary 失败五列回落「—」，不影响其他行", () => {
  const plan = { items: [{ candidate_count: 10 }] };
  const cells = historySummaryCells(plan, null);
  assert.deepEqual(cells, { reviewed: "—", selected: "—", backup: "—", rejected: "—", reasons: "—" });
});

import assert from "node:assert/strict";
import test from "node:test";
import { worldCreateOptions } from "./v2-world.js";
import {
  WORLD_TEMPLATE_ST_SG_01, applyWorldTemplate, worldLampOptions, worldSceneFamilyOptions, worldStyleOptions,
} from "./v2-atlas-core.js";

// Mixed v3 style cards: only production / review_pending style track ids survive,
// and the legacy FA-/CR- families never appear in the world dropdown.
const items = [
  { id: "ZM-R2-C", generation_name: "绢本青绿", status: "production", track: "style" },
  { id: "ZM-R2-L", generation_name: "水墨留白", status: "review_pending", track: "style" },
  { id: "ZM-R3-P", generation_name: "试验画风", status: "probe", track: "style" },
  { id: "ZM-R4-X", generation_name: "退役画风", status: "retired", track: "style" },
  { id: "FA-001", generation_name: "legacy 参考", status: "production", track: "style" },
  { id: "CR-002", generation_name: "legacy 色彩", status: "review_pending", track: "style" },
  { id: "SF-SG-01", generation_name: "军帐内", status: "probe", track: "scene_family" },
];

test("世界观 style 下拉只列 v3 production/review_pending，且无 FA- / CR- 前缀", () => {
  const options = worldStyleOptions(items);
  assert.deepEqual(options.map((option) => option.value), ["ZM-R2-C", "ZM-R2-L"]);
  assert.equal(options.filter((option) => option.value.startsWith("FA-")).length, 0);
  assert.equal(options.filter((option) => option.value.startsWith("CR-")).length, 0);
  assert.ok(options.every((option) => ["production", "review_pending"].includes(option.status)));
});

test("世界观 lamp 下拉恰为 C-37~C-42", () => {
  assert.deepEqual(worldLampOptions().map((option) => option.value), ["C-37", "C-38", "C-39", "C-40", "C-41", "C-42"]);
});

test("世界观 scene_family 下拉只列 v3 场景族，且不吃非 scene_family 轨", () => {
  assert.deepEqual(worldSceneFamilyOptions([]).map((option) => option.value), ["SF-SG-01", "SF-SG-02", "SF-SG-03", "SF-SG-04", "SF-SG-05"]);
  const merged = worldSceneFamilyOptions(items);
  assert.deepEqual(merged.map((option) => option.value), ["SF-SG-01", "SF-SG-02", "SF-SG-03", "SF-SG-04", "SF-SG-05"]);
  assert.ok(merged[0].label.includes("军帐内"));
  // 参考库条目与 legacy 轨不进下拉
  assert.equal(merged.filter((option) => /^(FA-|CR-)/.test(option.value)).length, 0);
});

test("创建表单下拉取自 worldCreateOptions：styles / lamps / sceneFamilies 三者闭合", async () => {
  const options = await worldCreateOptions(async () => items);
  assert.deepEqual(options.styles.map((option) => option.value), ["ZM-R2-C", "ZM-R2-L"]);
  assert.deepEqual(options.lamps.map((option) => option.value), ["C-37", "C-38", "C-39", "C-40", "C-41", "C-42"]);
  assert.deepEqual(options.sceneFamilies.map((option) => option.value), ["SF-SG-01", "SF-SG-02", "SF-SG-03", "SF-SG-04", "SF-SG-05"]);
  // 接口不可用时（mock / 未连接）不伪造风格卡
  const empty = await worldCreateOptions(async () => []);
  assert.deepEqual(empty.styles, []);
});

test("模板 ST-SG-01 一键填充 style_id / lamp_id / scene_family_ids", () => {
  const styles = worldStyleOptions(items);
  const fill = applyWorldTemplate(WORLD_TEMPLATE_ST_SG_01, { styles, lamps: worldLampOptions(), sceneFamilies: worldSceneFamilyOptions(items) });
  assert.equal(fill.style_id, "ZM-R2-C");
  assert.equal(fill.lamp_id, "C-40");
  assert.deepEqual(fill.scene_family_ids, ["SF-SG-01", "SF-SG-02", "SF-SG-03", "SF-SG-04", "SF-SG-05"]);
  // 目标风格卡不存在时回退到首个可用选项，仍不越界
  const fallback = applyWorldTemplate(WORLD_TEMPLATE_ST_SG_01, { styles: [{ value: "ZM-R9-Z" }], lamps: worldLampOptions(), sceneFamilies: worldSceneFamilyOptions([]) });
  assert.equal(fallback.style_id, "ZM-R9-Z");
  assert.ok(worldLampOptions().some((option) => option.value === fallback.lamp_id));
});

import assert from "node:assert/strict";
import test from "node:test";
import {
  attributionStats, bulkSlotDrafts, bulkSlotPatch, cardStats, checkTraitViolations, createSpecDraft, lockPatch, nextLocalNumber, promptAudit,
  rollWorldDice, similarStyles, slotPatch, toggleDiceLock, traitTokens, trialRequest, worldDiceDraft,
} from "./views/v2-atlas-core.js";
import {
  PLATFORM_PRESETS, acceptedLibraryItems, createStoredZip, crc32, exportManifest, filterLibrary, libraryItemOf, platformExportEntries, searchLibrary, timelineGroups,
} from "./views/v2-library-export.js";
import { resolveResourceRoute, searchCommands, searchResourceNames } from "./views/palette.js";

const style = (number, traits, tags = []) => ({ number, nameZh: number, traits, tags });
const styles = [
  style("ZM-A", "绢本设色 青绿山水 工笔线条 矿物颜料 大面积留白", ["青绿", "绢本"]),
  style("ZM-B", "绢本设色 青绿山水 工笔线条", ["青绿"]),
  style("ZM-C", "绢本设色 工笔线条 矿物颜料", ["绢本"]),
  style("ZM-D", "木版刻印 黑白对比 粗颗粒", ["版画"]),
  style("ZM-E", "绢本设色 水墨渲染", ["水墨"]),
];

test("找相似返回确定的前三名，并最多 12 项", () => {
  const result = similarStyles(styles[0], styles, 12);
  assert.deepEqual(result.slice(0, 3).map((item) => item.number), ["ZM-B", "ZM-C", "ZM-E"]);
  assert.equal(result.length, 3);
  assert.equal(similarStyles(styles[0], styles, 12).map((item) => item.number).join(","), "ZM-B,ZM-C,ZM-E");
  assert.ok(traitTokens("青绿山水").has("青绿"));
  assert.equal(similarStyles(styles[0], styles, 2).length, 2);
});

test("命令面板 C-40 直达色卡，输入生成无匹配", () => {
  assert.deepEqual(resolveResourceRoute("C-40"), { view: "atlas", params: { tab: "colors", q: "C-40" } });
  assert.deepEqual(resolveResourceRoute("ZL-004"), { view: "atlas", params: { tab: "layouts", q: "ZL-004" } });
  assert.deepEqual(resolveResourceRoute("ZM-R2-L"), { view: "atlas", params: { tab: "styles", q: "ZM-R2-L" } });
  assert.deepEqual(resolveResourceRoute("S-20261201-01"), { view: "world", params: { seriesId: "S-20261201-01" } });
  assert.deepEqual(searchCommands("生成"), []);
  assert.deepEqual(searchCommands("出图"), []);
  assert.deepEqual(searchCommands("快速生成"), []);
  assert.ok(searchCommands("C-40")[0].route);
  assert.ok(searchCommands("试跑").some((action) => action.id === "spec:trial"));
  assert.equal(searchCommands("开始夜跑")[0].id, "nightrun:start");
  assert.ok(searchCommands("").every((action) => !/生成|出图|生图/.test(`${action.label} ${action.keywords}`)), "命令清单不得含任何生成命令");
  const resources = { styles: [{ number: "ZM-001", nameZh: "青绿山水", traits: "绢本设色" }], colors: [{ id: "C-40", name_zh: "黛青" }] };
  assert.equal(searchCommands("青绿", resources)[0].route.params.q, "ZM-001");
  assert.equal(searchResourceNames("黛青", resources)[0].route.params.tab, "colors");
  assert.equal(searchResourceNames("不存在", resources).length, 0);
});

test("平台导出文件名、slot 顺序与 ZIP 条目一致", () => {
  const items = [
    { id: "b", series_id: "S-1", slot_no: 10, verdict: "selected", created_at: "2026-11-04" },
    { id: "a", series_id: "S-1", slot_no: 2, verdict: "backup", created_at: "2026-11-04" },
    { id: "x", series_id: "S-1", slot_no: 1, verdict: "rejected", created_at: "2026-11-04" },
  ];
  const accepted = filterLibrary(items);
  assert.deepEqual(accepted.map((item) => item.id), ["a", "b"], "rejected 不得进入成品库");
  assert.deepEqual(platformExportEntries(accepted, "douyin").map((entry) => entry.name), ["S-1_02_9x16.png", "S-1_10_9x16.png"]);
  assert.deepEqual(Object.keys(PLATFORM_PRESETS), ["douyin", "weixin_channels", "bilibili", "xiaohongshu"]);
  assert.deepEqual(platformExportEntries(accepted, "bilibili").map((entry) => entry.name), ["S-1_02_16x9.png", "S-1_10_16x9.png"]);
  assert.deepEqual(platformExportEntries(accepted, "xiaohongshu").map((entry) => entry.name), ["S-1_02_3x4.png", "S-1_10_3x4.png"]);
  assert.equal(platformExportEntries([{ id: "s", series_id: "S-1", slot_no: 3, verdict: "selected" }, { id: "bk", series_id: "S-1", slot_no: 3, verdict: "backup" }], "douyin").length, 1, "同 slot 只导出一张，避免文件名冲突");
  const manifest = exportManifest(accepted, "xiaohongshu");
  assert.ok(manifest.startsWith("filename,candidate_id,series_id,slot_no"));
  assert.ok(manifest.includes("S-1_02_3x4.png,a,S-1,02,backup"));
  const zip = createStoredZip([{ name: "S-1_02_9x16.png", data: new Uint8Array([1, 2, 3]) }, { name: "S-1_10_9x16.png", data: new Uint8Array([4, 5]) }]);
  assert.equal(new DataView(zip.buffer).getUint32(0, true), 0x04034b50);
  assert.equal(new DataView(zip.buffer).getUint32(zip.length - 22, true), 0x06054b50);
  assert.equal(new DataView(zip.buffer).getUint16(zip.length - 12, true), 2);
  assert.equal(new DataView(zip.buffer).getUint32(14, true), crc32(new Uint8Array([1, 2, 3])), "ZIP 条目 CRC 与数据一致");
  // Standard CRC-32 vector ("123456789" → 0xCBF43926) validates the implementation.
  assert.equal(crc32(new TextEncoder().encode("123456789")), 0xcbf43926);
});

test("traits 女将被拒，标红所需违规词可定位", () => {
  const violations = checkTraitViolations("女将持剑，身着汉服，站在长安街道");
  const words = violations.flatMap((entry) => entry.words);
  for (const word of ["女将", "持剑", "汉服", "长安"]) assert.ok(words.includes(word), `应命中 ${word}`);
  assert.ok(violations.some((entry) => entry.category === "人物"));
  assert.ok(violations.some((entry) => entry.category === "动作"));
  assert.deepEqual(checkTraitViolations("绢本设色，矿物颜料，细腻笔触"), []);
});

test("H16 违规词检查不误伤画风词汇与英文视觉语言", () => {
  assert.deepEqual(checkTraitViolations("朱砂 石青 石绿 留白 泥金 宋式 山水 藤黄 赭石"), [], "颜料与风格词汇不是人物/场景");
  assert.deepEqual(checkTraitViolations("朱砂点染，大面积留白，墨色氤氲"), []);
  assert.deepEqual(checkTraitViolations("ink wash, dry brush, mineral pigments, paper grain"), []);
  assert.ok(checkTraitViolations("a girl standing on a bridge").some((entry) => entry.category === "人物"));
  assert.ok(checkTraitViolations("a girl standing on a bridge").some((entry) => entry.category === "动作"));
  assert.ok(checkTraitViolations("李白 乘舟").some((entry) => entry.category === "角色名"));
});

test("自建编号、批量槽位与六段 Token 审计", () => {
  assert.equal(nextLocalNumber([], "styles"), "ZM-U-S-001");
  assert.equal(nextLocalNumber([{ number: "ZM-U-C-009" }], "colors"), "ZM-U-C-010");
  assert.equal(nextLocalNumber([{ id: "ZM-U-L-003" }], "layouts"), "ZM-U-L-004");
  const drafts = bulkSlotDrafts("雨檐\n\n茶烟\n舟行", { style: "ZM-A", light: "C-40" });
  assert.deepEqual(drafts.map((draft) => draft.slot_no), [1, 2, 3]);
  assert.ok(drafts.every((draft) => draft.light === "C-40" && draft.status === "draft"));
  assert.equal(createSpecDraft(4, "雨檐更鼓", {}).title, "雨檐更鼓");
  // 槽位补丁只带变化且未锁定的字段
  const slot = { title: "旧题", scene_family: "街道", camera: "固定", action: "无", composition: "", costume: "", notes: "", light: "C-40" };
  assert.deepEqual(slotPatch(slot, { ...slot, title: "新题" }, {}), { title: "新题" });
  assert.deepEqual(slotPatch(slot, { ...slot, title: "改了但被锁", light: "C-41" }, { title: true }), { light: "C-41" });
  assert.deepEqual(slotPatch(slot, { ...slot }, {}), {});
  assert.deepEqual(bulkSlotPatch({ title: "旧题" }, "雨檐更鼓", {}), { title: "雨檐更鼓" });
  assert.deepEqual(bulkSlotPatch({ title: "旧题" }, "旧题", {}), {}, "相同标题不写");
  assert.deepEqual(bulkSlotPatch({ title: "旧题" }, "新题", { title: true }), {}, "锁字段不覆盖");
  // 审计对齐 Go 编译器五段 + 负向
  const audit = promptAudit({ segment_chars: { subject: 10, composition: 30, light: 20, style: 30, environment: 10 }, prompt: "x", negative_prompt: "低质量" });
  assert.equal(audit.warning, "W_SUBJECT_THIN");
  assert.equal(audit.rows.length, 6, "五段 + 负向");
  assert.deepEqual(audit.rows.map((row) => row.key), ["subject", "composition", "light", "style", "environment", "negative"]);
  assert.equal(audit.total, 100, "负向不计入总字数");
  assert.equal(audit.subjectRatio, 0.1);
  assert.equal(promptAudit({ segment_chars: { subject: 30, composition: 20, light: 20, style: 20, environment: 10 } }).warning, "");
  assert.equal(promptAudit({ segment_chars: { subject: 30, composition: 20, light: 20, style: 20, environment: 10 }, ratios: { subject: 0.2 } }).warning, "W_SUBJECT_THIN", "以服务端 ratios 为准");
  assert.equal(promptAudit({}).warning, "");
  assert.equal(promptAudit({}).total, 0);
  assert.equal(promptAudit({ segment_chars: { subject: 2, composition: 3 }, segments: { subject: "主体", composition: "构图" } }).rows[0].text, "主体");
});

test("世界观骰子锁定任一项后保持不变且只产草稿", () => {
  const rolls = Array.from({ length: 20 }, (_, i) => rollWorldDice({ styles, light: "C-40", locks: { light: "C-40" }, random: () => i / 20 }));
  assert.ok(rolls.every((roll) => roll.light === "C-40"));
  assert.ok(rolls.every((roll) => roll.style.startsWith("ZM-")));
  const lockedScene = Array.from({ length: 10 }, (_, i) => rollWorldDice({ styles, locks: { sceneFamily: "街道" }, random: () => i / 10 }));
  assert.ok(lockedScene.every((roll) => roll.scene_family === "街道"));
  assert.deepEqual(toggleDiceLock({}, "light", "C-41"), { light: "C-41" });
  assert.deepEqual(toggleDiceLock({ light: "C-41" }, "light", "C-41"), {});
  assert.deepEqual(toggleDiceLock({ light: "C-41" }, "style", ""), { light: "C-41" }, "空值不锁定");
  const draft = worldDiceDraft(rolls[0]);
  assert.equal(draft.status, undefined, "草稿不得伪装为已出图");
  assert.equal(draft.light, "C-40");
  assert.equal("images" in draft, false);
  assert.throws(() => rollWorldDice({ styles, light: "C-10" }), /C-37/);
});

test("锁入当前世界观只允许画风与主题色，且不发送 locks", () => {
  assert.deepEqual(lockPatch("styles", "ZM-R2-L"), { field: "style_id", code: "ZM-R2-L", body: { style_id: "ZM-R2-L" } });
  assert.deepEqual(lockPatch("colors", "C-40").body, { color_id: "C-40" });
  assert.equal(lockPatch("layouts", "ZL-004"), null);
  assert.equal(lockPatch("styles", ""), null);
});

test("成品库只从 details 收 selected/backup，卡片指标不编造", () => {
  const items = acceptedLibraryItems([{ series: { id: "S-1", name: "一" }, slots: [{ slot_no: 1, candidates: [{ id: "a", verdict: "selected", image: "a.png" }, { id: "b", verdict: "backup", image: "b.png" }, { id: "c", verdict: "rejected", image: "c.png" }, { id: "d", selected: true }, { id: "e", role: "backup" }, { id: "f" }] }] }]);
  assert.deepEqual(items.map((item) => item.id), ["a", "b", "d", "e"], "无人工判定的候选不进成品库");
  assert.equal(libraryItemOf({ candidate: { id: "f" } }).verdict, "");
  const segments = [
    { workflow_hash: "w1", pool_revision: "p1", dimensions: { bystyle: { "ZM-A": { selected: 2, backup: 1, rejected: 1, total: 4, selection_rate: .5, candidate_rate: .75 } } } },
    { workflow_hash: "w2", pool_revision: "p1", dimensions: { bystyle: { "ZM-A": { selected: 1, backup: 0, rejected: 9, total: 10, selection_rate: .1, candidate_rate: .1 } } } },
  ];
  assert.equal(attributionStats(segments, "bystyle", "ZM-A").total, 10, "不跨 workflow_hash 合并，取样本最大的分段");
  assert.equal(attributionStats(segments, "bystyle", "ZM-Z"), null);
  assert.equal(attributionStats(null, "bystyle", "ZM-A"), null);
  assert.deepEqual(cardStats({ number: "ZM-A", __kind: "styles" }), { motion_pass_rate: null, recent: null, selection_rate: null, selected: null, total: null });
  const stats = cardStats({ number: "ZM-A", __kind: "styles" }, segments);
  assert.equal(stats.selection_rate, .1);
  assert.equal(stats.motion_pass_rate, null, "没有证据就不显示 motion");
  assert.equal(cardStats({ number: "ZM-A", __kind: "styles", motion_pass_rate: 0.8, recent_7_nights: { selected: 3, total: 5 } }).recent.selected, 3);
  assert.equal(cardStats({ number: "ZM-A", __kind: "styles" }, segments).motion_pass_rate, null);
});

test("成品库本地搜索与时间线分组", () => {
  const items = [{ id: "a", series_id: "S-1", slot_no: 2, verdict: "backup", created_at: "2026-11-04T10:00:00Z", spec: { style: "ZM-A" }, slot_title: "雨檐" }, { id: "b", series_id: "S-1", slot_no: 1, verdict: "selected", created_at: "2026-11-03T10:00:00Z", slot_title: "茶烟" }];
  assert.deepEqual(searchLibrary(items, "雨檐").map((item) => item.id), ["a"]);
  assert.deepEqual(searchLibrary(items, "zm-a").map((item) => item.id), ["a"], "搜 Spec 字段");
  assert.equal(searchLibrary(items, "").length, 2);
  assert.deepEqual(timelineGroups(items).map(([day]) => day), ["2026-11-04", "2026-11-03"]);
  assert.deepEqual(timelineGroups([{ id: "z", series_id: "S-1", slot_no: 1, verdict: "rejected" }]), []);
  assert.deepEqual(filterLibrary(items, { verdict: "selected" }).map((item) => item.id), ["b"]);
  assert.deepEqual(filterLibrary(items, { series_id: "S-1", slot_no: 1 }).map((item) => item.id), ["b"]);
});

test("试跑出图只提交编译后的 Spec 到统一生成入口", () => {
  const compiled = { spec: { theme_id: "T1", model_profile_hash: "abc", hero_subject: "x" }, output_mode: "natural", prompt: "手改的提示词" };
  const body = trialRequest(compiled, 7);
  assert.equal(body.generate, true);
  assert.equal(body.modelProfileHash, "abc");
  assert.equal(body.outputMode, "natural");
  assert.equal(body.seed, 7);
  assert.equal(body.spec, compiled.spec);
  assert.equal("prompt" in body, false, "提示词不得进入生成请求");
  assert.equal("items" in body, false, "自由主题不得进入生成请求");
  assert.throws(() => trialRequest({}, 1), /编译/);
  assert.throws(() => trialRequest({ spec: { hero_subject: "x" }, output_mode: "natural" }, 1), /model_profile_hash/);
  assert.throws(() => trialRequest({ spec: { model_profile_hash: "a" }, output_mode: "image" }, 1), /natural|bbox/);
  assert.throws(() => trialRequest(compiled, -1), /seed/);
});

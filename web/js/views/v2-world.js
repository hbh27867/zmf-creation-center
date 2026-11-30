import { el, toast } from "../api.js";
import { api } from "../api.js";
import { v2Api } from "../v2-api.js";
import { art, downloadJSON, empty, errorPanel, field, inputValue, modalForm, pageShell, readFilesAsDataUrls, runButton, section, seriesPicker } from "./v2-ui.js";
import { buildRecipeThumbnail } from "./recipes.js";
import { publishCommandContext } from "./palette.js";
import { openWorldDice, readLocalColors } from "./v2-atlas.js";
import {
  WORLD_TEMPLATE_ST_SG_01, applyWorldTemplate, loadStyleReview, rememberSeries, worldLampOptions, worldSceneFamilyOptions,
  worldStyleOptions,
} from "./v2-atlas-core.js";

const FIELD_DEFS = [
  ["style", "画风"], ["color", "色光"], ["light", "灯锁"], ["scene_family", "场景族"], ["costume", "服饰规则"],
];
// H6: the recipe card is the series lock fields; export is a read-only JSON copy of exactly those fields.
export function recipeExport(item) {
  return {
    id: item.id, name: item.name, world: item.world, ...Object.fromEntries(FIELD_DEFS.map(([key]) => [key, item[key] || ""])),
    locks: Object.fromEntries(FIELD_DEFS.map(([key]) => [key, Boolean(item.locks?.[key])])),
    slots: 15, reference_images: Array.isArray(item.reference_images) ? item.reference_images.filter((src) => !/^data:/i.test(String(src))) : [],
  };
}

export async function renderWorld(container, ctx, params = {}) {
  publishCommandContext(ctx, "world", params);
  const root = pageShell(container, "世界观工作台", "一个系列恰好 15 个槽位。锁字段约束整套一致性，参考图只进入对应 Spec。", [
    el("button", { type: "button", class: "btn", onclick: () => { void openWorldDice(ctx); } }, "世界观骰子"),
    runButton("＋ 创建世界观", () => openCreate(ctx), { primary: true, busyText: "准备表单…", successText: "表单已就绪", toast: "填写世界观并创建 15 个槽位", resetMs: 100 }),
  ]);
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在展开世界观…"));
  root.appendChild(host);
  const catalog = { styles: [], layouts: [], colors: [] };
  const catalogPromise = Promise.all([
    api("GET", "/api/resources/styles").catch(() => ({ items: [] })),
    api("GET", "/api/mine/styles").catch(() => ({ items: [] })),
    api("GET", "/api/resources/layouts").catch(() => ({ items: [] })),
    api("GET", "/api/mine/layouts").catch(() => ({ items: [] })),
    api("GET", "/api/resources/colors").catch(() => ({ items: [] })),
  ]).then(([styles, mine, layouts, mineLayouts, colors]) => {
    catalog.styles = [...(mine.items || []), ...(styles.items || [])];
    catalog.layouts = [...(mineLayouts.items || []), ...(layouts.items || [])];
    catalog.colors = [...readLocalColors(), ...(colors.items || [])];
  }).catch(() => {});
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    if (!root.isConnected) return;
    const series = list.items || [];
    if (!series.length) {
      host.replaceChildren(section("还没有世界观", "创建后自动生成 1–15 槽位", empty("先定义画风、色光、场景与角色规则。"), runButton("创建第一个世界观", () => openCreate(ctx), { primary: true, successText: "表单已就绪" })));
      return;
    }
    let selectedId = params.seriesId || series[0].id;
    const picker = seriesPicker(series, selectedId, (id) => { selectedId = id; load(id); });
    const detailHost = el("div");
    host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("当前世界观", picker), el("span", { class: "muted" }, "槽位编号 01–15 各一次；01/15 自动使用更严格留白。")), detailHost);

    async function load(id) {
      // Remember the active series so the atlas knows where 「锁入当前世界观」 writes.
      rememberSeries(id, series.find((item) => item.id === id)?.name || id);
      detailHost.replaceChildren(el("div", { class: "v2-loading" }, "正在读取 15 个槽位…"));
      try {
        const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
        if (!root.isConnected) return;
        paint(detail);
      } catch (error) {
        detailHost.replaceChildren(errorPanel(error, () => load(id)));
      }
    }

    function paint(detail) {
      const { series: item, slots } = detail;
      const settings = el("div", { class: "v2-world-fields" });
      FIELD_DEFS.forEach(([key, label]) => {
        const locked = Boolean(item.locks?.[key]);
        const input = el("input", { class: "input", value: item[key] || "", disabled: locked, "aria-label": label });
        settings.appendChild(field(`${label} ${locked ? "· 已锁定" : "· 可编辑"}`, input, locked ? "锁字段由世界观创建时冻结，槽位不能覆盖。" : "保存时同步到该系列 15 个槽位。"));
      });
      const apply = runButton("应用未锁字段", async () => {
        const updates = Object.fromEntries(FIELD_DEFS.filter(([key]) => !item.locks?.[key]).map(([key]) => [key, settings.querySelector(`[aria-label="${FIELD_DEFS.find(([k]) => k === key)[1]}"]`).value]));
        for (const slot of slots) await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(item.id)}/slots/${encodeURIComponent(slot.id)}`, updates);
        return { status: "succeeded" };
      }, { small: true, successText: "15 槽位已同步", toast: "未锁字段已同步到 15 个槽位" });

      const referenceImages = slots[0]?.reference_images?.length ? slots[0].reference_images : (item.reference_images || []);
      const refs = el("div", { class: "v2-ref-grid" },
        ...referenceImages.map((src, i) => el("figure", null, art(src, `世界观参考图 ${i + 1}`), el("figcaption", { class: "muted" }, `参考 ${i + 1}`))),
        !referenceImages.length ? empty("尚未添加参考图。") : null
      );
      const upload = runButton("上传参考图", () => openReference(item, ctx), { small: true, busyText: "读取图片…", successText: "图片已读取", toast: "选择图片后保存到世界观" });

      const slotGrid = el("div", { class: "v2-slot-grid" });
      slots.sort((a, b) => a.order - b.order).forEach((slot) => {
        const primary = slot.candidates.find((c) => c.selected);
        const edge = slot.slot_no === 1 || slot.slot_no === 15;
        slotGrid.appendChild(el("article", { class: "v2-slot-card" + (edge ? " is-edge" : ""), dataset: { slotNo: String(slot.slot_no) } },
          el("button", { type: "button", class: "v2-slot-image", onClick: () => openSlotEditor(item, slot, ctx), "aria-label": `编辑槽位 ${slot.slot_no}` },
            primary ? art(primary.image, slot.title) : el("div", { class: "v2-slot-placeholder" }, "待出图"),
            el("span", { class: "v2-edge-no" }, String(slot.slot_no).padStart(2, "0"))
          ),
          el("div", { class: "v2-slot-body" },
            el("strong", null, slot.title),
            el("span", { class: "muted" }, `${slot.scene_family} · ${slot.camera}`),
            el("div", { class: "row" }, el("span", { class: "badge" }, `${slot.candidates.length} 候选`), edge ? el("span", { class: "badge badge-warn" }, "留白加严") : null),
            runButton("编辑槽位", () => openSlotEditor(item, slot, ctx), { small: true, busyText: "展开…", successText: "编辑器已就绪", resetMs: 100 })
          )
        ));
      });
      detailHost.replaceChildren(
        section(item.name, item.world,
          el("div", { class: "v2-two-col" }, settings, el("div", { class: "v2-stack" }, buildRecipeThumbnail(item, catalog, "世界观配方卡"),
            el("div", { class: "row", style: { justifyContent: "space-between" } },
              el("div", { class: "row" }, el("strong", null, "参考图"), upload),
              el("button", { type: "button", class: "btn btn-sm", title: "导出世界观锁字段为 JSON（只读副本，不含 data URL 参考图）", onclick: () => { downloadJSON(`${item.id}_recipe.json`, recipeExport(item)); toast("配方卡已导出"); } }, "导出配方卡")),
            refs, apply))
        ),
        section("15 个镜头槽位", "01 / 15 黄标表示封面与收束镜头",
          slotGrid,
          el("div", { class: "row", style: { justifyContent: "flex-end", marginTop: "12px", flexWrap: "wrap" } },
            el("button", { type: "button", class: "btn", onClick: () => ctx.go("create", { seriesId: item.id }) }, "新建壁纸 / 批量填槽位"),
            el("button", { type: "button", class: "btn btn-primary", onClick: () => ctx.go("review", { seriesId: item.id }) }, "进入晨审台 →"),
            el("button", { type: "button", class: "btn", onClick: () => ctx.go("assemble", { seriesId: item.id }) }, "进入组装台 →")
          )
        )
      );
    }
    await catalogPromise;
    if (!root.isConnected) return;
    await load(selectedId);
  } catch (error) {
    host.replaceChildren(errorPanel(error, () => renderWorld(container, ctx, params)));
  }
}

// World dropdowns come from the v3 catalog: styles from GET /api/zmf/styles/review
// (production / review_pending only), lamps exactly C-37–C-42, scenes v3 families.
const FIELD_HINTS = {
  style: "只列 v3 风格卡且 status ∈ production / review_pending（GET /api/zmf/styles/review）",
  light: "灯锁只列 C-37–C-42",
  scene_family: "只列 v3 场景族（SF-SG-*）",
};

async function loadV3StyleItems() {
  try {
    const review = await loadStyleReview((method, path) => v2Api.request(method, path));
    return review.items;
  } catch {
    return [];
  }
}

// Exported so the create-form dropdown contract is testable without a DOM.
export async function worldCreateOptions(loadItems = loadV3StyleItems) {
  const items = await loadItems();
  return {
    styles: worldStyleOptions(Array.isArray(items) ? items : []),
    lamps: worldLampOptions(),
    sceneFamilies: worldSceneFamilyOptions(Array.isArray(items) ? items : []),
  };
}

function optionNodes(options) {
  return options.map((option) => el("option", { value: option.value }, option.label));
}

// Falls back to a free text input when the v3 style list is unavailable (mock or
// disconnected backend) so world creation never dead-ends; the old default text
// is kept only in that degraded branch.
function choiceControl(key, label, options, fallbackValue, fallbackHint) {
  if (options.length) {
    const select = el("select", { class: "select", "aria-label": label, dataset: { field: key } }, ...optionNodes(options));
    select.value = options.some((option) => option.value === fallbackValue) ? fallbackValue : options[0].value;
    return { node: select, hint: FIELD_HINTS[key] || "" };
  }
  const input = el("input", { class: "input", value: fallbackValue, "aria-label": label, dataset: { field: key } });
  return { node: input, hint: fallbackHint };
}

async function openCreate(ctx) {
  const name = el("input", { class: "input", required: true, placeholder: "例如：雨隐长安" });
  const world = el("textarea", { class: "textarea", rows: "3", placeholder: "时间、地点、人物与整套视觉叙事" });
  const styleOptions = worldStyleOptions(await loadV3StyleItems());
  const lampOptions = worldLampOptions();
  const familyOptions = worldSceneFamilyOptions([]);  const controls = {
    style: choiceControl("style", "画风 style_id", styleOptions, "", "v3 风格接口不可用（MOCK / 未连接），保留自由填写；REAL 模式只列 v3 风格卡"),
    color: { node: el("input", { class: "input", value: "黛青 / 朱砂 / 米金", "aria-label": "色光" }), hint: "" },
    light: choiceControl("light", "灯锁 lamp_id", lampOptions, "C-37", ""),
    scene_family: choiceControl("scene_family", "场景族 scene_family_ids", familyOptions, "", ""),
    costume: { node: el("input", { class: "input", value: "圆领袍、披帛、木簪", "aria-label": "服饰规则" }), hint: "" },
  };
  const values = Object.fromEntries(FIELD_DEFS.map(([key]) => [key, controls[key].node]));
  const locks = Object.fromEntries(FIELD_DEFS.map(([key, label], i) => [key, el("input", { type: "checkbox", checked: i !== 3, "aria-label": `锁定${label}` })]));
  const files = el("input", { type: "file", accept: "image/*", multiple: true });
  const refPath = el("input", { class: "input", placeholder: "本机图片路径或 HTTPS 图片地址", "aria-label": "参考图路径" });
  const realMode = v2Api.mode === "real";
  const referenceField = realMode
    ? field("参考图路径", refPath, "真实模式保存原路径或 HTTPS 地址；仅授权根目录可预览，不伪造上传成功。")
    : field("参考图（最多 5 张）", files, "仅读取为 data URL，供 mock Spec 使用。");
  const lockBox = el("div", { class: "v2-check-grid" }, ...FIELD_DEFS.map(([key, label]) => el("label", { class: "v2-check" }, locks[key], `锁定${label}`)));
  const templateNote = el("span", { class: "muted", dataset: { role: "template-note" } }, "未套用模板：下拉各自独立选择");
  // Template only fills the three dropdowns; the user still submits the form.
  const templateButton = el("button", {
    type: "button", class: "btn btn-sm", dataset: { role: "template-st-sg-01" },
    onclick: () => {
      const fill = applyWorldTemplate(WORLD_TEMPLATE_ST_SG_01, { styles: styleOptions, lamps: lampOptions, sceneFamilies: familyOptions });
      if (fill.style_id) values.style.value = fill.style_id;
      if (fill.lamp_id) values.light.value = fill.lamp_id;
      if (fill.scene_family_ids.length && familyOptions.length) values.scene_family.value = fill.scene_family_ids[0];
      templateNote.textContent = `已填充 ${WORLD_TEMPLATE_ST_SG_01.id}：style_id ${fill.style_id || "—"} · lamp_id ${fill.lamp_id} · scene_family_ids ${fill.scene_family_ids.join(" / ")}`;
    },
  }, `套用模板 ${WORLD_TEMPLATE_ST_SG_01.id}`);
  await modalForm("创建世界观 · 自动生成 15 槽位", [
    field("系列名称", name), field("世界观正文", world),
    el("div", { class: "row v2-toolbar" }, templateButton, templateNote),
    el("div", { class: "v2-form-grid" }, ...FIELD_DEFS.map(([key, label]) => field(label, values[key], controls[key].hint))),
    field("字段锁", lockBox, "锁字段在创建后不可被单槽位覆盖。"),
    referenceField,
  ], "创建 15 槽位", async (form) => {
    const reference_images = realMode ? [refPath.value.trim()].filter(Boolean) : await readFilesAsDataUrls(files.files);
    const result = await v2Api.request("POST", "/api/zmf/series", {
      name: name.value.trim(), world: world.value.trim(),
      ...Object.fromEntries(FIELD_DEFS.map(([key]) => [key, String(values[key].value ?? "").trim()])),
      locks: Object.fromEntries(FIELD_DEFS.map(([key]) => [key, locks[key].checked])),
      reference_images,
    });
    ctx.go("world", { seriesId: result.series.id });
    return { status: "succeeded" };
  }, { successText: "15 槽位已创建", toast: "世界观与 15 个槽位已创建" });
}

async function openSlotEditor(series, slot, ctx) {
  const defs = [["title", "镜头标题"], ["scene_family", "场景族"], ["light", "灯锁"], ["camera", "运镜"], ["action", "动作"], ["composition", "构图"], ["costume", "服饰规则"], ["notes", "备注"]];
  const inputs = Object.fromEntries(defs.map(([key, label]) => [key, el(key === "notes" || key === "action" ? "textarea" : "input", { class: key === "notes" || key === "action" ? "textarea" : "input", rows: "2", value: slot[key] || "", disabled: Boolean(series.locks?.[key]), "aria-label": label })]));
  const files = el("input", { type: "file", accept: "image/*", multiple: true });
  const realMode = v2Api.mode === "real";
  await modalForm(`${String(slot.slot_no).padStart(2, "0")} · ${slot.title}`, [
    el("div", { class: "v2-form-grid" }, ...defs.map(([key, label]) => field(label + (series.locks?.[key] ? " · 已锁定" : ""), inputs[key]))),
    realMode ? field("槽位参考图", el("span", { class: "muted" }, "沿用世界观参考图"), "真实后端没有逐槽覆盖契约；返回世界观工作台可更新系列参考图。") : field("槽位参考图（最多 5 张）", files, "上传后与槽位 Spec 一起保存。"),
  ], "保存槽位", async () => {
    const patch = Object.fromEntries(defs.filter(([key]) => !series.locks?.[key]).map(([key]) => [key, inputs[key].value]));
    if (!realMode && files.files?.length) patch.reference_images = await readFilesAsDataUrls(files.files);
    const result = await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(series.id)}/slots/${encodeURIComponent(slot.id)}`, patch);
    ctx.go("world", { seriesId: series.id });
    return { status: "succeeded", slot: result.slot };
  }, { successText: "槽位已保存", toast: "槽位 Spec 已更新" });
}

async function openReference(series, ctx) {
  const realMode = v2Api.mode === "real";
  const files = el("input", { type: "file", accept: "image/*", multiple: true, required: !realMode });
  const refPath = el("input", { class: "input", required: realMode, placeholder: "本机图片路径或 HTTPS 图片地址", "aria-label": "世界观参考图路径" });
  await modalForm("世界观参考图", [
    realMode ? field("参考图路径", refPath, "更新世界观参考图；各槽位 Spec 编译时沿用。仅作品目录、图库等授权根目录可预览。") : field("选择 1–5 张图片", files, "上传后写入该系列全部 15 个槽位 Spec。"),
  ], "读取并应用", async () => {
    const reference_images = realMode ? [refPath.value.trim()].filter(Boolean) : await readFilesAsDataUrls(files.files);
    if (!reference_images.length) throw new Error("请至少选择一张参考图");
    if (realMode) {
      const result = await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(series.id)}`, { reference_images });
      ctx.go("world", { seriesId: result.series.id });
      return { status: "succeeded" };
    }
    const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(series.id)}`);
    for (const slot of detail.slots) {
      await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(series.id)}/slots/${encodeURIComponent(slot.id)}`, { reference_images });
    }
    ctx.go("world", { seriesId: series.id });
    return { status: "succeeded" };
  }, { successText: "参考图已应用", toast: "世界观参考图已更新，编译各槽位 Spec 时沿用" });
}

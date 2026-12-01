import { el, localImg, toast } from "../api.js";
import { api } from "../api.js";
import { v2Api } from "../v2-api.js";
import { t } from "../zmf-labels.js";
import { downloadJSON, empty, errorPanel, field, modalForm, pageShell, readFilesAsDataUrls, runButton, section, seriesPicker } from "./v2-ui.js";
import { buildRecipeThumbnail } from "./recipes.js";
import { publishCommandContext } from "./palette.js";
import { openWorldDice, readLocalColors } from "./v2-atlas.js";
import {
  WORLD_TEMPLATE_ST_SG_01, applyWorldTemplate, loadStyleReview, rememberSeries, worldLampOptions, worldSceneFamilyOptions,
  worldStyleOptions,
} from "./v2-atlas-core.js";

// 15 格角色标签，取自 ZMF_SLOT_TEMPLATE.json（与核心模板一致，按槽位号取）。
const SLOT_ROLES = Object.freeze([
  "开场钩子", "世界观定场", "主镜 A", "细节镜", "主镜 B", "过渡", "主镜 C", "节奏钩子",
  "主镜 D", "细节镜", "主镜 E", "过渡", "主镜 F", "收尾镜", "落版",
]);
const KNOWN_ROLES = new Set(SLOT_ROLES);
function slotRole(slot) {
  return SLOT_ROLES[Number(slot?.slot_no ?? 1) - 1] || String(slot?.role || "");
}
function placeholderChar(name) {
  const match = String(name || "").match(/[一-鿿]/);
  return match ? match[0] : "?";
}
// 无图 / 图片加载失败：隐藏 img，用中文名首字占位块。
function safeFigure(src, name, className = "") {
  const fig = el("figure", null);
  const fallback = () => fig.replaceChildren(el("div", { class: "v2-slot-placeholder", "aria-hidden": "true" }, placeholderChar(name)));
  if (!src) { fallback(); return fig; }
  const img = el("img", { class: "v2-art " + className, src: localImg(src), alt: name || "", loading: "lazy", decoding: "async" });
  img.addEventListener("error", fallback);
  fig.appendChild(img);
  return fig;
}

const FIELD_DEFS = [
  ["style", "画风"], ["color", "光色"], ["light", "光色"], ["scene_family", "场景"], ["costume", "服饰规则"],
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
  const root = pageShell(container, "系列设定", "定一个系列的画风、光色、场景和 15 格题目", [
    el("button", { type: "button", class: "btn", onclick: () => { void openWorldDice(ctx); } }, "随机抽一组"),
    el("button", { type: "button", class: "btn", onclick: () => { void openCreate(ctx); } }, "新建系列"),
  ], {
    howto: [
      "一个系列就是一套 15 张壁纸。",
      "左边四项定完整个系列的样子，定完点「固定」。",
      "右边给 15 格各写一个题目，可以用「单张试跑」页批量填。",
      "都填完去「明晚跑什么」。",
    ],
    helpKey: "world",
  });
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取系列…"));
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
  const styleItemsPromise = loadV3StyleItems();
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    if (!root.isConnected) return;
    const series = list.items || [];
    if (!series.length) {
      host.replaceChildren(section("还没有系列", "创建后自动生成 1–15 格题目",
        empty("先定画风、光色、场景和服饰规则，再写 15 格题目。", { label: "新建系列", onClick: () => openCreate(ctx) })));
      return;
    }
    let selectedId = params.seriesId || series[0].id;
    const picker = seriesPicker(series, selectedId, (id) => { selectedId = id; load(id); });
    const detailHost = el("div");
    host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("系列", picker), el("span", { class: "muted" }, "第 1 格和第 15 格会自动用更严格的留白。")), detailHost);

    async function load(id) {
      // Remember the active series so the atlas knows where 「用到当前系列」 writes.
      rememberSeries(id, series.find((item) => item.id === id)?.name || id);
      detailHost.replaceChildren(el("div", { class: "v2-loading" }, "正在读取 15 格题目…"));
      try {
        const [detail, styleItems] = await Promise.all([
          v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`),
          styleItemsPromise,
        ]);
        if (!root.isConnected) return;
        paint(detail, styleItems || []);
      } catch (error) {
        detailHost.replaceChildren(errorPanel(error, () => load(id)));
      }
    }

    function paint(detail, styleItems = []) {
      const { series: item, slots } = detail;
      const styleOptions = plainStyleOptions(worldStyleOptions(styleItems));
      const lampOptions = worldLampOptions();
      const familyOptions = worldSceneFamilyOptions(styleItems);
      const locked = (key) => Boolean(item.locks?.[key]);

      const controls = {};
      const settings = el("div", { class: "v2-world-fields" });

      const styleSelect = makeSelect("style", t("style"), styleOptions, item.style, locked("style"));
      controls.style = styleSelect;
      settings.appendChild(settingRow("画风", styleSelect, styleThumb(item.style, catalog), locked("style"), "只列可用和待确认的画风"));

      const lightSelect = makeSelect("light", t("lamp"), lampOptions, item.light, locked("light"));
      const colorInput = el("input", { class: "input", value: item.color || "", disabled: locked("color"), "aria-label": "光色补充" });
      controls.light = lightSelect;
      controls.color = colorInput;
      settings.appendChild(el("div", { class: "v2-stack" },
        settingRow("光色", lightSelect, colorThumb(item.light, catalog), locked("light"), "光色限定 C-37 至 C-42"),
        field("光色补充", colorInput, "配合灯锁写一组色名，例如：黛青 / 朱砂 / 米金")));

      const sceneSelect = makeSelect("scene_family", t("scene_family"), familyOptions, item.scene_family, locked("scene_family"));
      controls.scene_family = sceneSelect;
      settings.appendChild(settingRow("场景", sceneSelect, sceneThumb(item.scene_family), locked("scene_family"), "只列整理过的场景族"));

      const costumeInput = el("input", { class: "input", value: item.costume || "", disabled: locked("costume"), "aria-label": "服饰规则" });
      controls.costume = costumeInput;
      settings.appendChild(settingRow("服饰规则", costumeInput, null, locked("costume"), "素材库还没有服饰规则轨，先手写"));

      // 按模板一键填：只填画风、灯锁、场景族；服饰规则仍由你自己写。
      const templateNote = el("span", { class: "muted", dataset: { role: "template-note" } }, "未套用模板：下拉各自独立选择");
      const templateButton = el("button", {
        type: "button", class: "btn btn-sm", dataset: { role: "template-fill" },
        onclick: () => {
          const fill = applyWorldTemplate(WORLD_TEMPLATE_ST_SG_01, { styles: styleOptions, lamps: lampOptions, sceneFamilies: familyOptions });
          if (fill.style_id) controls.style.value = fill.style_id;
          if (fill.lamp_id) controls.light.value = fill.lamp_id;
          if (fill.scene_family_ids.length && familyOptions.length) controls.scene_family.value = fill.scene_family_ids[0];
          templateNote.textContent = `已按模板填充：画风 ${fill.style_id || "—"} · 光色 ${fill.lamp_id} · 场景 ${fill.scene_family_ids.join(" / ")}`;
        },
      }, "按模板一键填");

      // 本页唯一主按钮：普通高度，放左栏设定区底部。
      const apply = runButton("保存固定设定", async () => {
        const updates = Object.fromEntries(FIELD_DEFS.filter(([key]) => !item.locks?.[key]).map(([key]) => [key, String(controls[key]?.value ?? "").trim()]));
        for (const slot of slots) await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(item.id)}/slots/${encodeURIComponent(slot.id)}`, updates);
        return { status: "succeeded" };
      }, { primary: true, successText: "15 格已同步", toast: "固定设定已同步到 15 格题目" });

      const referenceImages = slots[0]?.reference_images?.length ? slots[0].reference_images : (item.reference_images || []);
      const refs = el("div", { class: "v2-ref-grid" },
        ...referenceImages.map((src, i) => {
          const figure = safeFigure(typeof src === "object" ? src?.file || src?.image || "" : src, item.name || `系列参考图 ${i + 1}`);
          figure.appendChild(el("figcaption", { class: "muted" }, `参考 ${i + 1}`));
          return figure;
        }),
        !referenceImages.length ? empty("还没有参考图。") : null
      );
      const upload = runButton("上传参考图", () => openReference(item, ctx), { small: true, busyText: "读取图片…", successText: "图片已读取", toast: "选择图片后保存到系列" });

      // 右栏：15 格题目。每格：格号 + 角色标签（取自模板）+ 题目输入框；失焦自动保存。
      const slotGrid = el("div", { class: "v2-stack" });
      const ordered = [...slots].sort((a, b) => a.slot_no - b.slot_no);
      ordered.forEach((slot) => {
        const edge = slot.slot_no === 1 || slot.slot_no === 15;
        const candidates = slot.candidates || [];
        const role = slotRole(slot);
        const rawTitle = String(slot.title || "").trim();
        // 角色名不填进题目框：模板角色标签单独显示在左侧。
        const title = KNOWN_ROLES.has(rawTitle) ? "" : rawTitle;
        let savedTitle = title;
        const locked = Boolean(item.locks?.title);
        const titleInput = el("input", {
          class: "input", value: title, disabled: locked,
          placeholder: t("写这一格画什么，例：执幡仙官在巨阙前回望"),
          "aria-label": `题目 ${slot.slot_no}`,
        });
        const saveState = el("span", { class: "v2-slot-save muted", dataset: { role: "slot-save" } });
        titleInput.addEventListener("blur", async () => {
          const next = titleInput.value.trim();
          if (next === savedTitle) return;
          saveState.textContent = "…";
          try {
            await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(item.id)}/slots/${encodeURIComponent(slot.id)}`, { title: next });
            savedTitle = next;
            saveState.textContent = "✓";
            saveState.className = "v2-slot-save is-ok";
          } catch (error) {
            saveState.textContent = error?.message || "保存失败";
            saveState.className = "v2-slot-save is-error";
          }
        });
        const primary = candidates.find((c) => c.selected);
        const backup = candidates.find((c) => c.role === "backup" || c.backup);
        const statusNode = primary ? statusBadgeNode("selected") : backup ? statusBadgeNode("backup")
          : el("span", { class: "badge" }, candidates.length ? `${candidates.length} ${t("张候选")}` : t("还没出图"));
        slotGrid.appendChild(el("article", { class: "v2-slot-card" + (edge ? " is-edge" : ""), dataset: { slotNo: String(slot.slot_no) } },
          el("div", { class: "row v2-slot-row" },
            el("span", { class: "badge mono" }, String(slot.slot_no).padStart(2, "0")),
            el("span", { class: "v2-slot-role" }, role),
            titleInput,
            saveState,
            statusNode)));
      });

      const missing = ordered.filter((slot) => !String(slot.title || "").trim()).length;
      const headDiv = root.querySelector(".v2-page-head > div");
      if (headDiv) {
        let doingEl = headDiv.querySelector(".v2-doing");
        if (!doingEl) { doingEl = el("p", { class: "v2-doing" }); headDiv.appendChild(doingEl); }
        doingEl.textContent = missing
          ? `你现在该做：当前系列：${item.name}，缺 ${missing} 格题目`
          : `你现在该做：当前系列：${item.name}，15 格题目都填好了`;
      }

      detailHost.replaceChildren(
        section(item.name, item.world,
          el("div", { class: "v2-two-col" },
            el("div", { class: "v2-stack" },
              el("div", { class: "row", style: { justifyContent: "space-between", flexWrap: "wrap" } },
                el("strong", null, "这个系列的固定设定"), templateButton),
              templateNote,
              settings,
              buildRecipeThumbnail(item, catalog, "系列配方卡"),
              el("div", { class: "row", style: { justifyContent: "space-between" } },
                el("div", { class: "row" }, el("strong", null, "参考图"), upload),
                el("button", { type: "button", class: "btn btn-sm", title: "导出固定设定为 JSON（只读副本，不含图片）", onclick: () => { downloadJSON(`${item.id}_recipe.json`, recipeExport(item)); toast("固定设定已导出"); } }, "导出固定设定")),
              refs, apply),
            el("div", { class: "v2-stack" },
              section("15 格题目", "每格一个题目；第 1 格是封面，第 15 格是收尾", slotGrid),
              el("div", { class: "row", style: { justifyContent: "flex-end", flexWrap: "wrap" } },
                el("button", { type: "button", class: "btn", onClick: () => ctx.go("create", { seriesId: item.id }) }, "去单张试跑填题目"),
                el("button", { type: "button", class: "btn", onClick: () => ctx.go("review", { seriesId: item.id }) }, "去审图"),
                el("button", { type: "button", class: "btn", onClick: () => ctx.go("assemble", { seriesId: item.id }) }, "去排 15 格"))
            ))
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

// 下拉选项里的状态码换成词典中文；value 保持原码供写回。
function plainStyleOptions(options) {
  return options.map((option) => ({ ...option, label: option.status ? option.label.replace(option.status, t(option.status)) : option.label }));
}

function statusBadgeNode(status) {
  const color = status === "selected" ? "is-good" : "is-wait";
  return el("span", { class: "badge " + color }, t(status));
}

function matchCatalogItem(list, code) {
  const up = String(code || "").toUpperCase();
  if (!up) return null;
  return (list || []).find((it) => [it.number, it.id, it.code].some((k) => String(k || "").toUpperCase() === up)) || null;
}
function styleThumb(code, catalog) {
  const item = matchCatalogItem(catalog.styles, code);
  const src = item?.image || item?.image_url || item?.thumb || "";
  return src ? safeFigure(src, code, "v2-world-thumb") : el("span", { class: "badge mono" }, code || "待选");
}
function colorThumb(code, catalog) {
  const item = matchCatalogItem(catalog.colors, code);
  const hex = item?.hex || item?.color || "";
  if (/^#[0-9a-f]{3,8}$/i.test(String(hex))) {
    return el("span", { class: "badge", style: { background: hex, width: "46px", height: "22px", display: "inline-block" }, title: item.name_zh || item.name || code });
  }
  return el("span", { class: "badge mono" }, code || "待选");
}
function sceneThumb(code) {
  return el("span", { class: "badge mono" }, code || "待选");
}
function settingRow(label, control, thumb, locked, hintText) {
  return el("div", { class: "row v2-toolbar" },
    field(label, control, locked ? "已固定：出图单不能改这项" : (hintText || "")),
    thumb ? el("figure", { class: "v2-world-thumb", style: { margin: 0, minWidth: "64px" } }, thumb) : null
  );
}
function makeSelect(key, label, options, current, locked) {
  return el("select", { class: "select", "aria-label": label, dataset: { field: key }, disabled: locked },
    ...options.map((option) => el("option", { value: option.value, selected: option.value === current }, option.label)));
}

// World dropdowns come from the v3 catalog: styles from GET /api/zmf/styles/review
// (production / review_pending only), lamps exactly C-37–C-42, scenes v3 families.
const FIELD_HINTS = {
  style: "只列可用和待确认的画风",
  light: "光色限定 C-37 至 C-42",
  scene_family: "只列整理过的场景族",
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
  const world = el("textarea", { class: "textarea", rows: "3", placeholder: "时间、地点、人物与整套画面" });
  const styleOptions = plainStyleOptions(worldStyleOptions(await loadV3StyleItems()));
  const lampOptions = worldLampOptions();
  const familyOptions = worldSceneFamilyOptions([]);
  const controls = {
    style: choiceControl("style", "画风", styleOptions, "", "风格接口不可用（演示 / 未连接），保留自由填写；真实模式只列整理过的风格卡"),
    color: { node: el("input", { class: "input", value: "黛青 / 朱砂 / 米金", "aria-label": "光色" }), hint: "" },
    light: choiceControl("light", "光色", lampOptions, "C-37", ""),
    scene_family: choiceControl("scene_family", "场景", familyOptions, "", ""),
    costume: { node: el("input", { class: "input", value: "圆领袍、披帛、木簪", "aria-label": "服饰规则" }), hint: "" },
  };
  const values = Object.fromEntries(FIELD_DEFS.map(([key]) => [key, controls[key].node]));
  const locks = Object.fromEntries(FIELD_DEFS.map(([key, label], i) => [key, el("input", { type: "checkbox", checked: i !== 3, "aria-label": `固定${label}` })]));
  const files = el("input", { type: "file", accept: "image/*", multiple: true });
  const refPath = el("input", { class: "input", placeholder: "本机图片路径或 HTTPS 图片地址", "aria-label": "参考图路径" });
  const realMode = v2Api.mode === "real";
  const referenceField = realMode
    ? field("参考图路径", refPath, "真实模式保存原路径或 HTTPS 地址；仅授权根目录可预览，不伪造上传成功。")
    : field("参考图（最多 5 张）", files, "仅读取为图片，供演示出图单使用。");
  const lockBox = el("div", { class: "v2-check-grid" }, ...FIELD_DEFS.map(([key, label]) => el("label", { class: "v2-check" }, locks[key], `固定${label}`)));
  const templateNote = el("span", { class: "muted", dataset: { role: "template-note" } }, "未套用模板：下拉各自独立选择");
  // Template only fills the three dropdowns; the user still submits the form.
  const templateButton = el("button", {
    type: "button", class: "btn btn-sm", dataset: { role: "template-fill" },
    onclick: () => {
      const fill = applyWorldTemplate(WORLD_TEMPLATE_ST_SG_01, { styles: styleOptions, lamps: lampOptions, sceneFamilies: familyOptions });
      if (fill.style_id) values.style.value = fill.style_id;
      if (fill.lamp_id) values.light.value = fill.lamp_id;
      if (fill.scene_family_ids.length && familyOptions.length) values.scene_family.value = fill.scene_family_ids[0];
      templateNote.textContent = `已按模板填充：画风 ${fill.style_id || "—"} · 光色 ${fill.lamp_id} · 场景 ${fill.scene_family_ids.join(" / ")}`;
    },
  }, "按模板一键填");
  await modalForm("新建系列 · 自动生成 15 格题目", [
    field("系列名称", name), field("系列正文", world),
    el("div", { class: "row v2-toolbar" }, templateButton, templateNote),
    el("div", { class: "v2-form-grid" }, ...FIELD_DEFS.map(([key, label]) => field(label, values[key], controls[key].hint))),
    field("固定项", lockBox, "固定后出图单不能改这项。"),
    referenceField,
  ], "创建 15 格题目", async (form) => {
    const reference_images = realMode ? [refPath.value.trim()].filter(Boolean) : await readFilesAsDataUrls(files.files);
    const result = await v2Api.request("POST", "/api/zmf/series", {
      name: name.value.trim(), world: world.value.trim(),
      ...Object.fromEntries(FIELD_DEFS.map(([key]) => [key, String(values[key].value ?? "").trim()])),
      locks: Object.fromEntries(FIELD_DEFS.map(([key]) => [key, locks[key].checked])),
      reference_images,
    });
    ctx.go("world", { seriesId: result.series.id });
    return { status: "succeeded" };
  }, { successText: "15 格题目已创建", toast: "系列与 15 格题目已创建" });
}

async function openReference(series, ctx) {
  const realMode = v2Api.mode === "real";
  const files = el("input", { type: "file", accept: "image/*", multiple: true, required: !realMode });
  const refPath = el("input", { class: "input", required: realMode, placeholder: "本机图片路径或 HTTPS 图片地址", "aria-label": "系列参考图路径" });
  await modalForm("系列参考图", [
    realMode ? field("参考图路径", refPath, "更新系列参考图；各格题目生成提示词时沿用。仅作品目录、图库等授权根目录可预览。") : field("选择 1–5 张图片", files, "上传后写入该系列全部 15 格题目。"),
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
  }, { successText: "参考图已应用", toast: "系列参考图已更新，生成各格提示词时沿用" });
}

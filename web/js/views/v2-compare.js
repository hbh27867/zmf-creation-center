import { api, el } from "../api.js";
import { v2Api } from "../v2-api.js";
import { t } from "../zmf-labels.js";
import { loadStyleReview, worldStyleOptions } from "./v2-atlas-core.js";
import { empty, errorPanel, field, pageShell, section } from "./v2-ui.js";

export function validateStyleSelection(values) {
  const styles = [...new Set((Array.isArray(values) ? values : []).map((value) => String(value || "").trim()).filter(Boolean))];
  if (styles.length < 2 || styles.length > 4) throw new Error("同 Spec 对比必须选择 2–4 个不同 style_id");
  return styles;
}

export async function runStyleCompare(client, spec, styleIDs) {
  const styles = validateStyleSelection(styleIDs);
  if (!spec || typeof spec !== "object" || Array.isArray(spec)) throw new Error("请选择一条结构化 Spec");
  const result = await client("POST", "/api/zmf/compare", { spec, style_ids: styles });
  if (result?.mock_only !== true || result?.generated !== false || result?.scope !== "probe") throw new Error("对比接口未返回 probe/mock 契约");
  const items = Array.isArray(result.items) ? result.items : [];
  if (items.length !== styles.length || items.some((item) => item.provider_called !== false || item.scope !== "probe" || item.status !== "mock" || !item.compiled)) throw new Error("对比结果合同不完整");
  return items;
}

// Read-only digest per style. The first style is the baseline; every later row
// shows how many prompt characters it adds or removes relative to it.
export function compareSummary(items) {
  const baseline = Number(items[0]?.compiled?.prompt_chars) || 0;
  return items.map((item, index) => {
    const chars = Number(item?.compiled?.prompt_chars) || 0;
    const ratios = item?.compiled?.ratios && typeof item.compiled.ratios === "object" ? item.compiled.ratios : {};
    return {
      style_id: item?.style_id ?? "",
      prompt_chars: chars,
      delta_chars: index === 0 ? 0 : chars - baseline,
      ratios: Object.fromEntries(Object.entries(ratios).map(([key, value]) => [key, Number(value) || 0])),
    };
  });
}

// 出图单分段键与词典键就近对齐；词典缺键时映射到最接近的已有键。
const RATIO_ALIAS = { composition: "layout", light: "lamp", environment: "scene_family", background: "scene_family" };
function ratioLabel(key) { return t(RATIO_ALIAS[key] || key); }

function friendlyError(message) {
  if (/style_id/.test(message)) return "请选 2–4 个不同画风";
  if (/probe\/mock|合同/.test(message)) return "对比接口返回不符合约定，请稍后再试";
  return message || "对比失败";
}

export async function renderCompare(container, ctx, params = {}) {
  const root = pageShell(container, "同题换画风", "同一格内容换 2 到 4 种画风，只看提示词差别，不出图", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("world", { seriesId: params.seriesId }) }, "去系列设定"),
  ], {
    howto: [
      "这页不出图，只看换画风后提示词怎么变。",
      "用来判断某个画风会不会把主体描述挤掉。",
    ],
    helpKey: "compare",
  });
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);
  let series = [];
  let slots = [];
  let items = [];
  let error = "";
  let busy = false;
  let styleOptions = [];
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    series = list.items || list.series || [];
    if (!series.length) {
      host.replaceChildren(empty("还没有系列。先去『系列设定』建一个", {
        label: "去系列设定",
        onClick: () => ctx.go("world"),
      }));
      return;
    }
    // 画风多选来自素材库已确认的画风卡；接口取不到时诚实禁用，不手输编号。
    try {
      const review = await loadStyleReview((method, path) => v2Api.request(method, path));
      styleOptions = worldStyleOptions(review.items);
    } catch { styleOptions = []; }

    const selectedID = params.seriesId || series[0].id;
    const picker = el("select", { class: "select", "aria-label": "系列" }, ...series.map((item) => el("option", { value: item.id, selected: item.id === selectedID }, item.name || item.id)));
    const slotPicker = el("select", { class: "select", "aria-label": "格" });
    const styleBox = el("div", { class: "v2-check-grid", dataset: { role: "style-options" } });
    const styleName = new Map(styleOptions.map((opt) => [opt.value, opt.label]));
    const results = el("div", { class: "v2-compare-grid" });

    function paintStyleOptions() {
      styleBox.replaceChildren(...styleOptions.map((opt) => el("label", { class: "v2-check" },
        el("input", { type: "checkbox", value: opt.value }), opt.label)));
    }
    paintStyleOptions();

    async function loadSlots(id) {
      const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
      slots = detail.slots || [];
      slotPicker.replaceChildren(...slots.map((slot) => el("option", { value: slot.id }, `${String(slot.slot_no).padStart(2, "0")} · ${slot.title || slot.role || slot.id}`)));
      results.replaceChildren(empty("选系列、格和 2–4 种画风后，点「生成对比」。"));
    }
    picker.addEventListener("change", () => run(() => loadSlots(picker.value)));
    slotPicker.addEventListener("change", () => { items = []; results.replaceChildren(empty("格已切换，请重新点「生成对比」。")); paint(); });

    function selectedStyleIDs() {
      return Array.from(styleBox.querySelectorAll("input:checked")).map((input) => input.value);
    }
    async function compare() {
      if (busy) return;
      busy = true;
      error = "";
      items = [];
      paint();
      try {
        const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(picker.value)}`);
        const specResult = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(picker.value)}/slots/${encodeURIComponent(slotPicker.value)}/spec`);
        items = await runStyleCompare(api, specResult.spec || detail.slots?.find((slot) => slot.id === slotPicker.value)?.constraints?.spec, selectedStyleIDs());
      } catch (cause) { error = friendlyError(cause?.message || String(cause)); }
      finally { busy = false; paint(); }
    }
    const generate = el("button", { type: "button", class: "btn btn-primary", disabled: busy || !styleOptions.length, onClick: () => run(compare) }, busy ? "对比中…" : "生成对比");
    generate.dataset.primary = "1";
    const controls = el("div", { class: "row v2-toolbar" },
      field("系列", picker), field("格", slotPicker),
      field("画风（2–4 个）", styleBox, styleOptions.length ? "" : "素材库暂时没有可用画风，先去素材库确认"),
      generate
    );
    function paint() {
      if (!root.isConnected) return;
      generate.disabled = busy || !styleOptions.length;
      generate.textContent = busy ? "对比中…" : "生成对比";
      const summary = compareSummary(items);
      results.replaceChildren(...(items.length ? items.map((item, index) => el("article", { class: "v2-compare-card", dataset: { scope: item.scope } },
        el("strong", null, styleName.get(item.style_id) || item.style_id),
        el("span", { class: "badge badge-warn" }, "不出图"),
        el("p", { class: "muted" }, `提示词 ${summary[index].prompt_chars} 字${index === 0 ? " · 基准" : ` · 较基准 ${summary[index].delta_chars >= 0 ? "+" : ""}${summary[index].delta_chars} 字`}`),
        ...Object.entries(summary[index].ratios).map(([key, value]) => el("span", { class: "v2-compare-ratio" }, `${ratioLabel(key)} ${(value * 100).toFixed(1)}%`)),
        item.compiled?.prompt ? el("pre", { class: "v2-compile-readonly", tabindex: "0", "aria-label": "提示词原文（只读）" }, item.compiled.prompt) : el("p", { class: "muted" }, "提示词已生成")
      )) : [empty("选系列、格和 2–4 种画风后，点「生成对比」。")]));
      host.replaceChildren(controls, error ? errorPanel(new Error(error)) : null, section("对比结果", "只读预览；只看换画风后提示词的差别，不改、不出图", results));
    }
    async function run(task) { try { await task(); } catch (cause) { error = friendlyError(cause?.message || String(cause)); paint(); } }
    await loadSlots(selectedID);
    picker.value = selectedID;
    paint();
  } catch (cause) {
    host.replaceChildren(errorPanel(cause, () => renderCompare(container, ctx, params)));
  }
}

import { api, el } from "../api.js";
import { v2Api } from "../v2-api.js";
import { art, empty, errorPanel, field, pageShell, section } from "./v2-ui.js";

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

export async function renderCompare(container, ctx, params = {}) {
  const root = pageShell(container, "同 Spec 换风格对比", "同一份 WallpaperSpec，仅替换 style_id 后逐条编译；scope=probe，结果永远为 mock，不真实出图。", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("world", { seriesId: params.seriesId }) }, "返回世界观 →"),
  ]);
  const host = el("div", { class: "v2-stack" });
  root.appendChild(host);
  let series = [];
  let slots = [];
  let items = [];
  let error = "";
  let busy = false;
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    series = list.items || list.series || [];
    if (!series.length) { host.replaceChildren(empty("请先创建世界观，再选择槽位 Spec。")); return; }
    const selectedID = params.seriesId || series[0].id;
    const picker = el("select", { class: "select", "aria-label": "对比世界观" }, ...series.map((item) => el("option", { value: item.id, selected: item.id === selectedID }, item.name || item.id)));
    const slotPicker = el("select", { class: "select", "aria-label": "对比槽位" });
    const styleInput = el("input", { class: "input", value: "", placeholder: "ZM-001, ZM-002（2–4 个）", "aria-label": "style_id 列表" });
    const results = el("div", { class: "v2-compare-grid" });
    async function loadSlots(id) {
      const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
      slots = detail.slots || [];
      slotPicker.replaceChildren(...slots.map((slot) => el("option", { value: slot.id }, `${String(slot.slot_no).padStart(2, "0")} · ${slot.title || slot.role || slot.id}`)));
      results.replaceChildren(empty("选择槽位与 2–4 个 style_id 后开始 mock 对比。"));
    }
    picker.addEventListener("change", () => run(() => loadSlots(picker.value)));
    slotPicker.addEventListener("change", () => { items = []; results.replaceChildren(empty("槽位已切换，请重新执行 mock 对比。")); paint(); });
    async function compare() {
      if (busy) return;
      busy = true;
      error = "";
      items = [];
      paint();
      try {
        const detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(picker.value)}`);
        const specResult = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(picker.value)}/slots/${encodeURIComponent(slotPicker.value)}/spec`);
        items = await runStyleCompare(api, specResult.spec || detail.slots?.find((slot) => slot.id === slotPicker.value)?.constraints?.spec, styleInput.value.split(/[\s,，]+/));
      } catch (cause) { error = cause?.message || String(cause); }
      finally { busy = false; paint(); }
    }
    const controls = el("div", { class: "row v2-toolbar" },
      field("世界观", picker), field("槽位 Spec", slotPicker), field("style_id（2–4 个）", styleInput),
      el("button", { type: "button", class: "btn btn-primary", disabled: busy, onClick: () => run(compare) }, busy ? "编译中…" : "编译并 mock 对比")
    );
    function paint() {
      if (!root.isConnected) return;
      const summary = compareSummary(items);
      results.replaceChildren(...(items.length ? items.map((item, index) => el("article", { class: "v2-compare-card", dataset: { scope: item.scope } },
        el("strong", null, item.style_id), el("span", { class: "badge badge-warn" }, "probe · mock · 未出图"),
        el("p", { class: "muted" }, `字数 ${summary[index].prompt_chars}${index === 0 ? " · 基准" : ` · 较基准 ${summary[index].delta_chars >= 0 ? "+" : ""}${summary[index].delta_chars}`} 字 · provider 调用 0`),
        ...Object.entries(summary[index].ratios).map(([key, value]) => el("span", { class: "v2-compare-ratio" }, `${key} ${(value * 100).toFixed(1)}%`)),
        item.compiled?.prompt ? el("pre", { class: "v2-compile-readonly", tabindex: "0", "aria-label": `${item.style_id} 编译结果（只读）` }, item.compiled.prompt) : el("p", { class: "muted" }, "编译成功")
      )) : [empty("选择槽位与 2–4 个 style_id 后开始 mock 对比。")]));
      host.replaceChildren(controls, error ? errorPanel(new Error(error)) : null, section("并排编译结果", "只读编译预览；只验证风格分支的编译差异，不编辑、不出图", results));
    }
    async function run(task) { try { await task(); } catch (cause) { error = cause?.message || String(cause); paint(); } }
    await loadSlots(selectedID);
    picker.value = selectedID;
    paint();
  } catch (cause) {
    host.replaceChildren(errorPanel(cause, () => renderCompare(container, ctx, params)));
  }
}

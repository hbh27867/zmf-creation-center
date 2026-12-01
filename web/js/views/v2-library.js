import { clear, el, localImg, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { t } from "../zmf-labels.js";
import { detailsBox, empty, errorPanel, pageShell, section } from "./v2-ui.js";
import { installCreationStyles } from "./v2-creation-style.js";
import {
  PLATFORM_PRESETS, acceptedLibraryItems, createStoredZip, decodeBase64, downloadBlob, encodeImagePng, exportManifest,
  filterLibrary, platformExportEntries, safeFilePart, searchLibrary, timelineGroups,
} from "./v2-library-export.js";
import { publishCommandContext } from "./palette.js";

const STAR_KEY = "zmf-v2-library-stars";
const DARKROOM_KEY = "zmf-v2-library-darkroom";
function readJSON(key, fallback) { try { return JSON.parse(localStorage.getItem(key) || "null") ?? fallback; } catch { return fallback; } }
function writeJSON(key, value) { try { localStorage.setItem(key, JSON.stringify(value)); } catch {} }

const ORIENTATION_LABEL = { landscape: "横版", portrait: "竖版", "16x9": "横版", "9x16": "竖版", "3x4": "方图" };
function orientationLabel(value) { return ORIENTATION_LABEL[value] || value || "—"; }
function specText(item) {
  return typeof item.spec === "string" ? item.spec : JSON.stringify(item.spec || {}, null, 2);
}

export async function renderLibrary(container, ctx, params = {}) {
  publishCommandContext(ctx, "works", params);
  installCreationStyles();
  const state = { series_id: params.seriesId || "", slot_no: "", orientation: "", verdict: "", style: "", color: "", q: "", view: "grid", darkroom: readJSON(DARKROOM_KEY, true), fts: false };
  const root = pageShell(container, "成品库", "所有入选和备选的图", [], {
    howto: [
      "这里只有审图时标了入选或备选的图。",
      "用筛选找图，星标是本机记号。",
      "要发布就按平台导出 ZIP，文件名已按系列和格号排好。",
    ],
    helpKey: "works",
  });
  const host = el("div", { class: "v2-stack" }); root.appendChild(host);
  let seriesList = [], details = [], all = [], master = [], stars = readJSON(STAR_KEY, {});
  try {
    const response = await v2Api.request("GET", "/api/zmf/series");
    seriesList = response.items || response.series || [];
    if (!root.isConnected) return;
    for (const series of seriesList) {
      try { details.push(await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(series.id)}`)); }
      catch (error) { toast(`${series.name || series.id} 读取失败：${error.message}`); }
    }
    const withStars = (items) => items.map((item) => ({ ...item, starred: Boolean(stars[item.id] || item.starred) }));
    master = acceptedLibraryItems(details);
    all = withStars(master);

    // 「你现在该做」一行：入选与备选张数。
    const selectedCount = master.filter((item) => item.verdict === "selected").length;
    const backupCount = master.filter((item) => item.verdict === "backup").length;
    const headDiv = root.querySelector(".v2-page-head > div");
    if (headDiv) headDiv.appendChild(el("p", { class: "v2-doing" }, `你现在该做：共 ${selectedCount} 张入选，${backupCount} 张备选`));

    const grid = el("div", { class: "v2-library-grid", dataset: { role: "library-grid" } });
    const note = el("p", { class: "muted", role: "status", dataset: { role: "library-note" } }, "");
    host.appendChild(section("筛选与导出", "按系列、格号、画风等筛选；导出按格号排序打包 ZIP", toolbar(), note));
    host.appendChild(grid);
    paint();

    function toolbar() {
      const wrap = el("div", { class: "v2-stack" });
      const select = (key, label, options) => {
        const entries = options.map((opt) => typeof opt === "object" && opt !== null ? opt : { value: opt, label: key === "verdict" ? t(opt) : String(opt) });
        const node = el("select", { class: "select select-sm", "aria-label": label },
          el("option", { value: "" }, `全部${label}`),
          ...entries.map((entry) => el("option", { value: entry.value, selected: String(state[key]) === String(entry.value) }, entry.label)));
        node.addEventListener("change", () => { state[key] = node.value; paint(); }); return node;
      };
      const search = el("input", { class: "input", type: "search", value: state.q, placeholder: "搜索系列、格号、画风…", "aria-label": "搜索" });
      let timer, searchSequence = 0;
      search.addEventListener("input", () => {
        clearTimeout(timer); const sequence = ++searchSequence;
        timer = setTimeout(async () => {
          state.q = search.value;
          if (state.q.trim()) await serverSearch(sequence);
          else { state.fts = false; all = withStars(master); paint(); }
        }, 220);
      });
      const viewButton = el("button", { type: "button", class: "btn btn-sm", "aria-pressed": String(state.view === "timeline"), onclick: () => { state.view = state.view === "timeline" ? "grid" : "timeline"; syncViewButtons(); paint(); } }, "时间线");
      const darkroomButton = el("button", { type: "button", class: "btn btn-sm", "aria-pressed": String(state.darkroom), onclick: () => { state.darkroom = !state.darkroom; writeJSON(DARKROOM_KEY, state.darkroom); syncViewButtons(); paint(); } }, "暗房");
      function syncViewButtons() {
        viewButton.textContent = state.view === "timeline" ? "网格" : "时间线";
        viewButton.setAttribute("aria-pressed", String(state.view === "timeline"));
        darkroomButton.setAttribute("aria-pressed", String(state.darkroom));
      }
      syncViewButtons();
      wrap.append(el("div", { class: "v2-filter-row" },
        select("series_id", "系列", seriesList.map((s) => ({ value: s.id, label: s.name || s.id }))), select("slot_no", "格", Array.from({ length: 15 }, (_, i) => i + 1)),
        select("orientation", "横竖", [...new Set(master.map((x) => x.orientation))]), select("verdict", "入选或备选", ["selected", "backup"]),
        select("style", "画风", [...new Set(master.map((x) => x.style).filter(Boolean))]), select("color", "光色", [...new Set(master.map((x) => x.color).filter(Boolean))]), search,
        viewButton, darkroomButton),
      el("div", { class: "row v2-export-row" }, el("span", { class: "muted" }, "按平台导出 ZIP，文件名已按系列和格号排好，不改图片比例"),
        ...Object.entries(PLATFORM_PRESETS).map(([key, preset]) => el("button", { type: "button", class: "btn btn-sm", onclick: () => { void exportPlatform(key); } }, `导出到 ${preset.label}（ZIP）`))));
      return wrap;
    }
    async function serverSearch(sequence) {
      try {
        const result = await v2Api.request("GET", `/api/zmf/library?${new URLSearchParams({ q: state.q })}`);
        if (sequence !== searchSequence) return;
        const items = result.items || result.candidates || [];
        if (!Array.isArray(items)) throw new Error("搜索响应格式不正确");
        state.fts = true;
        // Server-returned IDs stay authoritative; fields hydrate through the known detail map.
        const byId = new Map(master.map((item) => [item.id, item]));
        all = withStars(items.map((item) => ({ ...(byId.get(item.id || item.candidate?.id) || {}), ...item, id: item.id || item.candidate?.id, verdict: item.verdict || item.candidate?.verdict || byId.get(item.id || item.candidate?.id)?.verdict || "" })));
        note.textContent = `搜到 ${all.length} 条`;
        paint();
      } catch {
        if (sequence !== searchSequence) return;
        state.fts = false; all = withStars(master); paint();
        note.textContent = "搜索端点未接入，当前用本机候选数据在浏览器内搜索出图单字段。";
      }
    }
    function visible() { return filterLibrary(state.fts ? all : searchLibrary(all, state.q), state); }
    function paint() {
      clear(grid);
      const items = visible();
      grid.classList.toggle("v2-darkroom", state.darkroom);
      grid.classList.toggle("is-timeline", state.view === "timeline");
      grid.dataset.count = String(items.length);
      if (!items.length) return grid.appendChild(empty("当前筛选下还没有入选或备选的图。", {
        label: "去审图",
        onClick: () => ctx.go("review"),
      }));
      if (state.view === "timeline") {
        for (const [day, rows] of timelineGroups(items)) grid.appendChild(el("section", { class: "v2-timeline-day" }, el("h3", null, day), el("div", { class: "v2-library-grid-inner" }, ...rows.map(card))));
      } else items.forEach((item) => grid.appendChild(card(item)));
    }
    function card(item) {
      const star = el("button", { type: "button", class: "btn btn-sm", "aria-pressed": String(item.starred), onclick: () => {
        item.starred = !item.starred; stars[item.id] = item.starred; writeJSON(STAR_KEY, stars);
        star.textContent = item.starred ? "★ 已星标" : "☆ 星标"; star.setAttribute("aria-pressed", String(item.starred));
        v2Api.request("POST", `/api/zmf/library/${encodeURIComponent(item.id)}/star`, { starred: item.starred }).catch(() => {});
      } }, item.starred ? "★ 已星标" : "☆ 星标");
      const seriesName = item.series_name || item.series_id;
      return el("article", { class: "card v2-library-card", dataset: { imageId: item.id, verdict: item.verdict } },
        el("figure", { class: "v2-library-figure" }, artOf(item, item.slot_title || item.id)),
        el("div", { class: "muted" }, `${seriesName} · 第 ${String(item.slot_no).padStart(2, "0")} 格`), el("strong", null, item.slot_title || item.id),
        el("div", { class: "row v2-library-badges" },
          el("span", { class: "badge " + (item.verdict === "selected" ? "badge-ok" : "") }, t(item.verdict)),
          el("span", { class: "badge" }, orientationLabel(item.orientation)),
          el("span", { class: "badge" }, item.style || "无画风"),
          el("span", { class: "badge" }, item.color || "无色")),
        detailsBox("出图单详情", [
          ["系列", seriesName],
          ["格号", `第 ${String(item.slot_no).padStart(2, "0")} 格`],
          ["图片路径", item.image || "—"],
          ["提示词原文", specText(item)],
        ]),
        el("div", { class: "row v2-library-actions" }, star,
          el("button", { type: "button", class: "btn btn-sm", onclick: () => { void reveal(item); } }, "打开文件夹"),
          el("button", { type: "button", class: "btn btn-sm", onclick: () => ctx.go("review", { seriesId: item.series_id, slotId: item.slot_id, candidateId: item.id }) }, "去审图"))
      );
    }
    function artOf(item, alt) {
      const src = item.thumb || item.image;
      return src ? el("img", { class: "v2-art", src: localImg(src), alt: alt || "", loading: "lazy", decoding: "async" }) : el("div", { class: "v2-image-missing" }, "无图");
    }
    async function reveal(item) {
      try {
        const result = await v2Api.request("POST", `/api/zmf/library/${encodeURIComponent(item.id)}/reveal`, {});
        toast(`已请求在文件夹中显示${result?.path ? `：${result.path}` : ""}`);
      } catch { toast(`文件位置：${item.image || "未知"}（待接入 reveal 端点）`); }
    }
    async function exportPlatform(platform) {
      const items = visible();
      if (!items.length) return toast("当前筛选下没有可导出的成品");
      const preset = PLATFORM_PRESETS[platform];
      const entries = platformExportEntries(items, platform);
      const base = `${safeFilePart(items[0].series_id)}_${platform}`;
      try {
        // Server-side ZIP writes atomically next to the ledger; prefer it when the endpoint exists.
        try {
          const result = await v2Api.request("POST", "/api/zmf/library/export", { platform, ids: entries.map((entry) => entry.item.id), filenames: entries.map((entry) => entry.name) });
          if (result?.path) return toast(`已导出到：${result.path}`);
          if (result?.zip_base64) { downloadBlob(new Blob([decodeBase64(result.zip_base64)], { type: "application/zip" }), `${base}.zip`); return toast(`已按格号导出 ${entries.length} 张（${preset.label} ${preset.orientation}）`); }
        } catch { /* documented fallback: local stored ZIP, no new shared routes required */ }
        const files = [{ name: "manifest.csv", data: new TextEncoder().encode(exportManifest(items, platform)) }];
        for (const entry of entries) {
          const source = entry.item.image;
          if (!source) throw new Error(`${entry.name} 缺少图片路径`);
          files.push({ name: entry.name, data: await encodeImagePng(localImg(source)) });
        }
        downloadBlob(new Blob([createStoredZip(files)], { type: "application/zip" }), `${base}.zip`);
        toast(`已按格号导出 ${entries.length} 张（${preset.label} ${preset.orientation}，本机打包 ZIP）`);
      } catch (error) { toast(`导出失败：${error.message}`); }
    }
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderLibrary(container, ctx, params))); }
}

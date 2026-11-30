import { clear, el, localImg, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { errorPanel, pageShell, section } from "./v2-ui.js";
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

export async function renderLibrary(container, ctx, params = {}) {
  publishCommandContext(ctx, "works", params);
  installCreationStyles();
  const state = { series_id: params.seriesId || "", slot_no: "", orientation: "", verdict: "", style: "", color: "", q: "", view: "grid", darkroom: readJSON(DARKROOM_KEY, true), fts: false };
  const root = pageShell(container, "壁纸成品库", "只收人工 selected / backup。星标保存在本机；导出按 slot_no 排序并打包 ZIP。", []);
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
    const grid = el("div", { class: "v2-library-grid", dataset: { role: "library-grid" } });
    const note = el("p", { class: "muted", role: "status", dataset: { role: "library-note" } }, "");
    host.appendChild(section("筛选与导出", "FTS5 搜索 Spec 字段", toolbar(), note));
    host.appendChild(grid);
    paint();

    function toolbar() {
      const wrap = el("div", { class: "v2-stack" });
      const select = (key, label, options) => {
        const node = el("select", { class: "select select-sm", "aria-label": label }, el("option", { value: "" }, `全部${label}`), ...options.map((value) => el("option", { value, selected: String(state[key]) === String(value) }, String(value))));
        node.addEventListener("change", () => { state[key] = node.value; paint(); }); return node;
      };
      const search = el("input", { class: "input", type: "search", value: state.q, placeholder: "FTS5 搜索 Spec 字段…", "aria-label": "搜索 Spec" });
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
        viewButton.textContent = state.view === "timeline" ? "网格" : "时间线"; viewButton.setAttribute("aria-pressed", String(state.view === "timeline"));
        darkroomButton.setAttribute("aria-pressed", String(state.darkroom)); darkroomButton.classList.toggle("btn-primary", state.darkroom);
      }
      syncViewButtons();
      wrap.append(el("div", { class: "v2-filter-row" },
        select("series_id", "世界观", seriesList.map((s) => s.id)), select("slot_no", "槽位", Array.from({ length: 15 }, (_, i) => i + 1)),
        select("orientation", "画幅", [...new Set(master.map((x) => x.orientation))]), select("verdict", "判定", ["selected", "backup"]),
        select("style", "画风", [...new Set(master.map((x) => x.style).filter(Boolean))]), select("color", "颜色", [...new Set(master.map((x) => x.color).filter(Boolean))]), search,
        viewButton, darkroomButton),
      el("div", { class: "row v2-export-row" }, el("span", { class: "muted" }, "按平台导出 ZIP · 文件名 {series_id}_{slot_no:02d}_{orientation}.png · 不改图片比例"),
        ...Object.entries(PLATFORM_PRESETS).map(([key, preset]) => el("button", { type: "button", class: "btn btn-sm", onclick: () => { void exportPlatform(key); } }, `导出${preset.label} ${preset.orientation} ZIP`))));
      return wrap;
    }
    async function serverSearch(sequence) {
      try {
        const result = await v2Api.request("GET", `/api/zmf/library?${new URLSearchParams({ q: state.q })}`);
        if (sequence !== searchSequence) return;
        const items = result.items || result.candidates || [];
        if (!Array.isArray(items)) throw new Error("FTS 响应格式不正确");
        state.fts = true;
        // Server-returned IDs stay authoritative; fields hydrate through the known detail map.
        const byId = new Map(master.map((item) => [item.id, item]));
        all = withStars(items.map((item) => ({ ...(byId.get(item.id || item.candidate?.id) || {}), ...item, id: item.id || item.candidate?.id, verdict: item.verdict || item.candidate?.verdict || byId.get(item.id || item.candidate?.id)?.verdict || "" })));
        note.textContent = `FTS5 服务端搜索：${all.length} 条`;
        paint();
      } catch {
        if (sequence !== searchSequence) return;
        state.fts = false; all = withStars(master); paint();
        note.textContent = "FTS5 端点未接入，当前用本地候选数据在浏览器内搜索 Spec 字段。";
      }
    }
    function visible() { return filterLibrary(state.fts ? all : searchLibrary(all, state.q), state); }
    function paint() {
      clear(grid);
      const items = visible();
      grid.classList.toggle("v2-darkroom", state.darkroom);
      grid.classList.toggle("is-timeline", state.view === "timeline");
      grid.dataset.count = String(items.length);
      if (!items.length) return grid.appendChild(el("div", { class: "v2-empty", style: { gridColumn: "1 / -1" } }, "当前筛选下暂无 selected / backup 成品。"));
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
      return el("article", { class: "card v2-library-card", dataset: { imageId: item.id, verdict: item.verdict } },
        el("figure", { class: "v2-library-figure" }, artOf(item, item.slot_title || item.id)),
        el("div", { class: "mono muted" }, `${item.series_id} · ${String(item.slot_no).padStart(2, "0")}`), el("strong", null, item.slot_title || item.id),
        el("div", { class: "row v2-library-badges" }, el("span", { class: "badge " + (item.verdict === "selected" ? "badge-ok" : "") }, item.verdict), el("span", { class: "badge" }, item.orientation), el("span", { class: "badge" }, item.style || "无画风"), el("span", { class: "badge" }, item.color || "无色")),
        el("details", { class: "v2-library-spec" }, el("summary", null, "Spec"), el("pre", { class: "mono" }, typeof item.spec === "string" ? item.spec : JSON.stringify(item.spec || {}, null, 2))),
        el("div", { class: "row v2-library-actions" }, star,
          el("button", { type: "button", class: "btn btn-sm", onclick: () => { void reveal(item); } }, "在文件夹中显示"),
          el("button", { type: "button", class: "btn btn-sm", onclick: () => ctx.go("review", { seriesId: item.series_id, slotId: item.slot_id, candidateId: item.id }) }, "去晨审")),
        el("p", { class: "mono muted v2-library-path", title: item.image || "" }, item.image || "路径未知"));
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
          if (result?.zip_base64) { downloadBlob(new Blob([decodeBase64(result.zip_base64)], { type: "application/zip" }), `${base}.zip`); return toast(`已按 slot 导出 ${entries.length} 张（${preset.label} ${preset.orientation}）`); }
        } catch { /* documented fallback: local stored ZIP, no new shared routes required */ }
        const files = [{ name: "manifest.csv", data: new TextEncoder().encode(exportManifest(items, platform)) }];
        for (const entry of entries) {
          const source = entry.item.image;
          if (!source) throw new Error(`${entry.name} 缺少图片路径`);
          files.push({ name: entry.name, data: await encodeImagePng(localImg(source)) });
        }
        downloadBlob(new Blob([createStoredZip(files)], { type: "application/zip" }), `${base}.zip`);
        toast(`已按 slot 导出 ${entries.length} 张（${preset.label} ${preset.orientation}，本机 ZIP）`);
      } catch (error) { toast(`导出失败：${error.message}`); }
    }
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderLibrary(container, ctx, params))); }
}

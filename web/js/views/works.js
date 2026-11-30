import { api, clear, closeModal, copyText, el, localImg, onEvent, showModal, toast } from "../api.js";
import { createCardSizeSwitcher, masonry } from "../masonry.js";
import { openLayoutEditorModal, openStyleEditorModal } from "./resource-editor.js";
import { drawPosts, openPostEditor } from "./posts.js";
import { renderLibrary } from "./v2-library.js";
import { publishCommandContext } from "./palette.js";

const state = {
  tab: "local", // local | posts
  q: "",
  mode: "",
  starred: false,
};

export async function renderWorks(root, ctx, params = {}) {
  publishCommandContext(ctx, "works", params);
  return renderLibrary(root, ctx, params);
}

async function renderLegacyWorks(root, ctx, params = {}) {
  if (params.tab === "local" || params.tab === "posts") state.tab = params.tab;
  clear(root);
  if (params.openPost) {
    state.tab = "posts";
    return openPostEditor(root, ctx, params.openPost, () => renderWorks(root, ctx));
  }

  const tabBar = el("div", { class: "tabs" });
  [
    ["local", "本地作品库"],
    ["posts", "笔记"],
  ].forEach(([k, label]) => {
    tabBar.appendChild(el("button", {
      type: "button",
      class: "tab" + (state.tab === k ? " active" : ""),
      onClick: () => { state.tab = k; renderWorks(root, ctx); },
    }, label));
  });

  const sizeSwitcher = createCardSizeSwitcher({
    storageKey: "handraw_works_size",
    host: root,
  });

  root.appendChild(el("div", { class: "page-head" },
    el("div", { class: "row" },
      el("h1", { class: "page-title" }, "作品中心"),
      tabBar
    ),
    el("div", { class: "row", style: { gap: "8px", flexWrap: "wrap", alignItems: "center" } },
      el("button", { type: "button", class: "btn btn-sm btn-primary", onClick: () => ctx.go("create") }, "+ 新建创作"),
      sizeSwitcher.el
    )
  ));

  const stage = el("div");
  root.appendChild(stage);

  async function draw() {
    clear(stage);
    if (state.tab === "local") await drawLocal(stage, ctx, root);
    else if (state.tab === "posts") await drawPosts(stage, ctx, (id) => renderWorks(root, ctx, { openPost: id }));

  }

  await draw();
  if (params.openRun) openRunDetail(params.openRun, ctx, draw);
}

async function drawLocal(stage, ctx, root) {
  const searchIn = el("input", { class: "input", type: "search", value: state.q, placeholder: "搜标题、主题、提示词…", style: { maxWidth: "240px" } });
  const modeSel = el("select", { class: "select select-sm" },
    el("option", { value: "" }, "全部类型"),
    ...[["quick", "快门"], ["single", "单图"], ["series", "系列"], ["article", "文章配图"], ["canvas", "画布"]].map(([v, l]) => el("option", { value: v, selected: state.mode === v }, l))
  );
  const starBtn = el("button", {
    type: "button",
    class: "pill-btn" + (state.starred ? " pill-accent" : ""),
    onClick: () => { state.starred = !state.starred; loadGrid(); starBtn.className = "pill-btn" + (state.starred ? " pill-accent" : ""); },
  }, "★ 只看星标");

  let timer = null;
  searchIn.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(() => { state.q = searchIn.value; loadGrid(); }, 180); });
  modeSel.addEventListener("change", () => { state.mode = modeSel.value; loadGrid(); });

  const filterBar = el("div", { class: "row", style: { marginBottom: "14px" } }, searchIn, modeSel, starBtn);
  const grid = masonry();
  stage.appendChild(filterBar);
  stage.appendChild(grid);

  async function loadGrid() {
    const qs = new URLSearchParams({
      q: state.q,
      mode: state.mode,
      starred: state.starred ? "1" : "",
      hasImages: "1",
      limit: "60",
    });
    const res = await api("GET", `/api/works?${qs.toString()}`).catch(() => ({ items: [] }));
    const items = (res.items || []).filter((run) => (run.images || []).some((i) => i.status === "done" && i.path));
    clear(grid);
    if (!items.length) {
      grid.appendChild(el("div", { class: "card muted", style: { gridColumn: "1 / -1" } }, "当前筛选下暂无本地作品。所有生成的图片默认均保存于本地目录。"));
      return;
    }
    items.forEach((run) => {
      const doneImgs = (run.images || []).filter((i) => i.status === "done" && i.path);
      const im = doneImgs[0];
      const src = im.thumb ? localImg(im.thumb) : localImg(im.path);
      let runMeta = {};
      try { runMeta = typeof run.meta === "string" ? JSON.parse(run.meta) : (run.meta || {}); } catch {}
      const isDirectCard = Boolean(runMeta.directPrompt);
      grid.appendChild(el("div", { class: "style-card", onClick: () => openRunDetail(run.id, ctx, loadGrid) },
        el("img", { class: "style-thumb", src, alt: run.title || "", loading: "lazy" }),
        el("div", { class: "style-body" },
          el("div", { class: "row", style: { justifyContent: "space-between" } },
            isDirectCard
              ? el("span", { class: "badge badge-direct" }, "⚡ 直出")
              : el("span", { class: "badge" }, run.mode || "single"),
            el("span", { class: "muted" }, "仅本地")
          ),
          el("div", { class: "style-name" }, (run.starred ? "★ " : "") + (run.title || "未命名作品")),
          el("div", { class: "muted" }, `${run.modelLabel || run.model} · ${doneImgs.length} 张`)
        )
      ));
    });
  }

  const unsub = onEvent((msg) => {
    if (!root.isConnected || state.tab !== "local") {
      unsub();
      return;
    }
    if (msg.type === "job" || msg.type === "run") loadGrid();
  });

  await loadGrid();
}

function parseRunRecipe(run) {
  let rec = {};
  try {
    rec = typeof run?.recipe === "string" ? JSON.parse(run.recipe) : (run?.recipe || {});
  } catch {
    rec = {};
  }
  const uniq = (arr) => Array.from(new Set(arr.map((x) => String(x || "").trim()).filter(Boolean)));
  const styleIds = uniq([
    ...(Array.isArray(rec.styleIds) ? rec.styleIds : []),
    rec.style,
    rec.style1,
    rec.style2,
  ]);
  const layoutId = String(rec.layoutId || rec.layout || "").trim();
  const colors = uniq([...(Array.isArray(rec.colors) ? rec.colors : []), rec.color]);
  const tones = uniq([...(Array.isArray(rec.tones) ? rec.tones : []), rec.tone]);
  const mood = String(rec.mood || "").trim();
  const ratio = String(rec.ratio || "").trim();
  const mode = String(rec.mode || run?.mode || "").trim();
  const quality = String(rec.quality || rec.resolution || "").trim();
  const shootType = String(rec.shootType || "").trim();
  const sc021Type = String(rec.sc021Type || "").trim();
  const count = Number(rec.count || 0) || 0;
  return { raw: rec, styleIds, layoutId, colors, tones, mood, ratio, mode, quality, shootType, sc021Type, count };
}

function extractExpandedPrompts(run, doneImages) {
  const perImage = [];
  (doneImages || []).forEach((im, idx) => {
    const p = String(im?.prompt || "").trim();
    if (p) perImage.push({ label: `图 #${idx + 1}`, prompt: p, theme: String(im?.theme || "").trim() });
  });
  const zh = String(run?.promptZh || "").trim();
  const en = String(run?.promptEn || "").trim();
  const distinctPerImage = new Set(perImage.map((x) => x.prompt));
  const defaultPrompt = perImage[0]?.prompt || zh || en || "";
  return {
    perImage,
    hasMultiImagePrompts: distinctPerImage.size > 1,
    zh,
    en,
    defaultPrompt,
  };
}

function modeLabel(mode) {
  const m = {
    quick: "快门",
    single: "单图",
    series: "系列",
    article: "文章配图",
    canvas: "画布",
    poster: "海报",
    edit: "局部改图",
    "graphic-text": "图文模式",
    "pure-image": "纯图模式",
  };
  return m[mode] || mode;
}

function formatRecipeItemLabel(item) {
  if (!item) return "";
  if (typeof item === "string") return item;
  const id = String(item.id || "").trim();
  const name = String(item.name || "").trim();
  if (id && name && id.toLowerCase() !== name.toLowerCase()) return `${id} · ${name}`;
  return id || name;
}

async function openRunDetail(runId, ctx, onChanged) {
  let detail;
  try {
    detail = await api("GET", `/api/works/${encodeURIComponent(runId)}`);
  } catch (e) {
    toast(e.message);
    return;
  }
  const run = detail.run;
  const versions = detail.versions || [];
  const doneImages = (run.images || []).filter((i) => i.status === "done" && i.path);
  const doneVersions = versions.filter((v) => v.id === run.id || v.status === "done");
  const fallbackRec = parseRunRecipe(run);
  const rr = detail.resolvedRecipe || {};
  const styleLabels = Array.isArray(rr.styles) && rr.styles.length
    ? rr.styles.map(formatRecipeItemLabel).filter(Boolean)
    : fallbackRec.styleIds;
  const layoutLabel = rr.layout ? formatRecipeItemLabel(rr.layout) : (rr.layoutId || fallbackRec.layoutId);
  const colorLabels = Array.isArray(rr.colorItems) && rr.colorItems.length
    ? rr.colorItems.map(formatRecipeItemLabel).filter(Boolean)
    : (Array.isArray(rr.colors) && rr.colors.length ? rr.colors : fallbackRec.colors);
  const toneLabels = Array.isArray(rr.toneItems) && rr.toneItems.length
    ? rr.toneItems.map(formatRecipeItemLabel).filter(Boolean)
    : (Array.isArray(rr.tones) && rr.tones.length ? rr.tones : fallbackRec.tones);
  const parsedRec = {
    raw: {
      ...fallbackRec.raw,
      styleIds: (Array.isArray(rr.styleIds) && rr.styleIds.length ? rr.styleIds : fallbackRec.styleIds),
      layoutId: rr.layoutId || fallbackRec.layoutId || "",
      colors: (Array.isArray(rr.colors) && rr.colors.length ? rr.colors : fallbackRec.colors),
      tones: (Array.isArray(rr.tones) && rr.tones.length ? rr.tones : fallbackRec.tones),
      mood: rr.mood || fallbackRec.mood || "",
      ratio: rr.ratio || fallbackRec.ratio || "",
      mode: rr.mode || fallbackRec.mode || "",
      resolution: rr.resolution || "",
      quality: rr.quality || fallbackRec.quality || "",
    },
    styleIds: (Array.isArray(rr.styleIds) && rr.styleIds.length ? rr.styleIds : fallbackRec.styleIds),
    styleLabels,
    layoutId: rr.layoutId || fallbackRec.layoutId || "",
    layoutLabel,
    colors: (Array.isArray(rr.colors) && rr.colors.length ? rr.colors : fallbackRec.colors),
    colorLabels,
    tones: (Array.isArray(rr.tones) && rr.tones.length ? rr.tones : fallbackRec.tones),
    toneLabels,
    mood: rr.mood || fallbackRec.mood || "",
    ratio: rr.ratio || fallbackRec.ratio || "",
    mode: rr.mode || fallbackRec.mode || "",
    resolution: rr.resolution || "",
    quality: rr.quality || fallbackRec.quality || "",
    text: rr.text || "",
    extra: rr.extra || "",
    redraw: Boolean(rr.redraw),
    shootType: rr.shootType || fallbackRec.shootType || "",
    sc021Type: rr.sc021Type || fallbackRec.sc021Type || "",
  };
  const expandedInfo = extractExpandedPrompts(run, doneImages);
  const originalReqText = String(run.originalRequest || "").trim();
  const isDirectPrompt = Boolean(detail.isDirectPrompt);
  const galleryLabelOf = (gid) => ({
    "ruic-poses": "姿态图鉴",
    "ruic-costumes": "衣装图鉴",
    "ruic-faces": "人像图鉴",
  }[String(gid || "")] || String(gid || "开源图鉴"));

  // Shared modal state
  let activeIdx = 0;
  let zoomed = false;
  let trashArmed = false;
  let trashTimer = null;

  // ---------- LEFT STAGE: Museum-paper hero viewer + filmstrip + action dock ----------
  const stageMetaEl = el("span", { class: "wd-meta-pill" }, "");
  const zoomBtn = el("button", { type: "button", class: "wd-meta-pill", style: { cursor: "pointer" } }, "🔍 放大查看");
  const versionStrip = el("div", { class: "row", style: { gap: "4px", flexWrap: "wrap" } });
  if (doneVersions.length > 1) {
    doneVersions.forEach((v, idx) => {
      versionStrip.appendChild(el("button", {
        type: "button",
        class: "pill-btn" + (v.id === run.id ? " pill-accent" : ""),
        style: { padding: "2px 8px", fontSize: "11.5px" },
        onClick: () => { closeModal(); openRunDetail(v.id, ctx, onChanged); },
      }, `v${idx + 1}`));
    });
  }

  const stageTop = el("div", { class: "wd-stage-top" },
    el("div", { class: "row", style: { gap: "6px", flexWrap: "wrap" } }, stageMetaEl, versionStrip),
    zoomBtn
  );

  const heroImg = el("img", { class: "wd-hero-img", alt: run.title || "作品预览" });
  const emptyHero = el("div", { class: "muted" }, "暂无已完成图片");
  const prevBtn = el("button", { type: "button", class: "wd-nav-btn is-prev", "aria-label": "上一张" }, "‹");
  const nextBtn = el("button", { type: "button", class: "wd-nav-btn is-next", "aria-label": "下一张" }, "›");
  const canvasWrap = el("div", { class: "wd-canvas-wrap" },
    doneImages.length ? heroImg : emptyHero,
    doneImages.length > 1 ? prevBtn : null,
    doneImages.length > 1 ? nextBtn : null
  );

  const setZoom = (next) => {
    zoomed = Boolean(next);
    canvasWrap.classList.toggle("is-zoomed", zoomed);
    zoomBtn.textContent = zoomed ? "↺ 还原适应" : "🔍 放大查看";
  };
  heroImg.addEventListener("click", () => setZoom(!zoomed));
  zoomBtn.addEventListener("click", () => setZoom(!zoomed));

  const filmstripEl = el("div", { class: "wd-filmstrip" });
  const copyImgBtn = el("button", { type: "button", class: "btn btn-sm" }, "📋 复制图片");
  const editImgBtn = el("button", { type: "button", class: "btn btn-sm" }, "🎨 垫图");
  const remixRecipeBtn = el("button", {
    type: "button",
    class: "btn btn-sm btn-accent-soft",
    onClick: () => {
      const curImg = doneImages[activeIdx] || doneImages[0];
      const activePrompt = String(curImg?.prompt || expandedInfo.defaultPrompt || originalReqText || run.title || "").trim();
      closeModal();
      if (isDirectPrompt) {
        ctx.go("create", {
          directPrompt: true,
          ratio: parsedRec.ratio || "",
          theme: activePrompt,
        });
      } else {
        ctx.go("create", {
          directPrompt: false,
          recipe: parsedRec.raw,
          theme: originalReqText || run.title || "",
        });
      }
    },
  }, isDirectPrompt ? "⚡ 同提示词再画" : "✨ 同配方再画");
  const exportBanner = el("div", { class: "wd-export-banner", hidden: true });
  const showExportBanner = (info) => {
    clear(exportBanner);
    const fullPath = String(info?.path || "");
    const fileName = String(info?.fileName || fullPath.split(/[\\/]/).pop() || "作品导出.zip");
    exportBanner.appendChild(el("div", { class: "wd-export-info" },
      el("strong", { style: { color: "#1e5638" } }, `✓ 已导出 ZIP：${fileName}`),
      el("span", { class: "wd-export-path mono", title: fullPath }, fullPath)
    ));
    exportBanner.appendChild(el("div", { class: "wd-export-actions" },
      el("button", {
        type: "button",
        class: "btn btn-sm btn-primary",
        onClick: async () => {
          try {
            await api("POST", `/api/works/${encodeURIComponent(run.id)}/reveal`, { path: fullPath });
          } catch (e) {
            toast(e.message || "打开目录失败");
          }
        },
      }, "📂 打开 ZIP 所在目录"),
      el("button", {
        type: "button",
        class: "btn btn-sm",
        onClick: async () => toast((await copyText(fullPath)) ? "已复制 ZIP 完整路径" : "复制失败"),
      }, "📋 复制路径"),
      el("button", {
        type: "button",
        class: "wd-ico-btn",
        "aria-label": "关闭导出提示",
        onClick: () => { exportBanner.hidden = true; },
      }, "✕")
    ));
    exportBanner.hidden = false;
  };

  const revealBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    title: "打开作品原图所在目录",
    onClick: () => api("POST", `/api/works/${encodeURIComponent(run.id)}/reveal`, {}),
  }, "📂 原图目录");
  const exportBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    title: isDirectPrompt
      ? "打包本作品所有图片与提示词记录为 ZIP，并在文件管理器中定位"
      : "打包本作品所有图片与配方记录为 ZIP，并在文件管理器中定位",
    onClick: async () => {
      exportBtn.disabled = true;
      exportBtn.textContent = "打包中…";
      try {
        const r = await api("POST", `/api/works/${encodeURIComponent(run.id)}/export`, { format: "zip", reveal: true });
        showExportBanner(r);
      } catch (e) {
        toast(e.message || "导出失败");
      } finally {
        exportBtn.disabled = false;
        exportBtn.textContent = "📦 导出 ZIP";
      }
    },
  }, "📦 导出 ZIP");

  copyImgBtn.addEventListener("click", async () => {
    const im = doneImages[activeIdx];
    if (!im) return;
    await api("POST", `/api/images/${encodeURIComponent(im.id)}/copy`);
    toast("图片已复制到剪贴板");
  });
  editImgBtn.addEventListener("click", () => {
    const im = doneImages[activeIdx];
    if (!im) return;
    closeModal();
    ctx.go("create", {
      directPrompt: isDirectPrompt,
      editImage: im.path,
      theme: (isDirectPrompt ? (im.prompt || expandedInfo.defaultPrompt) : originalReqText) || run.title,
    });
  });

  const extractStyleBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    title: "以当前作品为参考图提取自建画风",
    onClick: () => {
      const im = doneImages[activeIdx] || doneImages[0];
      if (!im?.path) return;
      const pText = String(im.prompt || expandedInfo.defaultPrompt || originalReqText || "").trim();
      openStyleEditorModal({ image: im.path, prompt: pText }, null, { stacked: true });
    },
  }, "🎨 提取画风");

  const extractLayoutBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    title: "以当前作品为参考图提取自建图型",
    onClick: () => {
      const im = doneImages[activeIdx] || doneImages[0];
      if (!im?.path) return;
      const pText = String(im.prompt || expandedInfo.defaultPrompt || originalReqText || "").trim();
      openLayoutEditorModal({ image: im.path, prompt: pText }, null, { stacked: true });
    },
  }, "📐 提取图型");

  const stageDock = el("div", { class: "wd-dock" },
    el("div", { class: "wd-dock-group" },
      doneImages.length ? copyImgBtn : null,
      doneImages.length ? editImgBtn : null,
      remixRecipeBtn,
      doneImages.length ? extractStyleBtn : null,
      doneImages.length ? extractLayoutBtn : null
    ),
    el("div", { class: "wd-dock-group" }, revealBtn, exportBtn)
  );

  const stageCol = el("div", { class: "wd-stage" },
    stageTop,
    canvasWrap,
    doneImages.length > 1 ? filmstripEl : null,
    exportBanner,
    stageDock
  );

  // ---------- RIGHT INSPECTOR: Inline title + icon actions + 2 focused tabs ----------
  let lastSavedTitle = run.title || "";
  const titleIn = el("input", {
    class: "wd-title-input",
    value: lastSavedTitle,
    placeholder: "未命名作品（点击编辑标题）",
    maxlength: 60,
    "aria-label": "作品标题",
  });
  const saveHint = el("span", { class: "wd-save-hint", hidden: true }, "✓ 已保存");
  const commitTitle = async () => {
    const next = titleIn.value.trim();
    if (!next || next === lastSavedTitle) {
      if (!next) titleIn.value = lastSavedTitle;
      return;
    }
    try {
      await api("PATCH", `/api/works/${encodeURIComponent(run.id)}`, { title: next });
      lastSavedTitle = next;
      run.title = next;
      saveHint.hidden = false;
      setTimeout(() => { saveHint.hidden = true; }, 1600);
      onChanged?.();
    } catch (e) {
      toast(e.message || "保存标题失败");
    }
  };
  titleIn.addEventListener("blur", commitTitle);
  titleIn.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); titleIn.blur(); }
  });

  const starBtn = el("button", {
    type: "button",
    class: "wd-ico-btn" + (run.starred ? " is-starred" : ""),
    title: run.starred ? "取消标星收藏" : "标星收藏",
    onClick: async () => {
      const next = !run.starred;
      await api("PATCH", `/api/works/${encodeURIComponent(run.id)}`, { starred: next });
      run.starred = next;
      starBtn.textContent = next ? "★" : "☆";
      starBtn.classList.toggle("is-starred", next);
      starBtn.title = next ? "取消标星收藏" : "标星收藏";
      toast(next ? "已标星收藏" : "已取消星标");
      onChanged?.();
    },
  }, run.starred ? "★" : "☆");

  const saveInspBtn = el("button", {
    type: "button",
    class: "wd-ico-btn",
    title: "暂存到本地灵感库",
    onClick: async () => {
      const activeImg = doneImages[activeIdx] || doneImages[0];
      const activePrompt = String(activeImg?.prompt || expandedInfo.defaultPrompt || originalReqText || run.title || "").trim();
      try {
        await api("POST", "/api/inspirations", {
          title: titleIn.value.trim() || run.title || "我的创作灵感",
          imagePath: activeImg?.path || "",
          prompt: activePrompt,
          promptZh: isDirectPrompt ? "" : (expandedInfo.zh || ""),
          source: "local",
          runId: run.id,
          recipe: isDirectPrompt ? {} : parsedRec.raw,
          suggestedStyle: isDirectPrompt ? "" : (parsedRec.styleIds[0] || ""),
        });
        toast("已暂存到本地灵感库，可随时 AI 整理");
      } catch (e) { toast(e.message); }
    },
  }, "💡");

  const trashBtn = el("button", {
    type: "button",
    class: "wd-ico-btn",
    title: "移入回收站",
    onClick: async () => {
      if (!trashArmed) {
        trashArmed = true;
        trashBtn.textContent = "确认删除?";
        trashBtn.classList.add("is-danger-arm");
        clearTimeout(trashTimer);
        trashTimer = setTimeout(() => {
          trashArmed = false;
          trashBtn.textContent = "🗑";
          trashBtn.classList.remove("is-danger-arm");
        }, 3500);
        return;
      }
      clearTimeout(trashTimer);
      await api("DELETE", `/api/works/${encodeURIComponent(run.id)}`);
      closeModal();
      toast("已移至 .trash 回收站");
      onChanged?.();
    },
  }, "🗑");

  const closeBtn = el("button", {
    type: "button",
    class: "wd-ico-btn",
    "aria-label": "关闭",
    title: "关闭 (Esc)",
    onClick: closeModal,
  }, "✕");

  const headBar = el("div", { class: "wd-head" },
    el("div", { class: "wd-title-wrap" }, titleIn, saveHint),
    el("div", { class: "wd-head-actions" }, starBtn, isDirectPrompt ? saveInspBtn : null, trashBtn, closeBtn)
  );

  // ---------- Details Tab Components ----------
  const directSpecsChips = [];
  const pushDirectChip = (k, v) => {
    if (!v) return;
    directSpecsChips.push(el("span", { class: "work-recipe-chip" }, el("span", { class: "k" }, k), el("strong", null, v)));
  };
  if (parsedRec.ratio) pushDirectChip("比例", parsedRec.ratio);
  if (parsedRec.resolution) pushDirectChip("分辨率", parsedRec.resolution);
  if (parsedRec.quality) pushDirectChip("规格", parsedRec.quality);
  if (run.modelLabel || run.model) pushDirectChip("生图模型", run.modelLabel || run.model);

  let activeDirectText = expandedInfo.defaultPrompt || originalReqText || "";
  const directPromptPre = el("pre", { class: "work-prompt-viewer mono", style: { fontSize: "12.5px" } }, activeDirectText || "（未记录生图提示词）");
  const copyDirectBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    onClick: async () => toast((await copyText(activeDirectText)) ? "已复制提示词" : "复制失败"),
  }, "📋 复制提示词");

  const directPromptCard = el("div", { class: "work-info-card", "data-work-section": "direct-prompt" },
    el("div", { class: "work-info-head" },
      el("div", { class: "work-info-title" },
        el("span", { class: "work-info-step is-direct" }, "⚡ 提示词直出"),
        "未调用手绘 Skill"
      ),
      copyDirectBtn
    ),
    directSpecsChips.length ? el("div", { class: "work-recipe-grid" }, ...directSpecsChips) : null,
    el("div", { class: "col", style: { gap: "4px" } },
      el("span", { class: "muted", style: { fontSize: "11.5px", fontWeight: "600" } }, "生图提示词（原样直出）"),
      directPromptPre
    )
  );

  const recipeChips = [];
  const pushChip = (k, v) => {
    if (!v) return;
    recipeChips.push(el("span", { class: "work-recipe-chip" }, el("span", { class: "k" }, k), el("strong", null, v)));
  };
  if (parsedRec.styleLabels.length) pushChip("画风", parsedRec.styleLabels.join(" + "));
  if (parsedRec.layoutLabel) pushChip("图型", parsedRec.layoutLabel);
  if (parsedRec.colorLabels.length) pushChip("主题色", parsedRec.colorLabels.join(" / "));
  if (parsedRec.toneLabels.length) pushChip("影调", parsedRec.toneLabels.join(" / "));
  if (parsedRec.mood) pushChip("情绪", parsedRec.mood);
  if (parsedRec.ratio) pushChip("比例", parsedRec.ratio);
  if (parsedRec.mode) pushChip("模式", modeLabel(parsedRec.mode));
  if (parsedRec.resolution) pushChip("分辨率", parsedRec.resolution);
  if (parsedRec.quality) pushChip("规格", parsedRec.quality);
  if (parsedRec.shootType) pushChip("景别", parsedRec.shootType);
  if (parsedRec.sc021Type) pushChip("版式", parsedRec.sc021Type);
  if (parsedRec.redraw) pushChip("重绘", "开启");
  if (parsedRec.text) pushChip("画面文案", parsedRec.text);
  if (parsedRec.extra) pushChip("补充要求", parsedRec.extra);
  if (run.modelLabel || run.model) pushChip("生图模型", run.modelLabel || run.model);

  const preSkillCard = el("div", { class: "work-info-card", "data-work-section": "pre-skill" },
    el("div", { class: "work-info-head" },
      el("div", { class: "work-info-title" },
        el("span", { class: "work-info-step" }, "① Skill 解析前"),
        "配方参数与原始输入"
      ),
      originalReqText ? el("button", {
        type: "button",
        class: "btn btn-sm",
        onClick: async () => toast((await copyText(originalReqText)) ? "已复制原始输入" : "复制失败"),
      }, "📋 复制") : null
    ),
    recipeChips.length
      ? el("div", { class: "work-recipe-grid" }, ...recipeChips)
      : el("span", { class: "muted", style: { fontSize: "12px" } }, "本次创作未选择画风/图型配方参数（纯提示词生图）。"),
    el("div", { class: "col", style: { gap: "4px" } },
      el("span", { class: "muted", style: { fontSize: "11.5px", fontWeight: "600" } }, "用户原始输入提示词"),
      el("pre", { class: "work-prompt-viewer" }, originalReqText || "（本次创作未单独记录用户原始输入）")
    )
  );

  let activeExpandedText = expandedInfo.defaultPrompt;
  const expandedPre = el("pre", { class: "work-prompt-viewer mono", style: { fontSize: "12px" } }, "");
  const expandedSwitchRow = el("div", { class: "row", style: { gap: "5px", flexWrap: "wrap" } });
  const copyExpandedBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    onClick: async () => toast((await copyText(activeExpandedText)) ? "已复制解析后提示词" : "复制失败"),
  }, "📋 复制");

  const syncPostSkillCard = () => {
    const curImg = doneImages[activeIdx];
    if (isDirectPrompt) {
      activeDirectText = String(curImg?.prompt || expandedInfo.defaultPrompt || originalReqText || "").trim();
      directPromptPre.textContent = activeDirectText || "（未记录生图提示词）";
      copyDirectBtn.hidden = !activeDirectText;
      return;
    }
    const variants = [];
    const pushVariant = (label, txt) => {
      const clean = String(txt || "").trim();
      if (!clean || variants.some((v) => v.txt === clean)) return;
      variants.push({ label, txt: clean });
    };
    if (curImg?.prompt) {
      pushVariant(doneImages.length > 1 ? `图 #${activeIdx + 1} 模型稿` : "生图模型实际稿", curImg.prompt);
    }
    pushVariant("中文解析稿", expandedInfo.zh);
    pushVariant("英文生图稿", expandedInfo.en);

    clear(expandedSwitchRow);
    const applyVariant = (txt, btn) => {
      activeExpandedText = txt;
      expandedPre.textContent = txt || "（未记录发给生图模型的解析后提示词）";
      copyExpandedBtn.hidden = !txt;
      expandedSwitchRow.querySelectorAll("button").forEach((b) => b.classList.toggle("pill-accent", b === btn));
    };
    if (variants.length > 1) {
      variants.forEach((v, idx) => {
        const b = el("button", {
          type: "button",
          class: "pill-btn" + (idx === 0 ? " pill-accent" : ""),
          style: { padding: "2px 8px", fontSize: "11.5px" },
          onClick: () => applyVariant(v.txt, b),
        }, v.label);
        expandedSwitchRow.appendChild(b);
      });
    }
    applyVariant(variants[0]?.txt || "", expandedSwitchRow.firstChild);
  };

  const postSkillCard = el("div", { class: "work-info-card", "data-work-section": "post-skill" },
    el("div", { class: "work-info-head" },
      el("div", { class: "work-info-title" },
        el("span", { class: "work-info-step" }, "② Skill 解析后"),
        "生图模型实际提示词"
      ),
      copyExpandedBtn
    ),
    expandedSwitchRow,
    expandedPre
  );

  // ---------- Sync Left Stage (Hero image + filmstrip + selection checkmarks) ----------
  const renderFilmstrip = () => {
    if (doneImages.length <= 1) return;
    clear(filmstripEl);
    doneImages.forEach((im, idx) => {
      const thumb = el("div", {
        class: "wd-thumb-item" + (idx === activeIdx ? " is-active" : ""),
        role: "button",
        tabindex: "0",
        "aria-label": `查看第 ${idx + 1} 张图`,
        onClick: () => selectImage(idx),
      },
        el("img", { src: localImg(im.thumb || im.path), alt: `#${idx + 1}` })
      );
      filmstripEl.appendChild(thumb);
    });
  };

  const selectImage = (idx) => {
    if (!doneImages.length) return;
    activeIdx = ((idx % doneImages.length) + doneImages.length) % doneImages.length;
    const im = doneImages[activeIdx];
    heroImg.src = localImg(im.path);
    heroImg.alt = `${run.title || "作品"} #${activeIdx + 1}`;
    setZoom(false);
    const dim = im.width && im.height ? ` · ${im.width}×${im.height}` : "";
    stageMetaEl.textContent = doneImages.length > 1 ? `第 ${activeIdx + 1} / ${doneImages.length} 张${dim}` : `原图${dim}`;
    renderFilmstrip();
    syncPostSkillCard();
  };

  prevBtn.addEventListener("click", () => selectImage(activeIdx - 1));
  nextBtn.addEventListener("click", () => selectImage(activeIdx + 1));

  const renderPane = () => {
    clear(pane);
    renderFilmstrip();
    if (isDirectPrompt) pane.appendChild(directPromptCard);
    else {
      pane.appendChild(preSkillCard);
      pane.appendChild(postSkillCard);
    }
  };

  const inspectorCol = el("div", { class: "wd-inspector" }, headBar, pane);
  const shell = el("div", { class: "wd-shell" }, stageCol, inspectorCol);

  // Keyboard navigation (←/→ switch images when not editing text)
  const onKeyDown = (e) => {
    const tag = (e.target && e.target.tagName) || "";
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
    if (doneImages.length > 1 && e.key === "ArrowLeft") { e.preventDefault(); selectImage(activeIdx - 1); }
    else if (doneImages.length > 1 && e.key === "ArrowRight") { e.preventDefault(); selectImage(activeIdx + 1); }
  };
  document.addEventListener("keydown", onKeyDown);

  if (doneImages.length) {
    selectImage(0);
  } else {
    stageMetaEl.textContent = "暂无图片";
    zoomBtn.hidden = true;
    syncPostSkillCard();
  }
  renderPane();

  showModal(run.title || "作品详情", shell, [], {
    className: "modal-work-detail",
    hideHeader: true,
    hideFooter: true,
    flush: true,
    onClose: () => {
      document.removeEventListener("keydown", onKeyDown);
      clearTimeout(trashTimer);
    },
  });
}

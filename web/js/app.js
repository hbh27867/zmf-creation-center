import { api, clear, connectEvents, el, getToken, installDialogLightDismiss, onEvent, reportClientError, setColorScheme, setToken } from "./api.js";
import { initPalette } from "./views/palette.js";
import { mountPluginFrame } from "./plugins-host.js";
import { renderHome } from "./views/home.js";
import { renderToday } from "./views/v2-today.js";
import { renderWorld } from "./views/v2-world.js";
import { renderReview } from "./views/v2-review.js";
import { renderCompare } from "./views/v2-compare.js";
import { renderNodes } from "./views/v2-nodes.js";
import { renderAssemble } from "./views/v2-assemble.js";
import { renderMotion } from "./views/v2-motion.js";
import { renderNightrun } from "./views/v2-nightrun.js";
import { renderQuota } from "./views/v2-quota.js";
import { GACHA_NAV, renderGachaPage, renderLookPage, renderPoolPage } from "./views/gacha.js";
import { GACHA_REVIEW_NAV, renderReviewPage } from "./views/gacha-review.js";
import { renderPublish } from "./views/v2-publish.js";
import { renderAtlas } from "./views/atlas.js";
import { renderStudio } from "./views/studio.js";
import { renderSeries } from "./views/series.js";
import { renderChat } from "./views/chat.js";
import { renderArticle } from "./views/article.js";
import { renderCanvas } from "./views/canvas.js";
import { renderWorks } from "./views/works.js";
import { renderInspirations } from "./views/inspirations.js";
import { renderPlugins } from "./views/plugins.js";
import { renderSettings } from "./views/settings.js";
import { renderInit406 } from "./views/init406.js";
import { openLayoutEditorModal, openStyleEditorModal } from "./views/resource-editor.js";
import { openPrivacyConsentDialog } from "./consent.js";
import { setV2ApiMode, v2Api } from "./v2-api.js";

const VIEWS = {
  gacha: renderGachaPage,
  look: renderLookPage,
  pool: renderPoolPage,
  "gacha-review": renderReviewPage,
  today: renderToday,
  world: renderWorld,
  review: renderReview,
  compare: renderCompare,
  nodes: renderNodes,
  assemble: renderAssemble,
  motion: renderMotion,
  nightrun: renderNightrun,
  quota: renderQuota,
  publish: renderPublish,
  home: renderHome,
  atlas: renderAtlas,
  create: renderStudio,
  series: renderSeries,
  chat: renderChat,
  article: renderArticle,
  canvas: renderCanvas,
  works: renderWorks,
  inspirations: renderInspirations,
  plugins: renderPlugins,
  settings: renderSettings,
  init406: renderInit406,
};

// 方案第二节：导航按一天的顺序分四组；前 3 组恒展开，「高级」默认折叠，
// 展开态记在 localStorage["nav-advanced"]。series 仅保留路由，不进导航。
const NAV_GROUPS = [
  { id: "gacha", name: "抽卡", items: GACHA_NAV },
  { id: "gacha-judge", name: "审图", items: GACHA_REVIEW_NAV },
  { id: "daily", name: "每天", items: [
    { id: "today", ico: "今", label: "今天" },
    { id: "review", ico: "审", label: "审图", badge: "review" },
    { id: "quota", ico: "配", label: "明晚跑什么", badge: "quota" },
    { id: "nightrun", ico: "夜", label: "夜跑", badge: "nightrun" },
  ] },
  { id: "prepare", name: "准备", items: [
    { id: "world", ico: "界", label: "系列设定" },
    { id: "create", ico: "新", label: "单张试跑" },
    { id: "atlas", ico: "鉴", label: "素材库" },
  ] },
  { id: "done", name: "成品", items: [
    { id: "assemble", ico: "组", label: "排 15 格" },
    { id: "motion", ico: "动", label: "动态化台" },
    { id: "works", ico: "品", label: "成品库" },
    { id: "publish", ico: "发", label: "发布登记" },
  ] },
  { id: "advanced", name: "高级", collapsed: true, items: [
    { id: "compare", ico: "比", label: "同题换画风" },
    { id: "nodes", ico: "节", label: "批量编排" },
    { id: "canvas", ico: "由", label: "自由画布" },
    { id: "init406", ico: "批", label: "初始化历史批次" },
  ] },
];

// Legacy renderers stay registered for hash links and integration, but are hidden
// from the v2 navigation. Plugin navigation is intentionally not mounted here.
const LEGACY_NAV = [{ id: "series", ico: "系", label: "旧系列草稿" }];
let currentView = "today";
let currentParams = {};

function installGlobalErrorHandlers() {
  if (window.__handrawErrHooked) return;
  window.__handrawErrHooked = true;
  const shortLoc = (src, line, col) => {
    const s = String(src || "").replace(/^https?:\/\/[^/]+/, "").split("?")[0];
    return line ? `${s}:${line}${col ? ":" + col : ""}` : s;
  };
  window.addEventListener("error", (ev) => {
    if (!ev || ev.target !== window) return;
    reportClientError({
      category: "js_error",
      severity: "error",
      route: `#${currentView || "home"}`,
      location: shortLoc(ev.filename, ev.lineno, ev.colno),
      message: ev.message || ev.error?.message || "Uncaught error",
      stack: ev.error?.stack || "",
    });
  });
  // Capture-phase resource error listener for broken <img>/<video>/<script>/<link>.
  // Resource error events do not bubble, so capture=true is required; only safe
  // route prefixes and host-only domains are ever reported (zero local paths/queries) (#194).
  window.addEventListener("error", (ev) => {
    const tgt = ev?.target;
    if (!tgt || tgt === window || !(tgt instanceof Element)) return;
    const tag = (tgt.tagName || "").toUpperCase();
    if (tag !== "IMG" && tag !== "VIDEO" && tag !== "SCRIPT" && tag !== "LINK") return;
    if (navigator.onLine === false) return;
    // Ignore media elements already detached by rapid view switching (#202).
    if (tag === "IMG" && !tgt.isConnected) return;
    const rawSrc = String(tgt.currentSrc || tgt.getAttribute("src") || tgt.getAttribute("href") || "").trim();
    if (!rawSrc || rawSrc.startsWith("data:") || rawSrc.startsWith("blob:") || rawSrc.endsWith("/img/logo.svg")) return;

    let route = "external_media";
    let domain = "";
    try {
      const u = new URL(rawSrc, location.origin);
      if (u.origin === location.origin) {
        if (u.pathname === "/files/remote") {
          route = "/files/remote";
          const inner = u.searchParams.get("url") || "";
          try { domain = new URL(inner, location.origin).hostname.toLowerCase(); } catch { domain = "remote"; }
        } else if (u.pathname.startsWith("/files/pack/")) {
          // Pack paths are public official catalog paths (no PII); preserve the
          // relative asset path so broken pack thumbnails can be pinpointed (#202).
          route = u.pathname.slice(0, 96);
          domain = "pack";
        } else if (u.pathname === "/files/local") {
          route = "/files/local";
          domain = "local";
        } else if (u.pathname.startsWith("/api/galleries/")) {
          route = "/api/galleries/image";
          domain = "gallery";
        } else {
          route = u.pathname.split("/").slice(0, 3).join("/") || "/";
          domain = "localhost";
        }
      } else {
        route = tag === "SCRIPT" || tag === "LINK" ? "external_asset" : "external_media";
        domain = (u.hostname || "").toLowerCase();
      }
    } catch {
      return;
    }

    const isAsset = tag === "SCRIPT" || tag === "LINK";
    reportClientError({
      category: isAsset ? "asset_load_fail" : "media_broken",
      severity: isAsset ? "error" : "warn",
      route,
      location: `#${currentView || "home"}`,
      domain,
      message: `${tag.toLowerCase()} load failed (${route}${domain ? " · " + domain : ""})`,
    });
  }, true);
  window.addEventListener("unhandledrejection", (ev) => {
    const reason = ev?.reason;
    const msg = typeof reason === "string"
      ? reason
      : (reason?.message || String(reason || "Unhandled promise rejection"));
    reportClientError({
      category: "unhandled_rejection",
      severity: "error",
      route: `#${currentView || "home"}`,
      message: msg,
      stack: reason?.stack || "",
    });
  });
}

async function start() {
  installGlobalErrorHandlers();
  installDialogLightDismiss();

  const boot = await api("GET", "/api/boot").catch(() => ({}));
  if (boot.token) setToken(boot.token);
  if (boot.v2?.enabled) setV2ApiMode(boot.v2.mock ? "mock" : "real");

  const settRes = await api("GET", "/api/settings").catch(() => ({ settings: {} }));
  if (settRes.settings?.theme) setColorScheme(settRes.settings.theme);

  const main = document.getElementById("main");
  const sidebar = document.getElementById("sidebar");
  const sidebarResizer = document.getElementById("sidebar-resizer");
  const navList = document.getElementById("nav-list");
  const settingsNavBtn = document.querySelector('.sidebar-foot .nav-item[data-view="settings"]');

  const MIN_SIDEBAR_W = 156;
  const MAX_SIDEBAR_W = 340;
  const COLLAPSE_THRESHOLD = 104;

  const applySavedSidebarWidth = () => {
    try {
      const saved = Number(localStorage.getItem("nav-width") || 0);
      if (Number.isFinite(saved) && saved >= MIN_SIDEBAR_W && saved <= MAX_SIDEBAR_W) {
        sidebar.style.setProperty("--sidebar-width", `${Math.round(saved)}px`);
      } else {
        sidebar.style.removeProperty("--sidebar-width");
      }
    } catch {}
  };

  try {
    if (localStorage.getItem("nav-expanded") === "1") {
      sidebar.classList.add("expanded");
      applySavedSidebarWidth();
    }
  } catch {}

  document.getElementById("btn-nav-toggle")?.addEventListener("click", () => {
    const expanded = sidebar.classList.toggle("expanded");
    if (expanded) applySavedSidebarWidth();
    try { localStorage.setItem("nav-expanded", expanded ? "1" : "0"); } catch {}
  });

  const qcPop = document.getElementById("quick-create-popover");
  if (qcPop) {
    qcPop.addEventListener("click", (ev) => {
      const btn = ev.target.closest("[data-quick-create]");
      if (!btn) return;
      const action = btn.dataset.quickCreate;
      if (typeof qcPop.hidePopover === "function") {
        try { qcPop.hidePopover(); } catch {}
      }
      if (action === "style") {
        openStyleEditorModal({}, () => {
          if (currentView === "atlas") go("atlas", { tab: "styles", group: "__mine" });
          else if (currentView === "home") go("home");
        });
      } else if (action === "layout") {
        openLayoutEditorModal({}, () => {
          if (currentView === "atlas") go("atlas", { tab: "layouts", group: "mine" });
          else if (currentView === "home") go("home");
        });
      } else if (action === "create") {
        go("create");
      }
    });
  }

  if (sidebarResizer) {
    sidebarResizer.addEventListener("dblclick", () => {
      sidebar.classList.add("expanded");
      sidebar.style.removeProperty("--sidebar-width");
      try {
        localStorage.removeItem("nav-width");
        localStorage.setItem("nav-expanded", "1");
      } catch {}
    });
    sidebarResizer.addEventListener("pointerdown", (ev) => {
      if (ev.button !== 0) return;
      ev.preventDefault();
      sidebarResizer.setPointerCapture(ev.pointerId);
      document.body.classList.add("is-resizing-sidebar");
      const startLeft = sidebar.getBoundingClientRect().left;
      const onMove = (e) => {
        const w = Math.round(e.clientX - startLeft);
        if (w < COLLAPSE_THRESHOLD) {
          sidebar.classList.remove("expanded");
          try { localStorage.setItem("nav-expanded", "0"); } catch {}
          return;
        }
        const clamped = Math.max(MIN_SIDEBAR_W, Math.min(MAX_SIDEBAR_W, w));
        sidebar.classList.add("expanded");
        sidebar.style.setProperty("--sidebar-width", `${clamped}px`);
        try {
          localStorage.setItem("nav-expanded", "1");
          localStorage.setItem("nav-width", String(clamped));
        } catch {}
      };
      const onUp = (e) => {
        document.body.classList.remove("is-resizing-sidebar");
        try { sidebarResizer.releasePointerCapture(e.pointerId); } catch {}
        sidebarResizer.removeEventListener("pointermove", onMove);
        sidebarResizer.removeEventListener("pointerup", onUp);
        sidebarResizer.removeEventListener("pointercancel", onUp);
      };
      sidebarResizer.addEventListener("pointermove", onMove);
      sidebarResizer.addEventListener("pointerup", onUp);
      sidebarResizer.addEventListener("pointercancel", onUp);
    });
  }

  const ctx = {
    boot,
    get token() { return getToken(); },
    go,
    refreshNav,
  };
  async function refreshNav() {
    const plugRes = await api("GET", "/api/plugins").catch(() => ({ builtin: [], community: [] }));
    const enabledBuiltins = new Set((plugRes.builtin || []).filter((b) => b.enabled).map((b) => b.id));
    clear(navList);

    const badgeRefs = {};

    const addBtn = (item) => {
      const isImg = typeof item.ico === "string" && (item.ico.startsWith("/") || item.ico.startsWith("http") || item.ico.startsWith("data:"));
      const icoNode = isImg
        ? el("span", { class: "nav-ico" }, el("img", { src: item.ico, alt: "", class: "nav-ico-img" }))
        : el("span", { class: "nav-ico" }, item.ico);
      const badge = item.badge
        ? el("span", { class: "nav-badge", "data-badge": item.badge, hidden: "hidden" })
        : null;
      if (item.badge) badgeRefs[item.badge] = badge;
      return el("button", {
        type: "button",
        class: "nav-item" + (currentView === item.id ? " active" : ""),
        dataset: { view: item.id },
        title: item.label,
        onClick: () => go(item.id),
      },
        icoNode,
        el("span", { class: "nav-label" }, item.label),
        badge
      );
    };

    let advancedSaved = false;
    try { advancedSaved = localStorage.getItem("nav-advanced") === "1"; } catch {}

    for (const group of NAV_GROUPS) {
      const groupWrap = el("div", { class: "nav-group", dataset: { group: group.id } });
      const collapsible = Boolean(group.collapsed);
      const expanded = collapsible ? advancedSaved : true;

      const titleBtn = el("button", {
        type: "button",
        class: "nav-group-title",
        "aria-expanded": String(expanded),
      },
        el("span", { class: "nav-group-name" }, group.name),
        collapsible ? el("span", { class: "nav-group-caret", "aria-hidden": "true" }, expanded ? "▾" : "▸") : null
      );
      const listWrap = el("div", { class: "nav-group-items" });
      if (collapsible) {
        listWrap.classList.toggle("is-collapsed", !expanded);
        titleBtn.addEventListener("click", () => {
          const next = listWrap.classList.contains("is-collapsed");
          listWrap.classList.toggle("is-collapsed", !next);
          titleBtn.setAttribute("aria-expanded", String(next));
          const caret = titleBtn.querySelector(".nav-group-caret");
          if (caret) caret.textContent = next ? "▾" : "▸";
          try { localStorage.setItem("nav-advanced", next ? "1" : "0"); } catch {}
        });
      }
      for (const item of group.items) {
        if (item.plugin && !enabledBuiltins.has(item.plugin)) continue;
        listWrap.appendChild(addBtn(item));
      }
      groupWrap.append(titleBtn, listWrap);
      navList.appendChild(groupWrap);
    }

    // Community plugin pages remain reachable through their existing hash routes.
    // They are deliberately hidden from the v2 primary navigation.
    updateActiveNav();
    loadNavBadges(badgeRefs);
  }

  // 角标只给 review（待审张数）/ quota（待采纳格数）/ nightrun（状态不明数）。
  // 数据走各页已有接口；任何一路取不到或异常都不显示角标，不报错、不阻塞导航。
  function loadNavBadges(badgeRefs) {
    const showBadge = (key, count) => {
      const node = badgeRefs[key];
      if (!node) return;
      const n = Number(count) || 0;
      if (n > 0) {
        node.textContent = String(n);
        node.removeAttribute("hidden");
      } else {
        node.textContent = "";
        node.setAttribute("hidden", "hidden");
      }
    };

    Promise.all(["main", "probe", "portrait"].map((cohort) =>
      v2Api.request("GET", `/api/zmf/review/queue?cohort=${cohort}`).catch(() => null)
    )).then((queues) => {
      const total = queues.reduce(
        (n, q) => n + ((q?.triage || []).length) + ((q?.items || []).length), 0
      );
      showBadge("review", total);
    }).catch(() => {});

    v2Api.request("GET", "/api/zmf/series").then((res) => {
      const total = (res.items || []).reduce((n, s) => n + Number(s.review_pending || 0), 0);
      showBadge("quota", total);
    }).catch(() => {});

    v2Api.request("GET", "/api/zmf/nightrun/plans").then((res) => {
      const total = (res.plans || []).reduce(
        (n, p) => n + (p.items || []).filter((i) => i.status === "unknown").length, 0
      );
      showBadge("nightrun", total);
    }).catch(() => {});
  }

  function updateActiveNav() {
    document.querySelectorAll(".sidebar .nav-item[data-view]").forEach((b) => {
      b.classList.toggle("active", b.dataset.view === currentView);
    });
  }

  const PADDED_VIEWS = new Set([
    "today", "world", "review", "compare", "nodes", "assemble", "motion", "nightrun", "quota", "publish",
    "home", "atlas", "works", "inspirations", "plugins", "settings",
  ]);
  let navSeq = 0;

  async function go(view, params = {}) {
    const myNavSeq = ++navSeq;
    main._navSeq = myNavSeq;
    if (view === "recipes") {
      view = "create";
      params = { ...(params || {}), openRecipes: true };
    }
    if (view === "settings" && params?.anchor === "settings-plugins") {
      view = "plugins";
      params = {};
    }
    currentView = view && view !== "community" ? view : "home";
    currentParams = params || {};
    if (location.hash !== "#" + currentView) {
      history.replaceState(null, "", "#" + currentView);
    }
    window.__handrawGo = go;
    updateActiveNav();
    const viewKind = currentView.startsWith("dsh:") ? "dsh" : (currentView.startsWith("plugin:") ? "plugin" : currentView);
    main.dataset.view = viewKind;
    main.classList.toggle("is-padded-view", PADDED_VIEWS.has(viewKind));
    clear(main);

    if (currentView.startsWith("dsh:")) {
      const pid = currentView.slice(4);
      const plugRes = await api("GET", "/api/plugins").catch(() => ({ community: [] }));
      if (navSeq !== myNavSeq) return;
      const comm = (plugRes.community || []).find((x) => x.id === pid && x.enabled && x.kind === "dsh");
      if (!comm) {
        main.appendChild(el("div", { class: "card muted", style: { margin: "14px" } }, "该 DSH 插件未启用或不存在。请先在侧栏「插件」中启用。"));
        return;
      }
      const titleEl = el("h1", { class: "page-title" }, comm.name || comm.id);
      const onMeta = (ev) => {
        if (ev.origin !== location.origin || ev.data?.kind !== "dsh-panel-meta" || ev.data?.pluginId !== comm.id) return;
        if (ev.data.label) titleEl.textContent = ev.data.label;
      };
      window.addEventListener("message", onMeta);
      const frame = el("iframe", {
        src: `/dsh-host.html?plugin=${encodeURIComponent(comm.id)}`,
        class: "dsh-plugin-frame",
        "data-dsh-plugin": comm.id,
        style: {
          width: "100%",
          flex: "1 1 auto",
          minHeight: "0",
          border: "0",
          background: "var(--surface)",
          display: "block",
        },
      });
      main.appendChild(el("div", { class: "page-head plugin-host-head" },
        titleEl,
        el("div", { class: "row" },
          el("span", { class: "badge badge-accent" }, "DSH 兼容插件"),
          comm.dsh?.compat === "partial" ? el("span", { class: "badge badge-warn", title: (comm.dsh.compatReasons || []).join("；") }, "部分兼容") : null,
          el("button", { type: "button", class: "btn btn-sm", onClick: () => { frame.src = frame.src; } }, "刷新")
        )
      ));
      main.appendChild(frame);
      return;
    }

    if (currentView.startsWith("plugin:")) {
      const [, pid, idxStr] = currentView.split(":");
      const plugRes = await api("GET", "/api/plugins").catch(() => ({ community: [] }));
      if (navSeq !== myNavSeq) return;
      const comm = (plugRes.community || []).find((x) => x.id === pid && x.enabled);
      const panel = idxStr === "page" ? comm?.page : comm?.panels?.[Number(idxStr || 0)];
      if (!comm || !panel) {
        main.appendChild(el("div", { class: "card muted", style: { margin: "14px" } }, "该社区插件未启用或面板不存在。"));
        return;
      }
      main.appendChild(el("div", { class: "page-head plugin-host-head" },
        el("h1", { class: "page-title" }, `${comm.name} · ${panel.title || "扩展页面"}`),
        el("span", { class: "badge" }, "沙箱插件")
      ));
      const frameWrap = el("div", { style: { flex: "1 1 auto", minHeight: "0", display: "flex", flexDirection: "column" } }, mountPluginFrame(comm.id, panel.file, { view: currentView }));
      main.appendChild(frameWrap);
      return;
    }

    const renderer = VIEWS[currentView] || renderHome;
    try {
      await renderer(main, ctx, currentParams);
    } catch (e) {
      if (navSeq !== myNavSeq) return;
      clear(main);
      main.appendChild(el("div", { class: "card col" },
        el("strong", null, "页面加载遇到问题"),
        el("span", { class: "muted" }, e.message || String(e)),
        el("button", { type: "button", class: "btn btn-sm", onClick: () => go(currentView, currentParams) }, "重试")
      ));
    }
  }

  settingsNavBtn?.addEventListener("click", () => go("settings"));

  onEvent((msg) => {
    if (msg.type === "plugins") {
      refreshNav();
    }
    if (msg.type === "galleries" && currentView === "atlas") {
      go("atlas", currentParams);
    }
    if (msg.type === "settings" && msg.data?.theme) {
      setColorScheme(msg.data.theme);
    }
  });

  connectEvents();
  initPalette();
  await refreshNav();

  const qView = new URLSearchParams(location.search).get("view");
  const rawInitial = (location.hash && location.hash.slice(1)) || qView || "today";
  if (rawInitial === "settings-plugins") {
    await go("plugins");
  } else if (rawInitial.startsWith("settings-")) {
    await go("settings", { anchor: rawInitial });
  } else {
    await go(rawInitial);
  }

  if (!settRes.settings?.privacyConsentVersion) {
    await openPrivacyConsentDialog(settRes.settings || {}, {
      initialGate: true,
      onAccepted: () => {
        if (currentView === "settings") go("settings", currentParams);
      },
    });
  }
}

start();

import { api, clear, closeModal, connectEvents, el, getToken, installDialogLightDismiss, onEvent, reportClientError, setColorScheme, setToken, showModal } from "./api.js";
import { initPalette } from "./palette.js";
import { fallbackPluginIcon } from "./plugin-icons.js";
import { mountPluginFrame } from "./plugins-host.js";
import { renderHome } from "./views/home.js";
import { renderAtlas } from "./views/atlas.js";
import { renderStudio } from "./views/studio.js";
import { renderChat } from "./views/chat.js";
import { renderArticle } from "./views/article.js";
import { renderCanvas } from "./views/canvas.js";
import { renderWorks } from "./views/works.js";
import { renderInspirations } from "./views/inspirations.js";
import { renderPlugins } from "./views/plugins.js";
import { renderSettings } from "./views/settings.js";
import { openLayoutEditorModal, openStyleEditorModal } from "./views/resource-editor.js";
import { openPrivacyConsentDialog } from "./consent.js";

const VIEWS = {
  home: renderHome,
  atlas: renderAtlas,
  create: renderStudio,
  chat: renderChat,
  article: renderArticle,
  canvas: renderCanvas,
  works: renderWorks,
  inspirations: renderInspirations,
  plugins: renderPlugins,
  settings: renderSettings,
};

const CORE_NAV = [
  { id: "home", ico: "🏠", label: "首页" },
  { id: "atlas", ico: "🎨", label: "画廊" },
  { id: "create", ico: "✨", label: "生图" },
  { id: "chat", ico: "💬", label: "聊天" },
  { id: "article", ico: "📰", label: "文章", plugin: "article" },
  { id: "canvas", ico: "🧩", label: "画布", plugin: "canvas" },
  { id: "works", ico: "🖼", label: "作品" },
  { id: "inspirations", ico: "💡", label: "灵感库" },
  { id: "plugins", ico: "🔌", label: "插件" },
];

let currentView = "home";
let currentParams = {};
let lastFocusRefresh = 0;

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
    refreshTopbar,
  };
  async function refreshNav() {
    const plugRes = await api("GET", "/api/plugins").catch(() => ({ builtin: [], community: [] }));
    const enabledBuiltins = new Set((plugRes.builtin || []).filter((b) => b.enabled).map((b) => b.id));
    clear(navList);

    const addBtn = (id, ico, label, dotCount = 0) => {
      const isImg = typeof ico === "string" && (ico.startsWith("/") || ico.startsWith("http") || ico.startsWith("data:"));
      const icoNode = isImg
        ? el("span", { class: "nav-ico" }, el("img", { src: ico, alt: "", class: "nav-ico-img" }))
        : el("span", { class: "nav-ico" }, ico);
      const btn = el("button", {
        type: "button",
        class: "nav-item" + (currentView === id ? " active" : ""),
        dataset: { view: id },
        title: dotCount > 0 ? `${label}（${dotCount} 个插件可更新）` : label,
        onClick: () => go(id),
      },
        icoNode,
        el("span", { class: "nav-label" }, label),
        dotCount > 0 ? el("span", { class: "nav-update-dot", "aria-label": `${dotCount} 个插件可更新` }) : null
      );
      navList.appendChild(btn);
    };

    for (const item of CORE_NAV) {
      if (item.plugin && !enabledBuiltins.has(item.plugin)) continue;
      addBtn(item.id, item.ico, item.label);
    }

    for (const c of plugRes.community || []) {
      if (!c.enabled) continue;
      const plugIco = c.page?.icon || fallbackPluginIcon(c);
      if (c.kind === "dsh" && c.dsh?.clientEntry) {
        addBtn(`dsh:${c.id}`, plugIco, c.name || c.id);
        continue;
      }
      if (c.page && c.page.file) {
        addBtn(`plugin:${c.id}:page`, plugIco, c.page.title || c.name);
      }
      (c.panels || []).forEach((p, idx) => {
        if (!p.slot || p.slot === "nav" || p.slot === "page") {
          addBtn(`plugin:${c.id}:${idx}`, plugIco, p.title || c.name);
        }
      });
    }
    updateActiveNav();
  }

  function updateActiveNav() {
    document.querySelectorAll(".sidebar .nav-item[data-view]").forEach((b) => {
      b.classList.toggle("active", b.dataset.view === currentView);
    });
  }

  const PADDED_VIEWS = new Set(["home", "atlas", "works", "inspirations", "plugins", "settings"]);
  let navSeq = 0;

  async function go(view, params = {}) {
    const myNavSeq = ++navSeq;
    main._navSeq = myNavSeq;
    if (view === "series") {
      view = "create";
    }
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

  async function refreshTopbar() {
    const queue = await api("GET", "/api/queue").catch(() => ({ active: 0 }));
    const qBtn = document.getElementById("btn-queue");
    const qCnt = document.getElementById("queue-count");
    if (!qBtn || !qCnt) return;
    const rawCount = Number.isFinite(Number(queue?.count))
      ? Number(queue.count)
      : (Array.isArray(queue?.active) ? queue.active.length : (Number.isFinite(Number(queue?.active)) ? Number(queue.active) : 0));
    const cnt = Math.max(0, Math.trunc(rawCount));
    qCnt.textContent = cnt > 0 ? `绘图中 ${cnt}` : "0";
    qBtn.title = cnt > 0 ? `后台有 ${cnt} 张图正在绘制，点击查看队列` : "后台任务队列";
    qBtn.classList.toggle("hidden", cnt <= 0);
  }

  settingsNavBtn?.addEventListener("click", () => go("settings"));
  document.getElementById("btn-queue")?.addEventListener("click", async () => {
    const running = await api("GET", "/api/works?limit=12").catch(() => ({ items: [] }));
    const body = el("div", { class: "col" });
    const list = (running.items || []).filter((r) => r.status === "queued" || r.status === "running");
    if (!list.length) {
      body.appendChild(el("div", { class: "muted" }, "当前没有正在进行中的任务。"));
    } else {
      list.forEach((r) => {
        body.appendChild(el("div", { class: "card row", style: { justifyContent: "space-between", padding: "8px 10px" } },
          el("span", null, `${r.title || "创作"} · ${r.status}`),
          el("button", { type: "button", class: "btn btn-sm", onClick: () => { closeModal(); go("works", { openRun: r.id }); } }, "查看")
        ));
      });
    }
    showModal("后台生图队列", body, [el("button", { type: "button", class: "btn btn-primary", onClick: closeModal }, "关闭")]);
  });

  window.addEventListener("focus", () => {
    const now = Date.now();
    if (now - lastFocusRefresh < 15000) return;
    lastFocusRefresh = now;
    refreshTopbar();
  });

  onEvent((msg) => {
    if (msg.type === "job" || msg.type === "run") {
      refreshTopbar();
    }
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
  initPalette(ctx);
  await refreshNav();
  await refreshTopbar();

  const qView = new URLSearchParams(location.search).get("view");
  const rawInitial = (location.hash && location.hash.slice(1)) || qView || "home";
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
        refreshTopbar();
        if (currentView === "settings") go("settings", currentParams);
      },
    });
  }
}

start();

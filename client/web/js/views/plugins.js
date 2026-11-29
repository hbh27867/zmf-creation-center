import { api, clear, el, toast } from "../api.js";
import { fallbackPluginIcon } from "../plugin-icons.js";
import {
  renderLocalGalleriesTab,
  renderLocalObsidianTab,
  renderLocalSkillsTab,
} from "./plugins-channels.js";

const VALID_TABS = new Set(["plugins", "galleries", "skills", "obsidian"]);
const state = {
  tab: "plugins",
  pluginSubMode: "installed",
  busyIds: new Set(),
};

function makePluginIcon(plugin) {
  const fb = fallbackPluginIcon(plugin);
  return el("img", {
    src: fb,
    alt: "",
    class: "pm-logo-img",
    onError: (ev) => {
      if (ev.currentTarget.dataset.fb) return;
      ev.currentTarget.dataset.fb = "1";
      ev.currentTarget.src = fb;
    },
  });
}

export async function renderPlugins(root, ctx, params = {}) {
  const hashQ = (location.hash.includes("?") ? new URLSearchParams(location.hash.split("?")[1]).get("tab") : "") || "";
  const reqTab = params.tab || hashQ;
  if (reqTab === "installed") {
    state.tab = "plugins";
    state.pluginSubMode = "installed";
  } else if (reqTab === "builtin") {
    state.tab = "plugins";
    state.pluginSubMode = "builtin";
  } else if (VALID_TABS.has(reqTab)) {
    state.tab = reqTab;
  } else if (reqTab) {
    state.tab = "plugins";
    state.pluginSubMode = "installed";
  }
  if (!VALID_TABS.has(state.tab)) state.tab = "plugins";
  if (!["installed", "builtin"].includes(state.pluginSubMode)) state.pluginSubMode = "installed";

  const [plugRes, skillsRes, obsRes] = await Promise.all([
    api("GET", "/api/plugins").catch(() => ({ builtin: [], community: [], dshStatus: {} })),
    state.tab === "skills" ? api("GET", "/api/skills").catch(() => ({ items: [] })) : Promise.resolve({ items: [] }),
    state.tab === "obsidian" ? api("GET", "/api/article/obsidian/plugins").catch(() => ({ plugins: [] })) : Promise.resolve({ plugins: [] }),
  ]);
  if (!root.isConnected) return;

  clear(root);
  const builtins = plugRes.builtin || [];
  const installed = plugRes.community || [];
  const dshStatus = plugRes.dshStatus || {};
  const dshRuntimeMap = new Map((dshStatus.plugins || []).map((p) => [p.id, p]));
  const permsMap = plugRes.knownPermissions || {};

  const tabs = [
    ["plugins", "工作台插件"],
    ["galleries", "本地图库"],
    ["skills", "Skills"],
    ["obsidian", "写作插件"],
  ];
  const tabBar = el("div", { class: "tabs", role: "tablist", "aria-label": "本地插件栏目" });
  tabs.forEach(([key, label]) => {
    tabBar.appendChild(el("button", {
      type: "button",
      role: "tab",
      class: "tab" + (state.tab === key ? " active" : ""),
      dataset: { pluginTab: key },
      "aria-selected": String(state.tab === key),
      onClick: () => { state.tab = key; renderPlugins(root, ctx); },
    }, label));
  });
  root.appendChild(el("div", { class: "pm-hub-bar" }, tabBar,
    el("span", { class: "muted", style: { fontSize: "12px" } }, "仅本地安装与管理")
  ));

  const stage = el("div", { class: "col", style: { gap: "12px" } });
  root.appendChild(stage);
  const helpers = { refreshHub: () => renderPlugins(root, ctx) };

  if (state.tab === "plugins") {
    renderWorkbenchPluginsTab(stage, root, ctx, {
      installed, builtins, dshRuntimeMap, permsMap, dshStatus, buildDshDiscover,
    });
  } else if (state.tab === "galleries") {
    await renderLocalGalleriesTab(stage, ctx, helpers);
  } else if (state.tab === "skills") {
    await renderLocalSkillsTab(stage, ctx, skillsRes.items || [], helpers);
  } else {
    await renderLocalObsidianTab(stage, ctx, obsRes.plugins || [], helpers);
  }
}

function buildDshDiscover({ idPrefix = "installed", onImported } = {}) {
  const panelId = `dsh-discover-${idPrefix}`;
  const discoverBox = el("div", {
    id: panelId,
    class: "col",
    hidden: true,
    style: { gap: "6px", display: "none" },
  });
  const hide = (restoreFocus = false) => {
    discoverBox.hidden = true;
    discoverBox.style.display = "none";
    discoverBox.removeAttribute("aria-busy");
    scanBtn.setAttribute("aria-expanded", "false");
    if (restoreFocus) scanBtn.focus();
  };
  const scanBtn = el("button", {
    type: "button",
    class: "btn btn-sm",
    "aria-expanded": "false",
    "aria-controls": panelId,
    onClick: load,
  }, "扫描本机 DSH");
  async function load() {
    discoverBox.hidden = false;
    discoverBox.style.display = "flex";
    discoverBox.setAttribute("aria-busy", "true");
    scanBtn.setAttribute("aria-expanded", "true");
    clear(discoverBox);
    discoverBox.appendChild(el("div", { class: "row", style: { justifyContent: "space-between", alignItems: "center", gap: "8px" } },
      el("span", { class: "muted" }, "正在扫描本机 ~/.dsh/profiles/desktop 插件…"),
      el("button", { type: "button", class: "btn btn-sm", onClick: () => hide(true) }, "收起")
    ));
    try {
      const res = await api("GET", "/api/plugins/dsh/discover");
      discoverBox.removeAttribute("aria-busy");
      clear(discoverBox);
      const items = res.items || [];
      discoverBox.appendChild(el("div", { class: "row", style: { justifyContent: "space-between", alignItems: "center", gap: "8px", flexWrap: "wrap" } },
        el("span", { class: "muted", role: "status" }, items.length ? `已发现 ${items.length} 个本机 DSH 插件` : "未在本机 DSH 目录中发现可导入的插件。"),
        el("button", { type: "button", class: "btn btn-sm", onClick: () => hide(true) }, "收起")
      ));
      items.forEach((it) => {
        let action;
        if (it.installed) {
          action = el("span", { class: "badge" }, "已导入");
        } else {
          action = el("button", {
            type: "button",
            class: "btn btn-sm btn-primary",
            disabled: it.compat === "unsupported",
            onClick: async () => {
              action.disabled = true;
              action.textContent = "导入中…";
              try {
                await api("POST", "/api/plugins/install", { source: "link:" + it.dir });
                toast(`已导入 DSH 插件「${it.name}」`);
                await onImported?.();
              } catch (e) {
                action.disabled = it.compat === "unsupported";
                action.textContent = "导入";
                toast(e?.message || "导入失败");
              }
            },
          }, "导入");
        }
        const compatClass = it.compat === "full" ? "badge badge-ok" : (it.compat === "partial" ? "badge badge-warn" : "badge badge-err");
        const compatText = it.compat === "full" ? "完全兼容" : (it.compat === "partial" ? "部分兼容" : "需完整 DSH");
        discoverBox.appendChild(el("div", { class: "settings-subcard row", style: { justifyContent: "space-between", padding: "8px 10px", gap: "8px" } },
          el("div", { class: "col", style: { gap: "2px", minWidth: 0 } },
            el("div", { class: "row", style: { flexWrap: "wrap", gap: "6px" } },
              el("strong", null, `${it.name} (${it.version || "dev"})`),
              el("span", { class: compatClass, title: (it.compatReasons || []).join("；") }, compatText)
            ),
            el("span", { class: "muted mono", style: { fontSize: "11px", wordBreak: "break-all" } }, it.dir)
          ),
          action
        ));
      });
    } catch (e) {
      discoverBox.removeAttribute("aria-busy");
      clear(discoverBox);
      discoverBox.appendChild(el("div", { class: "row", style: { justifyContent: "space-between", alignItems: "center", gap: "8px" } },
        el("span", { class: "muted", role: "status" }, "扫描失败：" + (e?.message || "未知错误")),
        el("button", { type: "button", class: "btn btn-sm", onClick: () => hide(true) }, "收起")
      ));
    }
  }
  return { button: scanBtn, box: discoverBox };
}

function renderWorkbenchPluginsTab(stage, root, ctx, bundle) {
  const { installed, builtins, dshRuntimeMap, permsMap, dshStatus, buildDshDiscover } = bundle;
  const enabledBuiltins = builtins.filter((b) => b.enabled).length;
  const subToggle = el("div", { class: "pm-seg-group", role: "tablist", "aria-label": "工作台插件视图" },
    el("button", {
      type: "button",
      class: "pm-seg-btn" + (state.pluginSubMode === "installed" ? " is-active" : ""),
      onClick: () => { state.pluginSubMode = "installed"; renderPlugins(root, ctx); },
    }, `已安装 (${installed.length})`),
    el("button", {
      type: "button",
      class: "pm-seg-btn" + (state.pluginSubMode === "builtin" ? " is-active" : ""),
      onClick: () => { state.pluginSubMode = "builtin"; renderPlugins(root, ctx); },
    }, `内置模块 (${enabledBuiltins}/${builtins.length})`)
  );
  stage.appendChild(el("div", { class: "card row", style: { justifyContent: "space-between", flexWrap: "wrap", gap: "8px", alignItems: "center" } },
    subToggle,
    el("span", { class: "muted", style: { fontSize: "12px" } }, "远程市场、在线更新与申请收录已停用")
  ));
  if (state.pluginSubMode === "builtin") {
    renderBuiltinTab(stage, ctx, builtins);
    return;
  }
  renderInstalledTab(stage, root, ctx, installed, dshRuntimeMap, permsMap, dshStatus, buildDshDiscover);
}

function renderInstalledTab(stage, root, ctx, installed, dshRuntimeMap, permsMap, dshStatus, buildDshDiscover) {
  const dshDiscover = buildDshDiscover({ onImported: () => { ctx.refreshNav?.(); renderPlugins(root, ctx); } });
  const srcIn = el("input", {
    id: "plugin-install-src",
    class: "input",
    style: { flex: "1", minWidth: "220px" },
    placeholder: "本地插件目录或 .zip / .tar.gz 文件路径…",
  });
  stage.appendChild(el("div", { class: "card col", style: { gap: "10px" } },
    el("strong", null, "从本机安装"),
    el("div", { class: "row", style: { flexWrap: "wrap", gap: "8px" } },
      srcIn,
      el("button", {
        type: "button", class: "btn btn-sm",
        onClick: async () => {
          try {
            const r = await api("POST", "/api/host/pick-directory", {});
            if (r?.path) srcIn.value = r.path;
          } catch (e) { toast(e?.message || "无法选择目录"); }
        },
      }, "选择目录"),
      el("button", {
        type: "button", class: "btn btn-sm btn-primary",
        onClick: async () => {
          const source = srcIn.value.trim();
          if (!source) return toast("请选择本地插件目录或 ZIP 文件");
          if (/^(?:https?|git|npm):/i.test(source)) return toast("远程安装已停用，请使用本地目录或 ZIP 文件");
          try {
            await api("POST", "/api/plugins/install", { source });
            srcIn.value = "";
            ctx.refreshNav?.();
            toast("插件已从本机安装");
            renderPlugins(root, ctx);
          } catch (e) { toast(e?.message || "安装失败"); }
        },
      }, "安装本地插件")
    ),
    el("div", { class: "row", style: { flexWrap: "wrap", gap: "8px", alignItems: "center" } },
      dshDiscover.button,
      el("span", { class: "muted", style: { fontSize: "12px" } }, "ZIP 可直接粘贴本机文件路径；不会访问远程市场。")
    ),
    dshDiscover.box
  ));

  if (!installed.length) {
    stage.appendChild(el("div", { class: "card col", style: { alignItems: "center", gap: "8px", padding: "24px 16px" } },
      el("span", { class: "muted" }, "暂无已安装的工作台插件")
    ));
    return;
  }

  const list = el("div", { class: "pm-installed-list" });
  installed.forEach((plugin) => {
    const isDSH = plugin.kind === "dsh";
    const runtime = dshRuntimeMap.get(plugin.id);
    const busy = state.busyIds.has(plugin.id);
    const chkId = `comm-${plugin.id}`;
    const chk = el("input", {
      id: chkId, type: "checkbox", checked: Boolean(plugin.enabled),
      disabled: (isDSH && plugin.dsh?.compat === "unsupported") || busy,
    });
    chk.addEventListener("change", async () => {
      state.busyIds.add(plugin.id);
      try {
        await api("PATCH", `/api/plugins/community:${encodeURIComponent(plugin.id)}`, { enabled: chk.checked });
        ctx.refreshNav?.();
        toast(chk.checked ? "插件已启用" : "插件已停用");
        renderPlugins(root, ctx);
      } catch (e) {
        chk.checked = !chk.checked;
        toast(e?.message || "切换状态失败");
      } finally { state.busyIds.delete(plugin.id); }
    });
    const badges = [];
    if (plugin.version) badges.push(el("span", { class: "pm-ver mono" }, `v${plugin.version}`));
    if (plugin.install?.type === "local") badges.push(el("span", { class: "pm-chip soft" }, "本地目录"));
    if (isDSH) {
      badges.push(el("span", { class: "badge badge-accent" }, "DSH · L2"));
      const compat = plugin.dsh?.compat || "full";
      badges.push(el("span", {
        class: compat === "full" ? "badge badge-ok" : (compat === "partial" ? "badge badge-warn" : "badge badge-err"),
        title: (plugin.dsh?.compatReasons || []).join("；"),
      }, compat === "full" ? "完全兼容" : (compat === "partial" ? "部分兼容" : "需完整 DSH")));
      if (runtime?.error) badges.push(el("span", { class: "badge badge-err", title: runtime.error }, "加载异常"));
    } else {
      (plugin.permissions || []).forEach((permission) => {
        badges.push(el("span", { class: "badge badge-warn", title: permsMap[permission] || permission }, permission));
      });
    }
    const subText = runtime?.error
      ? `启动异常：${runtime.error}`
      : (plugin.dsh?.compatReasons?.length ? `${plugin.description || plugin.dsh.packageName} · ${plugin.dsh.compatReasons.join("；")}` : (plugin.description || plugin.desc || plugin.author || plugin.source || ""));
    list.appendChild(el("div", { class: "pm-inst-row" + (!plugin.enabled ? " is-off" : "") },
      el("div", { class: "row", style: { gap: "11px", minWidth: 0, flex: 1, alignItems: "center" } },
        el("div", { class: "pm-logo" }, makePluginIcon(plugin)),
        el("div", { class: "col", style: { gap: "3px", minWidth: 0, flex: 1 } },
          el("div", { class: "row", style: { flexWrap: "wrap", gap: "6px" } }, el("strong", null, plugin.name || plugin.id), ...badges),
          el("span", { class: "muted", style: { fontSize: "12px", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }, title: subText }, subText)
        )
      ),
      el("div", { class: "row", style: { gap: "6px", flexShrink: 0 } },
        isDSH && plugin.enabled && plugin.dsh?.clientEntry
          ? el("button", { type: "button", class: "btn btn-sm", onClick: () => ctx.go(`dsh:${plugin.id}`) }, "打开")
          : null,
        el("label", { for: chkId, class: "row", style: { cursor: "pointer", fontSize: "12.5px" } }, chk, "启用"),
        el("button", {
          type: "button", class: "btn btn-sm btn-danger", disabled: busy,
          onClick: async () => {
            if (!window.confirm(`确定卸载插件「${plugin.name || plugin.id}」？`)) return;
            state.busyIds.add(plugin.id);
            try {
              await api("DELETE", `/api/plugins/${encodeURIComponent(plugin.id)}`);
              ctx.refreshNav?.();
              toast("已卸载插件");
              renderPlugins(root, ctx);
            } catch (e) { toast(e?.message || "卸载失败"); }
            finally { state.busyIds.delete(plugin.id); }
          },
        }, "卸载")
      )
    ));
  });
  stage.appendChild(list);
  stage.appendChild(el("div", { class: "pm-installed-foot" },
    el("span", { class: "muted", style: { fontSize: "12px" } },
      dshStatus?.nodeVersion ? `DSH 运行时 Node ${dshStatus.nodeVersion}` : "未检测到 Node.js（DSH 插件需 Node >= 20）")
  ));
}

function renderBuiltinTab(stage, ctx, builtins) {
  builtins.forEach((plugin) => {
    const chkId = `builtin-${plugin.id}`;
    const chk = el("input", { id: chkId, type: "checkbox", checked: plugin.enabled });
    const statusText = el("span", null, plugin.enabled ? "已开启" : "已关闭");
    chk.addEventListener("change", async () => {
      try {
        await api("PATCH", `/api/plugins/${encodeURIComponent(plugin.id)}`, { enabled: chk.checked });
        statusText.textContent = chk.checked ? "已开启" : "已关闭";
        ctx.refreshNav?.();
        toast(chk.checked ? `已启用「${plugin.name}」` : `已停用「${plugin.name}」`);
      } catch (e) {
        chk.checked = !chk.checked;
        toast(e?.message || "切换状态失败");
      }
    });
    const row = el("div", { class: "card col", style: { gap: "8px" } },
      el("div", { class: "row", style: { justifyContent: "space-between" } },
        el("div", { class: "col", style: { gap: "2px", minWidth: 0 } },
          el("strong", null, plugin.name),
          plugin.desc ? el("span", { class: "muted" }, plugin.desc) : null
        ),
        el("label", { for: chkId, class: "row", style: { cursor: "pointer" } }, chk, statusText)
      )
    );
    (plugin.settings || []).forEach((setting) => {
      const settingId = `plugin-cfg-${plugin.id}-${setting.key}`;
      const value = plugin.config?.[setting.key] ?? setting.default ?? "";
      let control;
      if (setting.type === "enum" && Array.isArray(setting.enum)) {
        control = el("select", { id: settingId, class: "select select-sm", style: { width: "auto" } },
          ...setting.enum.map((option) => el("option", { value: option, selected: String(value) === option }, option)));
      } else {
        control = el("input", { id: settingId, class: "input", style: { maxWidth: "200px" }, value: String(value) });
      }
      control.addEventListener("change", async () => {
        try {
          await api("PATCH", `/api/plugins/${encodeURIComponent(plugin.id)}`, { config: { ...plugin.config, [setting.key]: control.value } });
          toast("已更新模块配置");
        } catch (e) { toast(e?.message || "保存配置失败"); }
      });
      row.appendChild(el("div", { class: "row", style: { justifyContent: "space-between", paddingTop: "6px", borderTop: "1px dashed var(--line)" } },
        el("label", { for: settingId, class: "muted" }, setting.title || setting.key),
        control
      ));
    });
    stage.appendChild(row);
  });
}

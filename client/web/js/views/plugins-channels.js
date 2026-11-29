import { api, clear, closeModal, el, showModal, toast } from "../api.js";
import { formatSkillSourceLabel, openHarnessSkillImportModal } from "../skills-ui.js";
import { openReferencePickerModal } from "./ref-picker.js";

function formatBytes(n) {
  const b = Number(n || 0);
  if (b <= 0) return "0 KB";
  if (b < 1024 * 1024) return `${Math.max(1, Math.round(b / 1024))} KB`;
  return `${(b / (1024 * 1024)).toFixed(1)} MB`;
}

function localInstallNotice() {
  return el("div", { class: "card col", style: { gap: "6px", padding: "12px 14px" } },
    el("strong", null, "本地安装与管理"),
    el("span", { class: "muted", style: { fontSize: "12.5px", lineHeight: "1.6" } },
      "远程插件市场、在线更新与申请收录已停用。请从本机目录或 ZIP 文件安装，已安装项目仅在本机管理。")
  );
}

async function pickLocalDirectory(input) {
  try {
    const r = await api("POST", "/api/host/pick-directory", {});
    if (r?.path) input.value = r.path;
  } catch (e) {
    toast(e?.message || "无法选择本地目录");
  }
}

export async function renderLocalGalleriesTab(stage, ctx, helpers = {}) {
  stage.appendChild(localInstallNotice());
  const list = el("div", { class: "pm-installed-list" });
  stage.appendChild(list);
  const loading = el("p", { class: "muted" }, "正在读取已安装图库…");
  stage.appendChild(loading);
  const refresh = async () => {
    const galRes = await api("GET", "/api/galleries").catch(() => ({ galleries: [] }));
    const seen = new Set();
    const installed = (galRes.galleries || []).filter((g) => {
      if (!g?.installed || seen.has(g.id)) return false;
      seen.add(g.id);
      return true;
    });
    clear(list);
    if (!installed.length) {
      list.appendChild(el("div", { class: "card col", style: { alignItems: "center", gap: "8px", padding: "24px 16px" } },
        el("span", { class: "muted" }, "暂无已安装的扩展图库"),
        el("button", {
          type: "button", class: "btn btn-sm btn-primary",
          onClick: () => openReferencePickerModal({ title: "浏览本机图库与参考图" }),
        }, "打开参考图库")
      ));
      return;
    }
    installed.forEach((g) => {
      const uninstallBtn = el("button", {
        type: "button", class: "btn btn-sm btn-danger",
        onClick: async () => {
          uninstallBtn.disabled = true;
          try {
            await api("POST", `/api/galleries/packs/${encodeURIComponent(g.id)}/uninstall`, { purgeCache: true });
            toast(`已卸载「${g.name || g.id}」`);
            await refresh();
            helpers.refreshHub?.();
          } catch (e) {
            uninstallBtn.disabled = false;
            toast(e?.message || "卸载失败");
          }
        },
      }, "卸载");
      list.appendChild(el("div", { class: "pm-inst-row" },
        el("div", { class: "col", style: { gap: "3px", minWidth: 0, flex: 1 } },
          el("strong", null, g.name || g.id),
          el("span", { class: "muted", style: { fontSize: "12px" } },
            `${g.itemCount || g.count || 0} 条${g.cachedBytes ? ` · ${formatBytes(g.cachedBytes)}` : ""}`)
        ),
        el("div", { class: "row", style: { gap: "6px", flexShrink: 0 } },
          el("button", {
            type: "button", class: "btn btn-sm",
            onClick: () => openReferencePickerModal({ title: `浏览 ${g.name || g.id}` }),
          }, "浏览"),
          uninstallBtn
        )
      ));
    });
  };
  try {
    await refresh();
  } catch (e) {
    clear(list);
    list.appendChild(el("p", { class: "muted" }, `读取已安装图库失败：${e?.message || "未知错误"}`));
  } finally {
    loading.remove();
  }
}

export async function renderLocalSkillsTab(stage, ctx, installedSkills = [], helpers = {}) {
  stage.appendChild(localInstallNotice());
  let skills = Array.isArray(installedSkills) ? installedSkills : [];
  const sourceIn = el("input", {
    class: "input", style: { flex: "1", minWidth: "220px" },
    placeholder: "本地 Skill 目录、SKILL.md 或 .zip 文件路径…",
  });
  const fileIn = el("input", { type: "file", accept: ".zip,.md", class: "hidden" });
  const installPath = async () => {
    const source = sourceIn.value.trim();
    if (!source) return toast("请选择本地 Skill 目录或文件");
    try {
      await api("POST", "/api/skills/install", { source });
      sourceIn.value = "";
      await reload();
      toast("Skill 已从本机安装");
    } catch (e) { toast(e?.message || "安装失败"); }
  };
  fileIn.addEventListener("change", async () => {
    const file = fileIn.files?.[0];
    if (!file) return;
    const fd = new FormData();
    fd.append("file", file);
    try {
      await api("POST", "/api/skills/install", fd);
      fileIn.value = "";
      await reload();
      toast("Skill 文件已上传并安装");
    } catch (e) { toast(e?.message || "上传失败"); }
  });
  stage.appendChild(el("div", { class: "card row", style: { flexWrap: "wrap", gap: "8px" } },
    sourceIn,
    el("button", { type: "button", class: "btn btn-sm", onClick: () => pickLocalDirectory(sourceIn) }, "选择目录"),
    el("button", { type: "button", class: "btn btn-sm", onClick: () => fileIn.click() }, "上传 ZIP / SKILL.md"),
    el("button", { type: "button", class: "btn btn-sm btn-primary", onClick: installPath }, "安装"),
    fileIn,
    el("button", {
      type: "button", class: "btn btn-sm",
      onClick: () => openHarnessSkillImportModal({ onImported: reload }),
    }, "从本机客户端导入")
  ));

  const list = el("div", { class: "pm-installed-list" });
  stage.appendChild(list);
  const reload = async () => {
    const res = await api("GET", "/api/skills").catch(() => ({ items: skills }));
    if (Array.isArray(res.items)) skills = res.items;
    clear(list);
    if (!skills.length) {
      list.appendChild(el("p", { class: "muted" }, "暂无已安装的 Skill"));
      return;
    }
    skills.forEach((sk) => {
      const chk = el("input", { type: "checkbox", checked: sk.enabled !== false });
      chk.addEventListener("change", async () => {
        try {
          await api("PATCH", `/api/skills/${encodeURIComponent(sk.id)}`, { enabled: chk.checked });
          toast(chk.checked ? "Skill 已启用" : "Skill 已停用");
        } catch (e) {
          chk.checked = !chk.checked;
          toast(e?.message || "切换状态失败");
        }
      });
      const removeBtn = el("button", {
        type: "button", class: "btn btn-sm btn-danger",
        onClick: async () => {
          if (!window.confirm(`确定卸载 Skill「${sk.name || sk.id}」？`)) return;
          try {
            await api("DELETE", `/api/skills/${encodeURIComponent(sk.id)}`);
            await reload();
            helpers.refreshHub?.();
          } catch (e) { toast(e?.message || "卸载失败"); }
        },
      }, "卸载");
      list.appendChild(el("div", { class: "pm-inst-row" },
        el("div", { class: "col", style: { gap: "3px", minWidth: 0, flex: 1 } },
          el("div", { class: "row", style: { gap: "6px", flexWrap: "wrap" } },
            el("strong", null, sk.name || sk.id),
            sk.version ? el("span", { class: "pm-ver mono" }, `v${sk.version}`) : null,
            sk.builtin ? el("span", { class: "badge badge-accent" }, "内置") : null
          ),
          el("span", { class: "muted", style: { fontSize: "12px" }, title: sk.description }, sk.description || formatSkillSourceLabel(sk) || "本地 Skill")
        ),
        el("div", { class: "row", style: { gap: "6px", flexShrink: 0 } },
          el("button", { type: "button", class: "btn btn-sm", onClick: () => openSkillDetail(sk) }, "详情"),
          el("label", { class: "row", style: { gap: "4px", fontSize: "12.5px" } }, chk, "启用"),
          removeBtn
        )
      ));
    });
  };
  function openSkillDetail(sk) {
    const content = el("textarea", { class: "textarea mono", rows: 16, style: { width: "100%" } }, sk.content || "");
    const saveBtn = el("button", {
      type: "button", class: "btn btn-primary", disabled: !sk.path,
      onClick: async () => {
        try {
          await api("PATCH", `/api/skills/${encodeURIComponent(sk.id)}`, { content: content.value });
          closeModal();
          toast("Skill 内容已保存");
        } catch (e) { toast(e?.message || "保存失败"); }
      },
    }, "保存内容");
    showModal(sk.name || sk.id, el("div", { class: "col", style: { gap: "10px" } },
      el("span", { class: "muted mono", style: { wordBreak: "break-all" } }, sk.path || "内置 Skill"),
      content,
      sk.path ? null : el("span", { class: "muted" }, "内置 Skill 内容由本地客户端提供，不支持在线更新。")
    ), [el("button", { type: "button", class: "btn", onClick: closeModal }, "关闭"), saveBtn]);
  }
  await reload();
}

export async function renderLocalObsidianTab(stage, ctx, installedPlugins = [], helpers = {}) {
  stage.appendChild(localInstallNotice());
  let plugins = Array.isArray(installedPlugins) ? installedPlugins : [];
  const dirIn = el("input", {
    class: "input", style: { flex: "1", minWidth: "220px" },
    placeholder: "本地 Obsidian 兼容插件目录…",
  });
  const fileIn = el("input", { type: "file", accept: ".zip", class: "hidden" });
  const installDir = async () => {
    const dir = dirIn.value.trim();
    if (!dir) return toast("请选择本地插件目录");
    try {
      await api("POST", "/api/article/obsidian/install", { sourceType: "local", dir, enable: true });
      dirIn.value = "";
      await reload();
      toast("写作插件已从本机安装");
    } catch (e) { toast(e?.message || "安装失败"); }
  };
  fileIn.addEventListener("change", async () => {
    const file = fileIn.files?.[0];
    if (!file) return;
    const fd = new FormData();
    fd.append("file", file);
    try {
      await api("POST", "/api/article/obsidian/install", fd);
      fileIn.value = "";
      await reload();
      toast("写作插件 ZIP 已上传并安装");
    } catch (e) { toast(e?.message || "上传失败"); }
  });
  stage.appendChild(el("div", { class: "card row", style: { flexWrap: "wrap", gap: "8px" } },
    dirIn,
    el("button", { type: "button", class: "btn btn-sm", onClick: () => pickLocalDirectory(dirIn) }, "选择目录"),
    el("button", { type: "button", class: "btn btn-sm", onClick: () => fileIn.click() }, "上传 ZIP"),
    el("button", { type: "button", class: "btn btn-sm btn-primary", onClick: installDir }, "安装"),
    fileIn
  ));

  const list = el("div", { class: "pm-installed-list" });
  stage.appendChild(list);
  const reload = async () => {
    const res = await api("GET", "/api/article/obsidian/plugins").catch(() => ({ plugins }));
    if (Array.isArray(res.plugins)) plugins = res.plugins;
    clear(list);
    if (!plugins.length) {
      list.appendChild(el("p", { class: "muted" }, "暂无已安装的 Obsidian 兼容写作插件"));
      return;
    }
    plugins.forEach((op) => {
      const chk = el("input", { type: "checkbox", checked: op.enabled !== false });
      chk.addEventListener("change", async () => {
        try {
          await api("PATCH", `/api/article/obsidian/plugins/${encodeURIComponent(op.id)}`, { enabled: chk.checked });
          toast(chk.checked ? "写作插件已启用" : "写作插件已停用");
        } catch (e) {
          chk.checked = !chk.checked;
          toast(e?.message || "切换状态失败");
        }
      });
      list.appendChild(el("div", { class: "pm-inst-row" },
        el("div", { class: "col", style: { gap: "3px", minWidth: 0, flex: 1 } },
          el("strong", null, op.name || op.id),
          el("span", { class: "muted", style: { fontSize: "12px" } }, op.description || op.dir || op.path || "本地写作插件")
        ),
        el("div", { class: "row", style: { gap: "6px", flexShrink: 0 } },
          el("label", { class: "row", style: { gap: "4px", fontSize: "12.5px" } }, chk, "启用"),
          el("button", {
            type: "button", class: "btn btn-sm btn-danger",
            onClick: async () => {
              if (!window.confirm(`确定卸载写作插件「${op.name || op.id}」？`)) return;
              try {
                await api("DELETE", `/api/article/obsidian/plugins/${encodeURIComponent(op.id)}`);
                await reload();
                helpers.refreshHub?.();
              } catch (e) { toast(e?.message || "卸载失败"); }
            },
          }, "卸载")
        )
      ));
    });
  };
  await reload();
}

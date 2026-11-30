import { api, clear, el, openURL, toast } from "./api.js";

/**
 * Local-only usage notice for the standalone ZMF client. Acceptance records
 * the notice version; it cannot enable telemetry or online updates.
 */
export function openPrivacyConsentDialog(settingsObj = {}, { initialGate = false, onAccepted = null } = {}) {
  return new Promise((resolve) => {
    const existing = document.getElementById("privacy-consent-dialog");
    if (existing) {
      try { existing.close(); } catch {}
      existing.remove();
    }

    const s = settingsObj || {};
    const initLaunch = initialGate ? false : Boolean(s.launchAtLogin);

    const launchChk = el("input", {
      id: "consent-launch",
      name: "launchAtLogin",
      type: "checkbox",
      checked: initLaunch,
    });

    const statusBox = el("div", {
      class: "consent-status",
      role: "status",
      "aria-live": "polite",
      hidden: true,
    });

    const dlg = el("dialog", {
      id: "privacy-consent-dialog",
      class: "modal modal-consent",
      closedby: initialGate ? "none" : "any",
      "aria-labelledby": "consent-dialog-title",
    });

    if (initialGate) {
      dlg.addEventListener("cancel", (ev) => {
        ev.preventDefault();
        statusBox.textContent = "请先选择「同意并开始使用」或「暂不同意并退出」。";
        statusBox.hidden = false;
      });
    }

    const finish = (accepted, updatedSettings = null) => {
      try {
        if (dlg.open) dlg.close(accepted ? "accept" : "cancel");
      } catch {}
      dlg.remove();
      if (accepted && typeof onAccepted === "function") {
        onAccepted(updatedSettings);
      }
      resolve({ accepted, settings: updatedSettings });
    };

    const declineBtn = el("button", {
      type: "button",
      class: "btn btn-ghost",
      onClick: async () => {
        if (!initialGate) {
          finish(false);
          return;
        }
        declineBtn.disabled = true;
        acceptBtn.disabled = true;
        statusBox.textContent = "正在退出 ZMF 工作台…";
        statusBox.hidden = false;
        try {
          await api("POST", "/api/app/quit", {});
        } catch {}
      },
    }, initialGate ? "暂不同意并退出" : "关闭");

    const acceptBtn = el("button", {
      type: "submit",
      class: "btn btn-primary",
    }, initialGate ? "同意并开始使用" : "保存偏好设置");

    const form = el("form", {
      class: "col consent-form",
      onSubmit: async (ev) => {
        ev.preventDefault();
        acceptBtn.disabled = true;
        declineBtn.disabled = true;
        statusBox.hidden = true;
        try {
          const res = await api("PATCH", "/api/settings", {
            acceptPrivacyConsent: true,
            launchAtLogin: launchChk.checked,
          });
          if (!initialGate) toast("隐私与使用偏好已保存");
          finish(true, res?.settings || null);
        } catch (err) {
          statusBox.textContent = err?.message || "保存设置失败，请重试";
          statusBox.hidden = false;
          acceptBtn.disabled = false;
          declineBtn.disabled = false;
        }
      },
    },
      el("div", { class: "consent-head" },
        el("h1", { id: "consent-dialog-title", class: "consent-title" },
          initialGate ? "欢迎使用 ZMF 国风壁纸客户端" : "本地使用须知"
        ),
        el("p", { class: "consent-sub" },
          initialGate
            ? "作品、提示词与密钥保存在本机；遥测、网站账号和在线更新已关闭。"
            : "随时调整开机自启偏好，保存后立即生效。"
        )
      ),
      el("div", { class: "consent-promises" },
        el("div", { class: "consent-promise" },
          el("span", { class: "consent-p-ico", "aria-hidden": "true" }, "🔒"),
          el("strong", null, "数据仅存本机"),
          el("span", null, "提示词、图片与密钥不上传")
        ),
        el("div", { class: "consent-promise" },
          el("span", { class: "consent-p-ico", "aria-hidden": "true" }, "🌐"),
          el("strong", null, "仅本机 ComfyUI 出图"),
          el("span", null, "模型与工作流由你配置")
        ),
        el("div", { class: "consent-promise" },
          el("span", { class: "consent-p-ico", "aria-hidden": "true" }, "🎨"),
          el("strong", null, "人工决定入选"),
          el("span", null, "自动评分不替代人工裁决")
        )
      ),
      el("fieldset", { class: "consent-fieldset" },
        el("legend", { class: "consent-legend" }, "本机启动偏好"),
        el("div", { class: "consent-opt-list" },
          el("label", { for: "consent-launch", class: "consent-opt" },
            launchChk,
            el("span", { class: "consent-opt-copy" },
              el("strong", null, "开机静默启动"),
              el("small", null, "后台托盘待命、随时唤出；从 X 等平台一键收集提示词时，也需客户端处于运行状态")
            )
          )
        )
      ),
      statusBox,
      el("div", { class: "consent-foot" },
        el("div", { class: "consent-links" },
          el("button", {
            type: "button",
            class: "consent-link-btn",
            onClick: () => openURL("https://github.com/yang0/handraw-client"),
          }, "上游 Handraw 项目 ↗")
        ),
        el("div", { class: "consent-actions" }, declineBtn, acceptBtn)
      )
    );

    dlg.appendChild(el("div", { class: "modal-inner consent-inner" }, form));
    document.body.appendChild(dlg);
    dlg.showModal();
    requestAnimationFrame(() => acceptBtn.focus());
  });
}

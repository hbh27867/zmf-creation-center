import { el } from "../api.js";

// P8 任务五：设置页的「AI 服务」区块。
//
// 密钥永不回显：后端只回 api_key_set。密钥框只有在用户真的输入了内容时才会把值
// 放进请求体；保持 placeholder 状态时请求体里没有 api_key 字段，后端因此保留旧值。

export function cloudConfigPayload(form = {}) {
  const payload = {
    base_url: String(form.base_url ?? "").trim(),
    model: String(form.model ?? "").trim(),
    timeout_sec: Number(form.timeout_sec ?? 60),
    allow_image_upload: Boolean(form.allow_image_upload),
  };
  const key = String(form.api_key ?? "").trim();
  if (key !== "") payload.api_key = key;
  return payload;
}

function inputValue(node) {
  if (!node) return "";
  if (typeof node.value === "string" && node.value !== "") return node.value;
  const attr = typeof node.getAttribute === "function" ? node.getAttribute("value") : null;
  return attr == null ? "" : String(attr);
}

export function renderCloudSection(options = {}) {
  const client = options.client || null;
  const baseInput = el("input", { type: "text", class: "settings-cloud-input", "data-field": "base_url", value: "" });
  const modelInput = el("input", { type: "text", class: "settings-cloud-input", "data-field": "model", value: "" });
  const keyInput = el("input", { type: "password", class: "settings-cloud-input", "data-field": "api_key", placeholder: "", value: "" });
  const timeoutInput = el("input", { type: "number", class: "settings-cloud-input", "data-field": "timeout_sec", value: "60" });
  const uploadInput = el("input", { type: "checkbox", class: "settings-cloud-toggle", "data-field": "allow_image_upload" });
  const status = el("p", { class: "muted settings-cloud-status" }, "");

  const section = el("section", { id: "settings-cloud", class: "card settings-section" },
    el("div", { class: "settings-section-head" },
      el("div", { class: "col", style: { gap: "2px" } },
        el("h2", { class: "settings-section-title" }, "AI 服务"),
        el("p", { class: "muted", style: { margin: 0 } }, "导演层出题要用的云端地址、模型与密钥"),
      ),
    ),
    el("label", { class: "settings-cloud-row" }, el("span", null, "Base URL"), baseInput),
    el("label", { class: "settings-cloud-row" }, el("span", null, "Model"), modelInput),
    el("label", { class: "settings-cloud-row" }, el("span", null, "API Key"), keyInput),
    el("label", { class: "settings-cloud-row" }, el("span", null, "超时（秒）"), timeoutInput),
    el("label", { class: "settings-cloud-row" }, el("span", null, "允许上传图片"), uploadInput),
    el("div", { class: "settings-cloud-actions" },
      el("button", { type: "button", class: "btn btn-sm", onClick: () => { void save(); } }, "保存"),
    ),
    status,
  );

  function form() {
    return {
      base_url: inputValue(baseInput),
      model: inputValue(modelInput),
      api_key: inputValue(keyInput),
      timeout_sec: Number(inputValue(timeoutInput) || 60),
      allow_image_upload: Boolean(uploadInput.checked),
    };
  }

  function apply(result) {
    if (!result) return;
    baseInput.value = String(result.base_url ?? "");
    modelInput.value = String(result.model ?? "");
    timeoutInput.value = String(result.timeout_sec ?? 60);
    uploadInput.checked = Boolean(result.allow_image_upload);
    keyInput.value = "";
    if (typeof keyInput.setAttribute === "function") {
      keyInput.setAttribute("placeholder", result.api_key_set ? "••••••" : "");
    }
    status.textContent = result.api_key_set ? "已保存，密钥已设置" : "已保存，密钥尚未设置";
  }

  async function save() {
    if (!client) return null;
    const payload = cloudConfigPayload(form());
    const result = await client("POST", "/api/zmf/settings/cloud/save", payload);
    apply(result);
    return result;
  }

  async function load() {
    if (!client) return null;
    const result = await client("GET", "/api/zmf/settings/cloud");
    apply(result);
    return result;
  }

  return { node: section, save, load, form, keyInput, baseInput, modelInput, timeoutInput, uploadInput };
}

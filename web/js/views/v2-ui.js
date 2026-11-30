import { clear, closeModal, el, localImg, showModal, toast } from "../api.js";
import { isUnknownStatus, statusLabel, v2Api } from "../v2-api.js";
import { installTaskQueue } from "./v2-queue.js";

installTaskQueue();

export function pageShell(container, title, subtitle, actions = []) {
  clear(container);
  const root = el("div", { class: "v2-page" },
    el("header", { class: "v2-page-head" },
      el("div", null,
        el("div", { class: "v2-eyebrow" }, "ZMF V2 · 系列创作链"),
        el("h1", { class: "page-title" }, title),
        el("p", { class: "v2-subtitle" }, subtitle)
      ),
      el("div", { class: "row" },
        el("span", { class: "badge " + (v2Api.mode === "mock" ? "badge-warn" : "badge-ok"), dataset: { apiMode: "1" } }, v2Api.mode === "mock" ? "MOCK 合同模式" : "REAL API 模式"),
        ...actions
      )
    )
  );
  container.appendChild(root);
  return root;
}

export function section(title, meta, ...children) {
  return el("section", { class: "card v2-section" },
    el("header", { class: "v2-section-head" },
      el("h2", null, title),
      meta ? el("span", { class: "muted" }, meta) : null
    ),
    ...children
  );
}

export function field(label, input, hint = "") {
  return el("label", { class: "field" },
    el("span", null, label),
    input,
    hint ? el("span", { class: "muted" }, hint) : null
  );
}

export function empty(text) {
  return el("div", { class: "v2-empty" }, el("span", { class: "v2-empty-mark", "aria-hidden": "true" }, "卷"), text);
}

export function art(src, alt, className = "") {
  return el("img", { class: "v2-art " + className, src: localImg(src), alt: alt || "", loading: "lazy", decoding: "async" });
}

export function statusBadge(status) {
  const unknown = isUnknownStatus(status);
  const good = ["succeeded", "accept", "accepted", "published", "frozen"].includes(status);
  const bad = ["failed", "reject", "rejected"].includes(status);
  return el("span", { class: "badge " + (unknown ? "badge-warn" : good ? "badge-ok" : bad ? "badge-err" : "") }, statusLabel(status));
}

export function runButton(label, task, opts = {}) {
  const button = el("button", {
    type: "button",
    class: `btn ${opts.primary ? "btn-primary " : ""}${opts.small ? "btn-sm " : ""}v2-action`,
    dataset: { state: "idle" },
  }, label);
  button.addEventListener("click", async () => {
    if (button.disabled) return;
    const original = opts.label || label;
    button.disabled = true;
    button.dataset.state = "busy";
    button.textContent = opts.busyText || "处理中…";
    button.setAttribute("aria-busy", "true");
    try {
      const result = await task();
      const unknown = isUnknownStatus(result?.status ?? result?.clip?.status ?? result?.item?.status ?? result?.plan?.status);
      if (unknown) {
        button.dataset.state = "error";
        button.textContent = "状态不明 · 请对账";
        toast(opts.unknownText || "状态不明，未显示成功；请查询或对账");
      } else {
        button.dataset.state = "done";
        button.textContent = opts.successText || "已完成";
        toast(opts.toast || "操作完成");
      }
      opts.onDone?.(result);
      return result;
    } catch (error) {
      button.dataset.state = "error";
      button.textContent = opts.errorText || "失败 · 重试";
      toast(`${original}失败：${error?.message || String(error)}`);
      opts.onError?.(error);
      return null;
    } finally {
      button.removeAttribute("aria-busy");
      setTimeout(() => {
        if (!button.isConnected) return;
        button.disabled = false;
        button.dataset.state = "idle";
        button.textContent = original;
      }, opts.resetMs ?? 1300);
    }
  });
  return button;
}

export function errorPanel(error, retry) {
  return el("div", { class: "card v2-error", role: "alert" },
    el("strong", null, "页面数据加载失败"),
    el("span", null, error?.message || String(error)),
    retry ? runButton("重试", retry, { small: true, successText: "已重试", toast: "已重新加载" }) : null
  );
}

export function seriesPicker(series, selectedId, onChange) {
  const select = el("select", { class: "select v2-series-select", "aria-label": "选择系列" },
    ...series.map((s) => el("option", { value: s.id }, `${s.name} · ${s.slot_count ?? 15} 槽位`))
  );
  select.value = selectedId || series[0]?.id || "";
  select.addEventListener("change", () => onChange(select.value));
  return select;
}

export function modalForm(title, fields, submitLabel, onSubmit, opts = {}) {
  const form = el("form", { class: "col" });
  form.append(...fields);
  form.addEventListener("submit", (event) => event.preventDefault());
  const submit = runButton(submitLabel, async () => {
    if (!form.reportValidity()) throw new Error("请检查必填字段");
    const value = await onSubmit(form);
    closeModal();
    return value;
  }, { primary: true, busyText: "保存中…", successText: opts.successText || "已保存", toast: opts.toast || "保存成功", resetMs: 100 });
  showModal(title, form, [
    el("button", { type: "button", class: "btn", onClick: closeModal }, "取消"),
    submit,
  ], { className: "modal-v2" });
  return { form, submit };
}

export function inputValue(form, name) {
  return form.elements.namedItem(name)?.value ?? "";
}

export function checkValue(form, name) {
  return Boolean(form.elements.namedItem(name)?.checked);
}

export function readFilesAsDataUrls(fileList) {
  return Promise.all(Array.from(fileList || []).slice(0, 5).map((file) => new Promise((resolve, reject) => {
    if (!String(file.type || "").startsWith("image/")) { reject(new Error("参考图必须是图片文件")); return; }
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(new Error(`读取 ${file.name} 失败`));
    reader.readAsDataURL(file);
  })));
}

export function downloadJSON(filename, value) {
  const blob = new Blob([JSON.stringify(value, null, 2)], { type: "application/json;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const anchor = el("a", { href: url, download: filename });
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function cutSheetCSV(sheet) {
  const rows = [["shot_no", "slot_id", "title", "start_sec", "end_sec", "status", "clip_id"], ...sheet.shots.map((s) => [s.shot_no, s.slot_id, s.title, s.start_sec, s.end_sec, s.status, s.clip_id || ""])];
  return rows.map((row) => row.map((cell) => `"${String(cell ?? "").replaceAll('"', '""')}"`).join(",")).join("\r\n");
}

export function downloadText(filename, text, type = "text/csv;charset=utf-8") {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const anchor = el("a", { href: url, download: filename });
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function formatTime(value) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? String(value) : date.toLocaleString("zh-CN", { hour12: false });
}

export function progress(counts) {
  const done = Number(counts.succeeded || 0);
  const total = Object.values(counts).reduce((n, value) => n + Number(value || 0), 0);
  const percent = total ? Math.round(done / total * 100) : 0;
  return el("div", { class: "v2-progress", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": String(percent) },
    el("span", { style: { width: `${percent}%` } }),
    el("b", null, `${percent}%`)
  );
}

export function planCounts(plan) {
  const counts = {};
  for (const item of plan?.items || []) counts[item.status] = (counts[item.status] || 0) + 1;
  return counts;
}

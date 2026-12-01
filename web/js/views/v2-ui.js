import { clear, closeModal, el, localImg, showModal, toast } from "../api.js";
import { isUnknownStatus, statusLabel, v2Api } from "../v2-api.js";
import { installTaskQueue } from "./v2-queue.js";

installTaskQueue();

export function pageShell(container, title, subtitle, actions = [], options = {}) {
  clear(container);
  const { doing = "", howto: howtoSteps = [], helpKey = "" } = options || {};

  const howtoPanel = buildHowto(howtoSteps, helpKey);

  const headActions = el("div", { class: "row" },
    howtoPanel ? el("button", {
      type: "button",
      class: "btn btn-sm",
      onClick: () => howtoPanel.setOpen(true),
    }, "？怎么用") : null,
    ...actions
  );

  const root = el("div", { class: "v2-page", dataset: { plainView: helpKey || "" } },
    el("header", { class: "v2-page-head" },
      el("div", null,
        el("div", { class: "v2-eyebrow" }, "ZMF V2 · 系列创作链"),
        el("h1", { class: "page-title" }, title),
        subtitle ? el("p", { class: "v2-subtitle" }, subtitle) : null,
        doing ? el("p", { class: "v2-doing" }, `你现在该做：${doing}`) : null
      ),
      headActions
    ),
    howtoPanel ? howtoPanel.root : null
  );

  if (v2Api.mode === "mock") {
    const banner = el("div", { class: "v2-demo-banner", "data-demo-banner": "1" }, "当前为演示数据");
    root.appendChild(banner);
    // 页面内容由各视图随后追加到 root；横幅始终保持最后一个子节点（页脚位置）。
    if (typeof MutationObserver !== "undefined") {
      const bannerObserver = new MutationObserver(() => {
        if (root.lastChild !== banner) root.appendChild(banner);
      });
      bannerObserver.observe(root, { childList: true });
    }
  }

  container.appendChild(root);
  enforceSinglePrimary(root);
  return root;
}

// 「这页怎么用」折叠面板：首次默认展开；点「收起」后写
// localStorage["zmf-howto-<helpKey>"]="closed"，之后默认收起；
// 页头「？怎么用」只展开面板，不改写已存的 closed 标记。
function buildHowto(steps, helpKey) {
  if (!Array.isArray(steps) || !steps.length) return null;
  let closed = false;
  try { closed = localStorage.getItem(`zmf-howto-${helpKey}`) === "closed"; } catch {}

  const root = el("div", { class: "v2-howto", dataset: { howto: "1" } });
  const list = el("ol", { class: "v2-howto-list" }, ...steps.map((step) => el("li", null, step)));
  const toggleBtn = el("button", { type: "button", class: "btn btn-sm v2-howto-toggle" });
  const head = el("div", { class: "v2-howto-head" }, el("strong", null, "这页怎么用"), toggleBtn);

  const setOpen = (open) => {
    root.classList.toggle("is-collapsed", !open);
    toggleBtn.textContent = open ? "收起" : "展开";
    toggleBtn.setAttribute("aria-expanded", String(open));
  };
  toggleBtn.addEventListener("click", () => {
    const next = root.classList.contains("is-collapsed");
    setOpen(next);
    if (!next) {
      try { localStorage.setItem(`zmf-howto-${helpKey}`, "closed"); } catch {}
    }
  });

  root.append(head, list);
  setOpen(!closed);
  return { root, setOpen };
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

export function empty(text, action) {
  const node = el("div", { class: "v2-empty" },
    el("span", { class: "v2-empty-mark", "aria-hidden": "true" }, "卷"),
    text
  );
  // action: { label, onClick } —— 空状态必须能带下一步按钮。
  if (action && typeof action === "object" && action.label) {
    node.appendChild(el("button", { type: "button", class: "btn btn-sm", onClick: action.onClick }, action.label));
  }
  return node;
}

export function art(src, alt, className = "") {
  return el("img", { class: "v2-art " + className, src: localImg(src), alt: alt || "", loading: "lazy", decoding: "async" });
}

// 状态徽标：只输出词典中文，配四色 class（is-good / is-wait / is-bad / is-unknown）。
const GOOD_STATUSES = ["selected", "production", "succeeded", "published", "frozen", "accept", "accepted"];
const WAIT_STATUSES = ["backup", "review_pending", "pending", "hold", "planned", "draft", "submitting", "submitted", "running", "compiled"];
const BAD_STATUSES = ["rejected", "failed", "reject", "retired"];

export function statusBadge(status) {
  const unknown = isUnknownStatus(status);
  let color = "";
  if (unknown) color = "is-unknown";
  else if (GOOD_STATUSES.includes(status)) color = "is-good";
  else if (BAD_STATUSES.includes(status)) color = "is-bad";
  else if (WAIT_STATUSES.includes(status)) color = "is-wait";
  return el("span", { class: "badge " + color }, statusLabel(status));
}

// 折叠「详情」区，默认收起；rows 为 [标签, 值] 数组，用于放技术编号与原始字段。
export function detailsBox(title, rows = []) {
  const wrap = el("details", { class: "v2-details", dataset: { details: "1" } });
  const body = el("div", { class: "v2-details-body" },
    ...rows.map(([label, value]) => el("div", { class: "v2-details-row" },
      el("span", { class: "v2-details-label" }, label),
      el("span", { class: "v2-details-value" }, value)
    ))
  );
  wrap.append(el("summary", null, title || "详情"), body);
  return wrap;
}

// 开发期自检：一页只允许一个 btn-primary；多于一个时告警并把多余的降级为普通按钮，不抛错。
function enforceSinglePrimary(root) {
  try {
    const primaries = Array.from(root.querySelectorAll(".btn-primary"));
    if (primaries.length > 1) {
      console.warn(`[v2-ui] 页面出现 ${primaries.length} 个主按钮，多余的已降级为普通按钮`);
      for (const btn of primaries.slice(1)) {
        btn.classList.remove("btn-primary");
        btn.classList.add("btn");
      }
    }
  } catch {}
}

export function runButton(label, task, opts = {}) {
  const button = el("button", {
    type: "button",
    class: `btn ${opts.primary ? "btn-primary " : ""}${opts.small ? "btn-sm " : ""}v2-action`,
    dataset: { state: "idle", ...(opts.primary ? { primary: "1" } : {}) },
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
    ...series.map((s) => el("option", { value: s.id }, `${s.name} · ${s.slot_count ?? 15} 格`))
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

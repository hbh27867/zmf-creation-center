import { closeModal, el, localImg, showModal } from "../api.js";
import { isUnknownStatus, statusLabel, v2Api } from "../v2-api.js";

function statusBadge(status) { return el("span", { class: "badge " + (isUnknownStatus(status) ? "badge-warn" : status === "failed" ? "badge-err" : ["succeeded", "accepted"].includes(status) ? "badge-ok" : "") }, statusLabel(status)); }
function actionButton(label, task, busyText, doneText) {
  const button = el("button", { type: "button", class: "btn btn-sm" }, label);
  button.addEventListener("click", async () => {
    if (button.disabled) return;
    button.disabled = true; button.textContent = busyText;
    try { await task(); button.textContent = doneText; } catch (error) { button.textContent = error.message || "操作失败"; }
    setTimeout(() => { button.disabled = false; button.textContent = label; }, 1500);
  });
  return button;
}

function duration(seconds) {
  const value = Math.max(0, Number(seconds) || 0);
  const mins = Math.floor(value / 60);
  return `${String(mins).padStart(2, "0")}:${String(value % 60).padStart(2, "0")}`;
}

export function taskFeedback(task, opts = {}) {
  if (task?.id) {
    try {
      const tasks = JSON.parse(localStorage.getItem("zmf-v2-queue-snapshot") || "[]").filter((entry) => entry.id !== task.id);
      tasks.unshift(task);
      localStorage.setItem("zmf-v2-queue-snapshot", JSON.stringify(tasks.slice(0, 200)));
    } catch {}
  }
  const status = String(task.status || "");
  const active = ["planned", "compiled", "submitting", "submitted", "running", "stop_requested"].includes(status) || isUnknownStatus(status);
  const succeeded = ["succeeded", "accepted", "completed", "done"].includes(status);
  const paths = [...new Set([task.output_path, ...(task.output_paths || [])].filter(Boolean))];
  const children = [
    el("div", { class: "row" }, statusBadge(status), el("span", { class: "muted" }, active ? `进行中 · 已用时 ${duration(task.elapsed_seconds)}` : `用时 ${duration(task.elapsed_seconds)}`)),
  ];
  if (succeeded) children.push(el("div", { class: "v2-task-output" },
    el("strong", null, "落盘路径"),
    ...(paths.length ? paths.map((path) => el("code", { class: "mono" }, path)) : [el("span", { class: "muted" }, "等待本地落盘回执")]),
    ...paths.filter((path) => /\.(png|jpe?g|webp)$/i.test(path)).map((path) => el("img", { class: "v2-art", src: localImg(path), alt: "已完成任务输出" }))
  ));
  if (status === "failed") {
    children.push(el("div", { class: "v2-alert is-warn", role: "status" }, `失败原因：${task.message || task.error_code || "本地任务失败"}`));
    if (opts.onFallback) children.push(actionButton("换备选图", async () => {
      const fallback = await v2Api.request("POST", `/api/zmf/queue/tasks/${encodeURIComponent(task.id)}/fallback?kind=${encodeURIComponent(task.kind || "nightrun")}`, {});
      opts.onFallback(fallback);
      root.dataset.taskStatus = "succeeded";
      root.replaceChildren(el("div", { class: "v2-alert is-ok" }, "已切换到现有备选图；未创建新任务"),
        ...(fallback.output_paths || [fallback.output_path]).filter(Boolean).map((path) => el("code", { class: "mono" }, path)));
    }, "查找已有备选图…", "已切换到备选图"));
  }
  if (active && opts.onRefresh) children.push(actionButton("查询状态", opts.onRefresh, "查询中…", "状态已更新"));
  const root = el("div", { class: "v2-stack v2-task-feedback", dataset: { taskStatus: status } }, ...children);
  return root;
}

export function installTaskQueue() {
  if (typeof document === "undefined" || window.__zmfV2QueueInstalled) return;
  window.__zmfV2QueueInstalled = true;
  let active = 0;
  let timer = null;

  function mount() {
    const button = document.getElementById("btn-queue");
    if (!button) return false;
    button.classList.remove("hidden");
    button.title = "夜跑与 H3 本地任务队列";
    button.setAttribute("aria-expanded", "false");
    button.addEventListener("click", open);
    async function refresh() {
      try {
        const result = await v2Api.request("GET", "/api/zmf/queue");
        active = Number(result.active_count || 0);
        document.getElementById("queue-count").textContent = String(active);
        button.setAttribute("aria-label", `本地任务队列，进行中 ${active}`);
      } catch {
        let count = 0;
        try {
          const plans = JSON.parse(localStorage.getItem("zmf-v2-queue-snapshot") || "[]");
          count = plans.filter((task) => ["submitting", "submitted", "running", "unknown"].includes(task.status)).length;
        } catch {}
        active = count;
        document.getElementById("queue-count").textContent = String(count);
      }
      return active;
    }
    async function open() {
      button.setAttribute("aria-expanded", "true");
      const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取本地队列…"));
      showModal("本地任务队列", host, [el("button", { type: "button", class: "btn", onClick: () => { button.setAttribute("aria-expanded", "false"); timer && clearInterval(timer); closeModal(); } }, "关闭")]);
      const paint = () => {
        v2Api.request("GET", "/api/zmf/queue").then((result) => {
          const tasks = result.tasks || [];
          try { localStorage.setItem("zmf-v2-queue-snapshot", JSON.stringify(tasks.slice(0, 200))); } catch {}
          host.replaceChildren(el("div", { class: "row" }, el("strong", null, `进行中 ${result.active_count || 0}`), el("span", { class: "muted" }, "夜跑与 H3 共用；重启后只按 task_id 续查")),
            ...(tasks.length ? tasks.map((task) => el("article", { class: "card" }, el("strong", { class: "mono" }, `${task.kind} · ${task.series_id} / ${task.slot_id}`),
              taskFeedback(task, { onRefresh: () => refreshTask(task.id, task.kind).then(paint), onFallback: (fallback) => { optsFallback(fallback); paint(); } })
            )) : [el("span", { class: "muted" }, "暂无任务")]));
        }).catch((error) => host.replaceChildren(el("div", { class: "v2-alert is-warn" }, `队列读取失败：${error.message}`)));
      };
      const optsFallback = (task) => host.appendChild(el("div", { class: "v2-alert is-ok" }, `已选择现有输出：${task.output_path || (task.output_paths || []).join("、")}`));
      async function refreshTask(id, kind) {
        await v2Api.request("POST", `/api/zmf/queue/tasks/${encodeURIComponent(id)}/refresh?kind=${encodeURIComponent(kind)}`, {});
      }
      paint();
      timer = setInterval(() => { if (!host.isConnected) { clearInterval(timer); return; } paint(); }, 5000);
    }
    refresh();
    setInterval(refresh, 15000);
    return true;
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", mount, { once: true });
  else mount();

  window.addEventListener("beforeunload", (event) => {
    if (active <= 0) return;
    event.preventDefault();
    event.returnValue = "还有任务进行中，关闭窗口将最小化到托盘；任务不会取消。";
    return event.returnValue;
  });
}

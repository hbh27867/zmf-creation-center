import { api, el } from "../api.js";

// P8 任务七：历史批次初始化入口。
//
// 这一页只在「高级」区里，不进抽卡三页主流程：它是一次性的运维动作，把历史
// 406 批的产物扫进候选缓存，让抽卡页有底库可抽。

function reportLines(report) {
  if (!report) return [];
  const lines = [
    `共扫描 ${Number(report.total || 0)} 张`,
    `新增 ${Number(report.new_entries || 0)} 条`,
    `跳过 ${Number(report.skipped || 0)} 条`,
  ];
  const warnings = Array.isArray(report.warnings) ? report.warnings : [];
  for (const warning of warnings) lines.push(`提示：${warning}`);
  return lines;
}

export function renderInit406(root, ctx, params = {}) {
  const client = params?.client || ((method, path, body) => api(method, path, body));
  const result = el("div", { class: "init406-result" });
  const button = el("button", { type: "button", class: "btn btn-primary", onClick: () => { void run(); } }, "初始化历史批次");

  async function run() {
    button.disabled = true;
    result.replaceChildren(el("p", { class: "muted" }, "正在扫描历史批次…"));
    try {
      const payload = await client("POST", "/api/zmf/gene/init-406", {});
      result.replaceChildren(...reportLines(payload).map((line) => el("p", { class: "init406-line" }, line)));
    } catch (error) {
      const existing = error?.body?.existing_count;
      const message = error?.body?.error || error?.message || "初始化失败";
      result.replaceChildren(el("p", { class: "init406-error" },
        existing === undefined ? message : `${message}（已有 ${existing} 条）`));
    } finally {
      button.disabled = false;
    }
  }

  const section = el("section", { class: "v2-page init406-page", "data-plain-view": "init406" },
    el("header", { class: "v2-page-head" },
      el("h1", { class: "v2-page-title" }, "初始化历史批次"),
      el("p", { class: "v2-page-sub" }, "把历史批次的图扫进候选缓存，抽卡页才有底库"),
    ),
    el("div", { class: "v2-page-actions" }, button),
    result,
  );
  if (root && typeof root.appendChild === "function") root.appendChild(section);
  return section;
}

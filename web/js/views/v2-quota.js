import { el } from "../api.js";
import { V2_GROUP_HARD_LIMIT, v2Api } from "../v2-api.js";
import { empty, errorPanel, field, pageShell, runButton, section, seriesPicker, statusBadge } from "./v2-ui.js";

const quotaPlanKey = (seriesId) => `zmf-v2-quota-plan-${seriesId}`;

const DECISIONS = [
  ["S1", "主备齐备", "1 selected + ≥1 backup", 0],
  ["S2", "补备用", "1 selected + 0 backup", 2],
  ["S3", "修复 Spec", "候选不足或尚未完成晨审", 3],
  ["S4", "重新设计", "≥12 候选且无 selected", 0],
  ["S5", "重新锁定", "series mismatch", 1],
  ["S6", "动态风险", "motion risk", 1],
];

export async function renderQuota(container, ctx, params = {}) {
  const root = pageShell(container, "配额单", "按槽位候选结构计算 S1–S6，新增配额按组结算。一组输出 moss_base + krea2_refine 两张阶段图，仅二采为候选；null 不进分母，冻结后修改返回 409。", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("nightrun") }, "打开夜跑台账 →"),
  ]);
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在计算配额…"));
  root.appendChild(host);
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    if (!root.isConnected) return;
    const series = list.items || [];
    if (!series.length) { host.replaceChildren(empty("暂无系列。")); return; }
    let selectedId = params.seriesId || series[0].id;
    let detail = null;
    let reviewSummary = null;
    let frozenPlanId = "";
    try { frozenPlanId = localStorage.getItem(quotaPlanKey(selectedId)) || ""; } catch {}
    const picker = seriesPicker(series, selectedId, (id) => {
      selectedId = id;
      try { frozenPlanId = localStorage.getItem(quotaPlanKey(id)) || ""; } catch { frozenPlanId = ""; }
      load(id);
    });
    const budget = el("input", { class: "input", type: "number", min: "1", max: String(V2_GROUP_HARD_LIMIT), value: "75", "aria-label": "夜跑预算", onInput: () => { if (detail) paint(); } });
    const stage = el("div");
    host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("配额系列", picker), field("预算（组）", budget, `默认 75 · 硬上限 ${V2_GROUP_HARD_LIMIT} 组`)), stage);

    async function load(id) {
      stage.replaceChildren(el("div", { class: "v2-loading" }, "正在读取候选结构…"));
      try {
        [detail, reviewSummary] = await Promise.all([
          v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`),
          v2Api.request("GET", `/api/zmf/review/summary?${new URLSearchParams({ series_id: id })}`),
        ]);
        paint();
      } catch (error) { stage.replaceChildren(errorPanel(error, () => load(id))); }
    }

    function totals() {
      const result = Object.fromEntries(DECISIONS.map(([code]) => [code, { slots: 0, quota: 0 }]));
      let all = 0;
      detail.slots.forEach((slot) => {
        const q = slot.quota;
        result[q.decision].slots += 1;
        result[q.decision].quota += q.quota;
        all += q.quota;
      });
      return { result, all };
    }

    function paint() {
      const { result, all } = totals();
      const batchWarnings = Object.entries(reviewSummary?.batch_warnings || {});
      const amount = Number(budget.value);
      const valid = Number.isInteger(amount) && amount >= 1 && amount <= V2_GROUP_HARD_LIMIT && all <= V2_GROUP_HARD_LIMIT && all <= amount;
      const table = el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
        el("thead", null, el("tr", null, ...["槽位", "状态", "决策", "候选组数", "selected", "backup", "下一晚配额（组）"].map((h) => el("th", null, h)))),
        el("tbody", null, ...detail.slots.sort((a, b) => a.order - b.order).map((slot) => {
          const selected = slot.candidates.filter((c) => c.selected).length;
          const backup = slot.candidates.filter((c) => !c.selected && c.role === "backup").length;
          const candidateGroups = slot.candidates.length;
          return el("tr", null, el("td", null, `${String(slot.slot_no).padStart(2, "0")} · ${slot.title}`), el("td", null, el("span", { class: "badge" }, slot.quota.label)), el("td", null, el("strong", null, slot.quota.decision)), el("td", { title: "每个 krea2_refine 候选计 1 组" }, `${candidateGroups} 组`), el("td", null, String(selected)), el("td", null, String(backup)), el("td", null, `${slot.quota.quota} 组`));
        }))
      ));
      const freeze = runButton("冻结为夜跑计划", async () => {
        const currentAmount = Number(budget.value);
        if (!Number.isInteger(currentAmount) || currentAmount < 1 || currentAmount > V2_GROUP_HARD_LIMIT) throw new Error(`预算必须是 1–${V2_GROUP_HARD_LIMIT} 组的整数`);
        if (all > V2_GROUP_HARD_LIMIT || all > currentAmount) throw new Error(`总配额 ${all} 组超过硬上限 ${V2_GROUP_HARD_LIMIT} 组或计划预算 ${currentAmount} 组`);
        const created = await v2Api.request("POST", "/api/zmf/nightrun/plans", { series_id: selectedId, name: `${detail.series.name} · 配额冻结`, budget: currentAmount, quota_unit: "group" });
        const frozen = await v2Api.request("POST", `/api/zmf/nightrun/plans/${encodeURIComponent(created.plan.id)}/freeze`, {});
        frozenPlanId = frozen.plan.id;
        try { localStorage.setItem(quotaPlanKey(selectedId), frozenPlanId); localStorage.setItem("zmf-v2-last-plan", frozenPlanId); } catch {}
        paint();
        return { status: frozen.plan.status, plan: frozen.plan };
      }, { primary: true, busyText: "编译并冻结…", successText: "配额已冻结", toast: "计划、S 决策与 Spec 哈希已冻结" });
      const conflict = frozenPlanId ? runButton("验证冻结 409", async () => {
        try {
          const result = await v2Api.request("POST", `/api/zmf/nightrun/plans/${encodeURIComponent(frozenPlanId)}/freeze`, {});
          return { status: result.plan.status, plan: result.plan };
        } catch (error) {
          if (error?.status === 409) return { status: "frozen", expected_conflict: true };
          throw error;
        }
      }, { small: true, busyText: "验证中…", successText: "409 已验证", toast: "重复冻结按合同返回 409" }) : null;
      stage.replaceChildren(
        section("S1–S6 决策汇总", `建议新增配额 ${all} 组 · 不含 null 分母`,
          el("div", { class: "v2-decision-grid" }, ...DECISIONS.map(([code, label, rule, fallback]) => el("article", { class: "v2-decision-card" },
            el("span", { class: "v2-decision-code" }, code), el("strong", null, label), el("small", null, rule),
            el("div", { class: "row" }, el("span", { class: "badge" }, `${result[code].slots} 槽位`), el("span", { class: "badge badge-accent" }, `配额 ${result[code].quota} 组`)),
            el("span", { class: "muted" }, `规则配额 ${fallback} 组`)
          ))),
          el("div", { class: "v2-alert is-warn" }, "一组两图仅 krea2_refine 计入候选，因此 candidate_count = 1/组。自动 S 决策不是人工 selected；夜跑回写只新增候选，晨审仍须逐槽位确认。")
        ),
        section("批次质量警示", "来自 review/summary 顶层 batch_warnings",
          batchWarnings.length ? el("div", { class: "v2-stack" }, ...batchWarnings.map(([batch, warning]) => el("div", { class: "v2-alert is-warn", role: "status" }, `${batch}：${String(warning)}`))) : empty("当前没有批次警示。")
        ),
        section("槽位配额明细", "每个二采候选计 1 组；1 selected + 2 backup = filled / 0 组；1 selected + 0 backup = topping / 2 组", table),
        section("预算与冻结", frozenPlanId ? `已关联计划 ${frozenPlanId}` : "尚未冻结",
          el("div", { class: "v2-two-col" },
            el("div", { class: "v2-budget-box" },
              el("strong", null, valid ? `预算 ${amount} 组 · 主攻 ${Math.floor(amount * .7)} / 备用 ${amount - Math.floor(amount * .7)} 组` : "预算或总配额无效"),
              el("div", { class: "v2-budget-bar" }, el("span", { style: { width: "70%" } }, "主攻 70%"), el("span", { style: { width: "30%" } }, "备用 30%")),
              el("span", { class: "muted" }, `总预算默认 75 组，硬上限 ${V2_GROUP_HARD_LIMIT} 组且不得低于总配额 ${all} 组。活跃 series 最多 2 个。`)
            ),
            el("div", { class: "col" }, freeze, conflict, frozenPlanId ? el("div", { class: "row" }, statusBadge("frozen"), el("span", { class: "muted mono" }, frozenPlanId)) : null)
          )
        )
      );
    }
    await load(selectedId);
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderQuota(container, ctx, params))); }
}

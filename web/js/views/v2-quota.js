import { closeModal, el, showModal, toast } from "../api.js";
import { V2_GROUP_HARD_LIMIT, v2Api } from "../v2-api.js";
import { detailsBox, empty, errorPanel, field, pageShell, section, seriesPicker } from "./v2-ui.js";
import { t } from "../zmf-labels.js";

const quotaPlanKey = (seriesId) => `zmf-v2-quota-plan-${seriesId}`;

// 决定配色：绿 = 够了，黄 = 要补，红 = 要改。
const DECISION_COLOR = {
  S1: "is-good",
  S2: "is-wait",
  S3: "is-wait",
  S4: "is-bad",
  S5: "is-bad",
  S6: "is-bad",
};

// 纯函数：把某格补图数量写进副本并重算总数，便于断言与复用。
export function applySlotPatch(slots, slotNo, need) {
  const next = slots.map((slot) => slot.slot_no === Number(slotNo)
    ? { ...slot, quota: { ...(slot.quota || {}), quota: Number(need) } }
    : slot);
  const total = next.reduce((sum, slot) => sum + Number(slot.quota?.quota || 0), 0);
  return { slots: next, total };
}

function slotCard(slot, { manual = false, onPatch } = {}) {
  const selected = (slot.candidates || []).filter((c) => c.selected).length;
  const backup = (slot.candidates || []).filter((c) => !c.selected && c.role === "backup").length;
  const candidateTotal = (slot.candidates || []).length;
  const decision = slot.quota?.decision || "S3";
  const color = DECISION_COLOR[decision] || "is-wait";
  const need = Number(slot.quota?.quota || 0);
  const needNode = el("span", { class: "v2-decision-need" }, need > 0 ? `要补 ${need} 张` : "不用补");
  if (onPatch) {
    needNode.classList.add("is-clickable");
    needNode.addEventListener("click", () => onPatch(slot));
  }
  return el("article", { class: "v2-decision-card", dataset: { decision, slot: slot.slot_no } },
    el("div", { class: "v2-decision-head" },
      el("strong", { class: "v2-decision-slot" }, `第 ${String(slot.slot_no).padStart(2, "0")} 格`),
      el("span", { class: `badge ${color}`, "data-decision": decision }, t(decision)),
      manual ? el("span", { class: "badge is-wait" }, t("已手动改")) : null
    ),
    el("span", { class: "v2-decision-title muted" }, slot.title || "未命名题目"),
    el("div", { class: "v2-decision-counts" },
      el("span", null, `入选 ${selected}`),
      el("span", null, `备选 ${backup}`),
      el("span", null, `候选 ${candidateTotal}`)
    ),
    needNode
  );
}

export async function renderQuota(container, ctx, params = {}) {
  const root = pageShell(container, "明晚跑什么", "根据审图结果算出每格还要补几张", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("nightrun") }, "去夜跑页看 →"),
  ], {
    howto: [
      "这页不用你算，只用你点。",
      "绿色的格不用管。黄色的格会自动补，红色的格要你回「系列设定」改题目或画风。",
      "看一眼总数，点「采纳明晚计划」。",
      "想改某格补几张，点那张卡改数字再采纳。",
      "冻结后不能改，要改就在夜跑页先「取消冻结」。",
    ],
    helpKey: "quota",
  });
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在计算每格还要补几张…"));
  root.appendChild(host);
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    if (!root.isConnected) return;
    const series = list.items || [];
    if (!series.length) {
      host.replaceChildren(empty("还没有系列。先去『系列设定』建一个", {
        label: "去系列设定",
        onClick: () => ctx.go("world"),
      }));
      return;
    }
    let selectedId = params.seriesId || series[0].id;
    let detail = null;
    let reviewSummary = null;
    let frozenPlanId = "";
    const manualSlots = new Set();

    function openPatchModal(slot) {
      const currentNeed = Number(slot.quota?.quota || 0);
      const needInput = el("input", { class: "input", type: "number", min: "1", max: String(V2_GROUP_HARD_LIMIT), value: String(currentNeed || 1), "aria-label": "要补几张" });
      const reasonInput = el("input", { class: "input", placeholder: "改动理由（至少 4 个字）", "aria-label": "改动理由" });
      const body = el("div", { class: "col" },
        field("要补几张", needInput),
        field("改动理由", reasonInput, "至少 4 个字")
      );
      const submit = el("button", { type: "button", class: "btn", dataset: { role: "patch-quota" } }, t("改为这个数"));
      const cancel = el("button", { type: "button", class: "btn", onClick: closeModal }, "取消");

      async function submitPatch() {
        const need = Number(needInput.value);
        const reason = reasonInput.value.trim();
        if (!Number.isInteger(need) || need < 1) throw new Error("补图数量必须是至少 1 的整数");
        if (Array.from(reason).length < 4) throw new Error("改动理由至少 4 个字");
        await v2Api.patchSlotQuota(selectedId, slot.slot_no, { need, reason });
        slot.quota = { ...(slot.quota || {}), quota: need };
        manualSlots.add(slot.slot_no);
        closeModal();
        toast("已更新这一格的补图数量");
        paint();
      }
      submit.addEventListener("click", () => {
        submitPatch().catch((error) => {
          if (error && error.code === "frozen") {
            body.replaceChildren(
              el("div", { class: "v2-alert is-warn", role: "alert" }, t("计划已冻结")),
              el("button", { type: "button", class: "btn", onClick: () => { closeModal(); ctx.go("nightrun"); } }, t("去夜跑页"))
            );
          } else {
            toast(`改数失败：${error?.message || error}`);
          }
        });
      });
      showModal(`第 ${String(slot.slot_no).padStart(2, "0")} 格 · 改补图数量`, body, [cancel, submit], { className: "modal-v2" });
    }
    try { frozenPlanId = localStorage.getItem(quotaPlanKey(selectedId)) || ""; } catch {}
    const picker = seriesPicker(series, selectedId, (id) => {
      selectedId = id;
      try { frozenPlanId = localStorage.getItem(quotaPlanKey(id)) || ""; } catch { frozenPlanId = ""; }
      load(id);
    });
    const budget = el("input", { class: "input", type: "number", min: "1", max: String(V2_GROUP_HARD_LIMIT), value: "75", "aria-label": "夜跑预算", onInput: () => { if (detail) paint(); } });
    const stage = el("div");
    host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("系列", picker), field("预算（组）", budget, `默认 75 · 硬上限 ${V2_GROUP_HARD_LIMIT} 组`)), stage);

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

    async function adopt() {
      const currentAmount = Number(budget.value);
      if (!Number.isInteger(currentAmount) || currentAmount < 1 || currentAmount > V2_GROUP_HARD_LIMIT) {
        throw new Error(`预算必须是 1–${V2_GROUP_HARD_LIMIT} 组的整数`);
      }
      const total = detail.slots.reduce((sum, slot) => sum + Number(slot.quota?.quota || 0), 0);
      if (total > V2_GROUP_HARD_LIMIT || total > currentAmount) {
        throw new Error(`总配额 ${total} 组超过硬上限 ${V2_GROUP_HARD_LIMIT} 组或计划预算 ${currentAmount} 组`);
      }
      const created = await v2Api.request("POST", "/api/zmf/nightrun/plans", {
        series_id: selectedId,
        name: `${detail.series.name} · 夜跑计划`,
        budget: currentAmount,
        quota_unit: "group",
      });
      const frozen = await v2Api.request("POST", `/api/zmf/nightrun/plans/${encodeURIComponent(created.plan.id)}/freeze`, {});
      frozenPlanId = frozen.plan.id;
      try {
        localStorage.setItem(quotaPlanKey(selectedId), frozenPlanId);
        localStorage.setItem("zmf-v2-last-plan", frozenPlanId);
      } catch {}
      toast("明晚计划已采纳");
      paint();
    }

    function paint() {
      const slots = [...(detail.slots || [])].sort((a, b) => a.order - b.order);
      const total = slots.reduce((sum, slot) => sum + Number(slot.quota?.quota || 0), 0);
      const needSlots = slots.filter((slot) => Number(slot.quota?.quota || 0) > 0).length;
      const adopted = Boolean(frozenPlanId);

      // 「你现在该做」一行：按数据动态生成。
      const headDiv = root.querySelector(".v2-page-head > div");
      if (headDiv && !headDiv.querySelector(".v2-doing")) {
        headDiv.appendChild(el("p", { class: "v2-doing" }, adopted
          ? "计划已采纳，去夜跑页看今晚安排"
          : `有 ${needSlots} 格要补，共 ${total} 张，等你采纳`));
      } else if (headDiv) {
        const doing = headDiv.querySelector(".v2-doing");
        if (doing) doing.textContent = adopted
          ? "计划已采纳，去夜跑页看今晚安排"
          : `有 ${needSlots} 格要补，共 ${total} 张，等你采纳`;
      }

      const batchWarnings = Object.entries(reviewSummary?.batch_warnings || {});
      const cards = el("div", { class: "v2-decision-grid" }, ...slots.map((slot) => slotCard(slot, {
        manual: manualSlots.has(slot.slot_no),
        onPatch: openPatchModal,
      })));

      const actions = adopted
        ? el("div", { class: "col" },
            el("button", { type: "button", class: "btn", disabled: true }, "已采纳，去夜跑页看"),
            el("button", { type: "button", class: "btn", onClick: () => ctx.go("nightrun") }, "去夜跑页"),
            frozenPlanId ? detailsBox("详情", [["计划编号", frozenPlanId]]) : null
          )
        : el("div", { class: "col" },
            el("button", {
              type: "button",
              class: "btn btn-primary",
              dataset: { primary: "1" },
              onClick: () => adopt().catch((error) => stage.replaceChildren(errorPanel(error, () => load(selectedId)))),
            }, "采纳明晚计划"));

      stage.replaceChildren(...[
        cards,
        batchWarnings.length ? section("批次提醒", "",
          ...batchWarnings.map(([batch, warning]) => el("div", { class: "v2-alert is-warn", role: "status" }, `${batch}：${String(warning)}`))) : null,
        section("明晚总数", adopted ? "计划已采纳" : "等你采纳",
          el("div", { class: "v2-two-col" },
            el("div", { class: "v2-budget-box" },
              el("strong", null, `明晚共跑 ${total} 张`),
              el("span", { class: "muted" }, adopted ? "计划已写进明晚安排。" : `有 ${needSlots} 格要补，共 ${total} 张。`)
            ),
            actions
          ))
      ].filter(Boolean));
    }
    await load(selectedId);
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderQuota(container, ctx, params))); }
}

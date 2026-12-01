import { clear, copyText, el, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { t } from "../zmf-labels.js";
import { art, detailsBox, errorPanel, field, pageShell, runButton, section, seriesPicker, statusBadge } from "./v2-ui.js";
import { buildRecipeThumbnail } from "./recipes.js";
import {
  SERIES_SLOTS, SHARED_FIELDS, SLOT_FIELDS, bulkSlotDrafts, bulkSlotPatch, promptAudit, slotPatch, trialRequest,
} from "./v2-atlas-core.js";
import { publishCommandContext } from "./palette.js";
import { readLocalColors } from "./v2-atlas.js";

const COMPILE_MODE = "natural";
const SUBJECT_THIN_WARNING = "主体描述太少，模型容易画成风景";
function stableSeed(text) {
  let hash = 2166136261;
  for (const char of String(text || "")) { hash ^= char.codePointAt(0); hash = Math.imul(hash, 16777619) >>> 0; }
  return hash % 2147483647;
}
function candidateVerdict(candidate) {
  if (candidate.verdict) return candidate.verdict;
  if (candidate.selected || candidate.role === "primary") return "selected";
  if (candidate.role === "backup") return "backup";
  return "pending";
}
const SHARED_LABELS = { style: "画风", color: "光色", light: "光色", scene_family: "场景", costume: "服饰规则" };
const SLOT_LABELS = { title: "题目", scene_family: "场景", light: "光色", camera: "运镜", action: "动作", composition: "构图", costume: "服饰规则", notes: "备注" };

function tokenBar(audit) {
  const bar = el("div", { class: "v2-token-bar", role: "img", "aria-label": `提示词各部分占比，主体 ${(audit.subjectRatio * 100).toFixed(1)}%` },
    ...audit.rows.filter((row) => row.key !== "negative").map((row) => el("span", { class: `v2-token-seg is-${row.key}`, style: { flex: String(row.chars || 0.0001) }, title: `${row.label} ${(audit.ratios[row.key] * 100).toFixed(1)}%` })));
  return el("div", { class: "v2-token" }, bar, el("div", { class: "row v2-token-legend" }, ...audit.rows.map((row) => el("span", { class: "badge" }, `${row.label} ${(audit.ratios[row.key] * 100).toFixed(1)}%`))));
}

export async function renderWorkbench(container, ctx, params = {}) {
  publishCommandContext(ctx, "create", params);
  const root = pageShell(container, "单张试跑", "填一格的内容，先出一张看看", [], {
    doing: "选一格开始",
    howto: [
      "选系列和格。",
      "填主体、动作、场景，画风光色已被系列固定，不用填。",
      "点「生成提示词」看一眼，不能改，只能改上面的填写。",
      "点「出一张」，结果在中间，以前的图在右边。",
      "满意的话这张会进审图队列。",
    ],
    helpKey: "create",
  });
  const host = el("div", { class: "v2-stack" }); root.appendChild(host);
  let seriesList = [], detail = null, selectedSlot = null, audit = null, compiled = null, busy = false;
  try {
    const response = await v2Api.request("GET", "/api/zmf/series");
    seriesList = response.items || response.series || [];
    if (!root.isConnected) return;
    if (!seriesList.length) {
      host.replaceChildren(section("先创建系列", "格和固定设定来自系列", el("button", { type: "button", class: "btn", onclick: () => ctx.go("world") }, "去新建系列")));
      return;
    }
    const picker = seriesPicker(seriesList, params.seriesId || seriesList[0].id, (id) => load(id));
    host.appendChild(el("section", { class: "card v2-plan-loader" }, el("div", { class: "row" }, field("系列", picker), el("span", { class: "muted" }, "右边只看这格以前出过的图；批量填题目只写入还没提交的草稿。"))));
    const workspace = el("div", { class: "v2-workbench" });
    host.appendChild(workspace);
    const left = el("aside", { class: "v2-stack", "aria-label": "填出图单" }), center = el("section", { class: "v2-stack", "aria-label": "提示词与出图结果" }), right = el("aside", { class: "v2-stack", "aria-label": "这格以前出过的图" });
    workspace.append(left, center, right);
    const formHost = el("div", { class: "v2-stack" });
    left.append(section("填出图单", "固定项不能改", formHost), section("批量填题目", "每行一条主题", bulkHost()));
    const compileArea = compileHost(), resultArea = resultHost(), historyArea = historyHost();
    center.append(section("生成的提示词（只读）", "只读 · 各部分 / 字数 / 占比", compileArea), section("出图结果", "统一生成链", resultArea));
    right.append(section("这格以前出过的图", "入选 / 备选 / 其他候选", historyArea));
    const bottom = el("div", { class: "card v2-workbench-bottom" });
    host.appendChild(bottom);
    const tokenHost = el("div", { class: "v2-token-host", dataset: { role: "token-summary" } }, el("span", { class: "muted" }, "提示词各部分占比：等待生成"));
    const compileButton = el("button", { type: "button", class: "btn", onclick: () => { void compile(); } }, "生成提示词");
    const trialButton = el("button", { type: "button", class: "btn btn-primary", dataset: { primary: "1" }, onclick: () => { void trial(); } }, "出一张");
    bottom.append(tokenHost, el("div", { class: "row v2-workbench-actions" }, compileButton, trialButton,
      runButton("刷新历史", async () => { await load(detail.series.id); return { status: "succeeded" }; }, { small: true, busyText: "刷新中…", successText: "历史已刷新" })));
    const onTrial = async () => { if (root.isConnected) { await compile(); await trial(); } };
    document.addEventListener("zmf:trial-current-spec", onTrial);
    const disconnectObserver = new MutationObserver(() => {
      if (root.isConnected) return;
      document.removeEventListener("zmf:trial-current-spec", onTrial);
      disconnectObserver.disconnect();
    });
    disconnectObserver.observe(document.body, { childList: true, subtree: true });
    await load(params.seriesId || seriesList[0].id);

    function bulkHost() {
      const host = el("div", { class: "v2-stack" });
      const input = el("textarea", { class: "textarea", rows: "7", placeholder: "每行一个主题，例如：\n雨檐更鼓\n茶烟东市\n舟行洛水" });
      const notice = el("span", { class: "muted", role: "status" }, `草稿按 01–${SERIES_SLOTS} 顺序分配；超出 ${SERIES_SLOTS} 行会拒绝。`);
      const preview = el("div", { class: "v2-draft-list", dataset: { role: "draft-list" } });
      const drafts = [];
      const writeButton = el("button", { type: "button", class: "btn btn-sm", disabled: true, onclick: async (event) => {
        if (!drafts.length || !detail) return toast("请先生成草稿");
        const button = event.currentTarget;
        button.disabled = true;
        try {
          let written = 0;
          for (const draft of drafts) {
            const slot = detail.slots.find((s) => s.slot_no === draft.slot_no);
            if (!slot) throw new Error(`第 ${draft.slot_no} 格不存在`);
            const patch = bulkSlotPatch(slot, draft.theme, detail.series.locks);
            if (!Object.keys(patch).length) continue;
            await v2Api.request("PATCH", `/api/zmf/series/${detail.series.id}/slots/${slot.id}`, patch);
            written++;
          }
          notice.textContent = `${written} 条题目已写入`;
          drafts.splice(0, drafts.length); clear(preview); input.value = ""; writeButton.disabled = true;
          await load(detail.series.id);
        } catch (error) { notice.textContent = error.message; }
        finally { if (button.isConnected) button.disabled = false; }
      } }, "写入题目");
      host.append(input, el("div", { class: "row", style: { flexWrap: "wrap" } },
        el("button", { type: "button", class: "btn btn-sm", onclick: () => {
          if (!detail) return;
          const parsed = bulkSlotDrafts(input.value, detail.series, 1);
          if (parsed.length > SERIES_SLOTS) return toast(`一个系列只有 ${SERIES_SLOTS} 格`);
          drafts.splice(0, drafts.length, ...parsed);
          clear(preview);
          for (const draft of drafts) preview.appendChild(el("div", { class: "v2-draft-row" }, el("span", { class: "badge" }, String(draft.slot_no).padStart(2, "0")), el("span", null, draft.title), el("span", { class: "badge" }, t(draft.status))));
          notice.textContent = parsed.length ? `已分配 ${parsed.length} 条草稿到第 ${parsed.map((x) => String(x.slot_no).padStart(2, "0")).join("、")} 格` : "没有可分配的主题";
          writeButton.disabled = !parsed.length;
        } }, "生成题目草稿"), writeButton), notice, preview);
      return host;
    }
    function compileHost() {
      const host = el("div", { class: "v2-stack" });
      const prompt = el("pre", { class: "mono v2-prompt", tabindex: "0", "aria-readonly": "true", contenteditable: "false" }, "生成后在这里只读展示。不能手动修改；出图只接受系统生成的提示词。");
      const rows = el("div", { class: "v2-stack", dataset: { role: "ratios" } });
      const total = el("span", { class: "muted", dataset: { role: "audit-total" } }, "尚未生成");
      const copyButton = el("button", { type: "button", class: "btn btn-sm", onclick: async () => { if (compiled && await copyText(prompt.textContent)) toast("已复制提示词（只读副本）"); } }, "复制提示词");
      host.append(el("details", { class: "v2-prompt-panel", open: true }, el("summary", null, "生成的提示词（只读）"), prompt, copyButton), rows, total);
      host.paintCompile = (nextAudit, nextCompiled) => {
        clear(rows);
        prompt.textContent = nextCompiled?.prompt || "（系统未返回提示词）";
        for (const row of nextAudit.rows) {
          rows.appendChild(el("div", { class: "row v2-segment" },
            el("strong", null, row.label), el("span", { class: "mono" }, `${row.chars} 字`), el("span", { class: "badge" }, `${(nextAudit.ratios[row.key] * 100).toFixed(1)}%`),
            row.text ? el("span", { class: "muted v2-segment-text" }, row.text) : null));
        }
        if (nextAudit.warning) rows.appendChild(el("div", { class: "v2-error card", role: "alert", dataset: { role: "audit-warning" } }, SUBJECT_THIN_WARNING));
        rows.dataset.warning = nextAudit.warning || "";
        rows.dataset.ratios = JSON.stringify(nextAudit.ratios);
        total.textContent = nextAudit.total ? `总字数 ${nextAudit.total}` : "尚未生成";
        clear(tokenHost);
        tokenHost.append(nextAudit.total ? tokenBar(nextAudit) : el("span", { class: "muted" }, "提示词各部分占比：等待生成"),
          nextAudit.warning ? el("span", { class: "badge badge-warn", role: "alert" }, SUBJECT_THIN_WARNING) : null);
      };
      return host;
    }
    function resultHost() {
      const host = el("div", { class: "v2-stack" });
      host.appendChild(el("div", { class: "v2-empty", dataset: { role: "result-empty" } }, "还没有出图任务。点「出一张」后，结果在这里。"));
      host.paintTask = (task) => {
        host.querySelector("[data-role=result-empty]")?.remove();
        let list = host.querySelector("[data-role=result-list]");
        if (!list) { list = el("div", { class: "v2-stack", dataset: { role: "result-list" } }); host.appendChild(list); }
        clear(list);
        const images = task.images || [];
        const card = el("article", { class: "card v2-task-card", dataset: { taskId: task.taskId, runId: task.runId } },
          el("div", { class: "row" }, el("strong", null, "出图任务"), statusBadge(task.status)),
          task.note ? el("span", { class: "muted" }, task.note) : null,
          detailsBox("详情", [["任务编号", task.taskId || "—"], ["运行编号", task.runId || "—"]]),
          el("div", { class: "row" }, el("button", { type: "button", class: "btn btn-sm", onclick: () => document.getElementById("btn-queue")?.click() }, "在任务队列查看"))
        );
        list.appendChild(card);
        for (const image of images) list.appendChild(el("figure", { class: "v2-result-figure" }, image.path || image.src ? art(image.path || image.src, image.theme || "出图结果") : statusBadge(image.status), el("figcaption", { class: "muted" }, image.error || image.path || image.id || "")));
      };
      return host;
    }
    function historyHost() {
      const host = el("div", { class: "v2-stack" });
      host.paintHistory = (slot) => {
        clear(host);
        if (!slot) return host.appendChild(el("div", { class: "v2-empty" }, "请选择一格"));
        if (!slot.candidates?.length) return host.appendChild(el("div", { class: "v2-empty" }, "这格还没有出过图"));
        for (const candidate of [...slot.candidates].sort((a, b) => String(b.created_at || "").localeCompare(String(a.created_at || "")))) {
          const verdict = candidateVerdict(candidate);
          host.appendChild(el("article", { class: "card v2-history-card", dataset: { candidateId: candidate.id, verdict } },
            candidate.image ? art(candidate.image, slot.title) : el("div", { class: "v2-image-missing" }, "无图"),
            el("div", { class: "row" }, statusBadge(verdict)),
            detailsBox("详情", [["候选编号", candidate.id || "—"]]),
            candidate.created_at ? el("time", { class: "muted" }, candidate.created_at) : null));
        }
      };
      return host;
    }
    async function load(id) {
      try {
        detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
        if (!root.isConnected) return;
        const slots = [...(detail.slots || [])].sort((a, b) => a.slot_no - b.slot_no);
        selectedSlot = slots.find((slot) => slot.slot_no === Number(params.slotNo)) || slots[0];
        params.slotNo = selectedSlot.slot_no;
        paintForm();
        historyArea.paintHistory(selectedSlot);
        compiled = null; audit = null;
        compileArea.paintCompile(promptAudit({}), {});
      } catch (error) { left.replaceChildren(errorPanel(error, () => load(id))); }
    }
    function paintForm() {
      clear(formHost);
      const slot = selectedSlot, series = detail.series;
      const slotSelect = el("select", { class: "select", "aria-label": "格" }, ...detail.slots.map((s) => el("option", { value: s.id, selected: s.id === slot.id }, `${String(s.slot_no).padStart(2, "0")} · ${s.title || s.role || ""}`)));
      slotSelect.addEventListener("change", () => {
        selectedSlot = detail.slots.find((s) => s.id === slotSelect.value) || detail.slots[0];
        params.slotNo = selectedSlot.slot_no;
        compiled = null; audit = null;
        compileArea.paintCompile(promptAudit({}), {});
        paintForm(); historyArea.paintHistory(selectedSlot);
      });
      formHost.append(field("格", slotSelect));
      for (const [key, label] of SHARED_FIELDS) {
        const readOnly = key === "style" || key === "color";
        formHost.appendChild(field(`${SHARED_LABELS[key] || label}${series.locks?.[key] ? " · 已固定" : readOnly ? " · 只读" : ""}`, el("input", { class: "input", value: series[key] || "", disabled: Boolean(series.locks?.[key]) || readOnly, "aria-label": label }), "来自系列固定设定，格题目不能覆盖"));
      }
      for (const [key, label, tag] of SLOT_FIELDS) formHost.appendChild(field(`${SLOT_LABELS[key] || label}${series.locks?.[key] ? " · 已固定" : ""}`, el(tag, { class: tag === "textarea" ? "textarea" : "input", rows: "2", value: slot[key] ?? slot[roleKey(key)] ?? "", disabled: Boolean(series.locks?.[key]), "aria-label": label })));
      formHost.appendChild(el("button", { type: "button", class: "btn", onclick: () => { void saveSlot(); } }, "保存题目"));
      formHost.appendChild(buildRecipeThumbnail({ style: series.style, color: series.color, light: series.light }, { styles: [{ number: series.style, image: "" }], colors: [...readLocalColors(), { id: series.color, hex: hexOf(series.color) }] }, "当前系列"));
    }
    function roleKey(key) { return key === "title" ? "role" : key; }
    function hexOf(value) { return /^#[0-9a-f]{3,8}$/i.test(String(value || "")) ? value : ""; }
    function formValues() {
      return Object.fromEntries(SLOT_FIELDS.map(([key, label]) => [key, formHost.querySelector(`[aria-label="${label}"]`)?.value ?? ""]));
    }
    async function saveSlot() {
      if (!detail || !selectedSlot) return false;
      const patch = slotPatch(selectedSlot, formValues(), detail.series.locks);
      if (!Object.keys(patch).length) return true;
      try {
        await v2Api.request("PATCH", `/api/zmf/series/${detail.series.id}/slots/${selectedSlot.id}`, patch);
        toast("题目已保存");
        await load(detail.series.id);
        return true;
      } catch (error) { toast(`保存失败：${error.message}`); return false; }
    }
    async function compile() {
      if (busy || !detail || !selectedSlot) return null;
      busy = true;
      try {
        if (!(await saveSlot())) return null;
        // Resolve: the server builds the slot spec from the saved slot + series locks.
        const resolved = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(detail.series.id)}/slots/${encodeURIComponent(selectedSlot.id)}/spec`);
        if (!resolved?.spec) throw new Error("后端没有返回这格的题目内容");
        const modelProfileHash = String(resolved.spec.model_profile_hash || resolved.modelProfileHash || "").trim();
        if (!modelProfileHash) throw new Error("这格题目缺少模型配置编号，无法生成提示词");
        // Validate + Compile: the server re-validates and compiles the resolved spec.
        const result = await v2Api.request("POST", "/api/zmf/compile", { spec: resolved.spec, modelProfileHash, outputMode: COMPILE_MODE });
        compiled = result; audit = promptAudit(result);
        compileArea.paintCompile(audit, compiled);
        if (audit.warning) toast(SUBJECT_THIN_WARNING);
        return compiled;
      } catch (error) {
        compiled = null;
        toast(`生成提示词失败：${error.message}`);
        return null;
      } finally { busy = false; }
    }
    async function trial() {
      if (busy) return;
      if (!compiled) { toast("请先生成提示词"); return; }
      if (!window.confirm(`确认出第 ${String(selectedSlot.slot_no).padStart(2, "0")} 格的图？这会进入统一生成链并产生真实渲染任务。`)) return;
      busy = true;
      try {
        const body = trialRequest(compiled, stableSeed(`${detail.series.id}:${selectedSlot.id}`));
        const result = await v2Api.request("POST", "/api/zmf/tasks", body);
        if (!result?.taskId && !result?.runId) throw new Error("生成入口未返回任务编号");
        resultArea.paintTask({ ...result, taskId: result.taskId, runId: result.runId, status: result.status || result.run?.status || "queued", images: result.images || result.run?.images || [], note: "已提交统一生成链；结果以任务编号在队列中对账，不会自动重试。" });
        historyArea.paintHistory(selectedSlot);
        toast("已提交出图任务");
      } catch (error) { toast(`提交失败：${error.message}`); }
      finally { busy = false; }
    }
  } catch (error) { host.replaceChildren(errorPanel(error)); }
}

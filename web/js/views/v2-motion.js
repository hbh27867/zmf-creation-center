import { el, localImg, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { art, cutSheetCSV, downloadJSON, downloadText, empty, errorPanel, field, formatTime, pageShell, runButton, section, seriesPicker, statusBadge } from "./v2-ui.js";
import { taskFeedback } from "./v2-task-feedback.js";

const DEFAULT_PRICING = { "768p": 0.08, "2k": 0.18, seconds: 4, limit: 1 };
function pricing() {
  try { return { ...DEFAULT_PRICING, ...JSON.parse(localStorage.getItem("zmf-h3-pricing") || "{}") }; } catch { return { ...DEFAULT_PRICING }; }
}
function savePricing(value) { try { localStorage.setItem("zmf-h3-pricing", JSON.stringify(value)); } catch {} }
function estimateUSD(unitPrice, seconds, count) { return Number(unitPrice) * Number(seconds) * Number(count); }


function clipIds() {
  const ids = new Set();
  try { JSON.parse(localStorage.getItem("zmf-v2-clip-ids") || "[]").forEach((id) => ids.add(id)); } catch {}
  if (v2Api.mode === "mock") ["clip-1", "clip-2", "clip-3", "clip-4"].forEach((id) => ids.add(id));
  return [...ids];
}
function rememberClip(id) {
  try { localStorage.setItem("zmf-v2-clip-ids", JSON.stringify([...new Set([...clipIds(), id])])); } catch {}
}

function safeMotionText(value) { return typeof value === "string" || typeof value === "number" ? String(value) : "未命名槽位"; }
function primaryImage(candidate) {
  const source = candidate?.file || candidate?.image_url || candidate?.image || candidate?.image_path || "";
  return source ? (/^(data:|https?:|\/)/.test(source) ? source : localImg(source)) : "";
}
export function unmetStrictConstraints(slot) {
  if (![1, 15].includes(Number(slot?.slot_no))) return [];
  const required = Number(slot.slot_no) === 1
    ? { subject_height_min: .30, face_direction: "front_to_3q", top_safe_area: .33, contrast: "highest", action_tension: true }
    : { subject_height_max: .25, bottom_safe_area: .33, mood: "calm", color_echo_slot_01: true };
  const constraints = slot.constraints && typeof slot.constraints === "object" ? slot.constraints : {};
  return Object.entries(required).filter(([key, value]) => constraints[key] !== value).map(([key]) => key);
}

export function motionPretestSlots(detail, clips = []) {
  return [1, 7, 15].map((slotNo) => detail?.slots?.find((entry) => Number(entry.slot_no) === slotNo)).filter(Boolean)
    .filter((entry) => !clips.some((clip) => clip.slot_id === entry.id && clip.status !== "failed"))
    .slice(0, 3);
}

export async function renderMotion(container, ctx, params = {}) {
  const root = pageShell(container, "动态化台", "槽位片段使用模板字段替换。768P / 2K 分开计价；unknown 只查询，不自动重试。", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("nightrun", { seriesId: params.seriesId }) }, "查看夜跑台账 →"),
  ]);
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取槽位与片段…"));
  root.appendChild(host);
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    if (!root.isConnected) return;
    const series = list.items || [];
    if (!series.length) { host.replaceChildren(empty("暂无系列。")); return; }
    let selectedId = params.seriesId || series[0].id;
    let detail = null;
    let slot = null;
    let clips = [];
    let cutSheet = null;
    let resolution = "768p";
    const picker = seriesPicker(series, selectedId, (id) => { selectedId = id; slot = null; cutSheet = null; load(id); });
    const stage = el("div");
    host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("动态化系列", picker), el("span", { class: "muted" }, "每个片段 4 秒，15 个槽位组成 60 秒 cut_sheet。")), stage);

    async function load(id) {
      stage.replaceChildren(el("div", { class: "v2-loading" }, "正在读取片段…"));
      try {
        detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
        slot = detail.slots.find((s) => s.id === params.slotId) || detail.slots[0];
        const ids = clipIds();
        const results = await Promise.all(ids.map(async (clipId) => {
          try { return (await v2Api.request("GET", `/api/zmf/h3/clips/${encodeURIComponent(clipId)}`)).clip; } catch { return null; }
        }));
        clips = results.filter((c) => c && c.series_id === id);
        paint();
      } catch (error) { stage.replaceChildren(errorPanel(error, () => load(id))); }
    }

    async function refreshClip(clip) {
      const result = await v2Api.request("POST", `/api/zmf/h3/clips/${encodeURIComponent(clip.id)}/refresh`, {});
      clips = clips.map((c) => c.id === clip.id ? result.clip : c);
      paint();
      return { status: result.clip.status, clip: result.clip };
    }

    async function retryClip(clip) {
      const cost = estimateUSD(pricing()[clip.resolution] || 0, clip.duration_sec || 4, 1);
      if (!window.confirm(`确认显式重提失败片段？预估 $${cost.toFixed(4)}。`)) throw new Error("已取消重提");
      const result = await v2Api.request("POST", "/api/zmf/h3/clips", { confirm: true, series_id: clip.series_id, slot_id: clip.slot_id, image_id: clip.image_id || "", image_url: clip.image_url || primaryImage(detail.slots.find((entry) => entry.id === clip.slot_id)?.candidates.find((candidate) => candidate.selected)), resolution: clip.resolution, retry_of: clip.id });
      rememberClip(result.clip.id);
      clips.unshift(result.clip);
      paint();
      return { status: result.clip.status, clip: result.clip };
    }

    async function verdict(clip, value) {
      const result = await v2Api.request("POST", `/api/zmf/h3/clips/${encodeURIComponent(clip.id)}/verdict`, { verdict: value, note: value === "accepted" ? "人工验收通过" : "人工验收拒绝" });
      clips = clips.map((c) => c.id === clip.id ? result.clip : c);
      paint();
      return { status: "succeeded", clip: result.clip };
    }

    function paint() {
      const strip = el("div", { class: "v2-motion-strip" });
      detail.slots.forEach((s) => {
        const primary = s.candidates.find((c) => c.selected);
        strip.appendChild(el("button", { type: "button", class: "v2-motion-slot " + (s.id === slot?.id ? "is-active" : ""), onClick: () => { slot = s; paint(); } },
          primary ? art(primary.image, s.title) : el("div", { class: "v2-slot-placeholder" }, String(s.slot_no).padStart(2, "0")),
          el("span", null, `${String(s.slot_no).padStart(2, "0")} · ${s.title}`),
          clips.some((c) => c.slot_id === s.id && c.status === "succeeded") ? el("i", { class: "badge badge-ok" }, "已出片") : null
        ));
      });
      const resolutionSelect = el("select", { class: "select", value: resolution, onChange: (e) => { resolution = e.target.value; unitPrice.value = String(pricing()[resolution]); paintCost(); }, "aria-label": "片段分辨率" },
        el("option", { value: "768p" }, "768P · $0.08 / 4 秒"),
        el("option", { value: "2k" }, "2K · $0.18 / 4 秒")
      );
      const priceSettings = pricing();
      const unitPrice = el("input", { class: "input", type: "number", min: "0", step: "0.0001", value: String(priceSettings[resolution]), "aria-label": "每秒单价美元" });
      const seconds = el("input", { class: "input", type: "number", min: "1", step: "1", value: "4", "aria-label": "片段秒数" });
      const taskCount = el("input", { class: "input", type: "number", min: "1", step: "1", value: "1", "aria-label": "任务数" });
      const limit = el("input", { class: "input", type: "number", min: "0", step: "0.01", value: String(priceSettings.limit), "aria-label": "单次费用上限美元" });
      const cost = el("strong", { class: "v2-cost" }, "$0.00");
      function paintCost() {
        const value = estimateUSD(unitPrice.value, seconds.value, taskCount.value);
        cost.textContent = `$${value.toFixed(4)}`;
        cost.title = "预估美元 = 每秒单价 × 秒数 × 任务数";
        savePricing({ ...pricing(), [resolution]: Number(unitPrice.value), limit: Number(limit.value) });
      }
      unitPrice.addEventListener("input", paintCost);
      seconds.addEventListener("input", paintCost);
      taskCount.addEventListener("input", paintCost);
      limit.addEventListener("input", paintCost);
      async function submitH3(slotID, image, res, duration) {
        const count = Number(taskCount.value);
        const total = estimateUSD(res === resolution ? unitPrice.value : (pricing()[res] || 0), duration, count);
        if (!Number.isInteger(count) || count < 1 || !(duration > 0) || !(total >= 0)) throw new Error("单价、秒数与任务数无效");
        if (total > Number(limit.value) && !window.confirm(`预估 $${total.toFixed(4)} 超过上限 $${Number(limit.value).toFixed(4)}，确认提交？`)) throw new Error("已取消提交");
        let result = null;
        for (let index = 0; index < count; index++) {
          result = await v2Api.request("POST", "/api/zmf/h3/clips", { confirm: true, series_id: selectedId, slot_id: slotID, image_id: image?.image_id || "", image_url: primaryImage(image), resolution: res, duration });
          rememberClip(result.clip.id);
          clips.unshift(result.clip);
        }
        paint();
        return result;
      }
      const submit = runButton("提交槽位片段", () => submitH3(slot.id, slot.candidates.find((c) => c.selected), resolution, Number(seconds.value)), { primary: true, busyText: "提交 H3…", successText: "片段已提交", toast: "预估费用已确认，状态以 task_id 查询为准" });
      paintCost();
      const slotClips = clips.filter((c) => c.slot_id === slot?.id);
      const clipCards = el("div", { class: "v2-clip-grid" });
      if (!slotClips.length) clipCards.appendChild(empty("该槽位还没有片段。"));
      slotClips.forEach((clip) => {
        const unknown = clip.status === "unknown";
        const clipCard = el("article", { class: "v2-clip-card" },
          el("div", { class: "v2-clip-visual" },
            art(primaryImage(detail.slots.find((s) => s.id === clip.slot_id)?.candidates[0]), clip.slot_id),
            el("span", { class: "v2-play-mark" }, "▶"),
            el("span", { class: "v2-duration" }, "00:04")
          ),
          el("div", { class: "v2-clip-body" },
            el("div", { class: "row" }, statusBadge(clip.status), el("span", { class: "badge" }, clip.resolution.toUpperCase())),
            el("strong", null, clip.id),
            el("span", { class: "muted mono" }, clip.remote_task_id),
            el("div", { class: "v2-clip-stats" }, el("span", null, `retry ${clip.retry_count}`), el("span", null, `cost $${Number(clip.cost_usd).toFixed(2)}`), el("span", null, formatTime(clip.created_at))),
            taskFeedback({ ...clip, kind: "h3", status: clip.status, output_path: clip.file_path || clip.video_url, output_paths: [clip.file_path || clip.video_url].filter(Boolean), elapsed_seconds: clip.created_at ? Math.max(0, Math.floor((Date.now() - new Date(clip.created_at).getTime()) / 1000)) : 0 }, {
              onRefresh: () => refreshClip(clip),
              onFallback: (fallback) => toast(`已选择现有备选片段：${fallback.output_path || (fallback.output_paths || []).join("、")}`),
            }),
            unknown ? el("div", { class: "v2-alert is-warn" }, "状态不明：只允许 refresh 查询，禁止自动重试。") : null,
            clip.error_code ? el("span", { class: "badge badge-err" }, clip.error_code) : null,
            el("div", { class: "row" },
              clip.status === "failed" ? runButton("显式重试", () => retryClip(clip), { small: true, busyText: "重提中…", successText: "已重提", toast: "已显式重试 failed 片段" }) : null,
              clip.status === "succeeded" ? runButton("验收通过", () => verdict(clip, "accepted"), { small: true, primary: true, busyText: "验收中…", successText: "验收通过", toast: "片段已人工验收通过" }) : null,
              clip.status === "succeeded" ? runButton("验收拒绝", () => verdict(clip, "rejected"), { small: true, busyText: "验收中…", successText: "验收拒绝", toast: "片段已人工验收拒绝" }) : null
            ),
            clip.verdict !== "pending" ? statusBadge(clip.verdict) : null
          )
        );
        clipCards.appendChild(clipCard);
      });

      const exportJSON = runButton("导出 cut_sheet JSON", async () => {
        const result = await v2Api.request("POST", `/api/zmf/series/${encodeURIComponent(selectedId)}/cut-sheet`, {});
        cutSheet = result.cut_sheet;
        downloadJSON(`${detail.series.name}-cut-sheet.json`, cutSheet);
        paint();
        return { status: "succeeded", cut_sheet: cutSheet };
      }, { small: true, busyText: "生成 cut_sheet…", successText: "JSON 已导出", toast: "60 秒 cut_sheet 已导出" });
      const exportCSV = runButton("导出 CSV", () => {
        if (!cutSheet) throw new Error("请先生成 cut_sheet JSON");
        downloadText(`${detail.series.name}-cut-sheet.csv`, cutSheetCSV(cutSheet));
        return Promise.resolve({ status: "succeeded" });
      }, { small: true, busyText: "导出中…", successText: "CSV 已导出", toast: "cut_sheet CSV 已导出" });

      const pretests = motionPretestSlots(detail, clips);
      const pretestSection = section("01 / 07 / 15 动态预试", "仅填充 768P / 5 秒任务，必须逐项点击提交；页面加载不会提交",
        pretests.length ? el("div", { class: "v2-pretest-grid" }, ...pretests.map((entry) => {
          const primary = (entry.candidates || []).find((candidate) => candidate.selected) || (entry.candidates || [])[0];
          const unmet = unmetStrictConstraints(entry);
          const submitPretest = runButton("提交 768P / 5 秒预试", () => submitH3(entry.id, primary, "768p", 5), { primary: true, busyText: "提交预试中…", successText: "预试已提交", toast: "预试已由用户手动确认费用并提交" });
          return el("article", { class: "v2-pretest-card" },
            primary?.image ? art(primaryImage(primary), `${entry.slot_no} 预试首帧`) : el("div", { class: "v2-slot-placeholder" }, "待主图"),
            el("strong", null, `${String(entry.slot_no).padStart(2, "0")} · ${safeMotionText(entry.title)}`),
            unmet.length ? el("span", { class: "v2-alert is-warn", role: "status" }, `加严约束未满足：${unmet.join("、")}`) : null,
            el("span", { class: "muted" }, "768P · 5 秒 · 待提交"), submitPretest
          );
        })) : empty("01 / 07 / 15 均已有处理中或已出片段；不会重复填充。")
      );

      stage.replaceChildren(
        section("槽位片段", "点击槽位切换 · 15 × 4 秒 = 60 秒", strip),
        pretestSection,
        section(`${String(slot.slot_no).padStart(2, "0")} · ${slot.title}`, `${slot.camera} · ${slot.action}`,
          el("div", { class: "v2-submit-bar" },
            el("div", null, el("strong", null, "模板字段"), el("span", { class: "muted" }, `${slot.title} / ${slot.scene_family} / ${slot.camera} / ${slot.light}`)),
            field("分辨率", resolutionSelect),
            field("每秒单价（$）", unitPrice), field("秒数", seconds), field("任务数", taskCount), field("单次上限（$）", limit),
            el("div", { class: "v2-price" }, el("span", { class: "muted" }, "本次预估美元"), cost, el("span", { class: "muted" }, "单价 × 秒数 × 任务数；超过上限才确认")), submit
          ),
          clipCards
        ),
        section("cut_sheet", cutSheet ? `${cutSheet.total_duration_sec} 秒 · ${cutSheet.fps} fps · ${cutSheet.shots.filter((s) => s.status === "accepted").length} 个已验收` : "生成后可导出 JSON / CSV",
          el("div", { class: "row" }, exportJSON, exportCSV),
          cutSheet ? el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
            el("thead", null, el("tr", null, ...["镜头", "槽位", "时间", "片段", "状态"].map((h) => el("th", null, h)))),
            el("tbody", null, ...cutSheet.shots.map((shot) => el("tr", null, el("td", null, String(shot.shot_no).padStart(2, "0")), el("td", null, shot.title), el("td", { class: "mono" }, `${shot.start_sec}s–${shot.end_sec}s`), el("td", { class: "mono" }, shot.clip_id || "—"), el("td", null, statusBadge(shot.status)))))
          )) : empty("尚未生成 cut_sheet。")
        )
      );
    }
    await load(selectedId);
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderMotion(container, ctx, params))); }
}

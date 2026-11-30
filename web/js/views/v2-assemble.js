import { el, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { art, empty, errorPanel, field, pageShell, runButton, section, seriesPicker } from "./v2-ui.js";

export async function renderAssemble(container, ctx, params = {}) {
  const root = pageShell(container, "系列组装台", "15 格主备选、拖拽换序与横竖双版。01/15 自动使用封面/收束构图约束。", [
    el("button", { type: "button", class: "btn", onClick: () => ctx.go("motion", { seriesId: params.seriesId }) }, "进入动态化 →"),
  ]);
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在展开 15 格…"));
  root.appendChild(host);
  try {
    const list = await v2Api.request("GET", "/api/zmf/series");
    if (!root.isConnected) return;
    const series = list.items || [];
    if (!series.length) { host.replaceChildren(empty("暂无系列。")); return; }
    let selectedId = params.seriesId || series[0].id;
    let detail = null;
    let slots = [];
    let compare = false;
    let dragId = "";
    const picker = seriesPicker(series, selectedId, (id) => { selectedId = id; load(id); });
    const stage = el("div");
    host.replaceChildren(el("div", { class: "row v2-toolbar" }, field("组装系列", picker), el("span", { class: "muted" }, "拖拽卡片换序；主选与备选分别绑定 candidate。")), stage);

    async function load(id) {
      stage.replaceChildren(el("div", { class: "v2-loading" }, "正在读取主备选…"));
      try {
        detail = await v2Api.request("GET", `/api/zmf/series/${encodeURIComponent(id)}`);
        slots = [...detail.slots].sort((a, b) => a.order - b.order);
        paint();
      } catch (error) { stage.replaceChildren(errorPanel(error, () => load(id))); }
    }

    function payload() {
      return {
        slot_order: slots.map((s) => s.id),
        primary_by_slot: Object.fromEntries(slots.map((s) => [s.id, s.candidates.find((c) => c.selected)?.id || ""])),
        backup_by_slot: Object.fromEntries(slots.map((s) => [s.id, s.candidates.find((c) => c.role === "backup")?.id || ""])),
      };
    }

    async function persist(message = "组装顺序与主备选已保存") {
      const result = await v2Api.request("POST", `/api/zmf/series/${encodeURIComponent(selectedId)}/assemble`, payload());
      detail = result;
      slots = [...result.slots].sort((a, b) => a.order - b.order);
      paint();
      return { status: "succeeded", message };
    }

    function paint() {
      const grid = el("div", { class: "v2-assemble-grid" });
      slots.forEach((slot, index) => {
        const primary = slot.candidates.find((c) => c.selected);
        const backup = slot.candidates.find((c) => c.role === "backup");
        const edge = index === 0 || index === slots.length - 1;
        const card = el("article", {
          class: "v2-assemble-card" + (edge ? " is-edge" : ""),
          draggable: "true",
          dataset: { slotId: slot.id },
          onDragstart: (e) => { dragId = slot.id; card.classList.add("is-dragging"); e.dataTransfer.effectAllowed = "move"; e.dataTransfer.setData("text/plain", slot.id); },
          onDragend: () => { dragId = ""; card.classList.remove("is-dragging"); grid.querySelectorAll(".is-drop-target").forEach((n) => n.classList.remove("is-drop-target")); },
          onDragover: (e) => { e.preventDefault(); card.classList.add("is-drop-target"); },
          onDragleave: () => card.classList.remove("is-drop-target"),
          onDrop: async (e) => {
            e.preventDefault();
            card.classList.remove("is-drop-target");
            const fromId = e.dataTransfer.getData("text/plain") || dragId;
            const from = slots.findIndex((s) => s.id === fromId);
            const to = slots.findIndex((s) => s.id === slot.id);
            if (from < 0 || to < 0 || from === to) return;
            const [moved] = slots.splice(from, 1);
            slots.splice(to, 0, moved);
            slots.forEach((s, i) => { s.order = i + 1; s.slot_no = i + 1; });
            paint();
            await runSave(moved, "拖拽换序");
          },
        },
          el("div", { class: "v2-assemble-media" },
            primary ? art(primary.image, slot.title) : el("div", { class: "v2-slot-placeholder" }, "无主选"),
            el("span", { class: "v2-edge-no" }, String(index + 1).padStart(2, "0")),
            edge ? el("span", { class: "v2-edge-warn" }, index === 0 ? "封面 · 留白加严" : "收束 · 留白加严") : null,
            el("span", { class: "v2-drag-hint" }, "拖拽换序")
          ),
          el("div", { class: "v2-assemble-body" },
            el("strong", null, slot.title),
            el("span", { class: "muted" }, slot.camera),
            field("主选", candidateSelect(slot, primary?.id || "", (id) => {
              slot.candidates.forEach((c) => { c.selected = c.id === id; if (c.selected) c.role = "primary"; });
              runSave(slot, "主图");
            })),
            field("备选", candidateSelect(slot, backup?.id || "", (id) => {
              slot.candidates.forEach((c) => { if (c.role === "backup") c.role = "candidate"; });
              const c = slot.candidates.find((x) => x.id === id); if (c) c.role = "backup";
              runSave(slot, "备选");
            })),
            el("div", { class: "row" }, el("span", { class: "badge" }, `${slot.candidates.length} 候选`), slot.quota ? el("span", { class: "badge badge-warn" }, `${slot.quota.decision} · 配额 ${slot.quota.quota}`) : null)
          )
        );
        grid.appendChild(card);
      });

      async function runSave(changedSlot, kind) {
        const currentCard = changedSlot.closest(".v2-assemble-card");
        currentCard?.querySelector(".v2-inline-status")?.remove();
        const host = el("div", { class: "v2-inline-status", role: "status" }, `正在保存 ${kind}…`);
        currentCard?.appendChild(host);
        try {
          await persist(`${kind}已保存`);
          toast(`${kind}已保存`);
          const savedCard = stage.querySelector(`[data-slot-id="${changedSlot.id}"]`);
          savedCard?.querySelector(".v2-inline-status")?.remove();
          const done = el("div", { class: "v2-inline-status is-done", role: "status" }, `${kind}已保存`);
          savedCard?.appendChild(done);
          setTimeout(() => done.remove(), 1800);
        } catch (error) {
          host.textContent = `${kind}保存失败：${error?.message || String(error)}`;
          host.classList.add("is-error");
          toast(`${kind}保存失败：${error?.message || String(error)}`);
        }
      }

      const portrait = runButton("批量生成竖版 Spec", async () => {
        const result = await v2Api.request("POST", `/api/zmf/series/${encodeURIComponent(selectedId)}/variants/portrait`, { slot_ids: slots.map((s) => s.id) });
        const bySlot = new Map(result.variants.map((v) => [v.slot_id, v]));
        slots = slots.map((s) => {
          const variant = bySlot.get(s.id);
          return { ...s, candidates: s.candidates.map((c) => variant && (c.selected || (!s.candidates.some((x) => x.selected) && c === s.candidates[0])) ? { ...c, portrait_image: variant.image } : c) };
        });
        detail = { ...detail, slots };
        paint();
        return { status: "succeeded", variants: result.variants };
      }, { primary: true, busyText: "编译竖版 Spec…", successText: "15 竖版已生成", toast: "竖版：主体居中偏上，上 15% / 下 20% 安全区" });

      const compareButton = el("button", { type: "button", class: "btn " + (compare ? "btn-primary" : ""), onClick: () => { compare = !compare; paint(); } }, compare ? "退出横竖并排" : "横竖并排");
      const saveAll = runButton("保存整套组装", () => persist(), { busyText: "保存组装…", successText: "整套已保存", toast: "15 格顺序与主备选已保存" });
      stage.replaceChildren(...[
        section(`${detail.series.name} · 15 格`, "主选 / 备选即时保存；拖拽后自动保存",
          el("div", { class: "row", style: { justifyContent: "space-between" } }, el("span", { class: "muted" }, "竖版 Spec：720 × 1280 · 主体居中偏上 · 上 15% / 下 20% 安全区"), el("div", { class: "row" }, compareButton, portrait, saveAll)),
          grid
        ),
        compare ? section("横竖并排", "检查主体位置与安全区", el("div", { class: "v2-compare-grid" }, ...slots.map((slot) => {
          const primary = slot.candidates.find((c) => c.selected) || slot.candidates[0];
          return el("article", { class: "v2-compare-card" },
            el("header", null, el("strong", null, `${String(slot.slot_no).padStart(2, "0")} · ${slot.title}`), primary?.portrait_image ? el("span", { class: "badge badge-ok" }, "双版就绪") : el("span", { class: "badge badge-warn" }, "待竖版")),
            el("div", { class: "v2-compare-images" },
              el("figure", null, primary ? art(primary.image, "横版") : empty("无主选"), el("figcaption", null, "横版 · 16:9")),
              el("figure", null, primary?.portrait_image ? art(primary.portrait_image, "竖版") : el("div", { class: "v2-portrait-empty" }, "点击批量生成竖版"), el("figcaption", null, "竖版 · 9:16"))
            )
          );
        }))) : null
      ].filter(Boolean));
    }
    await load(selectedId);
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderAssemble(container, ctx, params))); }
}

function candidateSelect(slot, value, onChange) {
  const select = el("select", { class: "select select-sm", value: value || "", "aria-label": `${slot.title} 候选` },
    el("option", { value: "" }, "— 未指定 —"),
    ...slot.candidates.map((c) => el("option", { value: c.id }, `${c.id}${c.triage_pass === "accept" ? " · 通过" : ""}${c.motion_risk ? " · 动险" : ""}`))
  );
  select.addEventListener("change", () => onChange(select.value));
  return select;
}

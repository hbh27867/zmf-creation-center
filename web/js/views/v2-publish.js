import { el } from "../api.js";
import { PLATFORMS, platformLabel, v2Api } from "../v2-api.js";
import { empty, errorPanel, field, formatTime, pageShell, runButton, section, seriesPicker, statusBadge } from "./v2-ui.js";

const METRICS = [["views", "播放"], ["completion_rate", "完播率 %"], ["likes", "点赞"], ["dms", "私信"], ["sales", "成交"]];

function recentCount(records) {
  const weekAgo = Date.now() - 7 * 24 * 60 * 60 * 1000;
  return (records || []).filter((record) => {
    const time = Date.parse(record.published_at || "");
    return Number.isFinite(time) && time >= weekAgo;
  }).length;
}

export async function renderPublish(container, ctx) {
  const root = pageShell(container, "发布登记", "只记录你已经发过的，这里不会帮你发", [], {
    howto: [
      "发完视频回来填一条。",
      "一周后把播放、点赞填进去，以后能看哪种系列数据好。",
    ],
    helpKey: "publish",
  });
  const host = el("div", { class: "v2-stack" }, el("div", { class: "v2-loading" }, "正在读取登记记录…"));
  root.appendChild(host);
  try {
    const result = await v2Api.request("GET", "/api/zmf/publish");
    if (!root.isConnected) return;
    const records = result.items || [];
    const summary = result.summary || [];

    const headDiv = root.querySelector(".v2-page-head > div");
    if (headDiv) headDiv.appendChild(el("p", { class: "v2-doing" }, `你现在该做：本周登记 ${recentCount(records)} 条`));

    const seriesSelect = seriesPicker(summary.map((s) => ({ id: s.series_id, name: s.series_name, slot_count: s.slot_count })), summary[0]?.series_id, () => {});
    const platform = el("select", { class: "select", "aria-label": "发布平台" }, ...PLATFORMS.map((p) => el("option", { value: p }, platformLabel(p))));
    const title = el("input", { class: "input", required: v2Api.mode !== "real", placeholder: "填写发布标题" });
    const url = el("input", { class: "input", type: "url", placeholder: "https://…（可留空）" });
    const status = el("select", { class: "select", value: "published", "aria-label": "登记状态" }, el("option", { value: "published" }, "已发布 · 手动确认"), el("option", { value: "draft" }, "草稿"), el("option", { value: "unknown" }, "状态不明"));
    const note = el("textarea", { class: "textarea", rows: "2", placeholder: "备注：例如手动登记、样片链接、数据回流日期" });
    const now = new Date(Date.now() - new Date().getTimezoneOffset() * 60000).toISOString().slice(0, 16);
    const videoPath = el("input", { class: "input", required: v2Api.mode === "real", value: "outputs/integration.mp4", "aria-label": "视频文件" });
    const publishedAt = el("input", { class: "input", type: "datetime-local", required: v2Api.mode === "real", value: now, "aria-label": "发布时间" });
    const metrics = Object.fromEntries(METRICS.map(([key, label]) => [key, el("input", { class: "input", type: "number", min: "0", step: key === "completion_rate" ? "0.1" : "1", "aria-label": label })]));
    const form = el("form", { class: "v2-publish-form" },
      field("系列", seriesSelect), field("平台", platform),
      v2Api.mode === "real"
        ? el("div", { class: "v2-form-grid" }, field("视频文件", videoPath, "保存真实本地路径；登记行为不会上传或发布。"), field("发布时间", publishedAt))
        : el("div", { class: "v2-form-grid" }, field("标题", title), field("链接", url), field("登记状态", status)),
      field("备注", note),
      v2Api.mode === "real" ? el("div", { class: "v2-form-grid" }, ...METRICS.map(([key, label]) => field(label, metrics[key]))) : null
    );
    form.addEventListener("submit", (e) => e.preventDefault());
    const save = runButton("保存登记", async () => {
      if (!form.reportValidity()) throw new Error("请检查发布标题与链接");
      const payload = v2Api.mode === "real"
        ? { series_id: seriesSelect.value, platform: platform.value, video_path: videoPath.value.trim(), published_at: new Date(publishedAt.value).toISOString(), note: note.value.trim(), ...Object.fromEntries(METRICS.filter(([key]) => metrics[key].value !== "").map(([key]) => [key, Number(metrics[key].value)])) }
        : { series_id: seriesSelect.value, platform: platform.value, title: title.value.trim(), url: url.value.trim(), status: status.value, note: note.value.trim() };
      const created = await v2Api.request("POST", "/api/zmf/publish", payload);
      const latest = await v2Api.request("GET", "/api/zmf/publish");
      records.splice(0, records.length, ...(latest.items || []));
      summary.splice(0, summary.length, ...(latest.summary || []));
      title.value = ""; url.value = ""; note.value = "";
      Object.values(metrics).forEach((input) => { input.value = ""; });
      paint();
      return { status: created.item.status, item: created.item };
    }, { primary: true, busyText: "登记中…", successText: "记录已保存", unknownText: "状态不明，未显示成功", toast: "登记记录已手动保存" });
    save.dataset.primary = "1";

    function paint() {
      const rows = records.map((record) => el("tr", null,
        el("td", null, summary.find((s) => s.series_id === record.series_id)?.series_name || record.series_id),
        el("td", null, platformLabel(record.platform)),
        el("td", null, record.title || "未填标题"),
        el("td", null, statusBadge(record.status)),
        el("td", null, formatTime(record.published_at)),
        el("td", null,
          record.url ? (/^https?:\/\//i.test(record.url) ? el("a", { href: record.url, target: "_blank", rel: "noopener noreferrer" }, "打开链接") : el("span", { class: "mono" }, record.url)) : "—",
          record.note && record.title !== record.note ? el("span", { class: "muted" }, record.note) : null)
      ));
      const emptyRow = el("tr", null, el("td", { colspan: "6" }, empty("还没有登记记录。发完视频回来填一条。", {
        label: "去成品库",
        onClick: () => ctx.go("works"),
      })));
      const recordList = el("div", { class: "v2-table-wrap" }, el("table", { class: "v2-table" },
        el("thead", null, el("tr", null, ...["系列", "平台", "标题 / 备注", "状态", "发布时间", "视频路径 / 链接"].map((h) => el("th", null, h)))),
        el("tbody", null, ...(rows.length ? rows : [emptyRow]))
      ));
      host.replaceChildren(
        section("系列汇总", "每系列几格有主图、几条发布",
          el("div", { class: "v2-stat-grid" }, ...summary.map((s) => {
            const card = el("article", { class: "card v2-stat" },
              el("strong", null, s.series_name),
              el("span", { class: "muted" }, `${s.selected_count}/${s.slot_count} 格有主图`),
              el("span", null, `${s.published_count} 条发布`),
              el("div", { class: "row" }, ...(s.published_platforms || []).map((p) => el("span", { class: "badge badge-accent" }, platformLabel(p))))
            );
            return card;
          }))
        ),
        section("登记表单", "不自动发布；状态不明不显示成功", form, el("div", { class: "row", style: { justifyContent: "flex-end" } }, save)),
        section("历史登记", `${records.length} 条`, recordList)
      );
    }
    paint();
  } catch (error) { host.replaceChildren(errorPanel(error, () => renderPublish(container, ctx))); }
}

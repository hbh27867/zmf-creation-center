import { api, clear, closeModal, el, getToken, localImg, packImg, showModal, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import { t } from "../zmf-labels.js";
import { detailsBox, empty, pageShell, statusBadge } from "./v2-ui.js";
import {
  ATLAS_CATEGORIES, CATALOG_TABS, LEGACY_TRACKS, REFERENCE_BADGE, REVIEW_MIN_REASON, V3_TRACKS, ZM_LIGHT_LOCKS,
  atlasCardName, atlasCategoryOf, atlasHexList, atlasSortRows, currentSeries, legacyGroups, loadStyleReview, lockPatch,
  nextLocalNumber, payloadRows, readLocalColors, referenceErrors, referenceItems, reasonValid, resourceCode, reviewCard,
  rollWorldDice, submitStyleStatus, toggleDiceLock, v3Groups, v3Row, worldDiceDraft, writeLocalColors,
} from "./v2-atlas-core.js";
import { buildRecipeThumbnail } from "./recipes.js";
import { openLayoutEditorModal, openStyleEditorModal } from "./resource-editor.js";
import { publishCommandContext } from "./palette.js";

export { readLocalColors } from "./v2-atlas-core.js";

const MINE_KINDS = new Set(["styles", "layouts", "assets"]);
const catalogCache = new Map();
// 五类侧栏宿主与重绘回调：由 renderV2Atlas 挂宿主，renderV3Tab 挂重绘。
let railHost = null;
let railRepaint = null;
if (typeof window !== "undefined") {
  window.addEventListener("handraw:custom-resource-saved", () => catalogCache.clear());
}

// 三页签新名：精选素材（默认）/ 全部旧素材 / 只看不用。
const TAB_LABELS = Object.freeze({ v3: "精选素材", legacy: "全部旧素材", reference: "只看不用" });
// 五轨分类名：画风 / 光色 / 构图 / 场景 / 主体。
const TRACK_LABELS = Object.freeze({
  style: "画风", lamp: "光色", color: "光色", layout: "构图", compguide: "构图",
  scene_family: "场景", scene: "场景", subject: "主体", series_template: "系列模板", recipe: "配方",
});
// 状态筛选页签：全部 / 可用 / 试验 / 待确认。
const FILTER_TABS = Object.freeze([
  ["all", "全部"], ["production", "production"], ["probe", "probe"], ["review_pending", "review_pending"],
]);

function imageOf(item) {
  const src = item?.image || item?.image_url || item?.thumb || "";
  return item?._mine ? localImg(src) : packImg(src);
}

// 桩环境没有 insertBefore 时退回 children 数组前置；真实 DOM 走标准接口。
function prependNode(root, node) {
  if (typeof root.insertBefore === "function") root.insertBefore(node, root.firstChild);
  else root.children.unshift(node);
}

function readUrlParam(name) {
  try {
    const search = new URLSearchParams(location.search || "");
    if (search.get(name)) return search.get(name);
    const hash = String(location.hash || "");
    const qIndex = hash.indexOf("?");
    if (qIndex >= 0) return new URLSearchParams(hash.slice(qIndex + 1)).get(name) || "";
  } catch {}
  return "";
}
function persistUrlParam(name, value) {
  try {
    const view = String(location.hash || "#atlas").split("?")[0] || "#atlas";
    const params = new URLSearchParams();
    if (value) params.set(name, value);
    const query = params.toString();
    history.replaceState(null, "", query ? `${view}?${query}` : view);
  } catch {}
}

// 版本横幅：未启用时给版本下拉 + 理由 + 启用按钮；已启用只显示灰色小字。
export function buildVersionBanner(active, { onEnable } = {}) {
  const host = el("div", { class: "v2-atlas-version", dataset: { role: "active-version-host" } });
  const version = active?.version || null;
  const available = Array.isArray(active?.available) ? active.available : [];
  if (!version) {
    const select = el("select", { class: "select", "aria-label": "选择要启用的版本" },
      ...available.map((entry) => el("option", { value: entry.version }, `${entry.version}（${entry.cards} 张）`)));
    const reason = el("input", { class: "input", placeholder: "启用理由（至少 4 个字）", "aria-label": "启用理由" });
    const enable = el("button", { type: "button", class: "btn btn-primary", dataset: { role: "enable-version" } }, t("启用这个版本"));
    enable.disabled = true;
    reason.addEventListener("input", () => { enable.disabled = !reasonValid(reason.value); });
    enable.addEventListener("click", () => {
      if (!reasonValid(reason.value)) return;
      onEnable?.(select.value, reason.value);
    });
    host.append(
      el("div", { class: "v2-atlas-version-banner is-warn" }, t("素材库未启用版本")),
      el("div", { class: "row v2-atlas-version-actions" }, select, reason, enable)
    );
  } else {
    const entry = available.find((item) => item.version === version);
    host.appendChild(el("div", { class: "muted v2-atlas-version-current" }, `${t("当前启用版本")}：${version}${entry ? `（${entry.cards} 张）` : ""}`));
  }
  return host;
}
export async function loadCatalog(kind) {
  if (!catalogCache.has(kind)) {
    const request = (async () => {
      const official = await api("GET", `/api/resources/${kind}`).catch(() => ({ items: [] }));
      const mine = MINE_KINDS.has(kind) ? await api("GET", `/api/mine/${kind}`).catch(() => ({ items: [] })) : { items: [] };
      const local = kind === "colors" ? readLocalColors() : [];
      return [
        ...local.map((item) => ({ ...item, _mine: true, source: "local", __kind: kind })),
        ...(mine.items || []).map((item) => ({ ...item, _mine: true, source: "mine", __kind: kind })),
        ...(official.items || []).map((item) => ({ ...item, __kind: kind })),
      ];
    })().catch(() => []);
    catalogCache.set(kind, request);
  }
  return catalogCache.get(kind);
}
let lockTargetPromise = null;
export async function resolveLockTarget() {
  if (!lockTargetPromise) {
    lockTargetPromise = (async () => {
      const remembered = currentSeries();
      const list = await v2Api.request("GET", "/api/zmf/series").catch(() => ({ items: [] }));
      const items = list.items || list.series || [];
      if (!items.length) return null;
      const match = items.find((item) => item.id === remembered?.id) || items[0];
      return { id: match.id, name: match.name || match.id };
    })();
    lockTargetPromise.catch(() => { lockTargetPromise = null; });
  }
  return lockTargetPromise;
}
export function invalidateLockTarget() { lockTargetPromise = null; }

export async function renderV2Atlas(container, ctx, params = {}) {
  publishCommandContext(ctx, "atlas", params);
  const state = {
    catalogTab: CATALOG_TABS.some(([key]) => key === params.catalogTab) ? params.catalogTab : "v3",
    cat: ATLAS_CATEGORIES.some(([key]) => key === params.cat) ? params.cat : readUrlParam("cat") || "style",
    filter: "all",
  };
  const root = pageShell(container, "素材库", "看图挑画风、光色、构图、场景", [
    el("button", { type: "button", class: "btn", onclick: () => { void openWorldDice(ctx); } }, "随机抽一组"),
    el("button", { type: "button", class: "btn", onclick: () => ctx.go("create") }, "去单张试跑"),
    el("button", { type: "button", class: "btn", onclick: () => ctx.go("works") }, "去成品库"),
  ], {
    howto: [
      "默认看「精选素材」，这些是能用的。",
      "黄色「待确认」的画风要你看一眼，点卡片开详情，觉得整理后的描述还像这个画风就填一句理由点「标为可用」。",
      "挑中的素材点「用到当前系列」，会跳到系列设定。",
      "「全部旧素材」是原样搬来的旧库，只看。「只看不用」是参考，没有按钮。",
      "卡片上的「入选 / 跑过」是真实数据，没跑过就是空。",
    ],
    helpKey: "atlas",
  });
  const stage = el("div", { class: "v2-atlas-layout" });
  const bannerHost = el("div", { dataset: { role: "active-version-host" } });
  prependNode(root, bannerHost);
  root.appendChild(stage);

  async function refreshVersionBanner() {
    let active;
    try { active = await v2Api.catalogActiveVersion(); } catch { return; }
    bannerHost.replaceChildren(buildVersionBanner(active, {
      onEnable: async (version, reason) => {
        try {
          await v2Api.setCatalogActiveVersion({ version, reason });
          toast("版本已启用");
          await refreshVersionBanner();
        } catch (error) { toast(`启用失败：${error?.message || error}`); }
      },
    }));
  }
  void refreshVersionBanner();

  const nav = el("aside", { class: "atlas-groups v2-atlas-nav", "aria-label": "素材分类" });
  const content = el("section", { class: "v2-atlas-content", "aria-live": "polite" });
  stage.append(nav, content);

  const railButtons = new Map();
  for (const [key] of CATALOG_TABS) {
    const button = el("button", {
      type: "button", class: "group-btn v2-atlas-lib", dataset: { catalogRail: key }, "aria-pressed": "false",
      onclick: () => { void activate(key); },
    }, TAB_LABELS[key]);
    railButtons.set(key, button);
    nav.appendChild(button);
  }
  nav.appendChild(el("hr", { class: "v2-atlas-nav-rule" }));

  const catHost = el("div", { class: "v2-atlas-groups", dataset: { role: "atlas-categories" } });
  railHost = catHost;
  nav.appendChild(catHost);

  let seq = 0;
  async function activate(key) {
    state.catalogTab = key;
    railRepaint = null;
    if (railHost && key !== "v3") clear(railHost);
    const mine = ++seq;
    for (const [name, button] of railButtons) {
      button.classList.toggle("active", name === key);
      button.setAttribute("aria-pressed", String(name === key));
    }
    clear(content);
    content.appendChild(el("div", { class: "v2-loading" }, "正在读取素材…"));
    const host = el("div", { class: "v2-stack", dataset: { role: "catalog-body" } });
    try {
      if (key === "legacy") await renderLegacyTab(host);
      else if (key === "v3") await renderV3Tab(host, zmfGet, ctx, root, { state, railHost: catHost });
      else await renderReferenceTab(host);
      if (mine !== seq || !root.isConnected) return;
      clear(content);
      content.appendChild(host);
    } catch (error) {
      if (mine !== seq) return;
      clear(content);
      content.appendChild(el("div", { class: "card v2-error", role: "alert" }, error?.message || String(error)));
    }
  }
  await activate(state.catalogTab);
}

function lockableKind(track) {
  if (track === "style") return "styles";
  if (track === "lamp" || track === "color") return "colors";
  return null;
}
async function lockResource(item, ctx) {
  const code = resourceCode(item);
  const kind = lockableKind(item.track || item.__kind);
  const patch = kind ? lockPatch(kind, code) : null;
  if (!patch) return toast("只有画风、光色可以用到当前系列");
  const target = await resolveLockTarget();
  if (!target) return toast("还没有系列，请先去系列设定创建");
  try {
    await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(target.id)}`, patch.body);
    document.dispatchEvent(new CustomEvent("zmf:atlas-lock", { detail: { ...patch.body, series_id: target.id } }));
    toast(`${code} 已用到系列「${target.name}」`);
    ctx.go("world", { seriesId: target.id });
  } catch (error) {
    toast(`用到当前系列失败：${error.message}`);
  }
}

// --- 目录三分页：全部旧素材 / 精选素材 / 只看不用 -------------------------------
const zmfGet = (method, path, body) => v2Api.request(method, path, body);
const resourceGet = (method, path) => api(method, path);
const REFERENCE_KINDS = Object.freeze(["styles", "layouts", "colors", "tones"]);

// Legacy stills live outside the pack: /tujian/stills/BV…/sNN_mid.jpg maps to
// the read-only /api/zmf/stills route.
function stillsUrl(value) {
  let rel = String(value || "").trim().replace(/^\/tujian\/stills\//, "").replace(/^\/+/, "");
  if (/^BV[0-9A-Za-z]+\/s\d+$/.test(rel)) rel += "_mid.jpg";
  if (!/^BV[0-9A-Za-z]+\/s\d{2}_(mid|strip)\.jpg$/.test(rel)) return "";
  const token = getToken();
  return `/api/zmf/stills/${rel.split("/").map(encodeURIComponent).join("/")}?w=480${token ? `&t=${encodeURIComponent(token)}` : ""}`;
}

export async function renderLegacyTab(host, request = zmfGet) {
  clear(host);
  host.appendChild(el("div", { class: "v2-loading" }, "正在读取全部旧素材…"));
  const feeds = await Promise.all(LEGACY_TRACKS.map(async ([track]) => {
    try {
      const body = await request("GET", `/api/zmf/legacy/${track}`);
      return { track, items: Array.isArray(body?.items) ? body.items : [] };
    } catch (error) {
      return { track, items: [], error: error?.message || String(error) };
    }
  }));
  const groups = legacyGroups(feeds);
  clear(host);
  host.append(
    el("p", { class: "muted" }, "全部旧素材是原样搬来的旧库，只看不改。"),
    ...groups.map((group) => el("div", { class: "v2-stack", dataset: { legacyTrack: group.track } },
      el("div", { class: "row" },
        el("strong", null, TRACK_LABELS[group.track] || group.label),
        el("span", { class: "badge" }, `${group.items.length} 张`),
        group.error ? el("span", { class: "badge badge-warn" }, group.error) : null
      ),
      group.items.length
        ? el("div", { class: "v2-atlas-masonry", dataset: { role: "legacy-grid", track: group.track } },
          ...group.items.map((row) => el("article", { class: "card v2-atlas-card", dataset: { legacyCard: row.card_id } },
            stillsUrl(row.still) ? el("div", { class: "v2-atlas-figure" }, el("img", { class: "v2-art", src: stillsUrl(row.still), alt: row.name || row.card_id, loading: "lazy", decoding: "async" })) : null,
            el("div", { class: "v2-atlas-meta" },
              row.name ? el("strong", { class: "v2-atlas-name" }, row.name) : null,
              detailsBox("详情", [
                ["编号", row.card_id],
                ["来源版本", row.source_version || "—"],
                ["描述", row.traits || "—"],
              ])))))
        : el("div", { class: "v2-empty" }, group.error ? "该类读取失败" : "该类还没有素材")
    ))
  );
  return groups;
}

function statsLine(row) {
  if (row.selected_n == null && row.total_n == null) return el("span", { class: "muted v2-atlas-nostats" }, t("还没跑过"));
  return el("span", { class: "badge" }, `${t("入选")} ${row.selected_n ?? 0} / ${t("跑过")} ${row.total_n ?? 0}`);
}

function placeholderChar(name) {
  const match = String(name || "").match(/[一-鿿]/);
  return match ? match[0] : "?";
}

// 无图占位：光色画 HEX 色板（多 HEX 分段）；其余类用中文名首字，不用编号首字母。
function placeholderFigure(row, name) {
  const hexes = atlasHexList(row);
  if (hexes.length) {
    return el("div", { class: "v2-atlas-placeholder v2-atlas-hex", "aria-hidden": "true" },
      ...hexes.map((hex) => el("span", { class: "v2-atlas-hex-seg", style: { background: hex }, title: hex })));
  }
  return el("div", { class: "v2-atlas-placeholder", "aria-hidden": "true" }, placeholderChar(name));
}

function v3CardNode(row, ctx, actions) {
  const figure = el("div", { class: "v2-atlas-figure" });
  const still = stillsUrl(row.still);
  const name = atlasCardName(row) || t("未命名");
  if (still) {
    figure.appendChild(el("img", { class: "v2-art", src: still, alt: name, loading: "lazy", decoding: "async" }));
  } else {
    figure.appendChild(placeholderFigure(row, name));
  }
  if (row.status) figure.appendChild(el("span", { class: "v2-primary-badge" }, statusBadge(row.status)));
  const node = el("article", { class: "card v2-atlas-card", dataset: { v3Card: row.card_id, track: row.track } },
    figure,
    el("div", { class: "v2-atlas-meta" },
      el("strong", { class: "v2-atlas-name" }, name),
      statsLine(row))
  );
  node.addEventListener("click", (event) => {
    if (event.target.closest?.("button")) return;
    actions.onOpen(row);
  });
  const hover = el("div", { class: "v2-atlas-hover", dataset: { role: "atlas-actions" } },
    lockableKind(row.track)
      ? el("button", { type: "button", class: "btn btn-sm", onclick: () => { void lockResource(row, ctx); } }, t("用到当前系列"))
      : null,
    el("button", { type: "button", class: "btn btn-sm", dataset: { role: "v3-detail", card: row.card_id }, onclick: () => actions.onOpen(row) }, "详情"));
  node.appendChild(hover);
  return node;
}

// --- 弹窗复核 ---------------------------------------------------------------

function reviewLogLine(log) {
  if (!log || typeof log !== "object") return String(log ?? "");
  const from = log.from_status ?? log.fromStatus ?? "";
  const to = log.to_status ?? log.toStatus ?? "";
  const reason = log.reason ?? "";
  const at = log.created_at ?? log.createdAt ?? "";
  return [from && to ? `${t(from)} → ${t(to)}` : (t(to) || t(from)), reason, at].filter(Boolean).join(" · ") || JSON.stringify(log);
}

// 复核控件主体：理由输入 + 标为可用 / 标为试验 + 反馈行。供弹窗与兼容面板复用。
function reviewControlsNode(card, request, onRefresh) {
  const feedback = el("span", { class: "muted", dataset: { role: "review-feedback" }, "aria-live": "polite" });
  const reason = el("input", {
    class: "input", placeholder: `为什么可用（至少 ${REVIEW_MIN_REASON} 字）`,
    "aria-label": `复核原因 ${card.id}`, dataset: { role: "review-reason", card: card.id },
  });
  const cleaned = String(card.traits_after || "").trim();
  const thin = Array.from(cleaned).length > 0 && Array.from(cleaned).length < 12;
  const buttons = ["production", "probe"].map((status) => {
    const isProduction = status === "production";
    // 整理后描述不足 12 字：「标为可用」降级普通按钮，仍可点。
    const cls = `btn btn-sm${isProduction && !thin ? " btn-primary" : ""}`;
    const button = el("button", {
      type: "button", class: cls, dataset: { role: `review-status-${status}`, card: card.id },
    }, isProduction ? "标为可用" : "标为试验");
    button.disabled = true; // 未填满 4 个字前不可点，也不会发请求
    button.addEventListener("click", async () => {
      if (!reasonValid(reason.value)) return;
      button.disabled = true;
      try {
        const result = await submitStyleStatus(request, card.id, status, reason.value);
        if (!result.sent) return;
        feedback.textContent = `${card.id} ${t(status)}`;
        toast(`${card.id} 已${isProduction ? "标为可用" : "标为试验"}`);
        if (onRefresh) onRefresh();
      } catch (error) {
        // 422 等错误原样显示服务端文案，不翻译、不吞掉
        feedback.textContent = error?.message || String(error);
        button.disabled = !reasonValid(reason.value);
      }
    });
    return button;
  });
  reason.addEventListener("input", () => {
    const ok = reasonValid(reason.value);
    for (const button of buttons) button.disabled = !ok;
    if (!ok) feedback.textContent = "";
  });
  return el("div", { class: "v2-stack", dataset: { role: "review-controls" } },
    thin ? el("div", { class: "v2-alert is-warn" }, t("整理后几乎没剩内容，不建议标为可用")) : null,
    el("div", { class: "row", dataset: { role: "review-actions" } }, reason, ...buttons, feedback)
  );
}

function openV3Detail(row, { request, ctx, onRefresh } = {}) {
  const card = row.review || reviewCard(row.raw || row);
  const name = atlasCardName(row) || t("未命名");
  const sources = Number(card.sources ?? 0);
  const blockerNodes = [];
  if (sources > 0 && sources < 2) {
    blockerNodes.push(el("span", { class: "badge badge-warn" }, t("sources_hint").replace("{n}", String(sources))));
  }
  for (const blocker of (card.blockers || [])) {
    if (/sources?\s*=\s*1/.test(String(blocker))) continue; // 已由上面的来源提示覆盖
    blockerNodes.push(el("span", { class: "badge badge-warn" }, blocker));
  }

  const body = el("div", { class: "v2-stack" },
    el("div", { class: "row" },
      el("strong", null, name),
      row.status ? statusBadge(row.status) : null,
      el("span", { class: "badge" }, TRACK_LABELS[row.track] || row.track),
      ...blockerNodes),
    el("div", { class: "v2-two-col" },
      el("div", { class: "v2-stack" }, el("strong", null, t("原始描述")), el("p", { class: "muted" }, card.traits_before || "—")),
      el("div", { class: "v2-stack" }, el("strong", null, t("整理后描述")), el("p", { class: "muted" }, card.traits_after || "—"))),
    el("div", { class: "v2-stack" },
      el("div", null, el("strong", null, t("避免出现")), el("p", { class: "muted" }, card.style_avoid.join(" · ") || "—")),
      el("div", null, el("strong", null, t("整理备注")), el("p", { class: "muted" }, card.curation_notes.join(" · ") || "—"))),
    card.logs.length
      ? el("div", { class: "v2-stack" },
        el("strong", null, t("最近 5 条记录")),
        ...card.logs.map((log) => el("span", { class: "muted mono" }, reviewLogLine(log))))
      : null,
    row.track === "style" ? reviewControlsNode(card, request, onRefresh) : null,
    detailsBox("技术编号与来源", [
      ["编号", row.card_id],
      ["来源", row.origin || "—"],
      [t("入选"), `${row.selected_n ?? 0} / ${t("跑过")} ${row.total_n ?? 0}`],
      ...payloadRows(row).map((entry) => [entry.key, entry.value]),
    ]),
    el("div", { class: "muted v2-atlas-code-row" }, `${t("编号")}：${row.card_id}`)
  );
  const footer = [el("button", { type: "button", class: "btn", onclick: closeModal }, "关闭")];
  if (lockableKind(row.track)) {
    footer.unshift(el("button", { type: "button", class: "btn btn-sm", onclick: () => { void lockResource(row, ctx); } }, t("用到当前系列")));
  }
  showModal(name, body, footer);
}

export async function renderV3Tab(host, request = zmfGet, ctx = null, root = null, options = {}) {
  const state = options.state || { cat: "style", filter: "all" };
  clear(host);
  host.appendChild(el("div", { class: "v2-loading" }, "正在读取精选素材…"));
  let review = null;
  let reviewError = "";
  try {
    review = await loadStyleReview(request);
  } catch (error) {
    reviewError = error?.message || String(error);
  }
  // 其余轨走统一只读接口；失败只影响该轨，不伪造数据。
  const otherFeeds = await Promise.all(V3_TRACKS
    .filter(([track]) => track !== "style")
    .map(async ([track]) => {
      try {
        const body = await request("GET", `/api/zmf/catalog/${encodeURIComponent(track)}`);
        return (Array.isArray(body?.items) ? body.items : []).map((item) => ({ ...item, track }));
      } catch (error) {
        return [{ track, __trackError: error?.message || String(error) }];
      }
    }));
  const otherItems = otherFeeds.flat().filter((item) => !item.__trackError);
  const otherErrors = otherFeeds.flat().filter((item) => item.__trackError);

  const reviewItems = review?.items || [];
  const reviewRows = reviewItems.map((item) => {
    const card = reviewCard(item);
    const row = v3RowCompat(item, "style");
    row.review = card;
    row.generation_name = card.generation_name;
    return row;
  });
  const allRows = [...reviewRows, ...otherItems.map((item) => v3RowCompat(item))];

  // 侧栏五类计数：总数 · 可用数。
  const counts = new Map(ATLAS_CATEGORIES.map(([key]) => [key, { total: 0, available: 0 }]));
  for (const row of allRows) {
    const cat = atlasCategoryOf(row.track);
    if (!counts.has(cat)) continue;
    counts.get(cat).total += 1;
    if (row.status === "production") counts.get(cat).available += 1;
  }
  const localRail = options.railHost ? null : el("div", { class: "v2-atlas-groups", dataset: { role: "atlas-categories" } });
  const railTarget = options.railHost || localRail;
  paintCategoryRail(counts, state, railTarget);

  const groups = v3Groups(allRows);
  clear(host);
  if (localRail) prependNode(host, localRail);

  if (reviewError) host.appendChild(el("div", { class: "card v2-error", role: "alert" }, `画风轨读取失败：${reviewError}`));
  for (const failure of otherErrors) {
    host.appendChild(el("div", { class: "v2-empty" }, t("该类素材暂时读不到")));
  }

  // 状态筛选页签（全部 / 可用 / 试验 / 待确认），带数量。
  const filterCounts = { all: allRows.length, production: 0, probe: 0, review_pending: 0 };
  for (const row of allRows) filterCounts[row.status] = (filterCounts[row.status] || 0) + 1;
  const filterRow = el("div", { class: "v2-filter-row", dataset: { role: "atlas-filters" } },
    ...FILTER_TABS.map(([key, labelKey]) => {
      const pill = el("button", {
        type: "button", class: "pill-btn" + (state.filter === key ? " is-active" : ""),
        dataset: { filter: key },
        onclick: () => { state.filter = key; repaint(); },
      }, `${t(labelKey)} ${filterCounts[key] || 0}`);
      return pill;
    }));
  host.appendChild(filterRow);

  const grid = el("div", { class: "v2-atlas-grid", dataset: { role: "v3-grid" } });
  host.appendChild(grid);

  function repaint() {
    railRepaint = repaint;
    clear(grid);
    const bucket = allRows.filter((row) => atlasCategoryOf(row.track) === state.cat);
    const filtered = bucket.filter((row) => state.filter === "all" || row.status === state.filter);
    const ordered = atlasSortRows(filtered);
    if (!ordered.length) {
      grid.appendChild(el("div", { class: "v2-empty" }, t("该类还没有素材")));
      return;
    }
    for (const row of ordered) {
      grid.appendChild(v3CardNode(row, ctx, {
        onOpen: () => openV3Detail(row, { request, ctx, onRefresh: () => { void renderV3Tab(host, request, ctx, root, options); } }),
      }));
    }
  }
  repaint();

  // 页头「你现在该做」：按复核返回数据生成，不出现「待确认 0 张，先去确认」。
  if (root) {
    const headDiv = root.querySelector(".v2-page-head > div");
    if (headDiv) {
      let doingEl = headDiv.querySelector(".v2-doing");
      if (!doingEl) { doingEl = el("p", { class: "v2-doing" }); headDiv.appendChild(doingEl); }
      const available = reviewItems.filter((item) => item.status === "production").length;
      const pending = reviewItems.filter((item) => item.status === "review_pending").length;
      let doing = "";
      if (available === 0) doing = t("还没有可用画风，从试验卡里挑整理后描述完整的转正");
      else if (pending > 0) doing = t("pending_tip").replace("{n}", String(pending));
      else doing = t("available_tip").replace("{n}", String(available));
      doingEl.textContent = doing;
    }
  }
  return groups;
}

// 兼容旧测试/调用：v3Row 在 core 里按 track 归一化，这里包一层保留 raw。
function v3RowCompat(item, track = "") {
  const row = v3Row(item, track);
  row.raw = item;
  return row;
}

function paintCategoryRail(counts, state, target) {
  const host = target || railHost;
  if (!host) return;
  clear(host);
  for (const [key, label] of ATLAS_CATEGORIES) {
    const count = counts.get(key) || { total: 0, available: 0 };
    const button = el("button", {
      type: "button", class: "v2-atlas-group" + (state.cat === key ? " active" : ""),
      dataset: { category: key }, "aria-pressed": String(state.cat === key),
      onclick: () => {
        state.cat = key;
        persistUrlParam("cat", key);
        paintCategoryRail(counts, state, host);
        if (typeof railRepaint === "function") railRepaint();
      },
    }, `${label} ${count.total} · ${t("可用")} ${count.available}`);
    host.appendChild(button);
  }
}

export async function renderReferenceTab(host, request = resourceGet) {
  clear(host);
  host.appendChild(el("div", { class: "v2-loading" }, "正在读取只看不用的参考资料…"));
  const feeds = [];
  for (const kind of REFERENCE_KINDS) {
    try {
      const body = await request("GET", `/api/zmf/reference/${kind}`);
      feeds.push({ kind, items: Array.isArray(body?.items) ? body.items : [] });
    } catch (error) {
      feeds.push({ kind, items: [], error: error?.message || String(error) });
    }
  }
  const items = referenceItems(feeds);
  const errors = referenceErrors(feeds);
  clear(host);
  host.append(
    el("p", { class: "muted" }, `只看不用是参考资料，不能用于正式出图，没有任何写操作；参考资料没有预览图。`),
    ...errors.map((line) => el("span", { class: "badge badge-warn" }, line)),
    items.length
      ? el("div", { class: "v2-atlas-masonry", dataset: { role: "reference-grid" } }, ...items.map((item) => el("article", { class: "card v2-atlas-card", dataset: { referenceCard: item.card_id, kind: item.kind } },
        el("div", { class: "v2-atlas-meta" },
          el("span", { class: "badge badge-warn" }, REFERENCE_BADGE),
          el("strong", { class: "v2-atlas-name" }, item.name || item.card_id),
          el("span", { class: "muted v2-atlas-traits" }, item.traits.join(" · ").slice(0, 120) || "—")))))
      : el("div", { class: "v2-empty" }, "参考库还没有条目")
  );
  return items;
}

// 兼容入口：复核面板主体（弹窗复核控件的旧调用形状）。
export function renderReviewPanel(host, items, options = {}) {
  const request = options.request || zmfGet;
  const onRefresh = typeof options.onRefresh === "function" ? options.onRefresh : null;
  clear(host);
  host.append(
    el("div", { class: "row" },
      el("strong", null, "待确认画风复核"),
      el("span", { class: "muted" }, "理由去空白后少于 4 个字时按钮不能点，也不会发请求")),
    ...(items.length
      ? items.map((item) => {
        const card = reviewCard(item);
        return el("article", { class: "card v2-atlas-card", dataset: { reviewCard: card.id, role: "style-review" } },
          el("div", { class: "v2-atlas-meta" },
            rowStatusBadge(card.status),
            el("span", { class: "mono muted v2-atlas-code" }, card.id),
            el("strong", { class: "v2-atlas-name" }, card.generation_name || card.id),
            el("span", { class: "muted" }, `${t("入选")} ${card.selected_n}/${card.total_n} · 来源 ${card.sources}`),
            card.blockers.length ? el("span", { class: "badge badge-warn" }, card.blockers.join(" / ")) : null),
          el("div", { class: "v2-two-col" },
            el("div", { class: "v2-stack" }, el("strong", null, t("原始描述")), el("p", { class: "muted" }, card.traits_before || "—")),
            el("div", { class: "v2-stack" }, el("strong", null, t("整理后描述")), el("p", { class: "muted" }, card.traits_after || "—"))),
          reviewControlsNode(card, request, onRefresh));
      })
      : [el("div", { class: "v2-empty" }, "没有待确认的画风")])
  );
  return host;
}

function rowStatusBadge(status) {
  return status ? statusBadge(status) : el("span", { class: "badge" }, "—");
}

export async function openWorldDice(ctx) {
  const modal = showModal("随机抽一组", el("div", { class: "v2-loading" }, "正在准备本地资源…"), []);
  const body = modal.querySelector("#app-dialog-body") || modal;
  let styles;
  try { styles = await loadCatalog("styles"); } catch { styles = []; }
  if (!modal?.open) return modal;
  const state = { roll: null, locks: {} };
  const result = el("div", { class: "v2-stack" });
  const rollButton = el("button", { type: "button", class: "btn btn-primary", onclick: () => { state.roll = rollWorldDice({ styles, locks: state.locks }); paint(); } }, "抽一次");
  const saveButton = el("button", { type: "button", class: "btn", onclick: async () => {
    if (!state.roll) return toast("请先抽一次");
    const draft = worldDiceDraft(state.roll, `${state.roll.scene_family} · ${state.roll.light}`);
    try {
      const res = await v2Api.request("POST", "/api/zmf/series", draft);
      invalidateLockTarget();
      closeModal();
      toast("系列草稿已创建，未出图");
      ctx.go("world", { seriesId: res.series.id });
    } catch (error) { toast(error.message); }
  } }, "保存为系列草稿");
  body.replaceChildren(
    el("p", { class: "muted" }, "每次随机抽画风、光色与场景；可逐项固定。只产出系列草稿，不出图。"),
    el("div", { class: "row v2-dice-actions" }, rollButton, saveButton),
    result
  );
  function paint() {
    clear(result);
    if (!state.roll) return result.appendChild(el("div", { class: "v2-empty" }, "点「抽一次」生成组合；只产出草稿，不出图。"));
    result.appendChild(buildRecipeThumbnail({ style: state.roll.style, light: state.roll.light, sceneFamily: state.roll.scene_family }, { styles }, "系列组合"));
    result.appendChild(el("div", { class: "row v2-dice-locks" }, ...[["style", "画风", state.roll.style], ["light", "光色", state.roll.light], ["sceneFamily", "场景", state.roll.scene_family]].map(([key, label, value]) => el("button", {
      type: "button", class: "btn btn-sm" + (state.locks[key] ? " btn-primary" : ""), "aria-pressed": String(Boolean(state.locks[key])),
      onclick: () => {
        if (!value) return toast(`当前没有可固定的${label}`);
        state.locks = toggleDiceLock(state.locks, key, value);
        state.roll = rollWorldDice({ styles, locks: state.locks });
        paint();
      },
    }, `${state.locks[key] ? "已固定" : "固定"} ${label} · ${value || "无"}`))));
    result.appendChild(el("p", { class: "muted" }, `画风仅从 ZM-* 编号中抽取（共 ${styles.filter((style) => resourceCode(style).startsWith("ZM-")).length} 个）；光色限定 ${ZM_LIGHT_LOCKS[0]}–${ZM_LIGHT_LOCKS.at(-1)}。`));
  }
  paint();
  return modal;
}

export function openCreateDialog(ctx) {
  const body = el("div", { class: "v2-stack" },
    el("p", { class: "muted" }, "画风与图型走带违规词检查和 ZM-U 编号的编辑器；光色只存本机。"),
    el("button", { type: "button", class: "btn", onclick: () => { closeModal(); openStyleEditorModal({}, () => { catalogCache.delete("styles"); ctx.go("atlas", { tab: "styles" }); }); } }, "新建画风 ZM-U-S-xxx"),
    el("button", { type: "button", class: "btn", onclick: () => { closeModal(); openLayoutEditorModal({}, () => { catalogCache.delete("layouts"); ctx.go("atlas", { tab: "layouts" }); }); } }, "新建构图 ZM-U-L-xxx"),
    el("button", { type: "button", class: "btn", onclick: () => { closeModal(); openLocalColorDialog(ctx); } }, "新建光色 ZM-U-C-xxx")
  );
  showModal("新建本机素材", body, [el("button", { type: "button", class: "btn", onclick: closeModal }, "关闭")]);
}
export function openLocalColorDialog(ctx) {
  const name = el("input", { class: "input", placeholder: "光色名称", "aria-label": "光色名称", required: true });
  const hex = el("input", { class: "input", value: "#405b59", placeholder: "光色 HEX", "aria-label": "光色 HEX", required: true, maxlength: "9", pattern: "^#[0-9a-fA-F]{3,8}$" });
  const code = el("span", { class: "badge mono" }, `编号 ${nextLocalNumber(readLocalColors(), "colors")}`);
  const save = el("button", { type: "button", class: "btn btn-primary", onclick: () => {
    const color = hex.value.trim();
    if (!/^#[0-9a-fA-F]{3,8}$/.test(color)) return toast("光色必须是 HEX，例如 #405b59");
    if (!name.value.trim()) return toast("请填写光色名称");
    const number = nextLocalNumber(readLocalColors(), "colors");
    writeLocalColors([...readLocalColors(), { id: number, name: name.value.trim(), name_zh: name.value.trim(), name_en: name.value.trim(), hex: color, category: "mine", category_zh: "我的光色" }]);
    closeModal(); toast(`已保存 ${number}`); ctx.go("atlas", { tab: "colors", q: number });
  } }, "保存光色");
  showModal("新建本机光色 · 不与官方编号冲突", el("div", { class: "v2-stack" }, name, hex, code), [el("button", { type: "button", class: "btn", onclick: closeModal }, "取消"), save]);
}

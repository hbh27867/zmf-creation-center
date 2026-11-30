import { api, clear, closeModal, el, getToken, localImg, packImg, showModal, toast } from "../api.js";
import { v2Api } from "../v2-api.js";
import {
  ATLAS_LIBRARIES, CATALOG_TABS, COMPARE_LIMIT, LEGACY_TRACKS, LOCKABLE_KINDS, REFERENCE_BADGE, REVIEW_MIN_REASON, V3_TRACKS, ZM_LIGHT_LOCKS,
  atlasGroup, cardStats, currentSeries, legacyGroups, loadStyleReview, lockPatch, payloadRows, readLocalColors, reasonValid,
  referenceErrors, referenceItems, resourceCode, resourceName, resourceTraits, reviewCard, rollWorldDice, similarStyles,
  submitStyleStatus, toggleDiceLock, v3Groups, writeLocalColors,
} from "./v2-atlas-core.js";
import { nextLocalNumber } from "./v2-atlas-core.js";
import { buildRecipeThumbnail } from "./recipes.js";
import { openLayoutEditorModal, openStyleEditorModal } from "./resource-editor.js";
import { publishCommandContext } from "./palette.js";

export { readLocalColors } from "./v2-atlas-core.js";

const MINE_KINDS = new Set(["styles", "layouts", "assets"]);
const ATTRIBUTION_DIMENSION = { styles: "bystyle", colors: "bycolor", layouts: "bylayout" };
const catalogCache = new Map();
if (typeof window !== "undefined") {
  window.addEventListener("handraw:custom-resource-saved", () => catalogCache.clear());
}

function imageOf(item) {
  const src = item?.image || item?.image_url || item?.thumb || "";
  return item?._mine ? localImg(src) : packImg(src);
}
function formatRate(value) {
  return value === null || value === undefined || !Number.isFinite(Number(value)) ? "—" : `${Math.round(Number(value) * 100)}%`;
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
async function loadAttribution() {
  // Z7 attribution segments; the mock has no route yet, so absence must stay invisible rather than invented.
  const result = await v2Api.request("GET", "/api/zmf/attribution").catch(() => null);
  return Array.isArray(result?.segments) ? result.segments : null;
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
  const state = { catalogTab: CATALOG_TABS.some(([key]) => key === params.catalogTab) ? params.catalogTab : "legacy" };
  const root = el("div", { class: "v2-page" },
    el("header", { class: "v2-page-head" }, el("div", null,
      el("div", { class: "v2-eyebrow" }, "ZMF · 目录"),
      el("h1", { class: "page-title" }, "图鉴"),
      el("p", { class: "v2-subtitle" }, "legacy / v3 / 参考库 三栏只读目录：legacy 是迁移源，v3 是从 legacy 派生的目录，参考库只供查看。")
    ), el("div", { class: "row" },
      el("button", { type: "button", class: "btn", onclick: () => { void openWorldDice(ctx); } }, "世界观骰子"),
      el("button", { type: "button", class: "btn", onclick: () => ctx.go("create") }, "新建壁纸"),
      el("button", { type: "button", class: "btn", onclick: () => ctx.go("works") }, "壁纸成品库")
    ))
  );
  container.appendChild(root);
  const stage = el("div", { class: "v2-atlas-layout" });
  root.appendChild(stage);
  const nav = el("aside", { class: "atlas-groups v2-atlas-nav", "aria-label": "目录" });
  const content = el("section", { class: "v2-atlas-content", "aria-live": "polite" });
  stage.append(nav, content);

  const railButtons = new Map();
  for (const [key, label] of CATALOG_TABS) {
    const button = el("button", {
      type: "button", class: "group-btn v2-atlas-lib", dataset: { catalogRail: key }, "aria-pressed": "false",
      onclick: () => { void activate(key); },
    }, label);
    railButtons.set(key, button);
    nav.appendChild(button);
  }
  nav.appendChild(el("hr", { class: "v2-atlas-nav-rule" }));
  nav.appendChild(el("span", { class: "muted v2-atlas-nav-note" }, "只读目录；数据来自本地台账与迁移快照"));

  let seq = 0;
  async function activate(key) {
    state.catalogTab = key;
    const mine = ++seq;
    for (const [name, button] of railButtons) {
      button.classList.toggle("active", name === key);
      button.setAttribute("aria-pressed", String(name === key));
    }
    clear(content);
    content.appendChild(el("div", { class: "v2-loading" }, "正在读取目录…"));
    const host = el("div", { class: "v2-stack", dataset: { role: "catalog-body" } });
    try {
      if (key === "legacy") await renderLegacyTab(host);
      else if (key === "v3") await renderV3Tab(host);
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

function atlasCard(item, state, ctx) {
  const code = resourceCode(item), name = resourceName(item);
  const traits = resourceTraits(item).filter((x) => x !== name);
  const stats = cardStats(item, state.attribution);
  const card = el("article", { class: "card v2-atlas-card", dataset: { resource: code, kind: item.__kind, mine: item._mine ? "true" : "false" }, tabindex: "0" },
    el("div", { class: "v2-atlas-figure" }, el("img", { src: imageOf(item), alt: name, loading: "lazy", decoding: "async" })),
    el("div", { class: "v2-atlas-meta" },
      el("span", { class: "mono muted v2-atlas-code" }, code || "未编号"),
      el("strong", { class: "v2-atlas-name" }, name),
      el("span", { class: "muted v2-atlas-traits", title: traits.join(" · ") }, traits.join(" · ").slice(0, 120) || "暂无 traits")
    ),
    el("div", { class: "v2-atlas-stats" },
      stats.selection_rate !== null ? el("span", { class: "badge", title: `入选 ${stats.selected}/${stats.total}（当前 workflow_hash + pool_revision 分段）` }, `入选率 ${formatRate(stats.selection_rate)}`) : null,
      stats.motion_pass_rate !== null ? el("span", { class: "badge" }, `motion ${formatRate(stats.motion_pass_rate)}`) : null,
      stats.recent ? el("span", { class: "badge" }, `近7晚 ${stats.recent.selected}/${stats.recent.total}`) : null,
      !stats.selection_rate && stats.motion_pass_rate === null && !stats.recent ? el("span", { class: "muted v2-atlas-nostats" }, "暂无实测数据") : null
    ),
    el("div", { class: "v2-atlas-hover", dataset: { role: "atlas-actions" } },
      LOCKABLE_KINDS[item.__kind] ? el("button", { type: "button", class: "btn btn-sm btn-primary", onclick: () => { void lockResource(item, state, ctx); } }, "锁入当前世界观") : null,
      el("button", { type: "button", class: "btn btn-sm", onclick: () => openSimilar(item, state) }, "找相似"),
      item.__kind === "styles" ? el("button", { type: "button", class: "btn btn-sm", "aria-pressed": String(state.compare.includes(code)), onclick: () => toggleCompare(item, state) }, state.compare.includes(code) ? "已加入对比" : "加入对比") : null
    )
  );
  return card;
}
function compareBadge(state) {
  const node = document.querySelector("[data-role=compare-count]");
  if (node) { node.textContent = `对比 ${state.compare.length}/${COMPARE_LIMIT}`; node.disabled = state.compare.length < 2; }
}
function toggleCompare(item, state) {
  const code = resourceCode(item);
  const index = state.compare.indexOf(code);
  if (index >= 0) { state.compare.splice(index, 1); toast("已移出对比"); }
  else if (state.compare.length >= COMPARE_LIMIT) return toast(`对比最多 ${COMPARE_LIMIT} 项`);
  else state.compare.push(code);
  compareBadge(state);
  state.compare.includes(code) ? toast(`已加入对比（${state.compare.length}/${COMPARE_LIMIT}）`) : null;
  const card = document.querySelector(`.v2-atlas-card[data-resource="${CSS.escape(code)}"] button[aria-pressed]`);
  if (card) { card.setAttribute("aria-pressed", String(state.compare.includes(code))); card.textContent = state.compare.includes(code) ? "已加入对比" : "加入对比"; }
}
function goCompare(ctx, state) {
  if (state.compare.length < 2) return toast(`对比需要 2–${COMPARE_LIMIT} 个画风`);
  ctx.go("compare", { seriesId: state.target?.id || "", styleIds: [...state.compare] });
}
async function lockResource(item, state, ctx) {
  const code = resourceCode(item);
  const patch = lockPatch(item.__kind, code);
  if (!patch) return toast(`${code} 不是世界观锁字段（仅画风、主题色可锁入）`);
  const target = state.target || await resolveLockTarget();
  if (!target) return toast("还没有世界观，请先在 worldview 工作台创建");
  try {
    await v2Api.request("PATCH", `/api/zmf/series/${encodeURIComponent(target.id)}`, patch.body);
    document.dispatchEvent(new CustomEvent("zmf:atlas-lock", { detail: { ...patch.body, series_id: target.id } }));
    toast(`${code} 已锁入世界观「${target.name}」`);
    ctx.go("world", { seriesId: target.id });
  } catch (error) { toast(`锁入失败：${error.message}`); }
}
function openSimilar(item, state) {
  const code = resourceCode(item);
  const similar = similarStyles(item, state.items, 12);
  const body = el("div", { class: "v2-atlas-similar-grid" },
    ...similar.map((peer) => el("article", { class: "card v2-atlas-similar" },
      el("img", { src: imageOf(peer), alt: resourceName(peer), loading: "lazy" }),
      el("div", { class: "mono muted" }, resourceCode(peer)), el("strong", null, resourceName(peer)),
      el("p", { class: "muted" }, resourceTraits(peer).join(" · ").slice(0, 80)))));
  showModal(`${code} · 找相似（traits 分词 + 标签 Jaccard，前 12）`, similar.length ? body : el("div", { class: "v2-empty" }, "没有非零相似度结果"), [el("button", { type: "button", class: "btn", onclick: closeModal }, "关闭")]);
}

// --- 目录三分页：legacy / v3 / 参考库 ---------------------------------------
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
  host.appendChild(el("div", { class: "v2-loading" }, "正在读取 legacy 七轨…"));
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
    el("p", { class: "muted" }, "legacy 七轨只读（GET /api/zmf/legacy/{track}）；卡片只显示 card_id、track、source_version。"),
    ...groups.map((group) => el("div", { class: "v2-stack", dataset: { legacyTrack: group.track } },
      el("div", { class: "row" },
        el("strong", null, group.label),
        el("span", { class: "badge mono" }, group.track),
        el("span", { class: "badge" }, `${group.items.length} 张`),
        group.error ? el("span", { class: "badge badge-warn" }, group.error) : null
      ),
      group.items.length
        ? el("div", { class: "v2-atlas-masonry", dataset: { role: "legacy-grid", track: group.track } },
          ...group.items.map((row) => el("article", { class: "card v2-atlas-card", dataset: { legacyCard: row.card_id } },
            stillsUrl(row.still) ? el("div", { class: "v2-atlas-figure" }, el("img", { class: "v2-art", src: stillsUrl(row.still), alt: row.name || row.card_id, loading: "lazy", decoding: "async" })) : null,
            el("div", { class: "v2-atlas-meta" },
              el("span", { class: "mono muted v2-atlas-code" }, row.card_id),
              row.name ? el("strong", { class: "v2-atlas-name" }, row.name) : null,
              row.traits ? el("span", { class: "muted v2-atlas-traits", title: row.traits }, row.traits.slice(0, 90)) : null,
              el("div", { class: "row" },
                el("span", { class: "badge" }, row.track),
                el("span", { class: "muted" }, `source_version ${row.source_version || "—"}`))))))
        : el("div", { class: "v2-empty" }, group.error ? "该轨读取失败" : "该轨暂无卡片")
    ))
  );
  return groups;
}

function v3CardNode(row) {
  const rate = row.motion_pass_rate === null ? "—" : `${Math.round(row.motion_pass_rate * 100)}%`;
  return el("article", { class: "card v2-atlas-card", dataset: { v3Card: row.card_id, track: row.track } },
    stillsUrl(row.still) ? el("div", { class: "v2-atlas-figure" }, el("img", { class: "v2-art", src: stillsUrl(row.still), alt: row.generation_name || row.card_id, loading: "lazy", decoding: "async" })) : null,
    el("div", { class: "v2-atlas-meta" },
      el("span", { class: "mono muted v2-atlas-code" }, row.card_id),
      el("strong", { class: "v2-atlas-name" }, row.generation_name || row.card_id),
      el("div", { class: "row" },
        el("span", { class: "badge" }, row.status || "无 status"),
        el("span", { class: "badge" }, `origin ${row.origin || "—"}`),
        el("span", { class: "badge" }, `入选 ${row.selected_n ?? 0}/${row.total_n ?? 0}`),
        el("span", { class: "badge" }, `motion ${rate}`)
      )
    ),
    el("div", { class: "row" },
      el("button", { type: "button", class: "btn btn-sm", dataset: { role: "v3-detail", card: row.card_id }, onclick: () => openV3Detail(row) }, "payload / 映射"))
  );
}

function openV3Detail(row) {
  const payload = payloadRows(row);
  const body = el("div", { class: "v2-stack" },
    el("div", { class: "row" },
      el("span", { class: "badge" }, row.status || "无 status"),
      el("span", { class: "badge" }, row.track),
      el("span", { class: "muted" }, `入选 ${row.selected_n ?? 0}/${row.total_n ?? 0}`)),
    el("div", { class: "v2-stack" },
      el("strong", null, "payload"),
      payload.length
        ? el("div", { class: "v2-stack" }, ...payload.map((entry) => el("div", { class: "row" },
          el("span", { class: "mono muted" }, entry.key), el("span", null, entry.value))))
        : el("div", { class: "v2-empty" }, "服务端未下发 payload")),
    el("div", { class: "v2-stack" },
      el("strong", null, "zmf_catalog_map 来源行"),
      row.map.length
        ? el("div", { class: "v2-stack" }, ...row.map.map((entry) => el("div", { class: "row" },
          el("span", { class: "mono" }, entry.legacy_card_id),
          el("span", { class: "badge" }, entry.action || "—"),
          el("span", { class: "muted" }, entry.reason || "—"))))
        : el("div", { class: "v2-empty" }, "服务端未下发映射行（zmf_catalog_map 目前没有 HTTP 只读接口）"))
  );
  showModal(`${row.card_id} · ${row.track}`, body, [el("button", { type: "button", class: "btn", onclick: closeModal }, "关闭")]);
}

export async function renderV3Tab(host, request = zmfGet) {
  clear(host);
  host.appendChild(el("div", { class: "v2-loading" }, "正在读取 v3 六轨…"));
  let review = null;
  let reviewError = "";
  try {
    review = await loadStyleReview(request);
  } catch (error) {
    reviewError = error?.message || String(error);
  }
  // 其余五轨走统一只读接口；失败只影响该轨，不伪造数据。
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
  const groups = v3Groups([...(review?.items || []), ...otherItems]);
  const panels = [];
  const blocks = groups.map((group) => {
    const children = [
      el("div", { class: "row" },
        el("strong", null, group.label),
        el("span", { class: "badge mono" }, group.track),
        el("span", { class: "badge" }, `${group.items.length} 张`)),
    ];
    if (group.items.length) {
      children.push(el("div", { class: "v2-atlas-masonry", dataset: { role: "v3-grid", track: group.track } }, ...group.items.map((row) => v3CardNode(row))));
    } else {
      children.push(el("div", { class: "v2-empty" }, group.track === "style" ? "风格轨暂无卡片" : "该轨暂无卡片"));
    }
    if (group.track === "style" && !reviewError) {
      const panel = el("div", { class: "v2-stack", dataset: { role: "style-review" } });
      children.push(panel);
      panels.push([panel, review?.items || []]);
    }
    return el("div", { class: "v2-stack", dataset: { v3Track: group.track } }, ...children);
  });
  clear(host);
  const head = [
    el("p", { class: "muted" }, "v3 六轨只读：风格轨读 GET /api/zmf/styles/review，其余五轨读 GET /api/zmf/catalog/{track}。"),
  ];
  if (reviewError) head.push(el("div", { class: "card v2-error", role: "alert" }, `风格轨读取失败：${reviewError}`));
  for (const failure of otherErrors) head.push(el("div", { class: "badge badge-warn" }, `${failure.track}：${failure.__trackError}`));
  host.append(...head, ...blocks);
  for (const [panel, items] of panels) {
    renderReviewPanel(panel, items, { request, onRefresh: () => { void renderV3Tab(host, request); } });
  }
  return groups;
}

export async function renderReferenceTab(host, request = resourceGet) {
  clear(host);
  host.appendChild(el("div", { class: "v2-loading" }, "正在读取参考库…"));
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
    el("p", { class: "muted" }, `参考库只读：条目取自 GET /api/zmf/reference/{${REFERENCE_KINDS.join(",")}}，全部标注「${REFERENCE_BADGE}」，无任何写操作；参考库数据没有预览图。`),
    ...errors.map((line) => el("span", { class: "badge badge-warn" }, line)),
    items.length
      ? el("div", { class: "v2-atlas-masonry", dataset: { role: "reference-grid" } }, ...items.map((item) => el("article", { class: "card v2-atlas-card", dataset: { referenceCard: item.card_id, kind: item.kind } },
        el("div", { class: "v2-atlas-meta" },
          el("span", { class: "badge badge-warn" }, REFERENCE_BADGE),
          el("span", { class: "mono muted v2-atlas-code" }, item.card_id || "未编号"),
          el("strong", { class: "v2-atlas-name" }, item.name || item.card_id),
          el("span", { class: "muted v2-atlas-traits" }, item.traits.join(" · ").slice(0, 120) || "—")))))
      : el("div", { class: "v2-empty" }, "参考库暂无条目")
  );
  return items;
}

// 复核视图：左右并排 traits_before / traits_after；状态只能由点击写入。
export function renderReviewPanel(host, items, options = {}) {
  const request = options.request || zmfGet;
  const onRefresh = typeof options.onRefresh === "function" ? options.onRefresh : null;
  clear(host);
  host.append(
    el("div", { class: "row" },
      el("strong", null, "复核视图"),
      el("span", { class: "muted" }, "按服务端顺序；reason 去空白后少于 4 个字时按钮禁用且不发请求")),
    ...(items.length
      ? items.map((item) => reviewNode(item, request, onRefresh))
      : [el("div", { class: "v2-empty" }, "没有可复核的风格卡")])
  );
  return host;
}

function reviewLogLine(log) {
  if (!log || typeof log !== "object") return String(log ?? "");
  const from = log.from_status ?? log.fromStatus ?? "";
  const to = log.to_status ?? log.toStatus ?? "";
  const reason = log.reason ?? "";
  const at = log.created_at ?? log.createdAt ?? "";
  return [from && to ? `${from} → ${to}` : (to || from), reason, at].filter(Boolean).join(" · ") || JSON.stringify(log);
}

function reviewNode(item, request, onRefresh) {
  const card = reviewCard(item);
  const feedback = el("span", { class: "muted", dataset: { role: "review-feedback" }, "aria-live": "polite" });
  const reason = el("input", { class: "input", placeholder: `reason（去空白后 ≥ ${REVIEW_MIN_REASON} 字）`, "aria-label": `复核原因 ${card.id}`, dataset: { role: "review-reason", card: card.id } });
  const buttons = ["production", "probe"].map((status) => {
    const button = el("button", { type: "button", class: `btn btn-sm${status === "production" ? " btn-primary" : ""}`, dataset: { role: `review-status-${status}`, card: card.id } }, `设为 ${status}`);
    button.disabled = true; // 未填满 4 个字前不可点，也不会发请求
    button.addEventListener("click", async () => {
      if (!reasonValid(reason.value)) return;
      button.disabled = true;
      try {
        const result = await submitStyleStatus(request, card.id, status, reason.value);
        if (!result.sent) return;
        feedback.textContent = `${card.id} → ${status}`;
        toast(`${card.id} 已设为 ${status}`);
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
  return el("article", { class: "card v2-atlas-card", dataset: { reviewCard: card.id } },
    el("div", { class: "v2-atlas-meta" },
      el("span", { class: "badge" }, card.status || "无 status"),
      el("span", { class: "mono muted v2-atlas-code" }, card.id),
      el("strong", { class: "v2-atlas-name" }, card.generation_name || card.id),
      el("span", { class: "muted" }, `sources ${card.sources} · 入选 ${card.selected_n}/${card.total_n}`),
      card.blockers.length ? el("span", { class: "badge badge-warn" }, card.blockers.join(" / ")) : null),
    el("div", { class: "v2-two-col" },
      el("div", { class: "v2-stack" }, el("strong", null, "traits_before"), el("p", { class: "muted" }, card.traits_before || "—")),
      el("div", { class: "v2-stack" }, el("strong", null, "traits_after"), el("p", { class: "muted" }, card.traits_after || "—"))),
    el("div", { class: "v2-stack" },
      el("div", null, el("strong", null, "style_avoid"), el("p", { class: "muted" }, card.style_avoid.join(" · ") || "—")),
      el("div", null, el("strong", null, "curation_notes"), el("p", { class: "muted" }, card.curation_notes.join(" · ") || "—")),
      el("div", null, el("strong", null, "logs · 最近 5 条"),
        el("div", { class: "v2-stack" }, ...card.logs.map((log) => el("span", { class: "muted mono" }, reviewLogLine(log)))))),
    el("div", { class: "row", dataset: { role: "review-actions" } }, reason, ...buttons, feedback)
  );
}

export async function openWorldDice(ctx) {
  const modal = showModal("世界观骰子", el("div", { class: "v2-loading" }, "正在准备本地资源…"), []);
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
  } }, "保存为 series 草稿");
  body.replaceChildren(
    el("p", { class: "muted" }, "每次随机 ZM-* 画风、C-37–C-42 灯锁与场景族；可逐项锁定。只产出 series 草稿，不出图。"),
    el("div", { class: "row v2-dice-actions" }, rollButton, saveButton),
    result
  );
  function paint() {
    clear(result);
    if (!state.roll) return result.appendChild(el("div", { class: "v2-empty" }, "点击「抽一次」生成组合；只产出草稿，不出图。"));
    result.appendChild(buildRecipeThumbnail({ style: state.roll.style, light: state.roll.light, sceneFamily: state.roll.scene_family }, { styles }, "世界观组合"));
    result.appendChild(el("div", { class: "row v2-dice-locks" }, ...[["style", "ZM 画风", state.roll.style], ["light", "灯锁", state.roll.light], ["sceneFamily", "场景族", state.roll.scene_family]].map(([key, label, value]) => el("button", {
      type: "button", class: "btn btn-sm" + (state.locks[key] ? " btn-primary" : ""), "aria-pressed": String(Boolean(state.locks[key])),
      onclick: () => {
        if (!value) return toast(`当前没有可锁定的${label}`);
        state.locks = toggleDiceLock(state.locks, key, value);
        state.roll = rollWorldDice({ styles, locks: state.locks });
        paint();
      },
    }, `${state.locks[key] ? "已锁定" : "锁定"} ${label} · ${value || "无"}`))));
    result.appendChild(el("p", { class: "muted" }, `画风仅从 ZM-* 编号中抽取（共 ${styles.filter((style) => resourceCode(style).startsWith("ZM-")).length} 个）；灯锁限定 ${ZM_LIGHT_LOCKS[0]}–${ZM_LIGHT_LOCKS.at(-1)}。`));
  }
  paint();
  return modal;
}

export function openCreateDialog(ctx) {
  const body = el("div", { class: "v2-stack" },
    el("p", { class: "muted" }, "画风与图型走带违规词检查和 ZM-U 编号的编辑器；主题色只存本机。"),
    el("button", { type: "button", class: "btn", onclick: () => { closeModal(); openStyleEditorModal({}, () => { catalogCache.delete("styles"); ctx.go("atlas", { tab: "styles" }); }); } }, "新建画风 ZM-U-S-xxx"),
    el("button", { type: "button", class: "btn", onclick: () => { closeModal(); openLayoutEditorModal({}, () => { catalogCache.delete("layouts"); ctx.go("atlas", { tab: "layouts" }); }); } }, "新建图型 ZM-U-L-xxx"),
    el("button", { type: "button", class: "btn", onclick: () => { closeModal(); openLocalColorDialog(ctx); } }, "新建主题色 ZM-U-C-xxx")
  );
  showModal("新建本地资源", body, [el("button", { type: "button", class: "btn", onclick: closeModal }, "关闭")]);
}
export function openLocalColorDialog(ctx) {
  const name = el("input", { class: "input", placeholder: "主题色名称", "aria-label": "主题色名称", required: true });
  const hex = el("input", { class: "input", value: "#405b59", placeholder: "主题色 HEX", "aria-label": "主题色 HEX", required: true, maxlength: "9", pattern: "^#[0-9a-fA-F]{3,8}$" });
  const code = el("span", { class: "badge mono" }, `编号 ${nextLocalNumber(readLocalColors(), "colors")}`);
  const save = el("button", { type: "button", class: "btn btn-primary", onclick: () => {
    const color = hex.value.trim();
    if (!/^#[0-9a-fA-F]{3,8}$/.test(color)) return toast("主题色必须是 HEX，例如 #405b59");
    if (!name.value.trim()) return toast("请填写主题色名称");
    const number = nextLocalNumber(readLocalColors(), "colors");
    writeLocalColors([...readLocalColors(), { id: number, name: name.value.trim(), name_zh: name.value.trim(), name_en: name.value.trim(), hex: color, category: "mine", category_zh: "我的主题色" }]);
    closeModal(); toast(`已保存 ${number}`); ctx.go("atlas", { tab: "colors", q: number });
  } }, "保存主题色");
  showModal("新建本机主题色 · 不与官方编号冲突", el("div", { class: "v2-stack" }, name, hex, code), [el("button", { type: "button", class: "btn", onclick: closeModal }, "取消"), save]);
}

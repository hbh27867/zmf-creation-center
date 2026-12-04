import { el } from "../api.js";
import { t } from "../zmf-labels.js";
import { v2Api } from "../v2-api.js";

// 抽卡 / 看图 / 卡池 三页。
// 规则（与全站一致）：文案一律走 t()；每页 .btn-primary ≤ 1；不出现任何内部
// 技术编号（目录模式、配方、模板、批次前缀等一律不进界面）。
// 纯渲染函数接收 state，便于在不装 jsdom 的测试里直接断言；render* 三个
// 导出负责取数后调用它们，供 app.js 的 VIEWS 表使用。

export const GACHA_NAV = [
  { id: "gacha", ico: "抽", label: t("抽卡") },
  { id: "look", ico: "看", label: t("看图") },
  { id: "pool", ico: "池", label: t("卡池") },
];

// splitCards 把卡按「看过 / 没看过」分开。没看过的在卡池里保持模糊，
// 这样翻卡池时不会被已经看过的内容剧透。
export function splitCards(cards = []) {
  const shown = [];
  const hidden = [];
  for (const card of Array.isArray(cards) ? cards : []) {
    if (card && card.viewed) shown.push(card);
    else hidden.push(card);
  }
  return { shown, hidden };
}

// sourceLine 取这张卡的来源渲染行，只读展示，不提供编辑入口。
export function sourceLine(card) {
  if (!card) return "";
  return String(card.render_line || card.prompt_compiled || "").trim();
}

export function poolSummary(cards = []) {
  const { shown, hidden } = splitCards(cards);
  return {
    total: shown.length + hidden.length,
    shown: shown.length,
    hidden: hidden.length,
    text: t("共 {n} 张，看过 {m} 张")
      .replace("{n}", String(shown.length + hidden.length))
      .replace("{m}", String(shown.length)),
  };
}

function pageHead(title, sub) {
  const head = el("header", { class: "v2-page-head" },
    el("h1", { class: "v2-page-title" }, title),
    el("p", { class: "v2-page-sub" }, sub),
  );
  return head;
}

function emptyBox(title, hint) {
  return el("div", { class: "v2-empty" },
    el("p", { class: "v2-empty-title" }, title),
    el("p", { class: "v2-empty-hint" }, hint),
  );
}

function cardTile(card, options = {}) {
  const blurred = Boolean(options.blurred);
  const tile = el("article", {
    class: blurred ? "gacha-card is-blurred" : "gacha-card",
    "data-card-id": String(card?.card_id || ""),
  });
  if (blurred) {
    tile.appendChild(el("div", { class: "gacha-card-cover" }, t("点开看看")));
    return tile;
  }
  const line = sourceLine(card);
  if (line) tile.appendChild(el("p", { class: "gacha-card-line" }, line));
  tile.appendChild(el("p", { class: "gacha-card-meta" },
    String(card?.series_name || t("未分系列")) + " · " + String(card?.shot || t("未知景别"))));
  return tile;
}

// 抽卡页：一屏只做一件事——抽一批。
export function renderGacha(state = {}) {
  const cards = Array.isArray(state.cards) ? state.cards : [];
  const body = cards.length === 0
    ? emptyBox(t("还没有卡"), t("先抽一批，看看有没有喜欢的"))
    : el("div", { class: "gacha-grid" }, cards.map((card) => cardTile(card)));
  return el("section", { class: "v2-page gacha-page" },
    pageHead(t("抽卡"), t("一次抽一批，喜欢就留下")),
    body,
    el("div", { class: "v2-page-actions" },
      el("button", { class: "btn-primary", type: "button" }, t("抽一批"))),
  );
}

// 看图页：大图 + 来源行（只读）+ 一个主按钮。
export function renderLook(state = {}) {
  const card = state.card || null;
  const section = el("section", { class: "v2-page gacha-look" },
    pageHead(t("看图"), t("看清楚再决定")),
  );
  if (!card) {
    section.appendChild(emptyBox(t("还没有选中的图"), t("从卡池里点一张进来看")));
    return section;
  }
  section.appendChild(el("div", { class: "gacha-stage" },
    el("div", { class: "gacha-stage-frame", "data-card-id": String(card.card_id || "") }),
  ));
  const line = sourceLine(card);
  if (line) {
    section.appendChild(el("div", { class: "gacha-source" },
      el("p", { class: "gacha-source-title" }, t("这张的来源")),
      el("p", { class: "gacha-source-line" }, line),
      el("p", { class: "gacha-source-note" }, t("只读，不能改")),
    ));
  }
  section.appendChild(el("div", { class: "v2-page-actions" },
    el("button", { class: "btn-primary", type: "button" }, t("喜欢，收进卡池"))));
  return section;
}

// 卡池页：看过的正常显示，没看过的模糊。
export function renderPool(state = {}) {
  const cards = Array.isArray(state.cards) ? state.cards : [];
  const summary = poolSummary(cards);
  const section = el("section", { class: "v2-page gacha-pool" },
    pageHead(t("卡池"), summary.text),
  );
  if (cards.length === 0) {
    section.appendChild(emptyBox(t("卡池还是空的"), t("喜欢过的图会出现在这里")));
    return section;
  }
  const { shown, hidden } = splitCards(cards);
  section.appendChild(el("div", { class: "gacha-grid" },
    shown.map((card) => cardTile(card)),
    hidden.map((card) => cardTile(card, { blurred: true })),
  ));
  section.appendChild(el("div", { class: "v2-page-actions" },
    el("button", { class: "btn-primary", type: "button" }, t("抽一批"))));
  return section;
}

// ---- 取数包装（app.js 的 VIEWS 用） -------------------------------------

async function safeCards() {
  try {
    const payload = await v2Api.request("GET", "/api/zmf/pool/cards");
    return Array.isArray(payload?.items) ? payload.items : [];
  } catch {
    return [];
  }
}

export async function renderGachaPage() {
  return renderGacha({ cards: await safeCards() });
}

export async function renderLookPage(params = {}) {
  const cards = await safeCards();
  const wanted = String(params?.card_id || "");
  const card = cards.find((item) => String(item.card_id) === wanted) || cards[0] || null;
  return renderLook({ card });
}

export async function renderPoolPage() {
  return renderPool({ cards: await safeCards() });
}

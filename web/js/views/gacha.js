import { api, el } from "../api.js";
import { t } from "../zmf-labels.js";
import { v2Api } from "../v2-api.js";
import { detectArcGPU } from "../arc-detect.js";

// 抽卡 / 看图 / 卡池 三页。
// 规则（与全站一致）：文案一律走 t()；每页 .btn-primary ≤ 1；不出现任何内部
// 技术编号（目录模式、配方、模板、批次前缀等一律不进界面）。
// 纯渲染函数接收 state，便于在不装 jsdom 的测试里直接断言；render* 三个
// 导出负责取数后调用它们，供 app.js 的 VIEWS 表使用。

export const GACHA_NAV = [
  { id: "gacha", ico: "抽", label: t("nav_gacha_draw") },
  { id: "look", ico: "看", label: t("nav_gacha_review") },
  { id: "pool", ico: "池", label: t("nav_gacha_pool") },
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

// ---- P8 任务八 / 任务九：抽卡按钮行为 -----------------------------------

// arcDetected 是模块级变量：页面初始化时问一次 WebGL，之后点击直接读。
let arcDetected = false;
const ARC_ACK_KEY = "zmf-arc-hw-accel-ack";

export function setArcDetected(value) { arcDetected = Boolean(value); return arcDetected; }
export function getArcDetected() { return arcDetected; }

// initArcDetection 问一次显卡。任何异常都按「不是 Arc」处理。
export async function initArcDetection(detect = detectArcGPU) {
  try {
    arcDetected = Boolean(await detect());
  } catch {
    arcDetected = false;
  }
  return arcDetected;
}

function acked(storage) {
  try {
    return Boolean(storage && storage.getItem(ARC_ACK_KEY) === "1");
  } catch {
    return false;
  }
}

function rememberAck(storage) {
  try {
    if (storage) storage.setItem(ARC_ACK_KEY, "1");
  } catch {
    /* 会话存储不可用时只影响「不再打扰」，不影响出图 */
  }
}

// defaultClient 直连本地接口：抽卡这几条路由不在 v2-api 的真实模式白名单里。
const defaultClient = {
  request: (method, path, body) => api(method, path, body),
};

// bindDrawActions 把「开始抽卡」接到规划接口上：Arc 未确认时先出页内横幅，
// 确认之后才发请求；已确认或不是 Arc 时直接发。
export function bindDrawActions(page, options = {}) {
  const client = options.client || defaultClient;
  const storage = options.storage || globalThis.sessionStorage;
  const button = page && typeof page.querySelector === "function" ? page.querySelector(".btn-primary") : null;
  if (!button || typeof button.addEventListener !== "function") return () => {};

  const send = () => {
    // 反馈不能省：没有成功/失败提示时，点按钮在界面上就像什么都没发生。
    const label = button.textContent;
    button.disabled = true;
    button.textContent = t("submitting");
    void client
      .request("POST", "/api/zmf/gacha/plan", {
        world_id: options.worldID || "w-rain",
        count: options.count || 5,
      })
      .then(() => {
        button.disabled = false;
        button.textContent = label;
        page.appendChild(el("p", { class: "gacha-draw-note" }, t("submitted")));
      })
      .catch((err) => {
        button.disabled = false;
        button.textContent = label;
        const detail = String((err && err.message) || err || "").trim();
        page.appendChild(
          el("p", { class: "gacha-draw-note gacha-draw-error" }, detail ? t("failed") + " · " + detail : t("failed")),
        );
      });
  };

  const onClick = () => {
    if (!arcDetected || acked(storage)) {
      send();
      return;
    }
    const ackButton = el("button", { class: "btn gacha-arc-ack", type: "button" }, t("arc_hw_accel_ack"));
    const banner = el("div", { class: "gacha-arc-banner" },
      el("p", { class: "gacha-arc-text" }, t("arc_hw_accel_warning")),
      ackButton,
    );
    ackButton.addEventListener("click", () => {
      rememberAck(storage);
      if (banner.parentNode && typeof banner.parentNode.removeChild === "function") {
        banner.parentNode.removeChild(banner);
      }
      send();
    });
    page.appendChild(banner);
  };

  button.addEventListener("click", onClick);
  return () => {
    if (typeof button.removeEventListener === "function") button.removeEventListener("click", onClick);
  };
}

// ---- 取数包装（app.js 的 VIEWS 用） -------------------------------------

async function safeCards() {
  try {
    const payload = await defaultClient.request("GET", "/api/zmf/pool/cards");
    return Array.isArray(payload?.cards) ? payload.cards : [];
  } catch {
    return [];
  }
}

// mount 把渲染好的节点挂到 app.js 传进来的容器里。app.js 的 VIEWS 约定是
// renderer(main, ctx, params)：渲染函数必须自己往 main 里 append，只 return 节点
// 会让页面一片空白。
function mount(root, node) {
  if (root && typeof root.appendChild === "function") root.appendChild(node);
  return node;
}

export async function renderGachaPage(root, ctx, params = {}) {
  const node = renderGacha({ cards: await safeCards() });
  await initArcDetection(params?.detect);
  bindDrawActions(node, {
    client: params?.client,
    storage: params?.storage,
    worldID: params?.worldID,
    count: params?.count,
  });
  await applyStartupPreflight(node, params);
  return mount(root, node);
}

// applyStartupPreflight 读本次启动的预检结果。block 时不退出页面：只把「开始抽卡」
// 置灰，并在下方显示中文原因与「重新检测」按钮；重新检测走 P0 的实时预检。
export async function applyStartupPreflight(page, params = {}) {
  const client = params?.client || defaultClient;
  let result = null;
  try {
    result = await client.request("GET", "/api/zmf/nightrun/preflight/startup-result");
  } catch {
    return;
  }
  if (!result || result.result !== "block") return;
  const button = page.querySelector(".btn-primary");
  if (button) button.disabled = true;

  const reason = el("p", { class: "gacha-preflight-reason" }, String(result.reason || t("出图环境还没准备好")));
  const retry = el("button", { class: "btn gacha-preflight-retry", type: "button" }, t("重新检测"));
  const block = el("div", { class: "gacha-preflight-block" }, reason, retry);
  retry.addEventListener("click", async () => {
    try {
      await client.request("GET", "/api/zmf/nightrun/preflight");
    } catch {
      /* 实时预检失败时保持当前提示 */
    }
    let again = null;
    try {
      again = await client.request("GET", "/api/zmf/nightrun/preflight/startup-result");
    } catch {
      again = null;
    }
    if (again && again.result !== "block") {
      if (button) button.disabled = false;
      if (block.parentNode && typeof block.parentNode.removeChild === "function") {
        block.parentNode.removeChild(block);
      }
      return;
    }
    reason.textContent = String(again?.reason || result.reason || t("出图环境还没准备好"));
  });
  page.appendChild(block);
}

export async function renderLookPage(root, ctx, params = {}) {
  const cards = await safeCards();
  const wanted = String(params?.card_id || "");
  const card = cards.find((item) => String(item.card_id) === wanted) || cards[0] || null;
  return mount(root, renderLook({ card }));
}

export async function renderPoolPage(root, ctx, params = {}) {
  return mount(root, renderPool({ cards: await safeCards() }));
}

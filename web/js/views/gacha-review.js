import { api, el } from "../api.js";
import { t } from "../zmf-labels.js";

// defaultClient 直连本地接口：审图这几条路由不在 v2-api 的真实模式白名单里，
// 走 v2Api 会被判「真实后端当前接口不支持」。
const defaultClient = {
  request: (method, path, body) => api(method, path, body),
};

// 审图页（P7-B 新建的页面，不是 P6 三页改名）。
//
// 规则与全站一致：文案一律走 t()；每页 .btn-primary ≤ 1；界面不出现任何内部
// 技术编号。判定的唯一出口是 /api/zmf/review/judge——喜欢、不要、跳过都走它，
// 页面自己不写卡池，收藏与建卡只由后端在 judge 里完成。
//
// 页面状态机很小：进入页面开一次会话，逐张判定，退格撤回上一张（图回到队头），
// 审完或退出时结束会话，用统计显示「这批喜欢了 N 张，卡池现在 M 张」。

export const REVIEW_SOURCE_HISTORY = "history_406";
export const REVIEW_SOURCE_BATCH = "batch";

// GACHA_REVIEW_NAV 是审图页的顶层导航入口。P7 交付时这一页只能由模块入口
// renderReviewPage 进入；P8 把它接进主导航的非折叠区。
export const GACHA_REVIEW_NAV = [
  { id: "gacha-review", ico: "审", label: t("nav_gacha_judge") },
];

// 三个判定与按钮文案的映射。键是后端 verdict，值走词典。
export const REVIEW_ACTIONS = [
  { verdict: "like", label: t("喜欢"), primary: true },
  { verdict: "reject", label: t("不要"), primary: false },
  { verdict: "skip", label: t("跳过"), primary: false },
];

function pageHead(title, sub) {
  return el("header", { class: "v2-page-head" },
    el("h1", { class: "v2-page-title" }, title),
    el("p", { class: "v2-page-sub" }, sub),
  );
}

function emptyBox(title, hint) {
  return el("div", { class: "v2-empty" },
    el("p", { class: "v2-empty-title" }, title),
    el("p", { class: "v2-empty-hint" }, hint),
  );
}

// summaryLine 是审完后那一句：「这批喜欢了 N 张，卡池现在 M 张」。
export function summaryLine(summary = null) {
  if (!summary) return "";
  const liked = Number(summary.liked || 0);
  const active = Number(summary.active_cards || 0);
  return t("这批喜欢了 {n} 张，卡池现在 {m} 张")
    .replace("{n}", String(liked))
    .replace("{m}", String(active));
}

// progressLine 只显示还剩几张，不显示 like_rate 之类的比率，避免把审图变成
// 看数字。
export function progressLine(state = {}) {
  const left = Array.isArray(state.queue) ? state.queue.length : 0;
  return left === 0 ? t("这一批审完了") : t("还剩 {n} 张").replace("{n}", String(left));
}

// renderReview 是纯渲染：接收 state，返回节点，不取数、不绑定键盘。
export function renderReview(state = {}) {
  const queue = Array.isArray(state.queue) ? state.queue : [];
  const current = state.current || queue[0] || null;
  const section = el("section", { class: "v2-page gacha-review", "data-plain-view": "gacha-review" },
    pageHead(t("审图"), t("一张一张看，喜欢的才收进卡池")),
    el("p", { class: "gacha-review-progress" }, progressLine({ queue })),
  );

  if (!current) {
    section.appendChild(emptyBox(t("这一批审完了"), t("回到抽卡页再抽一批")));
    if (state.summary) {
      section.appendChild(el("p", { class: "gacha-review-summary" }, summaryLine(state.summary)));
    }
    return section;
  }

  section.appendChild(el("div", { class: "gacha-stage" },
    el("div", { class: "gacha-stage-frame", "data-image-id": String(current.image_id || "") }),
  ));
  const line = String(current.render_line || current.prompt_compiled || "").trim();
  if (line) {
    section.appendChild(el("div", { class: "gacha-source" },
      el("p", { class: "gacha-source-title" }, t("这张的来源")),
      el("p", { class: "gacha-source-line" }, line),
    ));
  }

  const actions = el("div", { class: "v2-page-actions gacha-review-actions" });
  for (const action of REVIEW_ACTIONS) {
    actions.appendChild(el("button", {
      class: action.primary ? "btn-primary" : "btn",
      type: "button",
      "data-verdict": action.verdict,
    }, action.label));
  }
  section.appendChild(actions);
  section.appendChild(el("p", { class: "gacha-review-hint" }, t("按退格撤回上一张")));
  return section;
}

// createReviewSession 是页面控制器：只发四个审图接口，不碰卡池写接口。
// client 默认是 v2Api，测试传入假 client 即可在无网络下断言调用序列。
export function createReviewSession(client = defaultClient) {
  let sessionId = "";
  let queue = [];
  let history = [];
  let summary = null;
  let ended = false;

  const call = (method, path, body) => client.request(method, path, body);

  return {
    get sessionId() { return sessionId; },
    get queue() { return queue.slice(); },
    get summary() { return summary; },
    get ended() { return ended; },
    current() { return queue[0] || null; },

    // start 开一次会话，并把这一批待审的图放进队列。
    async start({ source = REVIEW_SOURCE_HISTORY, plan_id = "", items = [] } = {}) {
      const payload = await call("POST", "/api/zmf/review/session/start", { source, plan_id });
      sessionId = String(payload?.session_id || "");
      queue = (Array.isArray(items) ? items : []).slice();
      history = [];
      summary = payload?.summary || null;
      ended = false;
      return sessionId;
    },

    // judge 判当前这张。喜欢/不要/跳过都走同一个接口。
    async judge(verdict) {
      const item = queue[0];
      if (!item) return null;
      const payload = await call("POST", "/api/zmf/review/judge", {
        session_id: sessionId,
        image_id: String(item.image_id || ""),
        task_id: String(item.task_id || ""),
        verdict,
      });
      queue.shift();
      history.push(item);
      if (payload?.summary) summary = payload.summary;
      return item;
    },

    // undo 撤回上一张，并把它放回队头，接着可以重新判。
    async undo() {
      const payload = await call("POST", "/api/zmf/review/undo", { session_id: sessionId });
      const item = history.pop();
      if (item) queue.unshift(item);
      if (payload?.summary) summary = payload.summary;
      return item || null;
    },

    // end 结束会话：后端把有效的喜欢入队提取并跑一次批量。
    async end() {
      const payload = await call("POST", "/api/zmf/review/session/end", { session_id: sessionId });
      summary = payload?.summary || summary;
      ended = true;
      return summary;
    },

    // refresh 取一次统计，用于中途显示卡池数量。
    async refresh() {
      const payload = await call("GET", `/api/zmf/review/session/${encodeURIComponent(sessionId)}/summary`);
      summary = payload || summary;
      return summary;
    },
  };
}

// bindReviewKeys 把退格接到撤回上。只处理退格，不抢其他按键。
export function bindReviewKeys(target, session) {
  if (!target || typeof target.addEventListener !== "function" || !session) return () => {};
  const handler = (event) => {
    const key = String(event?.key || "");
    if (key !== "Backspace") return;
    if (typeof event.preventDefault === "function") event.preventDefault();
    void session.undo();
  };
  target.addEventListener("keydown", handler);
  return () => {
    if (typeof target.removeEventListener === "function") target.removeEventListener("keydown", handler);
  };
}

// renderReviewPage 是 app.js 的页面入口：进入页面先开会话，再渲染。
export async function renderReviewPage(root, ctx, params = {}) {
  const session = createReviewSession(params?.client);
  const items = Array.isArray(params?.items) ? params.items : [];
  await session.start({ source: params?.source || REVIEW_SOURCE_HISTORY, plan_id: params?.plan_id || "", items });
  const node = renderReview({ queue: session.queue, current: session.current(), summary: session.summary });
  // app.js 的 VIEWS 约定是 renderer(main, ctx, params)：必须自己往 main 里 append，
  // 只 return 节点会让页面一片空白。
  if (root && typeof root.appendChild === "function") root.appendChild(node);
  return node;
}

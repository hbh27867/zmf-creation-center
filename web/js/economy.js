import { closeModal, el, showModal } from "./api.js";

/** Local-only formatting helper retained for provider cost displays. */
export function formatYuanMicros(micros, minDecimals = 2, maxDecimals = 4) {
  const n = Number(micros || 0);
  if (!Number.isFinite(n)) return "¥0.00";
  const neg = n < 0 ? "-" : "";
  const fixed = (Math.abs(n) / 1000000).toFixed(maxDecimals).replace(/0+$/, "");
  const [w, f = ""] = fixed.split(".");
  return `${neg}¥${w}.${f.padEnd(minDecimals, "0")}`;
}

/** Handle provider quota failures without linking to a website wallet. */
export function maybeHandleInsufficientCashError(err) {
  const code = String(err?.code || "").toLowerCase();
  const msg = String(err?.message || "");
  if (!["insufficient_cash", "insufficient_quota", "quota_exceeded"].includes(code)
    && !/余额不足|额度不足|quota|insufficient/i.test(msg)) {
    return false;
  }
  showModal("Provider 额度不足",
    el("div", { class: "col", style: { gap: "10px" } },
      el("p", { style: { margin: 0, lineHeight: "1.6" } }, "请配置自己的 API 或检查本地 provider 额度。"),
      el("p", { class: "muted", style: { margin: 0 } }, msg || "当前第三方接口未返回更详细的错误信息。")
    ),
    [el("button", { type: "button", class: "btn btn-primary", onClick: closeModal }, "知道了")]
  );
  return true;
}

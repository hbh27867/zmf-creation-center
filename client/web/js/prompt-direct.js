import { api } from "./api.js";

export async function compileDirectItems(items, shared = {}) {
  return Promise.all(items.map(async (item) => {
    const compiled = await api("POST", "/api/prompt", { ...shared, ...item });
    const prompt = String(compiled.result?.primary || "").trim();
    if (!prompt) throw new Error("本地提示词编译结果为空");
    return {
      theme: item.theme || item.subject || "",
      prompt,
      ratio: item.ratio || shared.ratio || "3:4",
      referenceImage: compiled.result?.referenceImage || "",
      refs: Array.isArray(item.refs) ? item.refs : undefined,
      refSpecs: Array.isArray(item.refSpecs) ? item.refSpecs : undefined,
      mode: "pure-image",
    };
  }));
}

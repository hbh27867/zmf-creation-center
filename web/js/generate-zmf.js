import { api } from "./api.js";

export const ZMF_GENERATE_PATH = "/api/zmf/generate";

export function buildZMFGenerateRequest(input = {}) {
  if (!input || typeof input !== "object" || Array.isArray(input)) {
    throw new Error("生成请求格式无效");
  }
  const items = Array.isArray(input.items) ? input.items : [];
  if (!items.length) throw new Error("请至少添加一个生成主题");
  const request = { ...input, generate: true };
  delete request.directPrompt;
  delete request.prompt;
  request.items = items.map((item) => {
    if (!item || typeof item !== "object" || Array.isArray(item)) {
      throw new Error("生成主题格式无效");
    }
    const clean = { ...item };
    delete clean.directPrompt;
    delete clean.prompt;
    return clean;
  });
  return request;
}

export function buildZMFPluginRequest(input = {}) {
  const request = { ...input };
  const source = request.input && typeof request.input === "object" ? request.input : {};
  const items = Array.isArray(request.items) && request.items.length ? request.items : [source];
  request.items = items.map((item) => {
    const clean = { ...item };
    if (!clean.theme) clean.theme = clean.prompt || clean.subject || "";
    return clean;
  });
  delete request.input;
  return buildZMFGenerateRequest({ ...request, mode: request.mode || "plugin" });
}

export function formatZMFError(err) {
  const data = err?.data || {};
  const code = err?.code || data.code;
  const message = data.message || data.error || err?.message || "生成失败";
  const field = data.field ? `；字段：${data.field}` : "";
  const sourceIds = Array.isArray(data.sourceIds) && data.sourceIds.length
    ? `；来源：${data.sourceIds.join("、")}`
    : "";
  return `${code ? `${code}：` : ""}${message}${field}${sourceIds}`;
}

export async function generateZMF(input, client = api) {
  const request = buildZMFGenerateRequest(input);
  const result = await client("POST", ZMF_GENERATE_PATH, request);
  const runId = String(result?.runId || result?.run?.id || "");
  if (!runId) throw new Error("生成接口未返回 runId");

  if (result.run && Array.isArray(result.images)) {
    return { ...result, taskId: result.taskId || "", runId, run: result.run, images: result.images };
  }

  try {
    const detail = await client("GET", `/api/works/${encodeURIComponent(runId)}`);
    const run = detail?.run;
    if (!run?.id) throw new Error("生成任务详情无效");
    return { ...result, taskId: result.taskId || "", runId, run, images: result.images || run.images || [] };
  } catch {
    return {
      ...result,
      taskId: result.taskId || "",
      runId,
      run: { id: runId, status: result.status || "queued", images: [] },
      images: [],
    };
  }
}

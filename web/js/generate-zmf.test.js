import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import {
  ZMF_GENERATE_PATH,
  buildZMFGenerateRequest,
  buildZMFPluginRequest,
  formatZMFError,
  generateZMF,
} from "./generate-zmf.js";

test("canonical request strips prompt bypass fields without mutating input", () => {
  const input = {
    mode: "single",
    directPrompt: true,
    prompt: "cached prompt",
    generate: false,
    items: [{ theme: "月下仙宫", prompt: "cached prompt", directPrompt: true, ratio: "16:9" }],
  };
  const request = buildZMFGenerateRequest(input);
  assert.equal(ZMF_GENERATE_PATH, "/api/zmf/generate");
  assert.equal(request.generate, true);
  assert.equal("directPrompt" in request, false);
  assert.equal("prompt" in request, false);
  assert.deepEqual(request.items, [{ theme: "月下仙宫", ratio: "16:9" }]);
  assert.equal(input.directPrompt, true);
  assert.equal(input.items[0].prompt, "cached prompt");
});

test("empty or malformed generation input is rejected before transport", () => {
  assert.throws(() => buildZMFGenerateRequest({ items: [] }), /至少添加/);
  assert.throws(() => buildZMFGenerateRequest({ items: [null] }), /主题格式/);
});

test("batch generation has no fixed item ceiling", () => {
  const items = Array.from({ length: 201 }, (_, index) => ({ theme: `主题 ${index + 1}` }));
  assert.equal(buildZMFGenerateRequest({ items }).items.length, 201);
});

test("plugin prompt input becomes a theme without retaining a bypass", () => {
  const request = buildZMFPluginRequest({
    directPrompt: true,
    galleryRefs: [{ kind: "styles", id: "FA-013" }],
    items: [{ prompt: "雨夜书店窗边打盹的橘猫" }],
  });
  assert.equal(request.mode, "plugin");
  assert.equal(request.generate, true);
  assert.equal("directPrompt" in request, false);
  assert.deepEqual(request.items, [{ theme: "雨夜书店窗边打盹的橘猫" }]);
  assert.deepEqual(request.galleryRefs, [{ kind: "styles", id: "FA-013" }]);
});

test("422 errors prefer structured validation messages and expose field and source ids", () => {
  const err = new Error("请求失败（422）");
  err.status = 422;
  err.code = "E_HERO_SUBJECT";
  err.data = { message: "主体字段无效", field: "hero_subject", sourceIds: ["ZMFA/s001"] };
  assert.equal(
    formatZMFError(err),
    "E_HERO_SUBJECT：主体字段无效；字段：hero_subject；来源：ZMFA/s001",
  );
});

test("generation uses only the canonical route and returns its run payload", async () => {
  const calls = [];
  const client = async (method, path, body) => {
    calls.push({ method, path, body });
    return {
      taskId: "task-1",
      runId: "run-1",
      status: "queued",
      run: { id: "run-1", images: [{ id: "img-1", status: "queued" }] },
      images: [{ id: "img-1", status: "queued" }],
    };
  };
  const result = await generateZMF({ items: [{ theme: "月下仙宫" }] }, client);
  assert.deepEqual(calls, [{
    method: "POST",
    path: "/api/zmf/generate",
    body: { items: [{ theme: "月下仙宫" }], generate: true },
  }]);
  assert.equal(result.runId, "run-1");
  assert.equal(result.images[0].id, "img-1");
});

test("minimal canonical response is resolved through the existing run detail API", async () => {
  const calls = [];
  const client = async (method, path) => {
    calls.push([method, path]);
    if (path === "/api/zmf/generate") return { taskId: "task-1", runId: "run-1", status: "queued" };
    return { run: { id: "run-1", images: [{ id: "img-1", status: "queued" }] } };
  };
  const result = await generateZMF({ items: [{ theme: "月下仙宫" }] }, client);
  assert.deepEqual(calls, [
    ["POST", "/api/zmf/generate"],
    ["GET", "/api/works/run-1"],
  ]);
  assert.equal(result.run.id, "run-1");
  assert.equal(result.images.length, 1);
});

test("accepted task remains tracked if the immediate detail read fails", async () => {
  const client = async (method, path) => {
    if (path === "/api/zmf/generate") return { taskId: "task-1", runId: "run-1", status: "queued" };
    throw new Error("detail unavailable");
  };
  const result = await generateZMF({ items: [{ theme: "月下仙宫" }] }, client);
  assert.equal(result.run.id, "run-1");
  assert.equal(result.run.status, "queued");
  assert.deepEqual(result.images, []);
});

test("plugin and chat adapters keep generation behind the unified contract", async () => {
  const dsh = await readFile(new URL("../dsh-host.html", import.meta.url), "utf8");
  assert.equal(dsh.includes("/api/generate"), false);
  assert.equal(dsh.includes("action: 'models.generate'"), true);
  assert.equal(dsh.includes("buildZMFPluginRequest"), true);

  const chat = await readFile(new URL("./views/chat.js", import.meta.url), "utf8");
  assert.equal(chat.includes("directPrompt: isDirect"), false);
  assert.equal(chat.includes('inputMode: isDirect ? "verbatim" : "skill"'), true);
});

test("palette reports structured generation failures without opening works", async () => {
  const source = await readFile(new URL("./palette.js", import.meta.url), "utf8");
  assert.equal(source.includes("toast(formatZMFError(e))"), true);
  assert.match(source, /catch \(e\) \{\s*toast\(formatZMFError\(e\)\);\s*\}/);
});

test("quick window blocks concurrent submit and preserves Tab focus navigation", async () => {
  const source = await readFile(new URL("./quick.js", import.meta.url), "utf8");
  assert.match(source, /if \(submitting\) return;/);
  assert.match(source, /submitting = true;\s*goBtn\.disabled = true;/);
  assert.match(source, /finally \{\s*submitting = false;\s*goBtn\.disabled = false;/);
  assert.equal(source.includes('e.key === "Tab"'), false);
  const html = await readFile(new URL("../quick.html", import.meta.url), "utf8");
  assert.equal(html.includes("<kbd>Tab</kbd> 换配方"), false);
  assert.equal(html.includes("<kbd>Tab</kbd> 切换焦点"), true);
});

test("palette serializes command execution and catches asynchronous failures", async () => {
  const source = await readFile(new URL("./palette.js", import.meta.url), "utf8");
  assert.match(source, /async function runRow\(row\)/);
  assert.match(source, /if \(actionRunning\)/);
  assert.match(source, /await row\.run\(\);/);
  assert.doesNotMatch(source, /^\s*row\.run\(\);$/m);
});

test("canvas guards each output node for the full submission lifetime", async () => {
  const source = await readFile(new URL("./views/canvas.js", import.meta.url), "utf8");
  assert.match(source, /const submittingNodeIds = new Set\(\);/);
  assert.match(source, /if \(submittingNodeIds\.has\(submissionKey\)\)/);
  assert.match(source, /submittingNodeIds\.add\(submissionKey\);/);
  assert.match(source, /finally \{\s*submittingNodeIds\.delete\(submissionKey\);\s*renderWorkspace\(\);/);
});

test("direct-mode UI copy describes unified compilation instead of a model bypass", async () => {
  const source = await readFile(new URL("./views/create.js", import.meta.url), "utf8");
  assert.equal(source.includes("原样直达生图模型"), false);
  assert.equal(source.includes("原始输入将统一经过 ZMF 校验与编译"), true);
});

test("series route stays registered instead of redirecting to single creation", async () => {
  const source = await readFile(new URL("./app.js", import.meta.url), "utf8");
  assert.equal(source.includes('import { renderSeries } from "./views/series.js"'), true);
  assert.equal(source.includes("series: renderSeries"), true);
  assert.equal(source.includes('{ id: "series",'), true);
  assert.equal(source.includes('if (view === "series")'), false);
});

test("all six browser generation entries avoid the legacy route and local prompt compiler", async () => {
  const files = [
    "quick.js",
    "palette.js",
    "views/create.js",
    "views/canvas.js",
    "views/article.js",
    "views/series.js",
  ];
  for (const file of files) {
    const source = await readFile(new URL(`./${file}`, import.meta.url), "utf8");
    assert.equal(source.includes("/api/generate"), false, `${file} still calls the legacy route`);
    assert.equal(source.includes("compileDirectItems"), false, `${file} still bypasses ZMF compilation`);
  }
});

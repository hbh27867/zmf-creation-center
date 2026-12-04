import assert from "node:assert/strict";
import test from "node:test";

// P8 任务九的自检：T-P8-28 / T-P8-29。
// 只桩 canvas 与 WebGL，不装 jsdom。

// installGL 装一份最小 WebGL 桩：context=false 表示拿不到上下文，
// extension=false 表示没有 WEBGL_debug_renderer_info。
function installGL(renderer, { context = true, extension = true } = {}) {
  globalThis.document = {
    createElement: () => ({
      getContext: () => {
        if (!context) return null;
        return {
          getExtension: () => (extension ? { UNMASKED_RENDERER_WEBGL: 0x9246 } : null),
          getParameter: () => renderer,
        };
      },
    }),
  };
}

const { detectArcGPU } = await import("./arc-detect.js");

// T-P8-28：getContext 返回 null → false，不抛异常。
test("TestArcDetectFalseWhenWebGLUnavailable：拿不到 WebGL 时返回 false 且不抛异常", async () => {
  installGL("", { context: false });
  let result;
  await assert.doesNotReject(async () => { result = await detectArcGPU(); });
  assert.equal(result, false);

  installGL("Intel(R) Arc(TM) B580 Graphics", { extension: false });
  await assert.doesNotReject(async () => { result = await detectArcGPU(); });
  assert.equal(result, false, "没有调试扩展时也必须返回 false");
});

// T-P8-29：Arc 渲染器 → true；NVIDIA → false。
test("TestArcDetectTrueOnArcRenderer：Arc 渲染器为 true，其它显卡为 false", async () => {
  installGL("Intel(R) Arc(TM) B580 Graphics");
  assert.equal(await detectArcGPU(), true);

  installGL("NVIDIA GeForce RTX 4070");
  assert.equal(await detectArcGPU(), false);
});

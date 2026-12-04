// P8 任务九（阻断项 B5）：Intel Arc 显卡检测。
//
// 12GB 的 Arc B580 上，浏览器硬件加速会和扩散模型抢显存。这里只在出图前问一次
// WebGL 渲染器字符串，任何异常一律返回 false：绝不 reject、绝不抛出，离屏 canvas
// 也不加入 DOM。

export async function detectArcGPU() {
  try {
    const canvas = document.createElement('canvas');
    const gl = canvas.getContext('webgl2') || canvas.getContext('webgl');
    if (!gl) return false;
    const ext = gl.getExtension('WEBGL_debug_renderer_info');
    if (!ext) return false;
    const renderer = gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) || '';
    return /intel.{0,12}arc/i.test(String(renderer));
  } catch (e) {
    return false;
  }
}

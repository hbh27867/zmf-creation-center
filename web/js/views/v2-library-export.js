// Platform export naming and a dependency-free stored ZIP writer.
export const PLATFORM_PRESETS = Object.freeze({
  douyin: Object.freeze({ label: "抖音", orientation: "9x16", width: 1080, height: 1920 }),
  weixin_channels: Object.freeze({ label: "视频号", orientation: "9x16", width: 1080, height: 1920 }),
  bilibili: Object.freeze({ label: "B站", orientation: "16x9", width: 1920, height: 1080 }),
  xiaohongshu: Object.freeze({ label: "小红书", orientation: "3x4", width: 1080, height: 1440 }),
});

export function libraryItemOf(entry, detail) {
  const candidate = entry?.candidate || entry?.image || entry || {};
  const slot = entry?.slot || candidate?.slot || {};
  // Read-only derivation: the UI never writes selected/backup; it only reads a stored human decision.
  const verdict = candidate.verdict || entry.verdict || (candidate.selected === true ? "selected" : candidate.role === "backup" ? "backup" : "");
  return {
    id: candidate.id || candidate.image_id || entry.id || "",
    image: candidate.image || candidate.file || candidate.path || candidate.image_url || entry.image || entry.file || "",
    thumb: candidate.thumb || candidate.thumbnail || entry.thumb || "",
    series_id: entry?.series_id || candidate.series_id || detail?.series?.id || "",
    series_name: entry?.series_name || detail?.series?.name || "",
    slot_no: Number(entry?.slot_no ?? candidate.slot_no ?? slot.slot_no ?? 0),
    slot_id: slot.id || candidate.slot_id || "",
    slot_title: slot.title || slot.role || candidate.title || "",
    orientation: candidate.orientation || entry.orientation || "landscape",
    verdict,
    style: candidate.style || candidate.style_id || entry.style || detail?.series?.style || "",
    color: candidate.color || candidate.color_id || entry.color || detail?.series?.color || "",
    created_at: candidate.created_at || entry.created_at || "",
    starred: Boolean(candidate.starred || entry.starred),
    spec: entry?.spec || candidate.spec || slot.spec || detail?.spec || null,
  };
}
export function acceptedLibraryItems(details) {
  return (Array.isArray(details) ? details : []).flatMap((detail) => (detail.slots || []).flatMap((slot) =>
    (slot.candidates || []).map((candidate) => libraryItemOf({ candidate, slot, series_id: detail.series?.id, series_name: detail.series?.name }, detail))
  )).filter((item) => ["selected", "backup"].includes(item.verdict));
}
export function filterLibrary(items, filters = {}) {
  return (items || []).filter((item) => {
    if (item.verdict !== "selected" && item.verdict !== "backup") return false;
    return ["series_id", "slot_no", "orientation", "verdict", "style", "color"].every((key) => !filters[key] || String(item[key]) === String(filters[key]));
  }).sort((a, b) => a.series_id.localeCompare(b.series_id, "en", { numeric: true }) || a.slot_no - b.slot_no || String(a.id).localeCompare(String(b.id), "en", { numeric: true }));
}
export function searchLibrary(items, query) {
  const terms = String(query || "").toLowerCase().trim().split(/\s+/).filter(Boolean);
  if (!terms.length) return items || [];
  return (items || []).filter((item) => {
    const haystack = `${item.id} ${item.series_id} ${item.series_name} ${item.slot_no} ${item.slot_title} ${item.style} ${item.color} ${typeof item.spec === "string" ? item.spec : JSON.stringify(item.spec || {})}`.toLowerCase();
    return terms.every((term) => haystack.includes(term));
  });
}
export function timelineGroups(items) {
  const groups = new Map();
  for (const item of filterLibrary(items)) {
    const day = String(item.created_at || "").slice(0, 10) || "未知日期";
    if (!groups.has(day)) groups.set(day, []);
    groups.get(day).push(item);
  }
  return [...groups.entries()].sort((a, b) => b[0].localeCompare(a[0]));
}
export function safeFilePart(value) {
  return String(value || "unnamed").replace(/[<>:"/\\|?*\u0000-\u001f]/g, "_").replace(/[. ]+$/g, "");
}
export function exportFilename(item, platform) {
  const preset = PLATFORM_PRESETS[platform];
  if (!preset) throw new Error(`不支持的平台：${platform}`);
  if (!item.series_id || !Number.isInteger(Number(item.slot_no)) || Number(item.slot_no) < 1) throw new Error("导出记录缺少 series_id 或 slot_no");
  return `${safeFilePart(item.series_id)}_${String(item.slot_no).padStart(2, "0")}_${preset.orientation}.png`;
}
export function platformExportEntries(items, platform) {
  const preset = PLATFORM_PRESETS[platform];
  if (!preset) throw new Error(`不支持的平台：${platform}`);
  // selected and backup can share a slot; the mandated filename has no candidate suffix.
  // Prefer selected, otherwise the first backup, so ZIP entries never collide.
  const bySlot = new Map();
  for (const item of filterLibrary(items)) {
    const key = `${item.series_id}\u0000${item.slot_no}`;
    const current = bySlot.get(key);
    if (!current || (current.verdict === "backup" && item.verdict === "selected")) bySlot.set(key, item);
  }
  return [...bySlot.values()].map((item) => ({ item, name: exportFilename(item, platform), orientation: preset.orientation }));
}
export function exportManifest(items, platform) {
  const preset = PLATFORM_PRESETS[platform];
  const header = ["filename", "candidate_id", "series_id", "slot_no", "verdict", "orientation", "style", "color"];
  const rows = platformExportEntries(items, platform).map(({ item, name }) => [name, item.id, item.series_id, String(item.slot_no).padStart(2, "0"), item.verdict, item.orientation, item.style, item.color]);
  return [header, ...rows].map((row) => row.map((cell) => /[",\r\n]/.test(String(cell ?? "")) ? `"${String(cell ?? "").replace(/"/g, '""')}"` : String(cell ?? "")).join(",")).join("\r\n");
}
export function decodeBase64(value) {
  const binary = atob(String(value || ""));
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let j = 0; j < 8; j++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    table[i] = c >>> 0;
  }
  return table;
})();
export function crc32(bytes) {
  let crc = 0xffffffff;
  for (const byte of bytes) crc = CRC_TABLE[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  return (crc ^ 0xffffffff) >>> 0;
}
function concat(parts) {
  const length = parts.reduce((sum, part) => sum + part.length, 0);
  const out = new Uint8Array(length);
  let offset = 0;
  for (const part of parts) { out.set(part, offset); offset += part.length; }
  return out;
}
// No compression: PNG/JPEG are already compressed, and this works without third-party dependencies.
export function createStoredZip(entries) {
  const encoder = new TextEncoder();
  const locals = [], centrals = [];
  let offset = 0;
  for (const entry of entries) {
    const name = encoder.encode(entry.name), data = entry.data instanceof Uint8Array ? entry.data : new Uint8Array(entry.data);
    if (name.length > 0xffff || data.length > 0xffffffff) throw new Error("ZIP 条目过大");
    const crc = crc32(data), header = new Uint8Array(30 + name.length), view = new DataView(header.buffer);
    view.setUint32(0, 0x04034b50, true); view.setUint16(4, 20, true); view.setUint16(6, 0x0800, true);
    view.setUint16(12, 0x21, true); view.setUint32(14, crc, true); view.setUint32(18, data.length, true);
    view.setUint32(22, data.length, true); view.setUint16(26, name.length, true); header.set(name, 30);
    locals.push(header, data);
    const central = new Uint8Array(46 + name.length), cv = new DataView(central.buffer);
    cv.setUint32(0, 0x02014b50, true); cv.setUint16(4, 20, true); cv.setUint16(6, 20, true); cv.setUint16(8, 0x0800, true);
    cv.setUint16(14, 0x21, true); cv.setUint32(16, crc, true); cv.setUint32(20, data.length, true); cv.setUint32(24, data.length, true);
    cv.setUint16(28, name.length, true); cv.setUint32(42, offset, true); central.set(name, 46); centrals.push(central);
    offset += header.length + data.length;
  }
  const centralBytes = concat(centrals), end = new Uint8Array(22), ev = new DataView(end.buffer);
  ev.setUint32(0, 0x06054b50, true); ev.setUint16(8, entries.length, true); ev.setUint16(10, entries.length, true);
  ev.setUint32(12, centralBytes.length, true); ev.setUint32(16, offset, true);
  return concat([...locals, centralBytes, end]);
}
export function downloadBlob(blob, filename) {
  const url = URL.createObjectURL(blob), a = document.createElement("a");
  a.href = url; a.download = filename; a.click();
  setTimeout(() => URL.revokeObjectURL(url), 10000);
}

// Browser-only fallback for the client-side ZIP: image bytes come from an <img> decode plus canvas,
// never from a direct fetch in a view. Dimensions are kept; only the container becomes PNG.
export async function encodeImagePng(src, { timeoutMs = 15000 } = {}) {
  if (typeof document === "undefined") throw new Error("导出图片需要在浏览器中进行");
  if (!src) throw new Error("图片路径为空");
  const image = await new Promise((resolve, reject) => {
    const node = new Image();
    const timer = setTimeout(() => { node.src = ""; reject(new Error("图片解码超时")); }, timeoutMs);
    node.onload = () => { clearTimeout(timer); resolve(node); };
    node.onerror = () => { clearTimeout(timer); reject(new Error("图片解码失败")); };
    node.decoding = "async";
    node.src = src;
  });
  const { naturalWidth: width, naturalHeight: height } = image;
  if (!width || !height) throw new Error("图片尺寸无效");
  const canvas = document.createElement("canvas");
  canvas.width = width; canvas.height = height;
  canvas.getContext("2d").drawImage(image, 0, 0);
  const blob = await new Promise((resolve) => canvas.toBlob(resolve, "image/png"));
  if (!blob) throw new Error("图片编码 PNG 失败");
  return new Uint8Array(await blob.arrayBuffer());
}

import { el } from "./api.js";

// ZMF 前端白话词典。
// 来源：《ZMF 客户端页面重排与重命名方案》第四节术语词典 + S1–S6 中文决定。
// 键为原术语（方案第四节左列原样写法，另附各别名单独成键便于页面查表），
// 值 { zh: 统一中文, hint: ⓘ 悬停说明 }。页面文案一律走 t() / hint() / info()，
// 不在视图里直接写英文状态词。

export const LABELS = {
  // 系列 / 世界观 / series
  "世界观": { zh: "系列", hint: "一套 15 张壁纸，共用一种画风和光色" },
  "系列": { zh: "系列", hint: "一套 15 张壁纸，共用一种画风和光色" },
  "series": { zh: "系列", hint: "一套 15 张壁纸，共用一种画风和光色" },

  // 槽位 / slot / slot_no
  "槽位": { zh: "第 N 格", hint: "一个系列有 15 格，每格一张主图加一张备用" },
  "slot": { zh: "第 N 格", hint: "一个系列有 15 格，每格一张主图加一张备用" },
  "slot_no": { zh: "第 N 格", hint: "一个系列有 15 格，每格一张主图加一张备用" },

  // Spec / WallpaperSpec
  "Spec": { zh: "出图单", hint: "一格要画什么的结构化描述，系统据此生成提示词" },
  "WallpaperSpec": { zh: "出图单", hint: "一格要画什么的结构化描述，系统据此生成提示词" },
  "spec": { zh: "出图单", hint: "一格要画什么的结构化描述，系统据此生成提示词" },

  // 编译 / compile
  "编译": { zh: "生成提示词", hint: "把出图单翻译成模型能读的文字，只读不可改" },
  "compile": { zh: "生成提示词", hint: "把出图单翻译成模型能读的文字，只读不可改" },

  // candidate / 候选
  "candidate": { zh: "候选图", hint: "跑出来还没判定的图" },
  "候选": { zh: "候选图", hint: "跑出来还没判定的图" },

  // 判定状态
  "selected": { zh: "入选", hint: "你认定可以做主图" },
  "backup": { zh: "备选", hint: "可以当备用" },
  "rejected": { zh: "淘汰", hint: "不用" },

  // 快筛 / triage_pass
  "triage_pass": { zh: "初筛通过", hint: "第一遍 24 张一屏粗看时留下的" },
  "快筛": { zh: "初筛通过", hint: "第一遍 24 张一屏粗看时留下的" },

  // 状态不明
  "unknown": { zh: "状态不明", hint: "提交后没收到确认，只查询不重发" },
  "状态不明": { zh: "状态不明", hint: "提交后没收到确认，只查询不重发" },

  // 初稿 / 精修
  "moss_base": { zh: "初稿", hint: "每次出图产两张，只有精修进审图" },
  "krea2_refine": { zh: "精修", hint: "每次出图产两张，只有精修进审图" },
  "moss_base / krea2_refine": { zh: "初稿 / 精修", hint: "每次出图产两张，只有精修进审图" },

  // 素材五轨
  "style": { zh: "画风", hint: "怎么画" },
  "画风": { zh: "画风", hint: "怎么画" },
  "lamp": { zh: "光色", hint: "光从哪来、什么颜色" },
  "色光": { zh: "光色", hint: "光从哪来、什么颜色" },
  "color": { zh: "光色", hint: "光从哪来、什么颜色" },
  "灯锁": { zh: "光色", hint: "光从哪来、什么颜色" },
  "layout": { zh: "构图", hint: "主体放哪、占多大" },
  "composition": { zh: "构图", hint: "主体放哪、占多大" },
  "构图": { zh: "构图", hint: "主体放哪、占多大" },
  "light": { zh: "光色", hint: "光从哪来、什么颜色" },
  "scene_family": { zh: "场景", hint: "在什么地方" },
  "environment": { zh: "场景", hint: "在什么地方" },
  "场景族": { zh: "场景", hint: "在什么地方" },
  "background": { zh: "场景 / 背景", hint: "画面铺底的地方与底色" },
  "subject": { zh: "主体", hint: "画谁、做什么动作" },
  "主体": { zh: "主体", hint: "画谁、做什么动作" },

  // 格首 / 格尾 / 画幅形状
  "封面": { zh: "封面", hint: "第 1 格是封面，上下留白要比中间多" },
  "收尾": { zh: "收尾", hint: "第 15 格是收尾，和封面呼应，上下留白要比中间多" },
  "方图": { zh: "方图", hint: "正方形构图" },

  // 旧配方 / 新素材（保存后才显示）
  "legacy_recipe": { zh: "旧配方", hint: "这张图是按旧配方还是按新素材库出的，审完才显示" },
  "v3_recipe": { zh: "新素材", hint: "这张图是按旧配方还是按新素材库出的，审完才显示" },
  "catalog_mode": { zh: "旧配方 / 新素材", hint: "这张图是按旧配方还是按新素材库出的，审完才显示" },
  "catalog_mode = legacy_recipe / v3": { zh: "旧配方 / 新素材", hint: "这张图是按旧配方还是按新素材库出的，审完才显示" },

  // 素材库三页签
  "legacy": { zh: "全部旧素材", hint: "旧素材是原样搬来的；精选是整理过能用的；只看不用是参考" },
  "v3": { zh: "精选素材", hint: "旧素材是原样搬来的；精选是整理过能用的；只看不用是参考" },
  "参考库": { zh: "只看不用", hint: "旧素材是原样搬来的；精选是整理过能用的；只看不用是参考" },
  "legacy / v3 / 参考库（素材库三页签）": { zh: "全部旧素材 / 精选素材 / 只看不用", hint: "旧素材是原样搬来的；精选是整理过能用的；只看不用是参考" },

  // 素材与计划状态
  "production": { zh: "可用", hint: "可以进正式出图" },
  "review_pending": { zh: "待确认", hint: "系统整理好了，等你看一眼点「可用」" },
  "probe": { zh: "试验", hint: "只能用来做实验，不进正式出图" },
  "retired": { zh: "停用", hint: "不再使用" },
  "adopted": { zh: "已采纳", hint: "已写进明晚计划" },

  // 动态化台相关（该页不改，词典仅登记）
  "H3": { zh: "片段", hint: "动态化台不改" },
  "clip": { zh: "片段", hint: "动态化台不改" },
  "H3 / 片段 / clip": { zh: "片段", hint: "动态化台不改" },
  "cut_sheet": { zh: "分镜表", hint: "15 段 4 秒拼成 60 秒" },

  // 搜索
  "FTS5": { zh: "搜索", hint: "" },
  "FTS5 搜索": { zh: "搜索", hint: "" },

  // 演示数据标记
  "MOCK": { zh: "演示数据", hint: "" },
  "REAL API": { zh: "不显示", hint: "" },
  "MOCK / REAL API": { zh: "演示数据 / 不显示", hint: "" },

  // 新旧对比实验
  "对照模式": { zh: "新旧对比实验", hint: "同一题目两种方式各出一半，盲审后比入选率" },
  "A 臂": { zh: "旧配方组", hint: "同一题目两种方式各出一半，盲审后比入选率" },
  "B 臂": { zh: "新素材组", hint: "同一题目两种方式各出一半，盲审后比入选率" },
  "对照模式 / A 臂 B 臂": { zh: "新旧对比实验 / 旧配方组 · 新素材组", hint: "同一题目两种方式各出一半，盲审后比入选率" },

  // 节点图
  "节点": { zh: "步骤 / 流程", hint: "" },
  "graph_json": { zh: "步骤 / 流程", hint: "" },
  "节点 / graph_json": { zh: "步骤 / 流程", hint: "" },

  // 锁入当前世界观
  "锁入当前世界观": { zh: "用到当前系列", hint: "" },

  // Token 占比
  "Token 占比": { zh: "提示词各部分占比", hint: "主体部分低于 25% 会提醒" },
  "六段": { zh: "提示词各部分占比", hint: "主体部分低于 25% 会提醒" },
  "Token 占比 / 六段": { zh: "提示词各部分占比", hint: "主体部分低于 25% 会提醒" },

  // 配额单
  "配额单": { zh: "明晚跑什么", hint: "见第五节" },
  "S1–S6": { zh: "明晚跑什么", hint: "见第五节" },

  // S1–S6 中文决定
  "S1": { zh: "这格够了", hint: "主图和备用都已齐备" },
  "S2": { zh: "缺备用，补 2 张", hint: "已有主图，缺备用" },
  "S3": { zh: "候选不够或还没审，补 3 张", hint: "候选数量不足或尚未审完" },
  "S4": { zh: "12 张全淘汰，题目要改", hint: "这格题目需要重写" },
  "S5": { zh: "跑偏了，画风光色要重定", hint: "系列画风或光色需要重新固定" },
  "S6": { zh: "入选了但不适合做动态", hint: "静态可用，动态化有风险" },

  // 出图 / 计划流程状态
  "planned": { zh: "待生成提示词", hint: "" },
  "compiled": { zh: "提示词已生成", hint: "" },
  "submitting": { zh: "提交中", hint: "" },
  "submitted": { zh: "已提交", hint: "" },
  "running": { zh: "运行中", hint: "" },
  "succeeded": { zh: "成功", hint: "" },
  "failed": { zh: "失败", hint: "" },
  "frozen": { zh: "已冻结", hint: "" },
  "pending": { zh: "待审", hint: "" },
  "accept": { zh: "入选", hint: "你认定可以做主图" },
  "reject": { zh: "淘汰", hint: "不用" },
  "hold": { zh: "加审", hint: "暂不归类，加一轮审核" },
  "accepted": { zh: "已验收", hint: "" },
  "draft": { zh: "草稿", hint: "" },
  "published": { zh: "已登记", hint: "" },

  // FIX2 接线：素材库版本横幅 / 配额改数
  "素材库未启用版本": { zh: "素材库还没有启用版本，启用后才能出图", hint: "目录版本必须人工启用后才会进正式出图" },
  "当前启用版本": { zh: "当前启用", hint: "" },
  "该类素材暂时读不到": { zh: "该类素材暂时读不到，稍后再试", hint: "只读接口失败只影响这一类，不影响其他类" },
  "启用这个版本": { zh: "启用这个版本", hint: "" },
  "已手动改": { zh: "已手动改", hint: "这一格的补图数量被人工覆盖过" },
  "改为这个数": { zh: "改为这个数", hint: "" },
  "计划已冻结": { zh: "计划已冻结，先去夜跑页取消冻结", hint: "冻结后的计划不能再改配额" },
  "去夜跑页": { zh: "去夜跑页", hint: "" },
};

const warned = new Set();

// 返回词典中文；键不存在时回退原键本身并只警告一次，绝不抛错、绝不返回 undefined。
export function t(key) {
  const entry = LABELS[key];
  if (entry && entry.zh) return entry.zh;
  if (!warned.has(key)) {
    warned.add(key);
    if (typeof console !== "undefined" && typeof console.warn === "function") {
      console.warn(`[zmf-labels] 词典缺少术语：${String(key)}`);
    }
  }
  return key == null ? "" : String(key);
}

// 返回 ⓘ 悬停说明；没有说明返回空串。
export function hint(key) {
  return LABELS[key]?.hint || "";
}

// 产出带 ⓘ 与 title=hint 的 span；仅在被调用时触碰 document。
export function info(key) {
  const h = hint(key);
  return el("span", {
    class: "v2-info-tip",
    "data-label": String(key ?? ""),
    title: h,
    "aria-label": h || t(key),
  }, "ⓘ");
}

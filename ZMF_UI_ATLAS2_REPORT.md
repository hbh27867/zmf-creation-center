# ZMF_UI_ATLAS2_REPORT — 素材库 v2-atlas 改版 + 系列设定 v2-world 修复

- 仓库：`zmf-main`，分支 `client-v2.1-review`
- 起点（git describe）：`zmf-ui-wired-1-gfe9f0e3`（HEAD `fe9f0e3`，工作树开工前干净）
- 门禁：`node --test web/js/*.test.js web/js/views/*.test.js` → **161 tests / 161 pass / 0 fail / 0 skip**；`go test -count=1 ./...` → **34 包 ok / 0 FAIL**
- 红线：仅改 `web/js`、`web/css`；未改后端、接口、字段名、`zmf-data.js`；`v2-motion.js`、`canvas.js`、`palette.js` diff 恒空；未出图、未 push、未碰 3415 端口服务、未装依赖。

## 一、改动文件清单

### 本轮修改
| 文件 | 内容 |
| --- | --- |
| `web/js/views/v2-atlas.js` | 素材库改版：三页签 + 五类侧栏（计数「画风 N · 可用 M」，`cat` 写 URL 参数刷新保持）；全部/可用/试验/待确认状态筛选带数量；排序 可用→待确认→试验；固定 4 列卡片（窄屏 2 列）；卡片正面仅图/中文名/一行数字；点卡片开居中复核弹窗；原始/整理后描述并排、避免出现、整理备注、理由输入、标为可用/试验全部进弹窗；不足 12 字黄色提示且「标为可用」降级普通按钮；来源不足提示改写；空记录整段隐藏；编号进弹窗底部灰色小字；页头「你现在该做」按数据三分支生成；删除旧副标题说明行与网格内展开的复核面板。 |
| `web/js/views/v2-atlas-core.js` | 新增纯函数 `ATLAS_CATEGORIES`、`atlasCategoryOf`、`atlasCardName`、`atlasHexList`、`atlasSortRows`；原有导出未删。 |
| `web/js/views/v2-world.js` | 系列设定修复：`safeFigure` 缺 src / onerror 后隐藏 img 并回退首字占位块；「保存固定设定」为本页唯一 `btn-primary`、普通高度、左栏设定区底部；页头「新建系列」降级普通按钮；15 格 = 格号 + 灰色角色标签 + 题目输入框，角色名不进题目 value；删除「改题目」按钮，失焦自动保存（成功 ✓ / 失败红字）；候选 0 写「还没出图」，有数写「N 张候选」；底部三个跳转按钮保持普通样式；删除死函数 `openSlotEditor`。 |
| `web/js/zmf-labels.js` | 补 16 类淘汰原因；补 atlas2/world2 新文案键（全部走 `t()`）。 |
| `web/css/v2-workbench.css` | 追加 `.v2-atlas-grid`（4 列 / ≤1080px 2 列）、`.v2-filter-row`、`.v2-atlas-hex(-seg)`、`.v2-atlas-code-row`、`.v2-slot-row/.v2-slot-role/.v2-slot-save(.is-ok/.is-error)`；未改动既有规则。 |

### 既有测试最小更新（未改业务断言、未加 `test.skip`）
| 文件 | 说明 |
| --- | --- |
| `web/js/views/plain-prepare.test.js` | 入选格式由旧写法改为新格式「入选 N / 跑过 M」；主体类切换后断言「还没跑过」。 |
| `web/js/views/v2-atlas-catalog.test.js` | 同上入选格式同步。 |
| `web/js/views/v2-style-review.test.js` | 测试入口由 `renderV3Tab` 改为直接调用 `renderReviewPanel`（面板契约仍由直接调用用例覆盖）；article 补 `dataset.role="style-review"`。 |

### 本轮新增测试
| 文件 | 用例 |
| --- | --- |
| `web/js/views/v2-atlas2.test.js` | 1. 左栏五类可点；切换后网格只渲染当前类。2. 卡片正面 DOM 不含 `SUB-SG-` / `ZM-R` / `C-3` / `C-4` 编号前缀。3. 点卡片开居中弹窗；网格内无 `INPUT` / `TEXTAREA`。4. 整理后描述不足 12 字：弹窗出现黄色提示，「标为可用」降级普通按钮。 |
| `web/js/views/v2-world2.test.js` | 5. 本页 `btn-primary` 恰好 1 个。6. 角色名不出现在题目 `input` 的 `value` 里；空题目输入框为空。7. 参考图加载失败后 DOM 无 broken img，出现首字占位块。 |

## 二、各轨 payload 实际键名（live DB 实测，只读连接 `%APPDATA%\zmf-client\db.sqlite`，表 `zmf_catalog_v3.payload_json`，65 行）

> 以下键名直接取自线上库样本，未猜测；中文名优先级与 `v2-atlas-core.js:atlasCardName` 一致。

### v3 五轨
- **style（画风）**：`id, generation_name, traits, traits_before_clean, style_avoid, curation_notes, not_for_prompt, sources`
  - 中文名：`generation_name` → `name`。
- **lamp（光色）**：`id, name_zh, key_light, ambient, shadow_ratio, forbidden_drift, conflicts, builtin{key_light, ambient, shadow_ratio}`
  - 中文名：`name_zh`。**v3 lamp 无 `hex` 字段**；HEX 只在 legacy color 轨存在。
- **layout（构图）**：`id, name, mechanism, builtin_mechanism, compguide_mechanism, slot_roles, motion_suitability, conflicts`
  - 中文名：`name`。
- **scene_family（场景）**：`id, name, series, elements, source_scene_ids, source_prompts, supporting_environment_pool`
  - 中文名：`title` → `zmf_name`（legacy 键）→ `name`。**v3 无 `title` / `zmf_name`**，二者是 legacy scene 键。
- **subject（主体）**：`id, name, poses, age_rule, costume_family`
  - 中文名：`name` → `label`。
- 附 **series_template**：`id, name, style_id, lamp_id, scene_family_ids, subject_ids, slot_template, slot_count, slot_layouts, style_fallback, style_fallback_reason`。

### legacy（`zmf_catalog_legacy.payload_json`）
- **style**：`number, generation_name, traits, traits_raw, curation_notes, style_avoid?, sources, reference, img`（另有候选/基线比对元数据键）。
- **color**：`id, name_zh, name_en, hex[], prompt_zh, quote_zh, samples, sources, img, reference`。
- **layout**：`id, name, mechanism, keywords, full_prompt, img, reference, sources`。

### 无中文名兜底
五轨都取不到中文名时，卡片显示词典「未命名」；编号不进正面，进弹窗底部灰色小字「编号」行。

## 三、撑大「保存固定设定」按钮的 CSS 规则调查

无头渲染实测（截图 `handoff/world-button-probe.png`，探针读取 `getComputedStyle` 与命中规则）：

- 按钮 class：`btn btn-primary v2-action`
- 实测尺寸：`offsetHeight = 37px`，`offsetWidth = 680px`
- 实测 computed：`height: 37px`、`min-height: auto`、`padding: 7px 14px`、`min-width: 104px`、`width: 679.5px`、`display: flex`、`align-self: auto`
- 命中的既有规则：
  1. `web/css/app.css:245-260` — `.btn, .pill-btn, .icon-btn, .account-btn { … padding: 7px 14px; … }`：普通高度内边距来源。
  2. `web/css/v2.css:35` — `.v2-stack { display: grid; grid-template-columns: minmax(0,1fr); gap: 18px; }`：左栏单列网格，子项默认横向拉伸到满宽（宽度 679.5px 的来源）。
  3. `web/css/v2.css:36` — `.v2-stack > * { min-width: 0; }`。
  4. `web/css/v2.css:72` — `.v2-action { min-width: 104px; transition: … }`：`runButton` 恒定附加类，最小宽度来源。
- 结论：**不存在显式 `min-height` / `height` 把按钮撑高的规则**；高度 37px 即 `.btn` 基类 `7px 14px` 内边距加一行文字。基线（HEAD）该按钮为 `runButton(..., { small: true, … })`，带 `btn-sm`（`app.css:270`，`padding: 4px 10px`，更矮更窄）且非 primary；本轮去掉 `small`、改为 primary，回到 `.btn` 基类普通高度。本轮未改动上述任何既有 CSS 规则，仅在 `v2-workbench.css` 追加新组件类。

## 四、「宋式山水 · 绢本设色」系列与钢笔参考图来源（只查不删）

### 系列
- 线上库 `zmf_series` 行：
  - `series_id = series_37582584-98f6-4c75-9a43-a6ab6379ad3f`
  - `name = 端到端验收 · 雨隐长安`
  - `style_id = 宋式山水 · 绢本设色`，`color_id = 黛青 / 朱砂 / 米金`，`lamp_id = 晨昏柔光，局部暖灯`
  - `created_at = 2026-11-29T20:57:56.5108051Z`，`status = active`
- **结论：用户创建（端到端验收流程写入）**，不是 mock 种子、不是迁移数据。
- 后端佐证：`internal/store/v2_repository.go:128` 的 `INSERT INTO zmf_series …` 是 `POST /api/zmf/series` 唯一写入路径；Go 侧无任何系列种子或迁移 INSERT（`v2_schema.go` 仅建表）。
- 前端两处同名出现（均为默认/兜底文案，不写库）：
  - mock 种子：`web/js/v2-api.js:129`（`makeSeries` index 0 的 `style`）
  - real adapter 兜底默认：`web/js/v2-api.js:819`（`REAL_SERIES_DEFAULTS.style_id`）

### 钢笔参考图（笔尖图标，4134 字节）
- 同行 `ref_image_path = C:\Users\hello Teng\Pictures\ZMF 作品\.v2-acceptance\reference.webp`，`ref_image_id = null`。
- 文件实测存在：4134 字节，极简钢笔尖线稿图标。
- **结论：用户上传 / 验收流程创建**，落盘在用户作品目录，不是仓库素材、不是内置种子。
- 另一张用户参考图：`%APPDATA%\zmf-client\references\S-三国青绶江东-001.png`（3,190,340 字节，青绶三国系列，同行 `series_5e2df1e7-…`）。
- 仓库内 `web/img/reference.webp` 与验收图同尺寸，但线上库引用的是用户目录路径。

## 五、人工验收清单（五条原样）与逐条状态

截图目录：`handoff/`。

### ① 左栏五类切换与数量
- 状态：**已目视验证 + 测试覆盖**。
- 证据：`handoff/atlas-v2.png`（默认画风类、三页签、筛选 pills、五类计数）；`handoff/atlas-lamp.png`（切到光色类，计数「光色 3 · 可用 2」，只渲染该类）；测试 `v2-atlas2.test.js` 用例 1。
- 计数格式「画风 N · 可用 M」；`cat` 记 URL 参数，刷新保持。

### ② 卡片正面无编号 + 占位正确
- 状态：**已目视验证 + 测试覆盖**。
- 证据：`handoff/atlas-lamp.png`（正面仅图/中文名/一行数字；无图占位为中文名首字「未」，未用编号首字母）；测试用例 2（正面 DOM 不含 `SUB-SG-` / `ZM-R` / `C-3` / `C-4` 前缀）。
- 数字规则：`0/0` 写「还没跑过」，否则「入选 N / 跑过 M」。

### ③ 弹窗复核链路完整
- 状态：**部分目视验证**。
- 证据：`handoff/atlas-modal.png`（居中弹窗；原始描述 / 整理后描述并排；避免出现；整理备注；技术编号与来源折叠；底部灰色小字「编号：ZM-C-37」；底部「用到当前系列 / 关闭」）；测试用例 3（弹窗打开、网格内无 input/textarea）、用例 4（<12 字提示 + 可用按钮降级）。
- 未目视点出：理由输入 → 提交「标为可用 / 标为试验」的写回链路——mock 画风轨为空，弹窗复核控件仅画风轨出现；该链路由既有 v2-review / api 契约与新增测试桩覆盖，本轮未出图、未真实提交。

### ④ 系列设定 15 格角色标签 + 自动保存
- 状态：**标签已目视验证；自动保存为代码 + 测试桩覆盖，未目视点出成功态**。
- 证据：`handoff/world-v2.png`、`handoff/world-apply.png`（每格：格号 + 灰色角色标签「开场钩子 / 世界观定场 / 主镜 A / 细节镜 / …」+ 题目输入框；角色名不在题目框内）；测试用例 6（角色名不进 `value`）。
- 角色模板（`SLOT_ROLES`，与 `ZMF_SLOT_TEMPLATE.json` 一致）：开场钩子 / 世界观定场 / 主镜 A / 细节镜 / 主镜 B / 过渡 / 主镜 C / 节奏钩子 / 主镜 D / 细节镜 / 主镜 E / 过渡 / 主镜 F / 收尾镜 / 落版。
- 失焦自动保存：成功显示 ✓（`.is-ok`），失败红字（`.is-error`）；空题目占位句「写这一格画什么，例：执幡仙官在巨阙前回望」。

### ⑤ 两个按钮 / 骨架屏修复
- 状态：**按钮已实测；骨架屏 / 失败图占位测试覆盖，部分目视**。
- 证据：`handoff/world-button-probe.png`（探针实测本页唯一 `btn-primary`，普通高度 37px、`padding 7px 14px`）；测试用例 5（`btn-primary` 恰好 1 个）。
- 图片失败占位：测试用例 7（onerror 后无 broken img、出现首字占位块）；`handoff/world-apply.png` 左下角配方卡为色块占位。
- 骨架占位条在数据返回后（含失败）必须移除：由 `paint()` 直接 `replaceChildren` 渲染结果承担；未单独截骨架屏 → **骨架屏移除未目视验证**。

## 六、截图清单

| 文件 | 内容 |
| --- | --- |
| `handoff/atlas-v2.png` | 素材库默认画风类：三页签、状态筛选、五类计数、空态文案。 |
| `handoff/atlas-lamp.png` | 光色类 4 列卡片网格：首字占位、中文名、入选/跑过数字、状态徽标。 |
| `handoff/atlas-modal.png` | 素材库居中复核弹窗：并排描述、避免出现、整理备注、编号行、底部按钮。 |
| `handoff/world-v2.png` | 系列设定 15 格：角色标签 + 题目框 + 入选/备选/候选数徽标。 |
| `handoff/world-apply.png` | 系列设定全列：固定设定区、配方卡占位、15 格角色与题目。 |
| `handoff/world-button-probe.png` | 探针实测「保存固定设定」按钮 class / 尺寸 / computed / 命中规则。 |

## 七、已知遗留与口径说明

- 测试运行期仍有 3 条「词典缺少术语」警告，均为**既有测试桩/兜底用例**，非本轮回归：`some_unknown_status`（词典回退用例）、`null`（空状态回退用例）、`光线平淡`（nightrun 桩 fixture，不在 16 类淘汰原因内）。本轮要求补的 16 类淘汰原因已全部入词典。
- 16 类淘汰原因（与 `ZMF_REASON_MAP.json`、`v2-review.js` `REVIEW_ANNOTATION_REASONS` 一致）：重复、无效风景、背景抢主体、主体太小、主体错误、动作错误、构图普通、色彩失败、国风不足、风格漂移、人物异常、材质廉价、缺视觉钩子、留白不合格、分辨率或画质不足、平台安全风险。
- 审图页盲审逻辑与既有禁词测试（`v2-review.js` `BLIND_TOKENS`：`ZR2-` / `ST-SG-` / `catalog_mode` / `recipe_id` / `template_id`）未改动。
- 本轮未改 Go 代码，未跑 `go fmt`（避免既有文件行尾 churn）。

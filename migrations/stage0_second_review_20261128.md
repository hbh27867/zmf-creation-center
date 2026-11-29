# ZMF 第二轮阶段 0 只读复核报告

- 日期：2026-11-28
- 仓库：`hbh27867/zmf-creation-center`
- 复核范围：第二轮指南所列 11 项断言、M1–M9、运行链路、MOSS 官方布局格式、references 数据源
- 复核方式：只读检查、全量统计、PNG IHDR 校验、SHA-256 校验；未重启服务、未启动夜跑、未提交 ComfyUI、未修改生产工作流
- 当前结论：**阶段 0 已完成，可进入阶段 1 的复制工作流实验；但真实出图仍需单独授权。**

## 1. 关键裁决

第二轮指南的方向判断成立：唯一编译器、追溯字段、语义去重、人工三态、反馈拆轨、验收量表重建都必须做。但指南本身有三处需要修正：

1. `night_gallery_plan.json` 不是 250 条全中文，而是 **51 条中文 + 199 条英文**。
2. 199 批是中文长提示词，但全量复算为 1/4/5 段结构，**不能称为严格六段中文六层模板**。
3. 440 批不是“只能从 key 解析 ID”：catalog 有独立 `style/color/layout/recipe/source` 字段，但确实使用 `CR3-/LR3-`、`CR2-/LR2-`、`CR4-/LR4-` 镜像 ID，且与 `C-37~C-42`、`ZL-001~010` 零交集。

## 2. 断言复核表

| 编号 | 断言 | 证据 | 结论 |
|---|---|---|---|
| A1 | 440 日跑为 99 主题、33 源素材、单主题最多 5 条 | `prompt_reuse_audit.json:3-11,644-655`；全量复算为 44 主题×5 + 55 主题×4 = 440 | 已证实 |
| A2 | 同主题相似度中位数约 0.831 | 770 对全组合，`SequenceMatcher(autojunk=False)` 中位数 0.831080；≥0.85 共 313 对 | 已证实 |
| A3 | 440 catalog 没有独立 ID 字段 | `evidence/real-samples-20261128/supplemental_daily440/catalog.json:11,16-21` 有 `style/color/layout/recipe/source` | 推翻 |
| A4 | 440 使用 CR/LR 镜像 ID，且与方法论 ID 零交集 | CR3/LR3 各 142，CR2/LR2 各 156，CR4/LR4 各 142；无 C-37~C-42、ZL-001~010 | 已证实，阶段 1 必须处理旧 ID 映射 |
| A5 | 11-24 是中文六层句法 | `records.jsonl:1` 为 395 字中文长稿；全量 199 条为 1 段 22、4 段 147、5 段 30 | 部分成立：中文长稿成立，严格六段结构推翻 |
| A6 | 11-24 的 style/color/layout/recipe 全空 | `records.jsonl:1`；`evidence/real-samples-20261128/coverage.json:48-58` | 已证实 |
| A7 | 11-24 自动 pass 170、near_reject 29，无逐条人工标签 | `coverage.json:6-17,54-63`；`source_records/auto_vision.json` | 已证实；总体性人工观察不等于逐条标签 |
| A8 | 夜跑 250 条 caption 全中文 | `handraw-skill/gallery/night_gallery_plan.json:11-2705`；Y001–Y051 中文，之后 199 条英文 | 推翻 |
| A9 | 夜跑 caption 含安静区、主色三元组、禁文字 | Y001–Y004 等均含；51 条中文均有禁文字，但主色数量存在双色/四色变体 | 部分成立，可作为校准语料但不是统一 Schema |
| A10 | 夜跑 `source_gallery_track="prompt_en"` 表示 caption 是英文派生 | 该字段只表示来源图鉴采用英文 prompt 轨；中文 caption 与英文条目并存 | 推翻 |
| A11 | 实际输出约 1360×768 | 节点 19 为 16:9 / 1.0 MP / multiple 16；199 张 PNG IHDR 全为 1360×768 | 已证实 |
| A12 | 已有 img2img 精修支路，长边 2048 | 节点 415=false；419 输入图；420 longest/2048/multiple 8；421 VAEEncode；424 切换空 latent | 已证实 |
| A13 | img2img 两路 denoise 都是 1.0 | 节点 417=1.0、427=1.0，经 429 切换 | 已证实；直接开启会重绘，不能作为精修默认值 |
| A14 | 负向词写在工作流节点 | `api_graph_moss.json` 节点 26；完整文本亦见 `model_profile.json:26` | 已证实 |
| A15 | `run_moss_batch.py` 有整图哈希守卫 | `source_records/run_moss_batch.py:16,67-82`；SHA-256 为 `3653b44c...48da74f`，不匹配即停止 | 已证实 |
| A16 | auto_accept 量表上限 8 且顶格 | `source_records/auto_accept.py:15-22` 规定四项各 0–2；实际 168 张 8 分、31 张 7 分 | 已证实；解析器却允许 score 0–100，口径不一致 |
| A17 | 自动验收没有分辨率和壁纸价值维度 | `auto_accept.py:15-22,36-42`；只缩图送模，没有原图分辨率检查 | 已证实 |
| A18 | 节点 76 残留默认文本，但提交时一定覆盖 | 节点 76 为 `PrimitiveStringMultiline`，默认是英文暗黑人像；`server.py:1327-1330` 成功提交前写回 prompt | 已证实 |
| A19 | rating_feedback 对未评分图与规则一致 | `rating_feedback.py:8` 写“未评为1”，`:93` 实际为 0，`:96` 的 `if s` 排除未评分图 | 推翻，存在规则/实现不一致 |
| A20 | 历史 `selected=true` 只代表人工入选 | `records.jsonl:1` 的 `selected=true` 与 `selection_status="auto_pass"`、`reviewer_type="automatic_vision"` 并存 | 推翻，历史证据字段语义已被污染，禁止用于人工通过率 |

## 3. M1–M9 复核

| 编号 | 内容 | 结果 |
|---|---|---|
| M1 | 节点 19 输出约 1360×768 | 证实；199/199 原图均匹配 |
| M2 | 节点 417/427 denoise 都为 1.0 | 证实 |
| M3 | 整图 SHA-256 守卫会阻断可变字段注入 | 证实；阶段 2 必须先改守卫 |
| M4 | source_records 中有真实生成、验收和工作流文件 | 证实 |
| M5 | auto_accept 四项各 2 分、总分 8，无壁纸价值 | 证实 |
| M6 | 夜跑中文 caption 可作 Spec 校准语料 | 部分证实；仅 51 条中文，需与 199 条英文分开处理 |
| M7 | 节点 76 是字符串节点且默认文本会被覆盖 | 证实 |
| M8 | run_moss_batch 的提交守卫应保留并扩展 | 证实；现有守卫覆盖 199 条、唯一 key/seed、prompt SHA/字数、源数据哈希、禁用来源零交集 |
| M9 | ResolutionSelector 为 1.0 MP / 16:9 / multiple 16 | 证实 |

## 4. 当前运行链路

### 4.1 网页/API 入口

- 手写：`wsPrompt → ws2Go → /api/generate_dual`，无 Spec 时走文本归一化。
- 场景底稿/证据反推：取图鉴 `prompt_moss` 后进入手写生成路径。
- 配方：`/api/assemble → assemble_recipe → spec_from_recipe → compile_wallpaper_spec`，返回 `skeleton/prompt/spec`，本身不入队。
- 矩阵：先 `/api/assemble`，再把 `skeleton` 送入 `/api/generate_dual`。
- MOSS：`/api/generate_moss → compile_generation_prompt → graph[76].inputs.value → node 25 CLIPTextEncode → node 16 KSampler.positive`。
- Krea2：独立探索路径，prompt 直接写节点 4，不经过 MOSS 编译器。

### 4.2 夜跑/日跑

- 夜跑 worker：caption 或图鉴 `prompt_moss → verify_gallery → /api/compile → /api/generate_dual(spec)`。
- 夜跑 CLI：同样先编译，再写 ledger，再以 `spec` 提交。
- 日跑候选：计划 JSON → `/api/compile` → 去重 → 默认只写 catalog；`--run` 才提交 `/api/generate_dual`。

### 4.3 尚未统一的入口

- `legacy_prompt=true` 可原样返回文本并进入多个生成路由。
- Krea2 路径仍绕过 MOSS 编译器。
- `expand`、`creative_branches` 是 LLM 文本扩写，不是模型出图入口，但会把未结构化文本继续传下去。
- `daily_generator.py:19-27` 仍用 JSON 解析读取 JavaScript catalog，存在已知未修复缺陷。

## 5. MOSS 官方布局格式

官方文档：<https://openmoss.ai/MOSS-Image/>

已核实：

- 布局通过文生图的同一个 prompt 字符串接口传入。
- bbox 字段名为 `bbox`，顺序由 `bbox_format` 指定。
- 官方示例为 `bbox_format: "yxyx"`、`bbox_coord_space: "abs_centralized"`。
- 坐标以画布中心为原点，单位像素；1024×1024 示例范围为 -512 到 +512。
- `summary.canvas: "single"`；实际 width/height 由推理参数指定，不写在 JSON 内。
- 对象项使用 `label: "object"`、`caption`、`bbox`；文本项额外使用 `text`。

未核实：当前 ComfyUI 的 `CLIPTextEncode + qwen3.5_9b` 路径是否实际执行该布局 JSON。必须由阶段 1 的 40 张小实验验证。

## 6. 数据源与启动审计

- `references/colors.json`、`layouts.json`、`props.json`、`scenes.json`、`styles.json` 均为空数组。
- 其中 styles/scenes/props 已在 hub 元数据中标记废弃；colors/layouts 仍被 `SKILL.md` 描述为元数据来源，文档与生产数据源脱节。
- 生产主数据是 `handraw-skill/gallery/zmf-data.js`，由迁移脚本从既有 hub 迁移并补入方法论颜色/构图后重写。
- 服务启动不会打印所有数据源路径、版本和哈希，只打印监听地址。
- 当前工作流 SHA-256 与 `model_profile.json` 记录值一致：`3653b44c22f6368996febcbf3a66752e7f799a1a5f275150aa4a9f13348da74f`。

## 7. 当前未提交候选改动

已存在但尚未提交：

- `zmf-backend/wallpaper_spec.py`：唯一编译器候选。
- `zmf-backend/server.py`：三个 MOSS 入口接编译器、新增 `/api/compile`、记录版本字段。
- `zmf-backend/night_worker.py`、`night_core.py`：夜跑先编译再以 Spec 提交。
- `zmf-backend/rating_feedback.py`：人工三态和多维聚合。
- `zmf-backend/daily_generator.py`：日跑候选，已知 catalog 解析缺陷。
- `migrations/`、`scripts/migrate_zmf_r4.py`、`tests/test_wallpaper_spec.py`。
- `zmf-data.js`、模型能力、版本文件和 SKILL frontmatter 的候选迁移。

这些改动与第二轮指南存在需要重新裁决的差异：

1. 当前编译器仍硬性限制 220–320 字（`wallpaper_spec.py:229-236`），应改为“主体 ≥40%、环境 ≤20%、总长 ≤420”。
2. 当前恢复中文链路是确定性默认路径；第二轮要求中文、英文、bbox 三臂对照，不能预判中文更优。
3. 当前必填字段缺少 `hero_appearance`、`focal_position`、`quiet_zone`、`source_asset_ids` 等第二阶段 Schema 要求。
4. 尚未实现二次精修参数化、结构哈希守卫、主题引擎、0–10 八维验收、成对比较、Beta 后验降权。
5. 当前 `legacy_prompt=true` 旁路与“所有入口必须先转 Spec”冲突。
6. 历史 `records.jsonl` 的 `selected=true` 已表示自动 pass，后续必须保留原值但不得继续沿用该字段语义。

## 8. 停点与下一步

阶段 0 判停条件满足：11 项断言均有结论，b 项镜像 ID 已被证实，不会被推翻后重估。

下一步只能是阶段 1 的**复制工作流**最小实验：

1. 二次精修：10 张 × denoise 0.30/0.38/0.45。
2. bbox：10 主题 × 2 种子 × A/B，共 40 张。
3. 负向词冲突：5 个多人主题 × 原负向词/删冲突词。

在获得真实出图授权前，不启动上述实验，不修改生产工作流哈希，不继续把当前候选改动合并为最终实现。

## 9. 阶段 3 候选实现追加验证（2026-11-28）

- 编译器已升级为 `ZMF-WPS-2.0.0` / Schema 2：主体段 ≥40%、环境段 ≤20%、总长 ≤420；自然语言与 bbox 共用同一份 Spec 和版本合同。
- bbox 使用 `abs_centralized` + `yxyx`，中心示例坐标为 `[-230, -204, 230, 204]`；y 轴正向仍未核实，继续标记 `positive_down_unverified`。
- 三个 MOSS 提交入口已统一走唯一编译器，并注入按 Spec 条件清理的负向词；`text`、`watermark` 始终保留。
- 拼装器与生成入口已统一使用过滤后的活动目录哈希；旧文本和 `legacy_prompt=true` 进入 `migration_review_required`，不再猜测风格、色彩或构图。
- 日跑目录已改为 Schema 2，并直接保存编译器输出的负向词；语义去重与主题、来源、动作配额均有测试覆盖。
- 人工三态与自动评分已分账；未评图为 0 且不参与均分，自动 pass 不产生 `selected=true`；淘汰原因枚举与编译器一致。
- 服务启动时打印数据源路径、SHA-256、池版本、编译器版本、Schema 版本和模型档案哈希。
- `python -m unittest discover -s tests -v`：21 项全部通过；迁移脚本只读预演通过。
- 当前候选元数据备份：`migrations/backups/20261128_stage3_meta_pre/`；代码备份：`migrations/backups/20261128_stage3_pre/`。
- 冻结工作流样本 SHA-256 仍为 `3653b44c22f6368996febcbf3a66752e7f799a1a5f275150aa4a9f13348da74f`。
- `default_output_mode=natural` 仍是临时值，必须等阶段 1 三臂对照结果后再裁决；未重启服务、未发布、未修改正式图鉴或四库。

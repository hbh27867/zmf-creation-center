# ZMF 阶段 0 最小审计报告

日期：2026-11-28
范围：只读审计。未修改生产工作流、代码、图鉴、四库、评分、ledger、catalog、records 或历史图片；未提交生成、未重启服务。唯一新增文件是本报告。

## 0. 结论与判停

1. **M2 归类：类 2（高 denoise 重绘），但最新 10 组属于低漂移批次。**
   - M2 不是类 1：它没有使用 ≤0.45 的低 denoise 精修。
   - M2 不是类 3：它不是独立放大，也不绕开图像条件；它使用 M1 像素放大后再 VAEEncode 的 latent 初始化。
   - 类 2 的机制成立，但附件中“构图经常变化”的观察描述**不被本批支持**：最新 10 组人工视觉初筛为 **10/10 主体位置与动作一致，0/10 不一致**。因此准确表述是“类 2，本批低漂移”，不能伪装成类 1，也不能据此宣称 M2 总会保持构图。
2. **哈希守卫：整文件字节 SHA-256，不是结构哈希。**
   - 修改落盘模板中的 seed、正向、负向、415、417 或任何其他字节都会先触发 `RuntimeError("daily graph hash changed")`，在提交前停止。
   - 守卫通过后，runner 在深拷贝中注入 seed、正向和保存前缀，不再次校验；当前 runner 不注入负向、415 或 denoise。
3. **当前运行链路与仓库候选代码存在部署断层。**
   - 8191 实际进程加载 `C:\tmp_zmf\gallery\server.py`，不是仓库候选 `zmf-backend\server.py`。
   - 运行中的服务没有 `/api/compile`，网页 dual 入口仍把前端 prompt trim 后直接写节点 76。
   - 仓库夜跑/日跑代码设计为 compile→dual，但对接当前运行进程时会因缺少 `/api/compile` 中断；候选编译器尚未在这套运行链生效。
4. **最新 10 组：10 个任务、20 个输出全部完成；单任务耗时中位数 95 秒，最大 100 秒，平均 94.7 秒。**
5. 阶段 0 两项判停条件均已有代码与文件证据：M2 分类有结论，守卫行为有结论。**本次停在阶段 0，不进入阶段 1。**

## 1. 审计对象与哈希

| 对象 | 路径 | SHA-256 |
|---|---|---|
| 最新 10 组实际 V2 模板 G | `C:\tmp_zmf\zmf_creative10_20261127\api_graph_mj45_v2_1mp.json` | `78992238130316f39bbbe70170e58e8f3072dfe13b13e1eb9bfbafb982cc83fd` |
| 最新 10 组实际 runner R10 | `C:\tmp_zmf\zmf_creative10_20261127\run_batch.py` | `25705a28ddf906d94132bf4bcda3b0c199cd935e2676636b00220530c6431f9b` |
| 仓库 legacy runner | `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-source-repo\migrations\legacy\run_batch.py` | `867f44cb3bed7cfdfb604bde1ca47faee2cfb6d0ec46a9f687a3e39bf77e6b10` |
| 运行中网页 dual 模板 D | `C:\tmp_zmf\gallery\api_graph_dual.json` | `892d8adb8f6a0a9efa6685c90551d92eda9b3b79c9bafdf130f50b5d9f95f118` |
| MOSS 单采模板 S | `C:\tmp_zmf\gallery\api_graph_moss.json` | `3653b44c22f6368996febcbf3a66752e7f799a1a5f275150aa4a9f13348da74f` |
| 运行中 8191 服务 | `C:\tmp_zmf\gallery\server.py` | `7b3b54084ced851e251e519edffea0c93ec5de57f3943af19f91fe65b21010c8` |
| 仓库候选服务 | `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-source-repo\zmf-backend\server.py` | `552a743ad16c3033da9127bb64fddab56bf14d38a0807f7eca3125a6e0319a34` |
| 现有 MOSS model profile | `C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-source-repo\evidence\real-samples-20261128\model_profile.json` | `5762fd6bcff593607ebcc16fe9767726c2fc4e2c43b4be38479c158235d0c3f6` |

R10 与仓库 legacy runner 不是同一文件哈希，但已逐段核对，本报告涉及的工作流哈希校验、节点校验和注入行为一致。最新 10 组应以 R10 和 G 为直接证据。

8191 进程信息：PID `16780`，启动时间 `2026-11-27 22:43:37`，命令行为 ComfyUI Python 解释器加载 `C:\tmp_zmf\gallery\server.py`。该 server.py 的最后修改时间早于进程启动时间。没有读取进程内存；磁盘文件与内存完全一致性未直接验证，但没有发现热重载证据。

## 2. M1/M2 生成机制

### 2.1 M1：MOSS 首采

M1 保存链：

```text
437 SaveImage
  ← 23 VAEDecode(samples=16, vae=27)
  ← 16 KSampler
       model=395
       positive=25 ← 76 PrimitiveStringMultiline
       negative=26 CLIPTextEncode（模板固定负向文本）
       latent_image=424
       denoise=429
       seed=16.inputs.seed
       steps=356=35
       cfg=357=2.5
       sampler_name=euler
       scheduler=simple
```

- `395 ← 394(strength=0.5) ← 396 MOSSMergePreset(base=397, sft=28, preset=Balanced, strength=1.0)`。
- Base：`moss_image_base_int8_convrot.safetensors`；SFT：`moss_image_sft_int8_convrot.safetensors`。
- LoRA：`feverdream-epoch-07.safetensors@0.5`、`TJFilmMoss_V1.safetensors@0.7000000000000002`。
- `424 ComfySwitchNode`：415=false 时选 `22 EmptyLatentImage`；415=true 时选 `421 VAEEncode(420,27)`。
- `22` 的尺寸来自 `19 ResolutionSelector`：16:9、1.0 MP、multiple=16，本批实际为 **1360×768**。
- `429`：415=false 时选 `427=1.0`；415=true 时选 `417=0.8`。最新 10 组 415=false，所以 **M1 denoise=1.0**。

### 2.2 M2：M1 像素放大后的 Krea2 重采样

M2 完整输出上游链：

```text
407 SaveImage
  ← 277 VAEDecode(samples=276, vae=271)
  ← 276 KSamplerAdvanced
       latent_image=77
       model=436
       positive=75 ← 76 PrimitiveStringMultiline
       negative=66 ConditioningZeroOut ← 75
       add_noise=enable
       noise_seed=276.inputs.noise_seed
       steps=358=8
       cfg=360=1.0
       sampler_name=er_sde
       scheduler=beta
       start_at_step=5
       end_at_step=99
       return_with_leftover_noise=disable
       ← 77 VAEEncode(pixels=441, vae=271)
            ← 441 ImageScaleBy(image=23, scale_by=355=1.5, upscale_method=bicubic)
                 ← 23 VAEDecode(M1 samples=16, vae=27)
```

关键结论：

- **latent 来源：M1 像素图 → RGB 像素空间 bicubic 1.5× → 2040×1152 → qwen_image_vae VAEEncode → M2 latent。**
- 不是 M1 latent 直接放大，也不是空 latent。
- M2 模型为 Krea2 turbo，经三个 `LoraLoaderModelOnly`，权重分别为 0.8、0.55、0.9；VAE 为 `qwen_image_vae.safetensors`。
- M2 正向文本仍来自同一节点 76；负向条件不是节点 26，而是 `66 ConditioningZeroOut`，即零化条件。
- M2 没有 denoise 输入。已直接读取本机 ComfyUI `nodes.py:1635-1667`：`KSamplerAdvanced.sample(..., denoise=1.0)`，随后把该值传给 `common_ksampler`；因此 **M2 实际 denoise=1.0**，不是 0.8，也不是 ≤0.45。
- `417=0.8` 只通过 `429` 作用于 M1 的参考图分支；`427=1.0` 是当前 415=false 时 M1 的实际值。二者均不控制 M2。
- `415=false` 关闭的是 M1 的参考图初始化，不会关闭 M2 从 M1 像素取条件的路径。
- 节点 276 标题中的“5→6”不是当前参数；JSON 实际 `start_at_step=5`、`steps=8`、`end_at_step=99`。本审计没有把标题当作参数证据。

### 2.3 分类裁决

| 类别 | 是否符合 | 依据 |
|---|---|---|
| 类 1：M1 低 denoise ≤0.45 精修，构图一致 | 不符合 | M2 denoise=1.0；417=0.8 不在 M2 链上 |
| 类 2：高 denoise 重绘，构图经常变化 | **机制符合，观察描述部分不符合** | M2 加噪重采样且换用 Krea2；本批 10/10 构图一致 |
| 类 3：独立放大，不经 img2img | 不符合 | M2 明确使用 M1 像素初始化 |

**最终：类 2（高 denoise 图像条件重绘），最新 10 组为低漂移样本。**

## 3. 最新 10 组逐组视觉核对

证据目录：`C:\tmp_zmf\zmf_creative10_20261127\`。
对照拼图（每行 M2 在左、M1 在右）：

- `review\stage0_m1m2_1.jpg`，SHA-256 `a84d4dac67d88ef5fc765926dc83c643a77447b056b5322ba331f65d89699773`
- `review\stage0_m1m2_2.jpg`，SHA-256 `7edd45897f489f6b20f87e21fafd54d25ae70e802505430ab338b10730badb5a`

| 任务 | 标题 | 主体位置与动作核对 | 结论 |
|---|---|---|---|
| T001 | 抚剑坐崖 | 人物均在右侧坐崖，剑横于膝前，手部动作一致 | 一致 |
| T002 | 云蟒听琴 | 人物均在右下弹琴，蛇首位于左上后方 | 一致 |
| T003 | 纵马金原 | 骑者与马的位置、朝向和行进姿态一致 | 一致 |
| T004 | 画舫琵琶 | 人物均在舟中怀抱琵琶，主体位置一致 | 一致 |
| T005 | 鹰妖展屏 | 展翼主体居中，双翼展开动作一致 | 一致 |
| T006 | 掌雪凝眉 | 近景人物居中，双手捧雪动作一致 | 一致 |
| T007 | 花廊托帘 | 人物在左侧抬手托竹帘，动作一致 | 一致 |
| T008 | 金尘狮舞 | 舞狮者居中，狮头位置与舞动姿态一致 | 一致 |
| T009 | 天梯独行 | 红衣人物位于长阶中下部，宫殿居中 | 一致 |
| T010 | 神阙巨像 | 人物位于巨像前居中，抬手动作一致 | 一致 |

合计：**一致 10 组，不一致 0 组**。这是人工视觉初筛，只回答“主体位置和动作是否一致”，不是阶段 A 的三态人工基线，不产生 p₀，也不能证明细节、材质或画质更优。

## 4. 哈希守卫行为

直接证据：R10 `run_batch.py:167-194`、`:369-374`。

### 4.1 守卫类型

```python
if hashlib.sha256(GRAPH.read_bytes()).hexdigest() != EXPECTED_GRAPH_SHA256:
    raise RuntimeError("daily graph hash changed")
```

这是**整文件字节 SHA-256**。JSON 键顺序、空白、注释式元数据、默认 prompt、任何 inputs 改变都会改变哈希；当前没有结构规范化或白名单。

守卫后另有节点存在性和少数硬编码检查：

- 节点 19 必须保持 16:9、1.0 MP、multiple=16；
- 415 必须 false，417 必须 0.8；
- 76、16、276、437、407 必须存在；
- catalog key、seed、prompt SHA-256 唯一且文本哈希匹配。

### 4.2 各类变更是否触发

| 操作 | 是否触发当前守卫 | 实际行为 |
|---|---|---|
| 修改落盘 G 中 seed | 是 | 整文件哈希失败，提交前停止 |
| 修改落盘 G 中正向节点 76 | 是 | 同上 |
| 修改落盘 G 中负向节点 26 | 是 | 同上 |
| 修改落盘 G 中 415 / 417 | 是 | 同上；即使只改其中一项也失败 |
| 修改落盘 G 中 CFG、steps、连线、LoRA、分辨率 | 是 | 同上 |
| 通过现有 runner 在深拷贝注入 seed | 否 | 已注入 16 与 276 |
| 通过现有 runner 在深拷贝注入正向 | 否 | 已注入 76 |
| 通过现有 runner 在深拷贝注入负向 / 415 / denoise | 当前代码不支持 | 若未来直接改深拷贝，现有守卫也不会发现，因为校验对象仍是原始模板字节 |
| 修改保存前缀 437 / 407 | 落盘模板会触发；runner 深拷贝注入不触发 | 现有 runner 注入深拷贝前缀 |

触发后行为：`validate_inputs()` 抛 `RuntimeError`，`run()` 在入队前终止；不会自动改回模板、不会跳过守卫、不会提交 ComfyUI。

**阶段 3 风险**：整文件哈希能防止误改模板，但不能证明每次提交的实际请求只改变了白名单字段。runner 当前只把期望模板哈希写入 summary，没有把每次深拷贝后的完整请求结构哈希写入 ledger。

## 5. 当前运行链路图

### 5.1 实际运行的 8191 服务

运行中 `server.py` 的 `/api/generate_dual` 位于 `:1305-1364`：读取请求 prompt，trim 后直接写 `graph['76']['inputs']['value']`，同时写 16/276 seed、强制 415=false、写保存前缀，然后提交 ComfyUI `/prompt`。没有调用 WallpaperSpec 编译器。

| 入口 | 提示词来源与函数链 | 最终模型写入 | 是否可原样入模 |
|---|---|---|---|
| 手写 | `zmf.html:1644-1660 ws2Go()` → `/api/generate_dual` → 运行中 `server.py:1316-1361` | 节点 76；M1/M2 共用 | **是**，仅 trim 首尾空白 |
| 场景底稿 | 场景库 `loadDraft()` 载入 `SCENES[].prompt`；创作台场景选择载入 `ann.prompt_moss` → `ws2Go()` → dual | 节点 76 | **是**，载入后可编辑，编辑后的文本原样进入 |
| 证据反推 | 创作台证据模式载入 `ann.prompt_moss`，同时显示 `ann.evidence` → 人工改词 → `ws2Go()` → dual | 节点 76 | **是**；当前不是提交时再调用反推模型 |
| 配方 | `assemble()` → `/api/assemble` → `recipe_response()` → `assemble_recipe()` 拼 skeleton → 文本域/`ws2Go()` | 节点 76 | skeleton 可原样进入；theme 被插入固定骨架，不是任意文本直达 |
| 矩阵 | 每格 `/api/assemble` → `plan.skeleton` → `/api/generate_dual` | 节点 76 | **是**，skeleton 原样进入 |
| 夜跑（仓库候选代码） | `night_core.py` → `/api/compile` → `/api/generate_dual` | 设计为编译后节点 76 | 候选服务下否；**当前运行服务无 `/api/compile`，链路不可用** |
| 日跑（仓库候选代码） | `daily_generator.py build()` → `/api/compile`；`run()` → `/api/generate_dual` | 设计为编译后节点 76 | 候选服务下否；**当前运行服务无 `/api/compile`，链路不可用** |
| 最新 10 组 | `catalog.json prompt` → R10 `run_batch.py:369-386` → 直接 ComfyUI `/prompt` | 节点 76 | **是**；完全绕过 8191 与编译器 |
| Krea2 | `/api/generate` 且 `mode=krea2` → 运行中 `server.py:1261-1283` | 节点 4；节点 5 零化负向；节点 9 保存 | **是**，仅 trim |

补充旁路：运行中 `/api/generate` 默认 MOSS 分支和 `/api/generate_moss` 也直接把 prompt 写节点 76。网页 dual 使用的模板 D 与最新 10 组 G 不是同一文件；D 的 M2 核心机制相同，但 D 的 417 默认 1.0，放大节点编号也不同，不能把两个模板的哈希混用。

### 5.2 仓库候选服务（未在实际 8191 进程生效）

候选 `zmf-backend/server.py`：

- `:164-167 compile_generation_prompt()` 调用 `wallpaper_spec.compile_request()`；
- `:177-180 inject_compiled_negative()` 只写节点 26，因此编译负向只影响 M1，M2 仍是零化条件；
- `:1268-1273` 提供 `/api/compile`；
- `:1274-1328` `/api/generate` 的 MOSS 分支先编译；
- `:1329-1352` `/api/generate_moss` 先编译；
- `:1353-1416` `/api/generate_dual` 先编译，再写节点 76；
- `:320-331 assemble_recipe()` 也从配方构造 Spec 并编译；
- Krea2 分支仍绕过 MOSS 编译器，prompt 直接写节点 4。

候选 `wallpaper_spec.compile_request()` 接受 Spec，或 `prompt + recipe`。对 active recipe 的普通 prompt，`normalize_prompt()` 目前会从配方补默认主体/动作/关系等字段，不会要求人工迁移。这是阶段 5 需要收紧的边界；阶段 0 未改代码。

**部署断层的实际影响**：当前 8191 进程使用 `C:\Users\hello Teng\.zcode\skills\handraw-skill\gallery\zmf-data.js`，而不是仓库内的数据文件；仓库候选代码、候选数据和运行中服务不是一套已部署状态。后续阶段必须先明确部署目标，不能把仓库测试通过等同于线上入口已切换。

## 6. 最新 10 组耗时与元数据

账本：`C:\tmp_zmf\zmf_creative10_20261127\ledger.json`。
计时口径：`completed_at - submitted_at`，单位为“一个任务 = M1+M2”。

| 任务 | 标题 | 秒 |
|---|---|---:|
| T001 | 抚剑坐崖 | 91 |
| T002 | 云蟒听琴 | 95 |
| T003 | 纵马金原 | 95 |
| T004 | 画舫琵琶 | 95 |
| T005 | 鹰妖展屏 | 95 |
| T006 | 掌雪凝眉 | 95 |
| T007 | 花廊托帘 | 95 |
| T008 | 金尘狮舞 | 91 |
| T009 | 天梯独行 | 100 |
| T010 | 神阙巨像 | 95 |

- 任务数：10；输出数：20。
- 中位数：**95 秒**；最大值：**100 秒**；平均值：**94.7 秒**；总生成计时：947 秒。
- 批次开始：`2026-11-27T23:25:15+08:00`；结束：`2026-11-27T23:41:02+08:00`。
- M1：10 张，1360×768；M2：10 张，2040×1152。
- 20 个输出文件 SHA-256 唯一，重复输出哈希 0。
- 每组 prompt 为 6 段，长度 2320–2902 字符。

写词追溯字段核查：

| 字段 | ledger | catalog | run_summary |
|---|---|---|---|
| `author_model` | 缺失 | 缺失 | 缺失 |
| `author_temperature` | 缺失 | 缺失 | 缺失 |
| `author_prompt_version` | 缺失 | 缺失 | 缺失 |

因此这 10 组不能从现有记录回答“哪个 LLM、什么温度、哪版写词提示词生成”。不得事后猜测或从当前 LLM 配置反推历史值。

## 7. 模型冻结快照

现有 `model_profile.json` 已记录 MOSS Base、SFT、Balanced merge、两个 LoRA、euler/simple、35 steps、CFG 2.5、denoise 1.0、节点 19 基础分辨率。其文件 SHA-256 为 `5762fd6bcff593607ebcc16fe9767726c2fc4e2c43b4be38479c158235d0c3f6`。

注意：该 profile 的 evidence.graph 指向 MOSS 单采模板 `3653...`，不是最新 10 组 V2 模板 `7899...`。MOSS 参数本身与 G 的 M1 链一致，但阶段 1/3 建立 `model_profile_hash` 与 `workflow_structure_hash` 合同时，应明确 profile 覆盖 M1 还是同时覆盖 M2，不能把两个哈希混为同一个证据。

## 8. 执行命令与验证

只读验证命令包括：

- `Get-CimInstance Win32_Process`：确认 8191 实际加载路径与 PID；
- `Get-Item` / `Get-FileHash` / `sha256sum`：核对文件哈希与修改时间；
- Python 标准库读取 ledger，重算 `completed_at - submitted_at`，得到 91/95/…/100 秒；
- Python 标准库读取 catalog，核对 prompt 段数与字符数；
- `Read` / `Grep`：核对工作流 JSON、runner、运行中 server、候选 server、前端、night_core、daily_generator、ComfyUI `nodes.py`；
- `Read` 两张 M1/M2 拼图，逐组视觉核对。

测试：**未运行代码测试**，因为本阶段无代码修改且明确只读。上述脚本仅做数据重算和文件核对，不作为功能测试。

改动文件：仅新增 `migrations/stage0_minimal_audit_20261128.md`。无 diff 形式的代码改动，无 commit/push。

## 9. 未核实项与后续边界

1. 最新 10 组的视觉一致性是人工初筛，不是阶段 A 的三态标签，未计算 p₀。
2. 未读取 20 张 PNG 内部 workflow metadata；写词 LLM 元数据在 ledger/catalog/summary 中确定缺失，PNG 是否另存其他作者信息未核实。
3. 未直接读取运行进程内存；server.py 磁盘哈希、mtime 与启动命令一致，但没有内存级证明。
4. 未验证候选 server 部署后的 `/api/compile`、night_core、daily_generator 端到端行为；当前运行服务缺少该接口。
5. 未测量 M2 各阶段单独耗时、显存峰值或节点级 profile；95 秒是 M1+M2 整个任务时间。
6. 未推断 Krea2 的 `start_at_step=5` 实际执行步数；报告只记录 JSON 配置，不编造节点内部步数。
7. 未修改生产工作流 `7899...`，未启动真实生成、夜跑或服务重启。

**停点：阶段 0 完成。等待用户确认报告后才进入阶段 1。**

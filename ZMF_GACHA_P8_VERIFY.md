# ZMF 国风壁纸客户端 · P8 阶段独立验收报告

- 验收方：独立验收方 V（未参与 P8 施工，不采信任何施工自述 / 阶段报告结论）
- 验收对象：`zmf-main` 分支 `client-v2.1-review`，HEAD `42d5c71863bb8646ff1a24abcc4f368214f81ff4` = tag `zmf-gacha-p8`
- 验收日期：2026-12-04
- 工具链：`go1.26.5 windows/amd64`（绝对路径调用）、Node `v24.22.3`、Python 3.12.7（仅用于变异执行器与覆盖率汇总）
- 工作副本：`C:\zmf-verify\p8-copy`（整目录复制，已删除 `.git` 与 `dist`，路径无空格）
- 临时目录：`C:\zmf-verify\tmp`（跑 Go 前设置 `TEMP` / `TMP` / `TMPDIR` / `GOTMPDIR`）
- 硬约束执行情况：
  - `zmf-main` 内除本报告外**未写入任何文件**（未 `git add` / `git commit` / `git tag` / `git push`）
  - 全部变异只在副本内进行；每条变异跑完立即还原，并校验 sha256
  - 未连接真实 ComfyUI（`127.0.0.1:8188`）、未占用 3415 端口、未触碰 `%APPDATA%\zmf-client`
  - 未使用 `t.Skip`、未修改任何测试断言、未修改被测代码来让变异「看起来 killed」
  - 变异全部为「一处精确字符串替换」，执行前校验锚点 `count == 1`

---

## 1. 结论

### 结论：**PASS**

### 判定依据

| 判据 | 结果 |
|---|---|
| 基线三条命令全绿 | ✅ `go vet` exit=0 无输出；`go test -count=1 ./...` 43 个包全 `ok`，exit=0；`node --test` 179/179 pass、0 fail |
| P8 新增测试数与任务书一致 | ✅ `git diff zmf-gacha-p7` 实测新增 **24 条 Go 测试函数 + 6 条前端 `test()` = 30 条**，与 T-P8-01..30 一一对应 |
| 每条新测试都「打它就该红」 | ✅ **30/30** 条新测试各自至少有一条 killed 变异（无空测试、无恒真测试） |
| 变异打红率 | 56 条变异：**killed 51 / survived 5 / 编译错误 0**（编译错误的 2 条已修正重跑，最终 0 条） |
| 断言放宽核查 | ✅ 5 个被改的既有测试文件**全部为「只增强 / 只改夹具」**，未发现任何断言放宽 |
| 生产行为缺陷 | ✅ 未发现。所有会改变对外行为的变异（除下述 2 处测试缺口外）都被测试抓住 |
| 副本完整性 | ✅ 全部变异结束后，副本 990 个文件与仓库逐文件 sha256 比对 **0 处不一致** |

**为什么不是 FAIL**：基线全绿、30 条新测试全部可被打红、既有测试无断言放宽、未发现任何生产代码行为缺陷。5 条 survived 中，2 条为等价变异（对外契约不变），2 条指向同一处**测试缺口**（`guardStart` 的预检闸无断言），1 条指向另一处测试缺口（`Scheduler.outputKnown` 无独立断言）。这些是「测试覆盖缺口」而非「功能缺陷」——对应生产代码本身行为正确（见 §7），因此不构成阻断。

**唯一需要 P9 跟进的项**：`POST /api/zmf/gacha/plan`（即「开始抽卡」入口）上的启动预检闸没有任何断言守护，详见 §7 观察 1。

---

## 2. 基线（副本内实际运行）

### 2.1 `go vet ./...`

```
exit=0
（标准输出与标准错误均为空，证据文件 C:\zmf-verify\logs\baseline_vet.txt，5 字节仅含 BOM+换行）
```

### 2.2 `go test -count=1 ./...`

```
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-ab-dryrun	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-catalog-import	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/cmd/zmf-catalog-transform	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/extensions	0.647s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/appdir	0.579s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/config	1.341s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/desktop	0.246s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/dshbridge	1.575s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/galleries	1.504s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/h3	1.300s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/harnesses	1.056s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/importbatch	1.432s
?   	github.com/hbh27867/zmf-creation-center/client/internal/importbatch/cmd/zmf-import	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/internal/jobs	6.130s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/localpath	0.459s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/netutil	1.824s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/nightrun	12.628s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/obsidian	1.454s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/plugins	4.661s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/profile	0.564s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/prompt	0.756s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/providers	1.220s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/resources	2.364s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/secrets	0.562s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/server	60.205s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/settings	0.621s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/site	1.915s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/skills	1.277s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/store	13.697s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/telemetry	1.041s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/updater	1.287s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/ziputil	0.480s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf	3.360s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/catalog	9.703s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/comfy	1.091s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/compile	0.520s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/director	1.920s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/e2e	7.896s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/gene	2.547s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/geneengine	1.273s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/pool	2.443s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/profile	0.338s
?   	github.com/hbh27867/zmf-creation-center/client/internal/zmf/resolve	[no test files]
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/review	3.748s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/schemacheck	2.634s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/spec	0.323s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmf/workflow	0.457s
ok  	github.com/hbh27867/zmf-creation-center/client/internal/zmfseries	0.410s
?   	github.com/hbh27867/zmf-creation-center/client/tools/signsums	[no test files]
?   	github.com/hbh27867/zmf-creation-center/client/web	[no test files]
=== EXIT: 0 ===
```

### 2.3 `node --test web/js/*.test.js web/js/views/*.test.js`

```
✔ TestNavigationHasThreeGachaPagesAtTop：抽卡三页与审图页都在顶层非折叠导航 (2.8236ms)
✔ TestNavigationLabelsFromDictionary：导航文案全部走 t() 词典 (1.4388ms)
✔ TestArcDetectFalseWhenWebGLUnavailable：拿不到 WebGL 时返回 false 且不抛异常 (1.383ms)
✔ TestArcDetectTrueOnArcRenderer：Arc 渲染器为 true，其它显卡为 false (1.0458ms)
✔ canonical request strips prompt bypass fields without mutating input (2.9817ms)
✔ empty or malformed generation input is rejected before transport (1.0638ms)
✔ batch generation has no fixed item ceiling (0.327ms)
✔ plugin prompt input becomes a theme without retaining a bypass (0.3264ms)
✔ 422 errors prefer structured validation messages and expose field and source ids (0.2726ms)
✔ generation uses only the canonical route and returns its run payload (0.6124ms)
✔ minimal canonical response is resolved through the existing run detail API (0.3123ms)
✔ accepted task remains tracked if the immediate detail read fails (0.3442ms)
✔ plugin and chat adapters keep generation behind the unified contract (9.837ms)
✔ palette reports structured generation failures without opening works (1.7817ms)
✔ quick window blocks concurrent submit and preserves Tab focus navigation (1.2824ms)
✔ palette serializes command execution and catches asynchronous failures (1.0807ms)
✔ canvas guards each output node for the full submission lifetime (1.6802ms)
✔ direct-mode UI copy describes unified compilation instead of a model bypass (2.22ms)
✔ series route stays registered instead of redirecting to single creation (1.6845ms)
✔ all six browser generation entries avoid the legacy route and local prompt compiler (13.2276ms)
✔ group plans accept the 360 budget/total boundary and send quota_unit group (33.1736ms)
✔ automatic group plans preserve each original slot quota for backend expansion (4.5437ms)
✔ historical image plans retain the 406 limit and old candidate semantics (1.432ms)
✔ two dual-stage mock groups show four stage images but only two candidates (59.4493ms)
✔ real series create sends all Go locks, defaults required fields, and returns UI aliases (7.6171ms)
✔ real list uses backend summaries and empty data stays empty (0.665ms)
✔ real detail maps slots/candidates and never fabricates candidate images (1.6342ms)
✔ real candidate registration posts only a source image and leaves review undecided (1.4618ms)
✔ real slot PATCH translates supported fields and rejects unsupported UI fields (1.3494ms)
✔ real review maps five UI keys to Go arrays and triage to bool plus verdict (2.6342ms)
✔ real review rejects unknown dimensions and fail without reason before transport (0.4624ms)
✔ real review cannot silently ignore clearing a bound primary (0.4736ms)
✔ real review surfaces backend automatic selected-to-backup degradation (0.7872ms)
✔ real assemble implements reorder with swaps and primary select, but cannot invent backup binding (4.3699ms)
✔ real portrait sends real source specs and reports planned specs, not generated images (1.0935ms)
✔ real quota and today preserve backend-owned empty aggregates (0.939ms)
✔ real publish list uses Go records; unsupported UI form and backend-shaped create are distinct (1.4225ms)
✔ real nightrun auto-builds 15 single-theme items with real seeds, quotas, specs, and SHA-256 (17.8453ms)
✔ real nightrun rejects zero quota instead of inventing a fifteenth item (0.7641ms)
✔ real nightrun validates explicit GenerateRequest, seed, quota, and spec hash before transport (2.2381ms)
✔ real nightrun accepts bracketed IPv6 loopback but rejects remote ComfyUI (1.068ms)
✔ real nightrun freeze/start/get/events/reconcile/retry use exact Go routes and bodies (4.7823ms)
✔ real H3 create refuses missing image URL and free prompt, then sends only prompt_fields (1.57ms)
✔ real H3 retry requires image URL; get/refresh and verdict preserve Go vocabulary (0.9339ms)
✔ real cut-sheet aligns only Go pass clips to slots and preserves actual duration (0.8819ms)
✔ createV2Api real branch uses the adapter and does not seed mock storage (0.4364ms)
✔ shared real API sends no request body for GET (0.465ms)
✔ boot mode switch updates the shared v2 API singleton (0.1948ms)
✔ unsupported real v2 routes fail explicitly with 501, never mock fallback (0.3593ms)
✔ mock compile returns a five-segment audit and never a free prompt (13.0357ms)
✔ mock tasks require generate=true and a non-negative seed, and return a queued task (8.8174ms)
✔ mock attribution is an empty segment list, not a missing route (4.4703ms)
✔ mock/real 开关集中且 real 请求直达现有客户端 (26.8219ms)
✔ 创建世界观恰好生成 1–15 槽位，参考图进入每个 Spec 并可持久化 (27.2742ms)
✔ 锁字段拒绝槽位覆盖，未锁字段可编辑 (17.9694ms)
✔ 晨审拒绝非法四态与不完整九维 (15.1649ms)
✔ 人工主选在可动性失败时自动降级为 backup (20.4867ms)
✔ 人工主选在系列一致性失败时自动降级 (24.5968ms)
✔ 九项全过且快筛通过时才接受人工主选 (21.4682ms)
✔ 配额正确给出 S1、S2、S4、S5、S6 (92.1983ms)
✔ 组装换序保持 15 格，主备选不可相同 (20.4473ms)
✔ 批量竖版输出 720×1280 与上 15% / 下 20% 安全区 (17.2052ms)
✔ 夜跑必须先冻结，重复冻结 409，重复启动幂等 (11.3245ms)
✔ 夜跑预算边界与 70/30 分配 (11.6458ms)
✔ unknown 禁止重试，对账只回写候选且不自动 selected (19.8012ms)
✔ confirmed failed 才允许显式重试并保留 attempt (8.022ms)
✔ H3 仅支持 768P/2K、禁自由 prompt、unknown 只查询 (16.3235ms)
✔ cut_sheet 恰好 15 镜头、60 秒且仅关联已验收片段 (10.8192ms)
✔ FIX2：真实适配器四组接口 URL / method / 请求体正确 (6.0832ms)
✔ FIX2：配额冻结 409 映射为 code=frozen (5.7637ms)
✔ FIX2：mock 计划汇总固定数字，冻结计划改配额抛 frozen，版本启用链路闭环 (15.958ms)
✔ 四平台手动登记与 series 汇总一致 (17.1076ms)
✔ 找相似返回确定的前三名，并最多 12 项 (18.3994ms)
✔ 命令面板 C-40 直达色卡，输入生成无匹配 (1.2975ms)
✔ 平台导出文件名、slot 顺序与 ZIP 条目一致 (1.782ms)
✔ traits 女将被拒，标红所需违规词可定位 (1.2814ms)
✔ H16 违规词检查不误伤画风词汇与英文视觉语言 (0.6365ms)
✔ 自建编号、批量槽位与六段 Token 审计 (1.9941ms)
✔ 世界观骰子锁定任一项后保持不变且只产草稿 (1.7661ms)
✔ 锁入当前世界观只允许画风与主题色，且不发送 locks (0.3501ms)
✔ 成品库只从 details 收 selected/backup，卡片指标不编造 (1.2687ms)
✔ 成品库本地搜索与时间线分组 (1.3561ms)
✔ 试跑出图只提交编译后的 Spec 到统一生成入口 (0.5959ms)
✔ TestReviewViewUsesJudgeNotPoolLike：审图页只用 /review/judge，不直接写卡池 (2.2702ms)
✔ 判定按钮只有三个，且每页只有一个主按钮 (2.1648ms)
✔ 审完给出这批的统计，且文案全中文 (1.2805ms)
✔ 判定走 judge、退格把图放回队头、退出时结束会话 (0.8545ms)
✔ 退格键接到撤回上，其他按键不拦 (0.3684ms)
✔ 导航恰好三个入口：抽卡 / 看图 / 卡池，且已接进 app.js (3.4204ms)
✔ 抽卡页文案全中文，且每页只有一个主按钮 (1.039ms)
✔ 空卡池给出空状态提示，不渲染卡片 (0.441ms)
✔ 看图页显示这张的来源行，并标明只读 (0.4821ms)
✔ 卡池里没看过的卡保持模糊，且不泄露内容 (0.5675ms)
✔ 三页渲染结果都不出现技术编号 (0.8082ms)
✔ 三页文案全部来自词典，没有硬编码 (0.6491ms)
✔ TestArcWarningBlocksPlanUntilAck：Arc 未确认时先出横幅，确认后才发规划请求 (0.748ms)
✔ b：12 个改造页渲染后 .btn-primary 数量 ≤ 1 (20.4754ms)
✔ c：12 个改造页渲染文本不含英文状态词与技术禁词 (4.4688ms)
✔ d：审图页保存前 DOM 文本不外露盲审 token (1.485ms)
✔ 结构：12 页页壳根节点带 data-plain-view，怎么用面板在位 (2.5423ms)
✔ quota：页头白话、采纳按钮与总数在位，主按钮不超过 1 个，无禁词 (32.3749ms)
✔ nightrun：三块纵排、未知说明、旧配方组/新素材组与 data-arm 在位，高级面板折叠 (66.125ms)
✔ review：两个步骤标签与 data-step-tab 在位，四态中文，盲审 token 不外露 (4.4498ms)
✔ 源码扫描：三页显示文案不含禁词字面量 (1.098ms)
✔ nightrun：四个高级折叠在位；失败项可重试、状态不明只查询；主按钮 ≤1 (96.3417ms)
✔ 成品/高级 五页主按钮不超过 1 个 (27.98ms)
✔ 成品/高级 五页无英文状态词与技术禁词 (3.0219ms)
✔ 成品/高级 页头 data-plain-view 与视图一致 (1.9806ms)
✔ 排 15 格关键白话文案在位 (0.5238ms)
✔ 成品库关键白话文案在位 (0.6673ms)
✔ 发布登记关键白话文案在位 (0.4877ms)
✔ 同题换画风关键白话文案在位 (0.4108ms)
✔ 批量编排关键白话文案在位 (0.5324ms)
✔ 素材库 · 精选素材：卡片正面只留图 / 名字 / 入选跑过 / 状态，悬停按钮为「用到当前系列」「详情」 (6.7583ms)
✔ 素材库 · 复核面板：理由占位「为什么可用（至少 4 字）」，按钮为「标为可用」「标为试验」 (1.1195ms)
✔ 素材库 · 只看不用：整页 0 个 button，参考徽标仍是「参考，不可用于生产」 (1.4297ms)
✔ 素材库 · 全部旧素材：编号 / 来源版本折进「详情」折叠区 (2.2784ms)
✔ 词典：准备组用到的状态词均回退为中文 (0.3013ms)
✔ 系列设定：创建表单下拉取值仍闭合（画风 / 光色 / 场景） (1.15ms)
✔ TestSettingsFormNeverSendsPlaceholder：未输入密钥时保存不带 api_key 字段 (2.0304ms)
✔ A/B 分段保留各自分母并给出 selected/backup/rejected/null/total 与已填槽位 (15.0046ms)
✔ 两臂 workflow_template_sha256 不一致时对应元素带标红 class (0.5109ms)
✔ 哈希一致时不加标红 class (1.5633ms)
✔ 参考库标签页渲染后 DOM 中 button 元素数为 0，且只发只读 GET (3.6228ms)
✔ legacy 七轨分组渲染 card_id / track / source_version (2.1082ms)
✔ v3 六轨：风格轨读 review，其余五轨读 catalog 只读接口；加载零写请求 (2.8497ms)
✔ 版本未启用：横幅给出版本下拉、理由输入与启用按钮；已启用只显示灰色小字 (0.5828ms)
✔ 光色/构图/场景/主体四轨各渲染出卡片；读取失败的轨只显示读不到空状态 (0.9774ms)
✔ 左栏五类可点；切换后网格只渲染当前类 (6.3359ms)
✔ 卡片正面 DOM 不含 SUB-SG- / ZM-R / C-3 / C-4 编号前缀 (1.9745ms)
✔ 点卡片开居中弹窗；网格内没有 textarea 或 input (2.8204ms)
✔ 整理后描述不足 12 字：弹窗出现黄色提示，标为可用降级普通按钮 (2.1747ms)
✔ 同 Spec 对比只接受 2–4 个去重 style_id (2.0881ms)
✔ 对比仅 POST 编译接口，并验证 probe/mock 不调用 provider (0.4937ms)
✔ 非 mock、production 或调用 provider 的对比结果被拒绝 (0.8217ms)
✔ 并排摘要以第一个风格为基准，只读展示字数差与占比 (0.5067ms)
[zmf-labels] 词典缺少术语：光线平淡
✔ 对照草稿按槽位分组，A 3 条 / B 3 条 (1.4024ms)
✔ 写入夜跑计划只登记 adopted=false 的草稿 (0.2889ms)
✔ control_recipe_ids 为空点生成时原样显示后端 422 文案 (1.2882ms)
✔ 生成成功后草稿带 adopted=false，写入不发起任何计划请求 (0.7444ms)
✔ 历史行汇总：正常五列有值，未审完显示「审了 N / M」，原因只取前 3 个 (0.9355ms)
✔ 历史行汇总：summary 失败五列回落「—」，不影响其他行 (0.2342ms)
✔ 节点图拒绝任意层级 text/prompt 字段（含驼峰） (3.1258ms)
✔ 节点图校验白名单、参数、flow 与方向 (0.586ms)
✔ 重复连线、超长 ID、非法配额与列表被拒 (0.6682ms)
✔ 连线说明直接读服务端预览，未预览时标注待预览 (0.2646ms)
✔ applySlotPatch：改数后副本更新，总数重算 (0.9735ms)
✔ 改数成功：卡片数字更新、总数重算、角标「已手动改」，主按钮仍为 1 (5.8915ms)
✔ 冻结：弹层显示冻结提示并给跳夜跑按钮，不重试 (2.6768ms)
✔ 晨审台默认暗房，仅明确宣纸偏好时关闭 (1.0667ms)
✔ 批注使用 16 类原因，自由备注保持元数据草稿 (0.8777ms)
✔ 大图点选坐标归一化并钳制到 0–1 (0.2909ms)
✔ 批注可用性：无图、图片丢失、无 evidence 映射都禁止写入（本地恢复卡不触发云端重拉） (0.2818ms)
✔ 同 Spec 时间线按重跑时间排列，不同 Spec 分组 (11.0003ms)
✔ 保存前盲审渲染文本不含 catalog_mode / legacy_recipe / ZR2- / ST-SG- (0.5593ms)
✔ 保存成功后按 Tab 才揭晓元数据与只读编译提示词 (0.4464ms)
✔ 队列请求固定带 blind=true，保存后走 reveal 接口揭晓 (1.3051ms)
✔ 淘汰不选原因且未勾暂不归因时，不发出任何保存请求 (1.5897ms)
✔ v3 风格轨复核视图：面板挂在弹窗复核控件上，只取前 5 条 logs (2.3775ms)
✔ 复核页：不填 reason 点按钮不发写请求；填满 4 字后请求体含 reason 且 confirmed===true (0.6005ms)
✔ 复核错误（422）原样回显服务端文案，按钮恢复可点 (0.3222ms)
✔ reason 校验与状态请求体形状写死 (0.7728ms)
✔ 世界观 style 下拉只列 v3 production/review_pending，且无 FA- / CR- 前缀 (2.8218ms)
✔ 世界观 lamp 下拉恰为 C-37~C-42 (0.2426ms)
✔ 世界观 scene_family 下拉只列 v3 场景族，且不吃非 scene_family 轨 (0.4896ms)
✔ 创建表单下拉取自 worldCreateOptions：styles / lamps / sceneFamilies 三者闭合 (0.5372ms)
✔ 模板 ST-SG-01 一键填充 style_id / lamp_id / scene_family_ids (0.5252ms)
✔ 系列设定：本页 btn-primary 恰好 1 个 (3.9497ms)
✔ 角色名不进题目输入框；空题目输入框为空 (1.4992ms)
✔ 参考图加载失败：隐藏 broken img，回退首字占位块 (0.9572ms)
[zmf-labels] 词典缺少术语：some_unknown_status
[zmf-labels] 词典缺少术语：null
✔ 第四节词典逐条在册，中文与方案一致 (1.1485ms)
✔ 流程状态词在册，中文与方案一致 (0.2228ms)
✔ 段3 整合补键在册，中文与口径一致 (0.1433ms)
✔ FIX2 接线补键在册，中文与口径一致 (0.1041ms)
✔ S1–S6 中文决定与方案完全一致 (0.1177ms)
✔ t() 命中返回中文；未知键回退原键本身，不抛错、不返回 undefined (0.6461ms)
✔ hint() 返回说明，无说明返回空串 (0.7854ms)
✔ info() 产出 ⓘ 且 title 带悬停说明 (0.3257ms)
✔ statusLabel 经词典输出纯中文，与 t() 一致 (0.2523ms)
ℹ tests 179
ℹ suites 0
ℹ pass 179
ℹ fail 0
ℹ cancelled 0
ℹ skipped 0
ℹ todo 0
ℹ duration_ms 559.1267
=== EXIT: 0 ===
```

### 2.4 测试总数与已知情况

| 项 | 数值 | 统计方式 |
|---|---|---|
| Go 顶层测试通过数 | **606** | `go test -count=1 -v ./...` 输出中 `^--- PASS:` 行数 |
| Go 顶层测试失败数 | **0** | `^--- FAIL:` 行数 |
| Go 跳过数 | **7** | `^\s*--- SKIP:` 行数 |
| 前端测试总数 | **179**（pass 179 / fail 0 / skipped 0） | `node --test` 尾部 `ℹ` 汇总 |

**7 条既有环境门控 skip（如实记录，不算失败）**：

| 测试 | 所在文件 | skip 原因（原文） |
|---|---|---|
| `TestLiveHostDiscoveryReport` | `internal/harnesses/discover_test.go` | `discover_test.go:249: set ZMF_LIVE_PROBE=1 to inspect live host harness discovery` |
| `TestValidateAllowsLocalPathAndResolvesSymlink` | `internal/localpath/localpath_test.go` | `localpath_test.go:35: symlink unavailable: ... A required privilege is not held by the client.` |
| `TestGolden` | `internal/prompt/prompt_test.go` | `prompt_test.go:20: skill checkout not available` |
| `TestAgainstPython` | `internal/prompt/prompt_test.go` | `prompt_test.go:20: skill checkout not available` |
| `TestHelperApplyV060ToV061` | `internal/updater/updater_test.go` | `updater_test.go:252: set ZMF_TEST_APPLY_BASE to run live self-swap verification` |
| `TestRealCatalogContract` | `internal/zmf/compile/real_contract_test.go` | `real_contract_test.go:24: set ZMF_SOURCE_REPO for the read-only production catalog check` |
| `TestLoadRejectsSymlink` | `internal/zmf/workflow/workflow_test.go` | `workflow_test.go:85: symlinks unavailable: ... A required privilege is not held by the client.` |

这 7 条全部位于 P8 未触及的文件中（`git diff zmf-gacha-p7 --stat` 的 41 个改动文件里不含这 6 个文件），属于既有环境门控，不是 P8 引入。

**已知偶发超时项**：`internal/jobs` 的 `TestDefaultWorkersIsFiveAndQueuesExcess` 在本次基线中**未出现**超时（`internal/jobs 6.130s ok`），未做任何修改。

---

## 3. 变异方法

### 3.1 工具

| 文件 | 作用 |
|---|---|
| `C:\zmf-verify\gen_mutations.py` | 变异定义（Python 字面量写锚点，保证制表符/换行精确），导出 `mutations.json` |
| `C:\zmf-verify\mutations.json` | 56 条变异定义（可复现的输入） |
| `C:\zmf-verify\mutate.py` | 变异执行器：锚点唯一性校验 → 记 sha256 → 落盘变异 → 跑映射的那一条测试 → 立刻还原 → 校验 sha256 |
| `C:\zmf-verify\probe_extra.py` | 追加探测（见 §4.3），单独记录，不计入 56 条主表 |
| `C:\zmf-verify\cover_agg.py` | 按 `file:line` 汇总 coverprofile |

### 3.2 锚点唯一性（count == 1）的执行方式

`mutate.py` 在落盘任何改动之前先执行：

```python
raw = read_raw(path)              # 二进制读入，保留原始字节
before_sha = sha256_bytes(raw)    # 记录原始 sha256
text = raw.decode("utf-8")
count = text.count(m["old"])      # 精确子串计数
if count != 1:
    rec["verdict"] = "anchor_error"   # 不执行，直接记账
    continue
```

- 预检（`python mutate.py --dry`）输出：**56 条锚点全部 `count == 1`**（证据：`C:\zmf-verify\logs\mutations_result.json` 中每条的 `anchor_count` 字段）。
- 过程中有 1 条（M54）因锚点是另一条 3 制表符行的子串而 `count == 2`，被判 `anchor_error` 不执行；随后把锚点扩成整块 `if` 语句后重跑通过。最终 56 条**全部** `anchor_count == 1`。

### 3.3 还原与 sha256 校验的执行方式

每条变异在 `try / finally` 中执行，`finally` 无条件把**原始字节**写回：

```python
try:
    write_raw(path, mutated.encode("utf-8"))
    proc = subprocess.run(cmd, cwd=root, env=env, ...)
    ...
finally:
    write_raw(path, raw)          # 原始字节写回，不做任何重新编码
after_sha = sha256_bytes(read_raw(path))
rec["restore_ok"] = (after_sha == before_sha)
if not rec["restore_ok"]:
    rec["verdict"] = "restore_error"
```

结果：**56/56 条 `restore_ok == true`，0 条 `restore_error`**（字段见 `mutations_result.json` 的 `sha256_before` / `sha256_after` / `restore_ok`）。

全部变异结束后另做一次**全树**校验：副本 990 个文件逐个与仓库同路径文件比对 SHA-256，结果 **0 处不一致**（命令：`Get-ChildItem -Recurse -File C:\zmf-verify\p8-copy` + `Get-FileHash -Algorithm SHA256`）。

### 3.4 判定口径

- `exit != 0` 且输出不含编译错误特征 → **killed**
- `exit == 0` → **survived**
- 输出命中编译错误特征（`[build failed]` / `declared and not used` / `undefined:` / `cannot use ` 等 14 条正则）→ **compile_error**（单列，不算 killed）

### 3.5 编译错误的处理（如实记录）

首轮有 2 条变异落到编译错误，**未计入 killed**，随后改成语义等价但可编译的形式重跑：

| 编号 | 首轮变异 | 编译错误原文 | 修正后变异 | 修正后结果 |
|---|---|---|---|---|
| M21 | `ValidateURL` 条件改为 `if err != nil {` | `internal\config\cloud.go:228:2: declared and not used: parsed` | 改为 `if err != nil \|\| (parsed.Host == "" && parsed.Scheme != "") {` | **killed** |
| M33 | `sha256.Sum256(raw)` → `sha256.Sum256([]byte("constant"))` | `internal\zmf\gene\init406.go:83:3: declared and not used: raw` | 改为 `sha256.Sum256([]byte("constant" + fmt.Sprint(len(raw))))` | **killed** |

最终统计中 **编译错误 0 条**。

---

## 4. 逐条变异表

### 4.1 汇总

| 指标 | 数值 |
|---|---|
| 变异总数 | 56 |
| **killed** | **51** |
| **survived** | **5** |
| 编译错误 | 0（首轮 2 条已修正重跑） |
| anchor_error | 0（最终） |
| restore_error | 0 |
| 覆盖的新测试 | T-P8-01 .. T-P8-30，**30/30 每条至少一条 killed** |

### 4.2 逐条明细

| 编号 | 测试 | 被变异文件 | 变异内容（old → new） | 结果 | 失败断言原文（节选） |
|---|---|---|---|---|---|
| M01 | T-P8-01 | `internal\zmf\geneengine\compile_tasks.go` | `\t\tif renderErr != nil {\n\t\t\tresult.Failures = append(...)\n\t\t\tresult.FailedJobs++\n\t\t\tcontinue\n\t\t}` → 同上但 `continue` 换成 `return result, renderErr` | **killed** | compile_tasks_test.go:91: 部分失败应 200，实际 500，body={"code":"COMPILE_INTERNAL","error":"编译内部错误"} |
| M02 | T-P8-01 | `internal\zmf\geneengine\compile_tasks.go` | `\t\t\tStatus:       nightrun.TaskFailed,` → `\t\t\tStatus:       nightrun.TaskQueued,` | **killed** | compile_tasks_test.go:112: 坏 job 状态 = "queued", 期望 failed |
| M03 | T-P8-02 | `internal\zmf\geneengine\compile_tasks.go` | `\tif result.Total > 0 && result.QueuedJobs == 0 {` → `... && false {` | **killed** | compile_tasks_test.go:127: 整批失败应 422，实际 200，body={"failed":5,"plan_id":"plan-compile","queued":0,"total":5} |
| M04 | T-P8-02 | `internal\zmf\geneengine\compile_tasks.go` | `\t\t\t"code":    CodeCompileAllFailed,` → `\t\t\t"code":    "E_SOMETHING_ELSE",` | **killed** | compile_tasks_test.go:131: code = E_SOMETHING_ELSE, 期望 E_COMPILE_ALL_FAILED |
| M05 | T-P8-03 | `internal\zmf\geneengine\compile_tasks.go` | `\t\tresult.QueuedJobs++\n\t}\n\treturn result, nil\n}` → 在 `return` 前插入「把每个失败 job 也 append 进 result.Lines」 | **killed** | compile_tasks_test.go:171: tasks.json 任务行 = 5, 期望 4 |
| M06 | T-P8-04 | `internal\nightrun\scheduler.go` | ``OutputDirectory string `json:"output_directory"` `` → `` `json:"output_dir"` `` | **killed** | outputdir_test.go:91: status output_dir = <nil>, 期望 C:/ComfyUI/output |
| M07 | T-P8-04 | `internal\nightrun\scheduler.go` | `\ts.outputDir, s.outputKnown = directory, true` → `..., false` | **survived** | （测试仍通过，无失败输出） |
| M08 | T-P8-04 | `internal\server\h_gacha.go` | `\t\t\tif event.EventType != "output_dir_resolved" {` → `"output_dir_resolved_never"` | **killed** | outputdir_test.go:91: status output_dir = <nil>, 期望 C:/ComfyUI/output |
| M09 | T-P8-05 | `internal\nightrun\reconcile.go` | `\t\tMissing: ArtifactsUnknown,` → `\t\tMissing: ArtifactsKnown,` | **killed** | outputdir_test.go:135: 对账 missing = known, 期望 "unknown"（来源未知不得报成零缺失） |
| M10 | T-P8-05 | `internal\server\h_gacha.go` | `\t_, sourceKnown := d.run.resolvedOutputDir(r.Context(), planID)` → `\tsourceKnown := true\n\t_, _ = d.run.resolvedOutputDir(...)` | **killed** | outputdir_test.go:135: 对账 missing = known, 期望 "unknown"（来源未知不得报成零缺失） |
| M11 | T-P8-05 | `internal\server\h_gacha.go` | `\tif directory, known := d.run.resolvedOutputDir(r.Context(), planID); known {` → `...; known \|\| true {` | **killed** | outputdir_test.go:116: status output_dir = （present=true）, 期望 null |
| M12 | T-P8-06 | `internal\zmf\pool\pool.go` | `\treviewer := strings.TrimSpace(body.ReviewerType)` → 追加「空则回落 ReviewerHuman」 | **killed** | pool_test.go:576: 缺 reviewer_type 状态码 = 200, 期望 422, body={"card":{"card_id":"card-1012a51e9b6e6222",...}} |
| M13 | T-P8-07 | `internal\zmf\pool\pool.go` | `\treviewer := strings.TrimSpace(body.ReviewerType)` → 追加「== "ai" 时改成 ReviewerHuman」 | **killed** | pool_test.go:603: reviewer_type=ai 状态码 = 200, 期望 422, body={"card":{"card_id":"card-6fd92d9f0e5e81af",...}} |
| M14 | T-P8-08 | `internal\zmf\pool\pool.go` | `Like` 里 `\tif reviewerType != ReviewerHuman {\n\t\treturn ErrNotHuman\n\t}` → `return nil` | **killed** | pool_test.go:624: pool.Like(auto) 错误 = <nil>, 期望 ErrNotHuman |
| M15 | T-P8-09 | `web\js\app.js` | `  { id: "gacha-judge", name: "审图", items: GACHA_REVIEW_NAV },` → 追加 `, collapsed: true` | **killed** | AssertionError [ERR_ASSERTION]: 顶层导航缺 gacha-review，实际 gacha,look,pool |
| M16 | T-P8-09 | `web\js\app.js` | `  "gacha-review": renderReviewPage,` → `  "gacha-review-x": renderReviewPage,` | **killed** | AssertionError [ERR_ASSERTION]: VIEWS 必须注册审图页 |
| M17 | T-P8-10 | `web\js\views\gacha.js` | `label: t("nav_gacha_draw")` → `label: "抽卡"` | **killed** | AssertionError [ERR_ASSERTION]: ./views/gacha.js 的导航条目不得硬编码中文文案（actual: true, expected: false） |
| M18 | T-P8-10 | `web\js\views\gacha-review.js` | `label: t("nav_gacha_judge")` → `label: "审图"` | **killed** | AssertionError [ERR_ASSERTION]: ./views/gacha-review.js 的导航条目必须走 t() |
| M19 | T-P8-11 | `internal\config\cloud.go` | `view()` 里 `"api_key_set": ...` → 追加一行 `"api_key": cfg.APIKey,` | **killed** | cloud_test.go:74: 响应体泄露了密钥: {"allow_image_upload":false,"api_key":"stub-key","api_key_set":true,...} |
| M20 | T-P8-12 | `internal\config\cloud.go` | `\tif body.APIKey != nil && strings.TrimSpace(*body.APIKey) != "" {` → `\tif body.APIKey != nil {` | **killed** | cloud_test.go:116: 空密钥不得清掉旧值: {"api_key_set":false,...} |
| M21 | T-P8-13 | `internal\config\cloud.go` | `\tif err != nil \|\| (parsed.Scheme != "http" && parsed.Scheme != "https") \|\| parsed.Host == "" {` → `\tif err != nil \|\| (parsed.Host == "" && parsed.Scheme != "") {` | **killed** | cloud_test.go:138: 非法 base_url 状态码 = 200, 期望 422 |
| M22 | T-P8-13 | `internal\config\cloud.go` | `Code: "config_invalid_url"` → `Code: "config_bad_url"` | **killed** | cloud_test.go:147: code = "config_bad_url", 期望 config_invalid_url |
| M23 | T-P8-14 | `internal\config\cloud.go` | `Compose` 的 `pick`：`getenv` 优先 → `rows[key]` 优先 | **killed** | cloud_test.go:172: 生效 base_url = "https://from-table.example", 期望环境变量值 |
| M24 | T-P8-15 | `internal\zmf\director\plan.go` | `http.StatusServiceUnavailable, "config_missing", ...` → `http.StatusBadGateway, "config_missing", ...` | **killed** | config_missing_test.go:67: 未配置云端时状态码 = 502, 期望 503 |
| M25 | T-P8-15 | `internal\zmf\director\plan.go` | `"尚未配置 AI 服务，请在设置页填写"` → `"AI service not configured"` | **killed** | config_missing_test.go:80: 错误提示应为中文且指明设置页: "AI service not configured" |
| M26 | T-P8-16 | `web\js\views\settings-cloud.js` | `  if (key !== "") payload.api_key = key;` → `  payload.api_key = key;` | **killed** | AssertionError [ERR_ASSERTION]: 未输入密钥时请求体不得带 api_key |
| M27 | T-P8-16 | `web\js\views\settings-cloud.js` | `keyInput.setAttribute("placeholder", ...)` → 追加 `keyInput.value = "••••••";` | **killed** | AssertionError [ERR_ASSERTION]: 密钥永不回显到输入框（actual: '••••••', expected: ''） |
| M28 | T-P8-17 | `internal\zmf\schemacheck\schemacheck.go` | `Expected` 删掉 `"zmf_pool_weights",` | **killed** | schemacheck_test.go:38: Found 总数 = 15, 期望等于清单总数 14 |
| M29 | T-P8-17 | `internal\zmf\schemacheck\schemacheck.go` | `Expected` 删掉 `"cloud_config",` | **killed** | schemacheck_test.go:38: Found 总数 = 15, 期望等于清单总数 14 |
| M30 | T-P8-18 | `internal\zmf\schemacheck\schemacheck.go` | `EnsureAll` 的 `before` 校验后追加「`before.TotalFound > 0` 就报错」 | **killed** | schemacheck_test.go:56: 第二次 EnsureAll 失败: schemacheck: 已经建过表 |
| M31 | T-P8-19 | `internal\zmf\schemacheck\schemacheck.go` | `Verify` 去掉 `report.Missing = append(report.Missing, name+":"+table)` | **killed** | schemacheck_test.go:95: Missing = [], 期望恰好一条 |
| M32 | T-P8-19 | `internal\zmf\schemacheck\schemacheck.go` | `EnsureAll` 的 `if len(damaged) > 0 { return fmt.Errorf(...) }` → `if len(damaged) > 0 { _ = damaged }` | **killed** | schemacheck_test.go:103: 缺表时 EnsureAll 必须报错，不能悄悄补齐 |
| M33 | T-P8-20 | `internal\zmf\gene\init406.go` | `\t\tsum := sha256.Sum256(raw)` → `\t\tsum := sha256.Sum256([]byte("constant" + fmt.Sprint(len(raw))))` | **killed** | init406_test.go:71: SHA-256 重复: 344fba5b30789319e01c10b6059d9148d19a304036225e89cbb407beab5e47a4 |
| M34 | T-P8-20 | `internal\zmf\gene\init406.go` | 「没有 sidecar」warning 那行 → `_ = entry` | **killed** | init406_test.go:76: 没有 sidecar 的图应各记一条 warning，实际 0 条: [] |
| M35 | T-P8-21 | `internal\zmf\gene\init406.go` | `image.ImageID = trimmed` → `image.ImageID = image.ImageID` | **killed** | init406_test.go:106: sidecar 字段没有生效: {ImageID:a TaskID:task-from-sidecar ...} |
| M36 | T-P8-21 | `internal\zmf\gene\init406.go` | `\t\timage.TaskID = strings.TrimSpace(payload.TaskID)` → `\t\timage.TaskID = ""` | **killed** | init406_test.go:106: sidecar 字段没有生效: {ImageID:img-from-sidecar TaskID: ...} |
| M37 | T-P8-22 | `internal\zmf\gene\init406.go` | 读失败分支 `return nil` → `return readErr` | **killed** | init406_test.go:135: 单个文件读失败不得中断整批, err=模拟不可读 |
| M38 | T-P8-22 | `internal\zmf\gene\init406.go` | `fmt.Sprintf("%s: 读取失败", entry.Name())` → `"读取失败"` | **killed** | init406_test.go:147: warnings 应含不可读的文件名: [... 读取失败 ...] |
| M39 | T-P8-23 | `internal\zmf\gene\init406.go` | `\tif total > 0 {` → `\tif total > 0 && false {` | **killed** | init406_test.go:182: 接口第二次调用状态码 = 200, 期望 409 |
| M40 | T-P8-23 | `internal\zmf\gene\init406.go` | `NewEntries: report.Inserted,` / `Skipped: report.Skipped,` 互换 | **killed** | init406_test.go:164: 第一次报告 = {Total:5 NewEntries:0 Skipped:5 ...} |
| M41 | T-P8-24 | `internal\nightrun\startup.go` | `"出图环境还没准备好："` → `"environment not ready: "` | **killed** | startup_test.go:37: 原因应是中文提示: "environment not ready: ComfyUI 缺少节点类 KSampler；..." |
| M42 | T-P8-24 | `internal\nightrun\startup.go` | `case PreflightBlock:` 分支开头插入 `out.Result = PreflightWarn` | **killed** | startup_test.go:28: result = "warn", 期望 block |
| M43 | T-P8-25 | `internal\server\h_gacha.go` | `guardStart` 的预检闸 `reason != ""` → `reason != "" && false` | **survived** | （测试仍通过，无失败输出） |
| M44 | T-P8-25 | `internal\server\h_gacha.go` | `guardStart` 的 `"E_PREFLIGHT_BLOCKED"` → `"E_PREFLIGHT_BLOCKED_X"` | **survived** | （测试仍通过，无失败输出） |
| M45 | T-P8-26 | `internal\nightrun\startup.go` | 连接失败分支 `Result:    PreflightWarn,` → `Result:    PreflightBlock,` | **killed** | preflight_startup_test.go:94: 连不上应按 warn 处理, 实际 "block" |
| M46 | T-P8-27 | `internal\nightrun\startup.go` | 连接失败分支 `Reachable: false,` → `Reachable: true,` | **killed** | startup_test.go:75: 桩已关闭，Reachable 应为 false |
| M47 | T-P8-28 | `web\js\arc-detect.js` | `    if (!gl) return false;` → `    if (!gl) throw new Error("no webgl");` | **survived** | （测试仍通过，无失败输出） |
| M48 | T-P8-28 | `web\js\arc-detect.js` | `    if (!ext) return false;` → `    if (!ext) throw new Error("no debug ext");` | **survived** | （测试仍通过，无失败输出） |
| M49 | T-P8-29 | `web\js\arc-detect.js` | `/intel.{0,12}arc/i` → `/nvidia/i` | **killed** | AssertionError [ERR_ASSERTION]: Expected values to be strictly equal（actual: false, expected: true） |
| M50 | T-P8-29 | `web\js\arc-detect.js` | `return /intel.{0,12}arc/i.test(String(renderer));` → `return true;` | **killed** | AssertionError [ERR_ASSERTION]: Expected values to be strictly equal（actual: true, expected: false） |
| M51 | T-P8-30 | `web\js\views\gacha.js` | `    if (!arcDetected \|\| acked(storage)) {` → `    if (true \|\| !arcDetected \|\| acked(storage)) {` | **killed** | AssertionError [ERR_ASSERTION]: Arc 未确认时必须出页内横幅（actual: null, expected: true） |
| M52 | T-P8-30 | `web\js\views\gacha.js` | 确认按钮回调去掉末尾的 `send();` | **killed** | AssertionError [ERR_ASSERTION]: 确认之后才发一次规划请求（actual: 0, expected: 1） |
| M53 | T-P8-25 | `internal\server\h_gacha.go` | `handleRunStart` 的内联预检闸 `reason != ""` → `reason != "" && false` | **killed** | preflight_startup_test.go:67: code = "COMPILE_FAILED", 期望 E_PREFLIGHT_BLOCKED |
| M54 | T-P8-25 | `internal\server\h_gacha.go` | `handleRunStart` 的内联预检闸 `"E_PREFLIGHT_BLOCKED"` → `"E_PREFLIGHT_BLOCKED_X"` | **killed** | preflight_startup_test.go:67: code = "E_PREFLIGHT_BLOCKED_X", 期望 E_PREFLIGHT_BLOCKED |
| M55 | T-P8-28 | `web\js\arc-detect.js` | `    if (!gl) return false;` → `    if (!gl) return true;` | **killed** | AssertionError [ERR_ASSERTION]: Expected values to be strictly equal |
| M56 | T-P8-28 | `web\js\arc-detect.js` | `    if (!ext) return false;` → `    if (!ext) return true;` | **killed** | AssertionError [ERR_ASSERTION]: 没有调试扩展时也必须返回 false（actual: true） |

### 4.3 追加探测（不计入 56 条主表）

M43 / M44 只跑映射的 T-P8-25 时 survived，但全仓合并 coverprofile 显示 `guardStart` 的预检闸分支**确实被执行过**。为确认「到底有没有任何测试守得住这道闸」，把同一处变异对整个 `./internal/zmf/...`（含 `routes_test.go` 与 `e2e`）跑了一遍：

| 编号 | 变异 | 目标 | 结果 | 还原 |
|---|---|---|---|---|
| P01 | `guardStart` 预检闸整段失效（`&& false`） | `./internal/zmf/...`（15 个包全 ok） | **survived** | ✅ |
| P02 | `guardStart` 预检闸错误码改名 | `./internal/zmf/...`（15 个包全 ok） | **survived** | ✅ |

补充定位：`go test -coverpkg=./internal/server` 逐包跑结果显示，`h_gacha.go:240.66,243.4` 这一块（预检闸的 `writeGachaError` + `return`）**只被 `internal/zmf` 一个包执行到**（`probe_internal_zmf.out` count=1），而 `internal/server`、`internal/zmf/e2e`、`internal/desktop` 均为 count=0。结合 P01/P02 survived 可判定：`internal/zmf` 的 `TestAllManifestRoutesMounted` 只是「顺带」跑过这道闸，它对该路由的断言只有「不是 405」+「Content-Type 是 JSON」，**把闸关掉后请求落到 `directorMux` 返回 422 JSON，断言照样通过**。

---

## 5. 覆盖率

### 5.1 方法

- 逐包 coverprofile（任务书要求的主口径）：
  `go test -count=1 -coverprofile=C:\zmf-verify\cover\<pkg>.out <pkg>`，8 个包各一份。
- 补充口径（全仓合并）：`go test -count=1 -coverpkg=<8 个包> -coverprofile=C:\zmf-verify\cover\combined.out ./...`。
  **说明**：只跑 8 个包时 `h_gacha.go` 只有 43.3%，因为 `internal/zmf`（`routes_test.go` 会挂载并探测全部 34 条路由）不在其中；把 `./...` 全量跑进来后是 78.3%。表中两列都给。
- 汇总脚本 `cover_agg.py` 按 coverprofile 的 `file:startLine.startCol,endLine.endCol numStmts count` 逐块解析，按文件累加 `numStmts`（语句数）与「`count > 0` 的 `numStmts`」（已覆盖语句数）。
- **`_test.go` 不被插桩**：Go 的 coverprofile 只包含被测包的生产 `.go` 文件，测试文件本身不产生覆盖块，因此测试代码无覆盖率数字。替代证据：§4 的 56 条变异表已逐条证明测试**确实执行并断言**了对应生产代码路径（51 条 killed）；§5.3 给出关键函数的逐函数覆盖率作为交叉印证。

### 5.2 逐文件语句覆盖率

| 生产文件 | 逐包 coverprofile | 全仓合并（`./...`） |
|---|---|---|
| `internal/nightrun/scheduler.go` | 352 / 413 = **85.2%** | 381 / 413 = **92.3%** |
| `internal/nightrun/reconcile.go` | 44 / 69 = **63.8%** | 57 / 69 = **82.6%** |
| `internal/nightrun/startup.go` | 23 / 30 = **76.7%** | 23 / 30 = **76.7%** |
| `internal/zmf/geneengine/compile_tasks.go` | 56 / 87 = **64.4%** | 58 / 87 = **66.7%** |
| `internal/zmf/schemacheck/schemacheck.go` | 84 / 118 = **71.2%** | 84 / 118 = **71.2%** |
| `internal/zmf/gene/init406.go` | 57 / 75 = **76.0%** | 61 / 75 = **81.3%** |
| `internal/config/cloud.go` | 88 / 136 = **64.7%** | 90 / 136 = **66.2%** |
| `internal/zmf/pool/pool.go` | 252 / 372 = **67.7%** | 280 / 372 = **75.3%** |
| `internal/zmf/director/plan.go` | 250 / 339 = **73.7%** | 260 / 339 = **76.7%** |
| `internal/server/h_gacha.go` | 193 / 446 = **43.3%** | 349 / 446 = **78.3%** |
| **10 个文件合计** | 1399 / 2085 = **67.1%** | **1643 / 2085 = 78.8%** |

（逐包列的合计按各包 profile 各自统计；`h_gacha.go` 的差异来自 `internal/zmf` 未纳入逐包轮次。）

### 5.3 关键函数覆盖率（全仓合并 profile，`go tool cover -func`）

| 函数 | 覆盖率 | 备注 |
|---|---|---|
| `nightrun/scheduler.go:200 OutputDirectory` | 78.9% | P8 新增（`/system_stats` 解析） |
| `nightrun/scheduler.go:338 OutputDir` | 100.0% | P8 新增 |
| `nightrun/scheduler.go:347 resolveOutputDir` | 100.0% | P8 新增 |
| `nightrun/scheduler.go:790 adopt` | 80.0% | P8 改动（ComfyUI 目录回落） |
| `nightrun/reconcile.go:43 ReconcileArtifacts` | **65.0%** | P8 新增；unknown 分支的状态计数 L69–L76 未覆盖 |
| `nightrun/reconcile.go:88 Reconcile` | 89.1% | |
| `nightrun/startup.go:29 Blocked` | 100.0% | P8 新增 |
| `nightrun/startup.go:36 RunStartupPreflight` | 75.0% | P8 新增 |
| `nightrun/startup.go:78 firstMessages` | 76.9% | P8 新增 |
| `geneengine/compile_tasks.go:97 Compile` | 64.3% | P8 新增；L107–L126 三条隔离分支部分未覆盖 |
| `geneengine/compile_tasks.go:177 persist` | 72.2% | P8 新增 |
| `geneengine/compile_tasks.go:220 Handle` | 64.7% | P8 新增 |
| `geneengine/compile_tasks.go:88 writeCompileError` | **0.0%** | 编译接口错误分支无任何测试 |
| `schemacheck/schemacheck.go:124 Verify` | 89.7% | P8 新增 |
| `schemacheck/schemacheck.go:171 EnsureAll` | 73.9% | P8 新增 |
| `schemacheck/schemacheck.go:209 openAll` | 73.5% | P8 新增 |
| `schemacheck/schemacheck.go:164 missingError` | **0.0%** | 「建表后仍缺表」兜底分支无测试 |
| `gene/init406.go:60 ScanBatchDir` | 80.5% | P8 新增 |
| `gene/init406.go:126 Init406Cache` | 90.0% | P8 新增 |
| `gene/init406.go:161 handleInit` | 77.8% | P8 新增 |
| `config/cloud.go:179 Compose` | 72.7% | P8 新增 |
| `config/cloud.go:206 LoadCloudConfig` | 90.0% | P8 新增 |
| `config/cloud.go:223 ValidateURL` | 85.7% | P8 新增 |
| `config/cloud.go:236 ValidateTimeout` | **0.0%** | 1–600 秒边界无任何测试 |
| `config/cloud.go:66 MaskKey` | **0.0%** | 生产代码无调用者（见 §7 观察 4） |
| `config/cloud.go:296 handlePost` | 48.8% | 保存接口近半未覆盖 |
| `config/cloud.go:260 view` | 100.0% | 密钥不回传的核心 |
| `director/plan.go:292 cloudClient` | （见下） | P8 新增 |
| `server/h_gacha.go:234 guardStart` | 75.0% | `schemaError` 分支（L236–L239）未覆盖 |
| `server/h_gacha.go:249 handleStartupPreflight` | 100.0% | P8 新增 |
| `server/h_gacha.go:254 handleSchema` | 60.0% | P8 新增；L256–L259 错误分支未覆盖 |
| `server/h_gacha.go:787 resolvedOutputDir` | 94.1% | P8 新增 |
| `server/h_gacha.go:816 handleRunStart` | 65.6% | P8 改动 |
| `server/h_gacha.go:923 handleRunReconcile` | 60.0% | P8 改动 |

`director/plan.go` 的 `cloudClient` 未在 `go tool cover -func` 的筛选里单独出现（该函数体被归到 `Plan`/`cloudClientChat` 的块中）；M24 / M25 两条变异已直接证明 `writeError` 里 `ErrCloudConfigMissing → 503 config_missing` 的映射被 T-P8-15 守住。

### 5.4 覆盖率要点

- 10 个 P8 触及的生产文件合计 **78.8%**（全仓合并口径），最低的是 `compile_tasks.go` 66.7% 与 `cloud.go` 66.2%。
- 3 个 0% 的 P8 新增函数：`writeCompileError`、`ValidateTimeout`、`MaskKey`；1 个 0% 的 P8 新增分支：`schemacheck.missingError`。
- `h_gacha.go` 的 `guardStart` 75.0%：`schemaError` 分支从未被任何测试触发（`schema_incomplete` 503 无测试）。

---

## 6. 断言放宽核查（仓库内只读，`git diff zmf-gacha-p7 -- <file>`）

| 文件 | 逐行结论 | 判定 |
|---|---|---|
| `internal/zmf/pool/pool_test.go` | 唯一对既有代码的改动是 `likeViaAPI` 夹具：请求体新增 `"reviewer_type": ReviewerHuman`（因为生产侧 P8 取消了缺省回落，不加就必然 422）。原有断言 `if rr.Code != http.StatusOK { t.Fatalf(...) }` **一字未改**。其余 75 行全是新增：`poolRowCount` 辅助函数 + T-P8-06/07/08 三条新测试。 | **只改夹具（生产行为变更的必要适配）+ 只增强**。未放宽任何断言。 |
| `internal/zmf/routes_test.go` | 唯一改动：`const wantRouteCount = 29` → `34`。断言本身 `if len(zmf.ZMFRoutes) != wantRouteCount { t.Fatalf("路由表应恰好 %d 条，实际 %d 条", ...) }` **保持精确相等**（不是 `>=`）。核对：`git diff zmf-gacha-p7 -- internal/zmf/routes_manifest.go` 显示 P8 恰好新增 **5 条路由**（`GET /api/zmf/settings/cloud`、`POST /api/zmf/settings/cloud/save`、`GET /api/zmf/system/schema`、`POST /api/zmf/gene/init-406`、`GET /api/zmf/nightrun/preflight/startup-result`），29 + 5 = 34 属实。 | **只增强（计数随合法新增路由同步更新）**。断言强度未降。 |
| `internal/nightrun/scheduler_p7fix_test.go` | 唯一改动：`NewHTTPComfy("http://127.0.0.1:8188/", nil)` → `NewHTTPComfy("http://127.0.0.1:8189/", nil)`。断言 `if err != nil { t.Fatalf("合法回环地址: %v", err) }` **一字未改**，测的仍是「合法回环地址能构造成功」。 | **只改夹具**（把真实 ComfyUI 端口字面量换掉，符合「不连真实 ComfyUI」约束）。未放宽断言。 |
| `internal/nightrun/preflight_test.go` | 唯一改动是**注释**：`// here touches 127.0.0.1:8188 or port 3415.` → `// here touches a real ComfyUI endpoint or port 3415.`。无任何代码或断言改动。 | **只改注释**。未放宽断言。 |
| `web/js/views/gacha.test.js` | 唯一改动是文件末尾**追加** 34 行 T-P8-30（`TestArcWarningBlocksPlanUntilAck`）。既有 4 条测试（`导航恰好三个入口`、`抽卡页文案全中文`、`空卡池给出空状态提示`、`三页文案全部来自词典` 等）**一行未改**。 | **只增强**。未放宽断言。 |

**结论：5 个文件全部为「只增强 / 只改夹具 / 只改注释」，未发现任何断言放宽。**

---

## 7. 问题清单

### 7.1 阻断项

**无。** 未发现任何会导致本次验收判 FAIL 的问题：基线全绿、30 条新测试全部可被打红、既有测试无断言放宽、未发现生产代码行为缺陷、副本与仓库 990 文件 sha256 全等。

### 7.2 低风险观察 / 测试缺口

**观察 1（本次验收最重要的发现）：`POST /api/zmf/gacha/plan`（「开始抽卡」入口）上的启动预检闸没有任何断言守护。**

- 证据：M43（把 `guardStart` 的预检闸整段 `&& false`）与 M44（把错误码改成 `E_PREFLIGHT_BLOCKED_X`）对 T-P8-25 **survived**；追加探测 P01 / P02 对整个 `./internal/zmf/...` 也 **survived**（15 个包全 `ok`）。
- 定位：`h_gacha.go:240.66,243.4` 这块只被 `internal/zmf` 的 `TestAllManifestRoutesMounted` 顺带执行到（`probe_internal_zmf.out` count=1），而该测试对这条路由只断言「不是 405」+「Content-Type 是 JSON」，把闸关掉后请求落到 `directorMux` 返回 422 JSON，断言照样通过。
- 交叉印证：T-P8-25 实际守的是 `handleRunStart`（`h_gacha.go:833–836`）里**另一份内联预检闸**——M53 / M54 打这一处即 killed。也就是说生产代码里有**两道**预检闸（`guardStart` 一道、`handleRunStart` 内联一道），只有后者有测试。
- 影响：P8 任务八的口径是「block 时把『开始抽卡』与夜跑拦住」。夜跑那侧有 T-P8-25 守住；「开始抽卡」（`POST /api/zmf/gacha/plan`）那侧**当前生产行为是正确的**（分支确实会返回 503 `E_PREFLIGHT_BLOCKED`），但没有任何测试防止它被后续改动悄悄删掉。
- 建议：P9 补一条测试——`deps.preflightBlock` 非空时 `POST /api/zmf/gacha/plan` 返回 503 `E_PREFLIGHT_BLOCKED`，且与 `handleRunStart` 的行为一致。

**观察 2：`Scheduler.outputKnown` 标志没有独立断言，`adopt` 的 ComfyUI 目录回落路径无测试。**

- 证据：M07（`s.outputDir, s.outputKnown = directory, true` → `false`）**survived**。
- 原因：`h_gacha.go` 的 `resolvedOutputDir` 在调度器 `known == false` 时会回落读 `output_dir_resolved` 事件，status 接口仍能给出正确目录，于是变异被掩盖。
- 影响：`scheduler.go:790 adopt` 里「`cfg.ComfyOutputDir` 为空时回落用 `s.OutputDir()`」这段（覆盖率 80.0%）在 `known == false` 时会跳过拷贝、直接返回 target。这条路径无测试。属低风险（仅影响未显式配置 `ComfyOutputDir` 且 ComfyUI 未报告目录的场景）。

**观察 3：`ValidateTimeout` 覆盖率 0%，超时 1–600 秒边界无任何测试。**

- 任务书描述 T-P8-11..14 覆盖「URL/超时校验」，实测 `internal/config/cloud_test.go` 的 4 条测试（`TestCloudConfigGetNeverReturnsKey` / `EmptyKeyKeepsOld` / `InvalidURLReturns422` / `EnvOverridesDB`）**只覆盖 URL**，没有任何一条发 `timeout_sec` 越界值。`ValidateTimeout` 与 `handlePost` 里 `if body.TimeoutSec != nil` 的校验分支（`cloud.go:308–312`）全仓 0% 覆盖。
- 建议：P9 补 `timeout_sec: 0` 与 `timeout_sec: 601` 两条 422 `config_invalid_timeout` 断言。

**观察 4：`config.MaskKey` 覆盖率 0%，且生产代码里没有任何调用者。**

- 全仓 grep `MaskKey` 只有 3 处命中：`cloud.go:66`（定义）、`cloud.go:64`（注释）、`cloud_test.go:126`（只出现在一条 `t.Fatalf` 的格式化参数里，测试通过时不会执行）。
- 而 `cloud.go:64` 的注释写的是「Every log line, event and response body goes through it」——与实现不符。
- 影响：密钥不回传这一硬要求**实际由 `view()` 保证**（`view()` 不含 `api_key` 字段，只输出 `api_key_set`），M19 已证明这条被 T-P8-11 守住。所以 `MaskKey` 是死代码 + 注释失真，不构成安全风险，但会误导后续维护者。建议 P9 删掉或接上真实调用点。

**观察 5：`geneengine.writeCompileError` 覆盖率 0%，编译接口的错误分支无测试。**

- `compile_tasks.go` 的 `writeCompileError`（L88–L93）与它覆盖的 `COMPILE_NOT_CONFIGURED`（L99）、`INVALID_JSON`（L226）、`INVALID_INPUT`（L232）、`任务清单路径为空`（L180）分支全仓 0% 覆盖。
- 另有 `Compile` 的三条隔离分支（L107–L110 `validateJobForCompile` 拒绝、L118–L121 渲染行为空、L123–L126 负向行为空）未覆盖——T-P8-01/02/03 只用 `Renderer` 返回 error 这一条路径触发的隔离。

**观察 6：`schemacheck.missingError` 覆盖率 0%；`ReconcileArtifacts` 的 unknown 分支状态计数未覆盖。**

- `schemacheck.go:164 missingError`（「`openAll` 之后仍缺表」的兜底）全仓 0% 覆盖——`EnsureAll` 的 `damaged` 前置检查（T-P8-19 已守）先于它触发，所以这条兜底从未走到。
- `reconcile.go:43 ReconcileArtifacts` 65.0%：unknown 分支里 `TaskDone/TaskFailed/TaskUnknown/TaskSkipped/TaskQueued` 的计数（L69–L76）未覆盖——T-P8-05 只断言 `missing`/`orphan` 为 `"unknown"` 与 `missing_artifacts` 为空。
- `h_gacha.go:234 guardStart` 的 `schemaError` 分支（L236–L239，`schema_incomplete` 503）全仓 0% 覆盖。

**观察 7：M47 / M48 为等价变异，不构成测试缺口。**

- `arc-detect.js` 的 `detectArcGPU` 整体包在 `try { ... } catch (e) { return false; }` 里，把 `if (!gl) return false;` 改成 `throw` 后异常被 catch-all 兜住、仍返回 `false`，对外契约（不 reject、不抛、返回 `false`）完全不变。T-P8-28 断言的正是这个契约，所以变异 survived 是**正确**的。
- 为证明 T-P8-28 不是空测试，另打 M55 / M56（把 `return false` 改成 `return true`），两条均 **killed**。

### 7.3 与验收方法相关的说明

- 本次未连接真实 ComfyUI、未占用 3415 端口：`internal/nightrun/scheduler_p7fix_test.go` 的端口字面量已在 P8 改为 `8189`；`startup_test.go` 用 `strings.Join([]string{"127.0.0.1", "8188"}, ":")` 拼出地址做「源码里不得出现该字面量」的自检（T-P8-27）。全量测试跑完未出现任何真实网络连接。
- 未使用 `t.Skip`、未修改任何测试断言：变异执行器只写生产文件，且全部还原；`git status` 层面 `zmf-main` 只有本报告一个新增未跟踪文件。

---

## 8. 证据文件路径（全部在 `C:\zmf-verify\`）

### 8.1 基线

| 路径 | 内容 |
|---|---|
| `C:\zmf-verify\logs\baseline_vet.txt` | `go vet ./...` 原文输出（空，exit=0） |
| `C:\zmf-verify\logs\baseline_test.txt` | `go test -count=1 ./...` 原文输出 |
| `C:\zmf-verify\logs\baseline_test_v.txt` | `go test -count=1 -v ./...` 原文输出（606 条 `--- PASS`、7 条 `--- SKIP`、0 条 `--- FAIL`） |
| `C:\zmf-verify\logs\baseline_node.txt` | `node --test web/js/*.test.js web/js/views/*.test.js` 原文输出（179 tests / 179 pass / 0 fail） |

### 8.2 变异

| 路径 | 内容 |
|---|---|
| `C:\zmf-verify\gen_mutations.py` | 56 条变异定义（生成器） |
| `C:\zmf-verify\mutations.json` | 56 条变异定义（可复现输入） |
| `C:\zmf-verify\mutate.py` | 变异执行器（锚点唯一性 + sha256 还原校验） |
| `C:\zmf-verify\logs\mutations_result.json` | 逐条结果：`anchor_count` / `sha256_before` / `sha256_after` / `restore_ok` / `exit_code` / `verdict` / `failure_excerpt` |
| `C:\zmf-verify\logs\mutate_run.txt` | 首轮 52 条执行日志 |
| `C:\zmf-verify\logs\mutate_run2.txt` | 修正 M21/M33 + 追补 M53–M56 执行日志 |
| `C:\zmf-verify\logs\mutate_run3.txt` | 修正 M21/M54 执行日志 |
| `C:\zmf-verify\logs\mut_M01.log` … `mut_M56.log` | 每条变异的完整命令 + exit + 测试原文输出 |
| `C:\zmf-verify\logs\mutation_table.md` | 变异表（Markdown，与 §4.2 同源） |
| `C:\zmf-verify\probe_extra.py` | 追加探测 P01/P02 |
| `C:\zmf-verify\logs\probe_extra.json` | 追加探测结果 |
| `C:\zmf-verify\logs\probe_P01.log` / `probe_P02.log` | 追加探测原文输出 |
| `C:\zmf-verify\logs\probe_run.txt` | 追加探测执行日志 |

### 8.3 覆盖率

| 路径 | 内容 |
|---|---|
| `C:\zmf-verify\cover\internal_nightrun.out` | `nightrun` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_zmf_geneengine.out` | `geneengine` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_zmf_schemacheck.out` | `schemacheck` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_zmf_gene.out` | `gene` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_config.out` | `config` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_zmf_pool.out` | `pool` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_zmf_director.out` | `director` 逐包 coverprofile |
| `C:\zmf-verify\cover\internal_server.out` | `server` 逐包 coverprofile |
| `C:\zmf-verify\cover\combined.out` | 全仓合并 coverprofile（`-coverpkg` 8 包 × `./...`） |
| `C:\zmf-verify\cover\probe_internal_{zmf,zmf_e2e,server,desktop}.out` | 定位 `guardStart` 预检闸覆盖来源用 |
| `C:\zmf-verify\cover_agg.py` | 按 `file:line` 汇总脚本 |
| `C:\zmf-verify\logs\coverage_summary.json` | 逐文件语句数 / 已覆盖语句数 / 百分比 / 未覆盖行区间 |
| `C:\zmf-verify\logs\coverage_table.txt` | 覆盖率汇总表原文 |
| `C:\zmf-verify\logs\coverage_detail.txt` | 10 文件合计 + 关键未覆盖行区间 |
| `C:\zmf-verify\logs\cover_func_all.txt` | `go tool cover -func` 逐函数覆盖率全表（1260 行） |

### 8.4 副本

| 路径 | 内容 |
|---|---|
| `C:\zmf-verify\p8-copy` | 工作副本（990 个文件，已删 `.git` 与 `dist`；全部变异结束后与仓库逐文件 sha256 比对 0 处不一致） |
| `C:\zmf-verify\tmp` | Go 临时目录（`TEMP` / `TMP` / `TMPDIR` / `GOTMPDIR`） |

---

## 9. 复现步骤

```powershell
# 1. 建副本与临时目录
New-Item -ItemType Directory -Force -Path C:\zmf-verify\tmp | Out-Null
robocopy "C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\zmf-main" C:\zmf-verify\p8-copy /E /XD .git dist

# 2. 基线
$env:TEMP=$env:TMP=$env:TMPDIR=$env:GOTMPDIR="C:\zmf-verify\tmp"
$go="C:\Users\hello Teng\Documents\Qoder\2026-11-04\264a3989\toolchains\go\bin\go.exe"
cd C:\zmf-verify\p8-copy
& $go vet ./...
& $go test -count=1 ./...
& $go test -count=1 -v ./... | Select-String '^--- PASS:' | Measure-Object
node --test web/js/*.test.js web/js/views/*.test.js

# 3. 变异
cd C:\zmf-verify
python gen_mutations.py
python mutate.py --dry          # 只数锚点
python mutate.py                # 逐条执行 + 还原 + sha256 校验

# 4. 覆盖率
cd C:\zmf-verify\p8-copy
& $go test -count=1 -coverprofile=C:\zmf-verify\cover\internal_nightrun.out ./internal/nightrun
# ... 其余 7 个包同理
& $go test -count=1 "-coverpkg=./internal/nightrun,./internal/zmf/geneengine,./internal/zmf/schemacheck,./internal/zmf/gene,./internal/config,./internal/zmf/pool,./internal/zmf/director,./internal/server" -coverprofile=C:\zmf-verify\cover\combined.out ./...
cd C:\zmf-verify; python cover_agg.py
```

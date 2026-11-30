# ZMF_HALT — 阶段 2 规则冲突（已解除）

状态：2026-12-01 已解除。A → 新增 v3-3 并在正式库删除 v3-2（用户指示“不留”）；B → 闸门白名单 2 红；D → 三个 tag 已在本仓重打（legacy→008d7ed，v3→a23866e，ab→7fec14c）；C → 2026-11-29 验收批位置仍待你提供，第 12 条回写保持未做。

停止点（历史记录）：阶段 2 开工前检查。

## 为什么停

本命令的阶段 2 规则与仓库里已实现并已测试的 v3-2 转换互相矛盾；在“不改既有 `*_test.go` 期望值”的红线下无法同时满足。

### 冲突 1：风格卡 status

- 命令要求：清洗后 traits 非空且 `sources >= 2` → `production`，其余 `probe`；status 枚举只有 `production / probe / retired`。
- 现状（v3-2，`zmf_catalog_v3` 正式库）：style 轨 `probe 3`、`review_pending 22`、`production 0`；并**删除了 sources≥2 门槛**，清洗后非空一律 `review_pending`。
- 既有测试锁死现状：`internal/zmf/catalog/v3_test.go:184 TestV3_2StylesNeverReachProduction`；枚举里也没有命令要求的 `review_pending` 之外的分支。

### 冲突 2：traits 清洗归类

- 命令要求：含人物、服装、剧情、建筑专名的句子移到 `curation_notes`。
- 现状：v3-2 明确把建筑、材质、器物类（殿、宇、檐、梁、瓦、栏、阶、纸、木、铜、绢、纱等）**留在 traits**；这套规则被 `TestV3StyleTraitsExcludeNegativeMarkers` 与 ported fixtures 断言覆盖。
- 两套规则对同一批句子的归属相反，不能同时成立。

### 冲突 3：闸门“go test 全绿”不可达

- 本仓有两个既有红测试：`TestV2SeriesH3AndNightRunIntegration`（`h3_primary_required`）、`TestSlotAndReasonAssetsMatchContracts`（原因图 15→16）。
- 按红线不改测试，闸门无法全绿；夜跑时你批准过“白名单放行”，本命令没有给这个口径。

### 冲突 4：人工结果回写缺数据源

- 命令第 12 条要求读 2026-11-29 验收批回写 `selected_n/total_n`。
- 正式库 `sqlite_master` 里没有验收批表（无 `%accept%` 表），当前 v3 卡 `selected_n/total_n` 全为 0。
- 不能从别的表猜，也不能编造；需要你给出验收批的实际位置（文件 / 表 / 目录）。

### 冲突 5：tag 来源

- `zmf-catalog-legacy`、`zmf-catalog-v3`、`zmf-catalog-ab` 三个 tag 已存在，但它们是 W1 执行 `git fetch zmfsrc` 时从源仓带进来的标签，指向源对象，不代表本仓的闸门通过。
- 需要你确认：是否以本仓提交重新打这三个 tag。

## 需要你决定

| 编号 | 决定 | 我的建议 |
|---|---|---|
| A | 风格 status 与清洗以哪套为准 | 新增 `v3-3` transform_version 按本命令规则生成，**旧 v3-2 卡不动**，两套并存；避免改既有测试 |
| B | 闸门口径 | 允许“白名单 2 个既有红”通过，白名单写进报告 |
| C | 验收批位置 | 给出路径/表；否则第 12 条标记“无法归因”，不回写 |
| D | 三个 tag | 用本仓提交重打，或在报告里注明源自 fetch |

在 A/B/C/D 明确前不进入阶段 2，不执行阶段 3。

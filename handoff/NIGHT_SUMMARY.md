PARTIAL

# NIGHT_SUMMARY — 2026-12-01 夜间施工

- BASE：`632d964`（tag `zmf-v2.1`）；BASE2（W1 合并后）：`008d7ed`（tag `zmf-merged-catalog`）；最终 HEAD：`7fec14c`（tag `zmf-ui-ab`）
- 用时：02:42 开工，03:35 收口；四个工作者分支全部 MERGED，无 REJECTED、无 HALT 文件

## 各工作者状态

| 代号 | 分支 → sha | 状态 | 交接 |
|---|---|---|---|
| W1 | `night/w1-merge` → `e7be306` | MERGED（C0 接手修正后） | `handoff/DONE_W1.md` |
| W2 | `night/w2-fix` → `a7f11e7` | MERGED（核对模式） | `handoff/DONE_W2.md` |
| W3 | `night/w3-atlas` → `95c4d5f` | MERGED | `handoff/DONE_W3.md` |
| W4 | `night/w4-review` → `7c5cbad` | MERGED（先于 W3 合并，文件不重叠） | `handoff/DONE_W4.md` |
| R | — | 完成 | `handoff/ACCEPTANCE.md` |

## 测试总数

- Go：`go vet` 通过；32 包 ok；白名单 2 包 FAIL（`TestV2SeriesH3AndNightRunIntegration`、`TestSlotAndReasonAssetsMatchContracts`，均为暂停前既有冲突，未改测试）
- JS：111/111（基线 89 + W3 12 + W4 10）
- 期间出现过 1 次 `internal/jobs` 计时测试偶发红，单跑 3/3 通过，全量复跑通过

## 留给人的决定

1. **ACCEPTANCE 项 c 为 FAIL**：`POST /api/zmf/series` 不校验 `style_id` 白名单，`FA-001` 会被接受（UI 下拉已过滤）。是否补 API 层拦截，需你定。
2. W4 的两处受限：`GET /api/zmf/tasks` 队列响应无 `compiled_prompt`，保存后揭晓区留空（不伪造）；「写入夜跑计划」只登记本地 `adopted=false` 草稿，后端无草稿写入接口。
3. W3 的两处受限：v3 六轨只有 style 轨有只读 HTTP 接口，其余五轨界面显式留空；参考库没有专用只读路由（当前走 `/api/resources/*` + `not_for_production` 过滤）。
4. 两个白名单红测试仍是既有冲突：原因图 15→16、`h3_primary_required`。
5. 干跑台账：406 批未回算模板哈希（未提供 2026-11-29 ledger 输入目录），台账哈希列保持 `pre_template_hash`。

## 下一步建议

进 A/B 前先补 ACCEPTANCE 项 c 的 API 拦截面；其余 HALT 无。b/e/f 三项交互请你在客户端里点一遍（约 15 分钟）。

## 夜间异常记录

- W1 的首个后台智能体在执行中切到了 Linux 沙箱，最终汇报失真；其已完成的提交经 C0 逐项复验后接受，后续适配由 C0 直接完成。
- worktree 检出受 `core.autocrlf=true` 影响，字节敏感资产（工作流/profile）哈希漂移；已加 `.gitattributes -text` 并在交付前复核哈希。
- `ZMF_UI_GAP.md` 在 W3/W4 合并时 add/add 冲突，C0 保留两节合并解决。

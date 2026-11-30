# ACCEPTANCE（R 独立验收，2026-12-01 03:3x）

- HEAD：`7fec14c`；tag：`zmf-ui-ab`（另 `zmf-merged-catalog` @ `008d7ed`）
- 工作树：干净（仅 `handoff/` 未跟踪）

## 测试计数

| 套件 | 结果 | 证据 |
|---|---|---|
| `go vet ./...` | PASS | `handoff/test-output/R_go.txt` |
| `go test -count=1 ./...` | 32 包 ok；2 包 FAIL（白名单）：`internal/server` 的 `TestV2SeriesH3AndNightRunIntegration`、`internal/zmf/catalog` 的 `TestSlotAndReasonAssetsMatchContracts` | 同上 |
| JS `node --test web/js/*.test.js web/js/views/*.test.js` | 111/111 PASS | `handoff/test-output/R_js.txt` |
| W3/W4 声明的 6 个测试文件单跑 | 27/27 PASS | — |

## 手工验收清单中可自动化的部分

| 项 | 结果 | 证据 |
|---|---|---|
| a. 参考库无写操作字段 | PASS | `internal/resources/builtin/references/reference_library.json` 仅 `not_for_production:true`，无 actions/write 键；W3 测试断言参考库标签页 button=0 |
| c. 世界观创建对 `style_id=FA-001` 返回 422 | **FAIL** | `internal/zmfseries/service.go:47` `CreateSeries` 只校验 style_id 非空（≤80 字符），不查白名单；FA-001 会被接受。UI 下拉已过滤，API 层未拦截。复现：`POST /api/zmf/series {style_id:"FA-001",...}` → 201 |
| d. control-plan 的 `control_recipe_ids` 为空 → 422 | PASS | `TestControlPlanRequiresHumanRecipeSelection` |
| b/e/f | 需人工点击 | 见 NIGHT_SUMMARY |

## 数据核对

| 项 | 结果 |
|---|---|
| `docs/zmf-ported/zmf-data.js` SHA-256 | `04b90f96c0f2a8396fcfef4f0df2b3ce65de49afc236b0c9a20a1a678f2212a7` ✓ |
| legacy 导入各轨行数 | style 63 / color 170 / layout 123 / scene 175 / recipe 259 / lamp 170 / compguide 123 = **1083**，与 `docs/zmf-ported/ZMF_CATALOG_REPORT.md` 一致 ✓ |
| v3-2 风格卡 status | probe 3、review_pending 22、**production 0** ✓（v3-1 保留 production 2，符合“v3-1 不删”） |
| dry-run | 90 草稿、A 45 / B 45、45 对；hero_subject/hero_action、workflow_template_sha256、reference_sha256、seed 全部成对一致；与已存文件逐字节一致 ✓ |
| 预标注响应剔除三个字段 | `TestPreLabelResponseOmitsCatalogMode` PASS；实现见 `h_zmf_control.go:188 blindZMFSpec` ✓ |

## 非本报告范围

- 真机 WebView 排版、macOS 验证、b/e/f 三项交互：需人工。

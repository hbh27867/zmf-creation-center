# DONE_W1

- 分支：`night/w1-merge`；最终 sha：`e7be306`；已合并到 main：`008d7ed`，tag `zmf-merged-catalog`
- 打入的提交（源 `fix/zmf-v21-candidate` → 新）：
  - `cdef942`/`5cdb058`/`dead83b` 等 7 个提交经 `format-patch --relative=client` + `am --3way` 全部打入（见 worktree log）
  - 额外：`8714781` 盘点、`2440bb1` 归因路由去重（保留 main 的 `/api/zmf/attribution`，源实现留档为 `/api/zmf/attribution/segments`）、`40f99de` 移植、`e7be306` 适配
- 留档：`docs/zmf-ported/{ZMF_CATALOG_REPORT.md,ZMF_CATALOG_GAP.md,ZMF_AB_DRYRUN.json,zmf-data.js}`；`zmf-data.js` SHA-256 = `04b90f96…f2212a7` ✓
- 越界但接受：`internal/server/{server,h_galleries,h_resources,h_settings}.go`、`internal/resources/*`（新增只读 legacy 路由 405 守卫与参考库装载，+93/-1 行）
- C0 接手修正（worker 环境故障）：
  1. worktree 被 `core.autocrlf=true` 检出成 CRLF，导致工作流哈希漂移 → LF 归一 + `.gitattributes` 钉住字节敏感资产
  2. `catalog_mode`/`workflow_template_sha256` 改为旁表（`zmf_spec_catalog`/`zmf_evidence_template`），保持 zmf_spec 25 列、zmf_evidence 16 列
  3. `TemplateSHA256` 的参考图节点改为可选（参考图自由工作流不再报缺 419）
  4. v2 扫描补 `CatalogMode`
- 测试：`go vet ./...` 通过；`go test ./...` 仅白名单 2 红（`TestV2SeriesH3AndNightRunIntegration`、`TestSlotAndReasonAssetsMatchContracts`）
- 冻结核对：profile hash `a2668dd4…c3ff` ✓，工作流 `92a233d9…009d3` ✓
- 未完成：worker 自己的心跳在 8714781 后中断；无其他遗留

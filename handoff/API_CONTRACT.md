# API_CONTRACT（W2 → W3/W4，核对自 `008d7ed` 实际代码）

所有接口走 `web/js/v2-api.js` 的 `v2Api.request`；写请求自动带 `X-Handraw-Token`。
状态接口只允许人工点击写入：页面不得预填、不得自动保存、不得批量代填。

## GET /api/zmf/styles/review

响应：

```json
{
  "items": [{
    "id": "ZM-...", "generation_name": "...", "status": "production|review_pending|probe|retired",
    "traits_before": "...", "traits_after": "...",
    "style_avoid": ["..."], "curation_notes": ["..."],
    "sources": 2, "selected_n": 3, "total_n": 10,
    "blockers": ["清洗后 traits 为空…", "sources=1 不足 2"],
    "logs": [{ "...": "最近 5 条，倒序" }]
  }],
  "total": 30, "production": 0, "probe": 30
}
```

排序：`total_n>0` 的在前，按 `total_n` 降序，再按 id。

## POST /api/zmf/styles/{id}/status

请求体（**不是** `to_status`）：

```json
{ "status": "production", "confirmed": true, "reason": "人工检查通过，四字以上" }
```

- `status` ∈ `production | review_pending | probe | retired`
- `confirmed` 必须为 `true`，否则 422 `human_confirmation_required`
- `reason` 去空白后少于 4 个字符 → 422 `status_reason_required`
- 成功：200，响应体为该卡最新 `V3Card`（含 status）
- 同一事务写 `zmf_catalog_status_log`（card_id、from_status、to_status、reason、actor、created_at），`GET /styles/review` 的 `logs` 会新增一条

## 其它已合并接口（W3/W4 可直接用）

- `GET /api/zmf/legacy/{track}`、`GET /api/zmf/legacy/{track}/{card_id}`：只读，非 GET 返回 405
- `GET /api/zmf/attribution`（main 实现）：`{segments:[{workflow_hash,pool_revision,dimensions:{byrecipe,…}}]}`
- `GET /api/zmf/attribution/segments`（源实现留档）：`{segments:{mode|template:{verdicts,reject_reasons}}}`
- `POST /api/zmf/control-plan`：请求 `{series_id, seed_base, control_recipe_ids:[...], reference_image?}`；`control_recipe_ids` 为空返回 422
- `GET /api/zmf/tasks`：预标注响应已剥离 `catalog_mode / recipe_id / template_id`

## 前端约定

- v3 风格卡 status 只能由页面点击写入；页面加载时**零写请求**。
- 参考库条目只读渲染，DOM 中不得出现 button。
- 测试用 `node --test web/js/*.test.js web/js/views/*.test.js`；现有 89 条基线全绿，改完必须仍是 89+N 全绿。

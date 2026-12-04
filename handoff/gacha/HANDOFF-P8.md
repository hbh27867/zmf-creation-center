STAGE: P8
TAG_EXPECTED: zmf-gacha-p8
HEAD_BEFORE: aeb6fa6 (zmf-gacha-p7)
FILES_ADDED: internal/config/{cloud,cloud_test}.go internal/zmf/schemacheck/{schemacheck,schemacheck_test}.go internal/zmf/geneengine/{compile_tasks,compile_tasks_test}.go internal/zmf/director/{frozen_jobs,config_missing_test}.go internal/zmf/gene/{init406,init406_test}.go internal/nightrun/{startup,startup_test}.go internal/server/{h_gacha_compile,outputdir_test,preflight_startup_test}.go web/js/{arc-detect,arc-detect.test,app.test}.js web/js/views/{init406,settings-cloud,settings.test}.js
FILES_MODIFIED: internal/server/h_gacha.go internal/nightrun/{scheduler,reconcile,preflight,preflight_test,scheduler_p7fix_test}.go internal/zmf/director/{plan,validate}.go internal/zmf/pool/{pool,pool_test}.go internal/zmf/{routes_manifest,routes_test}.go web/js/{app,zmf-labels}.js web/js/views/{gacha,gacha-review,gacha.test,settings}.js
TESTS_ADDED: 30 规格 (T-P8-01..30：Go 24 + 前端 6) + 验收补漏 1 条 (T-P8-31)；后端 41→43 包，顶层 582→607，前端 173→179
GATES: go vet 零输出 | go test 43 包 ok / 0 FAIL / 7 条既有环境门控 skip | node 179 pass / 0 fail | 路由 34 = 29 + 5 | 四条红线 diff 全 0 字节 | 跨阶段复跑 P0 7 条 / P2 8 条 / P5 12 条 / P7 四条全绿
VERIFY_REPORT: ZMF_GACHA_P8_VERIFY.md（另一会话在仓库外副本执行，PASS：56 条变异 killed 51 / survived 5，0 阻断项；10 文件语句覆盖率 78.8%；5 个被改既有测试文件无断言放宽）
DEVIATIONS: 见 ZMF_GACHA_P8_REPORT.md 第 7 节共 27 条；关键：设置页写接口落在 POST /api/zmf/settings/cloud/save（P7 的 T-P7-03 禁止同路径挂两个方法）、wantRouteCount 29→34（唯一被改的既有测试常量）、likeViaAPI 补 reviewer_type 字段、nightrun 两处既有 8188 字面量改写、reconcile 新增 missing/orphan 状态字段而非改既有报错行为、EnsureAll 对已存在但缺表的库报错不悄悄补齐、编译步落在 geneengine（director 会成环）、审图页作为第四个顶层导航入口
NEXT: 真机首跑三步（用户在场：设置页配 AI 服务三键、启动 ComfyUI、高级区点初始化历史批次），不属于 P8；详见 ZMF_GACHA_P8_REPORT.md 第 8 节
OPEN: 真机四项未验证（真实出图、云端规划质量与 token、Arc B580 耗时与 OOM、真实 406 批提取质量）；独立验收低风险观察未修（MaskKey 生产无调用者且注释失真、outputKnown 无独立断言、ValidateTimeout / writeCompileError / missingError 覆盖率 0%）；表数口径三方冲突（实测 14 + cloud_config = 15，历史文档写 11 / 13）；仓库内 17 行旧桩 docs/ZMF_P8_施工命令.md 未删

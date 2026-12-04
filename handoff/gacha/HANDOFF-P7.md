STAGE: P7
TAG_EXPECTED: zmf-gacha-p7
HEAD_BEFORE: c564941 (zmf-gacha-p6)
FILES_ADDED: internal/zmf/routes_manifest.go internal/zmf/routes_test.go internal/server/h_gacha.go internal/zmf/review/{review,adapters,review_test}.go internal/zmf/gene/{spec_file,spec_file_test}.go internal/zmf/e2e/{e2e_test,stubs}.go internal/nightrun/scheduler_p7fix_test.go web/js/views/gacha-review.js web/js/views/gacha-review.test.js
FILES_MODIFIED: internal/server/{server,v2_integration}.go internal/zmf/gene/extract_spec.go internal/zmf/pool/pool.go internal/nightrun/scheduler.go web/js/{zmf-labels.js,views/gacha.js,views/gacha.test.js}
TESTS_ADDED: 13 规格 (T-P7-01..13) + 守卫若干；前端 167→173，后端 38→41 包
GATES: G1 e2e -count=3 ok 12.389s | G2 V报告 PASS（25/25 killed, survived=0）| G3 四条 diff 全 0 字节
VERIFY_REPORTS: ZMF_GACHA_P7_VERIFY.md（R1 FAIL，807 行）→ ZMF_GACHA_P7_VERIFY_R2.md（R2 PASS，840 行）
DEVIATIONS: 见 ZMF_GACHA_P7_REPORT.md 第 7 节共 11 条；关键：gacha-review.* 命名冲突已裁定、/pool/like 缺省 human 裁定合规、scheduler.go 跨阶段 +35 行、tasks.json 生产链路无写入方、审图页未进导航
NEXT: 真机首跑（用户在场启动 ComfyUI + 配云端 + 预检 pass），不属于 P7

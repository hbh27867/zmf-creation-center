# ZMF 抽卡改造 · 闭环判定

| 项 | 内容 |
|---|---|
| 判定 | **桩闭环成立** |
| 依据 | 见下「机器闸门」三条的命令原文与结果；独立验收报告 `ZMF_GACHA_P7_VERIFY_R2.md`，结论 **PASS**（必做 25 条变异全部 killed，survived = 0） |
| 已证明 | 29 条路由全部挂载；三页通过 HTTP 连通；审图口径确定；夜跑零云端调用；冻结清单不被回写；状态不明不重发；撤回可以回退 |
| 未证明 | 真实 ComfyUI 出图；真实云端规划质量与 token 用量；Intel Arc B580 实际耗时与 OOM 行为；真实 406 批数据上的提取质量 |
| 真机首跑前置 | 用户手动启动 ComfyUI；配置云端地址与模型名；运行预检得到 pass |
| 首周观察项 | 沿用最终方案第六节的「上线后两周观察项」 |

---

## 机器闸门

### G1 冒烟

```
$ go test -count=3 -run 'TestE2E' ./internal/zmf/e2e/
ok  github.com/hbh27867/zmf-creation-center/client/internal/zmf/e2e  12.389s
```

`TestE2EStubClosedLoop`（13 步）与 `TestE2EUnknownThenResume`（4 步）在 `-count=3` 下连续 3 次全部通过，无偶发失败。

### G2 独立验收

```
最新报告：ZMF_GACHA_P7_VERIFY_R2.md（840 行，出自未参与 P5/P6/P7 施工的新会话）
结论：PASS
必做变异 25 条：25/25 killed，survived = 0
计入判定变异合计 38 条（25 必做 + 3 随机 + 10 高风险分支）：全部 killed
高风险文件覆盖率：scheduler.go 91.9%（341/371）、reconcile.go 89.8%（44/49），均 ≥ 80%
断言强度：只增不减（gacha.test.js 禁词表 6 → 19 且大小写不敏感；TestSchedulerSerialOnly 由延时改为阻塞 gate 的结构性判定）
```

第一轮验收（`ZMF_GACHA_P7_VERIFY.md`，807 行）结论为 FAIL，问题为 survived 4 条与覆盖率 70.9%/71.4%。修复轮补强测试与实现后，由**另一个全新 V** 重做完整 P7-D，得出上述 PASS。

### G3 红线

| 命令 | 输出字节 |
|---|---:|
| `git diff zmf-gacha-p6 -- web/js/views/v2-motion.js web/js/views/canvas.js web/js/views/palette.js` | 0 |
| `git diff zmf-gacha-p6 -- internal/zmf/compile/` | 0 |
| `git diff zmf-gacha-p6 -- go.mod go.sum` | 0 |
| `git diff zmf-gacha-p6 -- LICENSE NOTICE.md` | 0 |

四条全为空。

---

## 全量门禁（收尾时执行）

```
$ go vet ./...
exit 0，零输出

$ go test -count=1 ./...
ok  41 包 / 0 FAIL

$ go test -count=3 -run 'TestE2E' ./internal/zmf/e2e/
ok  internal/zmf/e2e  12.389s

$ node --test web/js/*.test.js web/js/views/*.test.js
# tests 173 / pass 173 / fail 0
```

**已知既有抖动（不计入判定，如实记录）**：`internal/jobs/TestDefaultWorkersIsFiveAndQueuesExcess` 在全仓并行负载下偶发超时（10.2–10.6s），隔离 `-count=3` 1.0s 通过。P7 期间共撞到 3 次，均隔离确认后复跑取干净基线，未修改该测试。

---

## 边界声明

本判定证明的是**桩闭环成立**：全部 HTTP 路由在进程内可寻址、审图与夜跑口径按规格执行、端到端流程在 ComfyUI 与云端的 httptest 桩上跑通。

本阶段没有连接真实 ComfyUI，没有调用真实云端模型，没有使用真实 406 批数据。真实出图质量、真实规划质量与 token 用量、目标显卡的实际耗时与 OOM 行为、真实数据上的基因提取质量，均**未经验证**，见上表「未证明」一行。

真机首跑需要用户在场启动 ComfyUI 并配好云端地址与模型名，不属于 P7 范围。

---

## 附：本轮未关闭的事项（供人工决定）

1. `/pool/like` 省略 `reviewer_type` 时回落 `human`，裁定为合规（发生在 handler 内、属用户动作入口），但字面上是第二条 human 写入路径。
2. 审图页 `gacha-review.js` 未加入导航（T-P6-01 锁死三个入口）。
3. 生产链路缺「compile → `tasks.json`」，夜跑会返回 422 `SNAPSHOT_UNAVAILABLE`。
4. 生产导演层在未配置云端时返回 503 `DIRECTOR_NOT_CONFIGURED`。
5. `ComfyOutputDir` 未配置时调度器只记路径不复制产物，对账会把 done 报成缺失产物。

以上均写入 `ZMF_GACHA_P7_REPORT.md` 第 7 节，不阻断本判定。

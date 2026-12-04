# ZMF P8 真机首跑修复包施工命令

## 阻断清单（5条）

| # | 阻断项 | 来源 |
|---|---|---|
| B1 | 配置文件不存在，云端 base_url、model、api_key 槽位、allow_image_upload、timeout 均无处写入 | CLOSURE §真机首跑前置 |
| B2 | 生产数据库未建表，`%APPDATA%\zmf-client\zmf.db` 对 P0–P7 新增的 11 张表是空库 | CLOSURE §未证明 |
| B3 | 406 批候选缓存从未初始化，真实 `%APPDATA%\zmf-client` 批次目录没有被扫描过 | CLOSURE §未证明 |
| B4 | 预检只在 httptest 桩跑过，真实 ComfyUI 127.0.0.1:8188 的 object_info 路径没有接线到启动流程 | CLOSURE §未证明 |
| B5 | Intel Arc B580 硬件加速提示在前端只是文案，实际出图前不会自动触发；Arc 驱动检测路径未实现 | CLOSURE §未证明 |

---

## 前置确认

O 执行，全部通过才派发给 B；任一不满足立即写阻断报告停止。

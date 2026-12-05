# Bug Fix: 通知请求乱序及跨刷新重复扣减

- **Slug**: notification-count-races-20261205（沿用本会话 assessment）
- **Fixed**: 2026-12-05
- **Assessment**: ./assessment.md
- **Status**: applied

## Summary

列表、统计及其失败和加载结束分支按请求版本写入状态；通知 ID 管理在途及成功已读，刷新后的行同步已读结果。统计与提交交错时重新取全局未读，全部已读成功使旧统计失效。

## Changes

| File | Change | Notes |
|------|--------|-------|
| `user-web/src/views/Notifications.vue` | modified | 分离列表及计数版本，保护乱序回调；按 ID 合并单条请求；交错时重新取全局计数；保留未知与真实零 |
| `user-web/tests/unit/notification_count_scopes.test.js` | modified | 新增可控 Promise 的 9 项并发与失败重试用例；使用真实组件与 Element Plus |

## Tests Added or Updated

旧统计成功及失败各一项、旧列表成功及失败各一项、刷新已包含已读、刷新后同 ID 重复查看、单条已读与旧统计、全部已读与旧统计、失败重试，共 9 项。

## Local Verification

- RED：`node node_modules/vitest/vitest.mjs run tests/unit/notification_count_scopes.test.js --maxWorkers=1 --no-file-parallelism --reporter=json --outputFile=<evidence>/notification-count-races-red-20261205-vitest.json` → exit 1，25 项中 17 通过、8 断言失败、0 跳过；生产组件与 HEAD 完全相同。
- GREEN：通知、locale catalog/chunk/storage、i18n resources/compile、submenu i18n 共 7 文件 → exit 0，58 通过、0 失败、0 跳过。
- `eslint src/views/Notifications.vue tests/unit/notification_count_scopes.test.js --max-warnings=0` → exit 0、空日志。
- 完整命令、时间、文件哈希及输出见外层 `internal-docs/t2-acceptance-20261205/notification-count-races-{red,green}-20261205*`。

## Deviations from Assessment

按已完整阅读文件的现行规则，手工删除组件原有 4 行功能说明及 catch 内说明；没有改变链接处理、文案、样式或 API。

## Follow-ups

主干组合、浏览器回归和最终全量验收继续由唯一任务清单约束；本报告不声明主干或线上已修复。

## 父会话补充 — 2026-12-05

浏览器组件验收与独立候选完整构建现已完成。实际组件和依赖配合合成 API，逐元素检查了统计范围、重复查看、分页、筛选、503 未知状态及恢复、空结果和合成全部已读；生产接口请求为零。最新候选英文四标签检查完成，没有重复执行合成全部已读。异步乱序的精确完成顺序仍以原可控 Promise 的真实 RED/GREEN 为证，不把顺序浏览器操作当作同等竞态证明。

候选 `3e794347f52d7430c43ad17f1a11d0daaa77a340` 已清理九种语言中不再使用的“总消息”词条；i18n、编码门与七文件58项回归通过，独立清理复核各级发现均为零。完整 `npm run build` 在精确 SHA 的独立工作树运行，退出0、记录703个产物、入口资源完整、PWA 正常生成，原候选未变化。构建保留6240个未使用词条的 warn-only 提示。

证据见外层 `internal-docs/t2-acceptance-20261205/notification-candidate-browser-20261205-verification.json`、`notification-candidate-browser-20261205-latest-locale.json`、`notification-locale-orphan-20261205-200350-verification.json`、`notification-locale-cleanup-independent-review-20261205.json`、`notification-full-frontend-build-20261205-verification.json`。MSG-01 已归还 T2 集成窗口，原生产操作不重放。最新主干组合、实际主干回归、全量测试/lint 与适用发布验证继续开放。

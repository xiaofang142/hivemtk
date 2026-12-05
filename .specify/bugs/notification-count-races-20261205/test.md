# Bug Verification: 通知请求乱序及跨刷新重复扣减

- **Slug**: notification-count-races-20261205（沿用本会话 assessment/fix）
- **Tested**: 2026-12-05
- **Assessment**: ./assessment.md
- **Fix**: ./fix.md
- **Result**: verified（仅本地组件及相关组合范围）

## Summary

assessment 中的原异步顺序已通过真实组件、可控 API Promise 重新执行，8 个原失败断言全部通过。修改后的 7 个相关文件共 58 项测试通过，定向 ESLint 无告警。

## Checks Performed

| Check | Command / Action | Result | Notes |
|-------|------------------|--------|-------|
| 原缺陷 RED | 单文件 Vitest，生产组件与 HEAD 字节一致 | 8 fail / 17 pass | 0 skipped；实际出现 9489、重复提交和旧响应覆盖 |
| 修复复现与相关回归 | Vitest 通知 + locale catalog/chunk/storage + i18n resources/compile + submenu i18n，maxWorkers=1，no-file-parallelism | 58 pass / 0 fail | 0 skipped；25 项通知用例包括全部新增顺序 |
| 代码检查 | eslint 两个修改文件 --max-warnings=0 | pass | exit 0，空日志 |
| 差异检查 | git diff --check | pass | exit 0 |
| 稳定输入 | 验证前后两个文件 SHA256 | pass | 与 GREEN 记录一致 |

## Output Excerpts

RED：`numTotalTests=25, numPassedTests=17, numFailedTests=8, numPendingTests=0`。

GREEN：`success=true, numTotalTests=58, numPassedTests=58, numFailedTests=0, numPendingTests=0`。

完整命令、执行时间、日志哈希及源码哈希见外层 `internal-docs/t2-acceptance-20261205/notification-count-races-{red,green}-20261205-verification.json`，没有重放原 49 项阶段冒充本次验证。

## Residual Risks

- 该结果绑定当前隔离候选文件哈希；尚未在最新主干组合运行。
- 没有执行修复后的浏览器或线上验收、全量前端门；没有推送或部署。
- 全局计数表示服务端响应时快照，不承诺未来自然入站或跨客户端状态始终不变。

## Recommendation

两个独立复核发现已在本地组件范围通过 RED/GREEN 关闭；保留修复候选，继续串行主干组合和整体任务验收。不能关闭 T4–T13 整项或宣称线上已修复。

## 后续验证 — 2026-12-05

原残余风险中的“尚未浏览器验证、未构建”仅描述当时阶段：父会话随后完成真实组件的合成浏览器验收，以及 `3e794347f52d7430c43ad17f1a11d0daaa77a340` 的隔离完整构建。浏览器证据没有生产请求；完整构建退出0，703个产物、入口引用和服务工作线程均已检查，原候选未变化。最终九语言清理后的七文件58项回归、i18n与编码门通过，清理独立复核各级发现为零。

完整记录见同目录外层证据 `notification-candidate-browser-20261205-verification.json`、`notification-candidate-browser-20261205-latest-locale.json`、`notification-locale-orphan-20261205-200350-verification.json`、`notification-locale-cleanup-independent-review-20261205.json`、`notification-full-frontend-build-20261205-verification.json`。保留构建中6240个未使用词条的 warn-only 提示；没有把该构建称为全量 lint 或全量测试。主干组合、实际主干和已发布候选验收仍未完成，整项审计不关闭。

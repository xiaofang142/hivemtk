# Bug Assessment: Bridge 实际运行但弹窗显示离线

- **Slug**: bridge-runtime-status
- **Created**: 2026-12-05
- **Source**: 用户授权的线上验收，发现问题必须修复
- **Verdict**: valid
- **Severity**: medium

## Report

HiveBridge 1.3.22 已启用；抖音和小红书现有私信页的精确 ping 均 matched=true，自检有入站计数和账号、会话身份，后台 getStatus 却返回空状态，弹窗显示“当前无已连接账号”。

## Symptom

已经启动的内容脚本没有进入弹窗连接状态。预期显示实际运行的渠道及账号，停止、页面关闭或报告过期后不再显示在线。

## Reproduction

1. 复用用户浏览器及现有两个私信标签页，分别执行只读 ping、自检；输出仅保留身份存在性和计数。
2. 扩展页调用 getStatus，statuses 为空。
3. 精确点击“刷新连接状态”，仍显示无连接账号。

## Suspected Code Paths

- `user-web/bridge/src/content/common.js`：启动、停止和统计定时器没有状态上报。
- `user-web/bridge/src/background/index.js`：读取 bridgeActiveByChannel，却没有状态写入方。

## Root Cause Hypothesis

置信度高。全仓搜索确认连接状态只有读取方；内容脚本真实自检成功，故不能把空状态解释为渠道未匹配或凭证失败。Embedding 探针另有独立配置及供应商余额问题，不属于本状态修复。

## Proposed Remediation

内容脚本启动及周期报告最少运行元数据，停止时报告离线。后台根据真实发送标签页和文档隔离报告，串行写入避免并发覆盖，以 60 秒有效期聚合渠道最新状态。旧文档退出不得删除新文档状态，关闭一个标签页不得抹去其他标签页。

**Files likely to change**:

- `user-web/bridge/src/content/common.js`
- `user-web/bridge/src/background/index.js`
- `user-web/bridge/src/background/runtime-status.js`
- `user-web/bridge/test/content-lifecycle-cancellation.test.js`
- `user-web/bridge/test/runtime-status.test.js`
- `user-web/bridge/package.json`
- `user-web/bridge/package-lock.json`
- `user-web/bridge/manifest.json`
- `user-web/bridge/scripts/release.mjs`

**Tests to add or update**:

- 启动、周期报告、身份变化、停止及卸载后不再报告在线。
- 真实 sender 身份校验、并发渠道保留、多标签页聚合、过期过滤、旧文档退出隔离。
- 上报白名单不含凭证或消息正文。

## Risks & Considerations

- 连接状态表示内容脚本运行，不伪造服务端请求成功或依赖健康。
- 保留原扩展加载路径、配置和发送缓存；不触发批量同步或客户消息发送。
- 发布版本双源及变更说明同步，完整扩展回归后合并主分支再发布。

## Open Questions

无实现阻塞；供应商 402 需要独立验证现有部署凭据后记录外部恢复条件。

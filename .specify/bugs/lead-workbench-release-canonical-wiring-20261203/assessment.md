# Bug Assessment: 发布候选恢复已删除的旧传输装配

- Slug: lead-workbench-release-canonical-wiring-20261203
- Created: 2026-12-03
- Verdict: valid
- Severity: critical
- Baseline: 05118928b 已合入施工分支，保留群消息安全策略修复

## Evidence and Root Cause

主控只读报告 outbound-release-readonly-audit-20261203.md 与当前 router.go 一致：生产仍注册不存在的 Bridge ingest/SSE、channelgw WS，以及已删除的 SageX upload/bootstrap。SageX 构造仍传旧三参数。canonical channelbus 网关与 v4 commit 没有生产装配。现有 source_guard_test 与 ingress_unification_test 明确禁止这些旧路径。

Git 对照确认 `f3801d1d5` 的 router blob 与旧第二父一致，覆盖了第一父 `c6756b54d` 的 canonical 装配。缺失项还包括共享的处置仓储、真实 ACK 推进器及双管理档 migration 参数；限流豁免和 SSE CORS 仍指向退役路径。`setupChatPublicWebSocket` 只剩本文件调用，当前树已无定义，`c6756b54d` 的装配也无此调用；现有运行期守卫明确禁止访客 WS 注册。其删除归属同一旧装配回潮根因。

## Remediation

逐处恢复 `/api/channelbus` 的 InitGuard、BridgeIngressGuard、gateway/outbox/commit/ack；commit 注入同一 InboxIngressService，保留 v4 准入。selector-health/capabilities 按现有 canonical 地址装配；SageX 只保留已登录的安装管理构造与路由。删除已退役传输的装配引用，不恢复入口或修改 SageX 入站 v1 协议。不改扩展安装目录与真实运行态。核对最近正确 Git 装配作参考，不覆盖整个文件。

Webhook 回复处理和 ACK 推进器注入同一 ConversationDispositionRepository；迁移路由分别注入 tenantAdmin/systemAdmin。全局限流豁免改回 canonical gateway，删除仅用于退役 outbox SSE 的 CORS 分支和未定义的访客 WS 装配调用。线索上下文 provider 的其他历史差异不混入本次路由提交。

## Scope and Verification

首选范围 router/router.go 及现有 canonical 源码守卫补充 commit 与守卫顺序断言。先执行已有源码守卫复现，再构建验证；service 基线残留缺符号另行逐根因评估，不以文件级测试代替完整编译。此发布依赖独立提交，与线索规则行为修复分离。

# Bug Fix: canonical channelbus 生产装配恢复

- Slug: lead-workbench-release-canonical-wiring-20261203
- Fixed: 2026-12-03
- Assessment: ./assessment.md
- Status: applied, awaiting package compilation and runtime verification
- Synchronized master: 31965f54b7cb7391b889ae8b04d3563ed87c1891

## Root Cause

`f3801d1d5` 合并时 router.go 采用旧第二父的完整 blob，第一父 `c6756b54d` 中已完成的 canonical 装配被覆盖，当前树已删除的传输接口重新出现在装配点。

## Changes

只修改 router.go 及对应源码/运行期守卫。恢复 `/api/channelbus` 的 gateway、outbox、commit、ack、selector-health、capabilities，共用 InitGuard 与 BridgeIngressGuard；生产 InboxIngressService 显式注入现有账号出站授权器。commit 使用同一 ingress 实例。

Webhook 回复处理与真实 outbox ACK 使用同一处置仓储，ACK 推进器经现有 app 装配接口注入。selector-health 读侧仍使用登录态。migration 按现有函数签名分别注入租户管理与平台管理组。

删除已退役的 bridge ingest、SSE/wake、channel WS、SageX upload/bootstrap 和访客 WS 装配引用；SageX 的安装管理路由仍由 service_routes.go 原有装配负责。限流豁免恢复为 canonical gateway，删除退役 SSE 专用 CORS 分支。未修改协议、能力表、权限逻辑或生产配置。

## Verification and Limits

12 项文件级源码守卫通过，gofmt 与 diff 空白检查通过，层级门命中 0 处新增跨层 import。完整 router 包运行期测试已实际发起，但在 service 依赖编译阶段失败，未执行 Setup。完整构建同样有 service 缺符号阻塞；不能据源码守卫通过宣称运行期已通过。具体命令、日志和缺符号见 test.md。

本提交供主控独立审查集成；未合入主仓、未推送、未发布。线索工作台行为修改及 env 模板登记不混入此提交。

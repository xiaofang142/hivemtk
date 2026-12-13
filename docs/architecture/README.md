# 用户端架构约束

实现以当前源码和测试为准。结构从 [服务装配](../../user-server/internal/app/)、[路由](../../user-server/internal/router/)、[模型](../../user-server/internal/model/) 和 [迁移](../../migrations/) 读取，不维护第二份功能或数据库结构盘点。

| 修改范围 | 必要约束 |
|---|---|
| 仓库代码地图 | [当前代码架构图](CODE_ARCHITECTURE.md) · [子系统图谱](2026-12-08-subsystem-atlas/README.md) |
| 后端分层 | [Go 五层架构](GO_FIVE_LAYER_ARCHITECTURE.md) |
| 多租户与部署 | [SaaS 多租户](SaaS_MULTI_TENANT.md) · [租户与版本控制](2026-12-09-tenant-edition-control.md) · [用户端部署](部署方案_用户端.md) |
| 平台通信与计费 | [通信契约](PLATFORM_USER_COMMUNICATION.md) · [LLM 计费](LLM_BILLING_FLOW.md) |
| 消息与浏览器自动化 | [消息总线](MESSAGE_BUS.md) · [浏览器自动化](BROWSER_AUTOMATION.md) |
| 线索发掘 | [两层处理流程](2026-12-10-lead-two-layer-pipeline.md) |
| 数据库类型 | [PostgreSQL ENUM 策略](pg_enum_strategy.md) |
| 已采纳的技术约束 | [ADR](adr/README.md) |

其他开发要求见[规范入口](../standards/README.md)。

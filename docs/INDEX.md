# 用户端文档入口

功能和接口以当前代码、数据库迁移及测试为准；本页保留运行、开发和部署所需的入口。

| 要做什么 | 入口 |
|---|---|
| 安装、启动 | [仓库 README](../README.md) · [部署指南](DEPLOYMENT_GUIDE.md) |
| 使用与日常操作 | [使用手册](handbook/README.md) |
| 开发与提交 | [工程规则](../AGENTS.md) · [开发规范](standards/README.md) · [Git 协作](contribute/GIT_RULES.md) |
| 修改后端 | [服务装配](../user-server/internal/app/) · [路由](../user-server/internal/router/) · [数据模型](../user-server/internal/model/) · [迁移](../migrations/) |
| 修改工作台 | [前端路由](../user-web/src/router/) · [API 调用](../user-web/src/api/) |
| 修改跨端契约或部署方式 | [架构约束](architecture/README.md) · [ADR](architecture/adr/README.md) |
| 接入聊天组件 | [嵌入 SDK](../embed-sdk/README.md) · [Chat Widget ADR](architecture/adr/ADR-011-chat-widget-embed.md) |
| 开发蜂桥 | [扩展开发规范](standards/FRONTEND-CODING-STANDARDS.md) · [消息总线与协议](architecture/MESSAGE_BUS.md)；源码位于相邻独立仓 `../hivemtk-bridge/`，扩展专用开发手册为该仓 `docs/dev/DEVELOPMENT.md` |
| 私域穿透部署 | [FRP 私域部署指南](architecture/FRP私域部署指南.md) |
| 运维、发布与排障 | [运维入口](operations/README.md) · [故障排查](TROUBLESHOOTING.md) |

已完成的规格、旧审计和功能快照不再维护。尚未完成的规格保留在 `specs/`，跨仓待办由工作区的唯一任务清单跟踪。

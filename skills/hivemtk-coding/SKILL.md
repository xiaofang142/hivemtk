---
name: hivemtk-coding
description: Use when coding, fixing bugs, changing tests, or updating coding rules in HiveMtk user-server/, user-web/, embed-sdk/, packages/, website/, or skills/hivemtk-coding/. 用户要求开发接口、编写 Go 分层代码、Vue 组件、路由或调整本仓编码约束时使用。
---

# 编码约束编排器（统一标准的动作序列）

本 skill 不复述任何规则——规则本体在权威文档（单一事实源）。它只保证**顺序**：
开工读对文档 → 写码踩住红线 → 收工跑对门禁、贴出证据。跳过任何一步 = 未完成。

## 1. 开工三步（写第一行代码之前）

1. **定位应用根目录**：按 `AGENTS.md` §0 向上查找 `deploy/deploy-api.sh`（外层仓启动走兜底）。
2. **读对应标准**（按本轮触碰面，至少一项，逐个 Read）：
   | 触碰面 | 必读 |
   |---|---|
   | `user-server/**` | `docs/standards/BACKEND-CODING-STANDARDS.md`（五层职责/命名/Controller 样板/响应错误表）+ `AGENTS.md` §2 硬规则 |
   | `user-web/**` | `docs/standards/FRONTEND-CODING-STANDARDS.md`（api 层铁律/路由台账/隐私红线/引导体系） |
   | `embed-sdk/**`、`packages/**` | 同上 §5（ADR-011 零依赖/iframe 隔离/IIFE；packages 被管理端 request.js 消费，两侧测试都要跑） |
   | `website/**` | `website/TERMINOLOGY.md`（命名权威）+ `CLAUDE.md` 数据零出域 |
   | 接口/toast/i18n/路由 | `docs/standards/INTERACTION-STANDARDS.md` |
   | 写测试/判读失败 | `docs/standards/TESTING-STANDARDS.md` |
3. **读可判定契约**：`docs/standards/AI-EDITOR-CONTRACT.md` 逐条对照（C/D 系为编码契约）。
   分支、文件归属、并行与集成读 `docs/contribute/GIT_RULES.md`；检查阶段与复用条件读 `docs/standards/TESTING-STANDARDS.md` §1。
   Bug/新功能走 spec-kit 车道的，按 `CLAUDE.md` 规则 3/4 + `docs/standards/SPEC-KIT-WORKFLOW.md` 执行。

## 2. 写码中红线（一行口径，细节在标准文档）

- 五层 `Router→Controller→Service→Repository→Model` 禁跨层；**本仓无 `handler` 包，新域一律 `XxxController`**。
- 响应 `{"code":0,"data":...,"message":"ok"}`；错误码两条通道不得混用（`CLAUDE.md` §API 规范）。
- Router = 映射 + 依赖装配，禁业务逻辑/内联闭包；Service 不碰 `gin.Context`（流式用 `http.ResponseWriter`）。
- 新功能必须同步三层引导 + i18n 双语（`FRONTEND-CODING-STANDARDS.md` §1.6）；数据零出域。
- 本轮引入或影响验收的问题按规则 2 闭环；任务分工与共享资源按 Git 规则执行，不踩其他会话在途文件。

## 3. 收工自检（宣称完成之前，全绿 + 贴证据）

按 `docs/standards/TESTING-STANDARDS.md` §1 选择本段快速检查、集成组合检查和最终完整回归，记录命令、被测输入与真实结果。Go 测试库配置与环境失败判据见 `CLAUDE.md` §3.5，重型任务预算见 `AGENTS.md` 规则 0c。纯规则/文档执行文档门，不启动产品构建或数据库。

宣称「已完成/已修复/已通过」必须附真实证据（测试输出/快照文本/接口状态码/截图路径），
无证据不得声称——契约 E1。

## 4. 完成后

每段验证后定向提交；已验收批次由单一集成入口按 `docs/contribute/GIT_RULES.md` 集成并及时推送，不等待其他独立任务结束。

可发布产品批次按触碰范围加载 skill `hivemtk-release` 执行对应链路；只改管理端 SPA 时遵循该 skill 的适用范围。纯规则/文档无需产品发布。相同被测输入和产物的复用条件以测试规范为准。

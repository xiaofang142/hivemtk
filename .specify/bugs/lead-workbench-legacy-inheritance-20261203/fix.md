# Bug Fix: 新分析周期只消费显式账号与智能体配置

- **Slug**: lead-workbench-legacy-inheritance-20261203
- **Fixed**: 2026-12-03
- **Assessment**: ./assessment.md
- **Status**: partial

## Summary

新周期不再读取旧单例配置，仅解析启用的账号或渠道规则以及有效绑定的线索智能体。前端按相同优先级展示来源，缺配置给出操作指引；历史数据保持保留。

## Changes

| File | Change | Notes |
|------|--------|-------|
| `user-server/internal/service/lead_rule.go` | modified | resolver 移除旧配置仓储依赖，拒绝缺失、停用、删除、类型或 ID 不符的智能体 |
| `user-server/internal/service/lead_mining_config.go` | added | 从显式快照构造独立执行配置，空字段保持空，评分下限固定为50 |
| `user-server/internal/service/lead_mining.go` | modified | 删除克隆旧配置后按非空覆盖的函数；退役方法清理属于独立依赖提交 |
| `user-server/internal/service/lead_analysis_cycle.go` | modified | 新周期必须有 resolver；恢复旧冻结策略前重置结构体，保持冻结配置不变 |
| `user-server/internal/service/lead_*_test.go` | updated | 更新共享夹具，验证配置来源、有效绑定、租户隔离及旧周期恢复 |
| `user-web/src/views/leadMining/AccountMatrix.vue` | modified | 展示第一条启用规则、提示缺配置；保存前读取账号详情以保留归属字段 |
| `user-web/src/views/leads/Rules.vue` | modified | 历史 global 行显示不参与发掘并禁止编辑 |
| `user-web/src/i18n/resources.json`、`locales/leadWorkbench.*.json` | updated / added | 注册中英文文案 |
| `user-web/tests/unit/lead_workbench_rules.test.js` | added | 9条组件行为用例，包括清空保存和刷新读回 |

本轮改动文件已逐文件阅读全文并人工审核差异，清除其中说明性注释；未批量改写其他文件。现有页面导览入口已核对，无新增路由或功能入口。

## Tests Added or Updated

- resolver：空字段不继承旧配置；明确规则和有效智能体必需；规则查询错误保持拒绝。
- 持久周期：新周期旧单例读取次数为0；缺 resolver 不注册回执；旧格式可无 Agent 快照，仍校验绑定、规则和 Config。
- 冻结策略：保留旧周期的模型与评分；使用 `require.JSONEq` 排除 Postgres jsonb 格式重排造成的假失败。
- 前端：启用账号优先、停用账号继承启用渠道、无规则和无有效绑定提示、编辑不复制渠道规则。
- 清空 `keywords`、`semantic_keywords`、`system_description` 的保存 payload 与刷新读回；保留两类绑定及详情独有 `owner_user_ids`、`data_scope`、备注。
- 历史 global 行保留关键词、显示不参与发掘且不能打开编辑对话框。

## Local Verification

证据目录：`../lead-workbench-fallback-evidence-20261203/`，相对于施工工作树根目录。

- 前端全量：163文件、1420用例通过；`frontend-workbench-full-final.log`。
- 前端 build 通过；`frontend-build-final.log`。lint exit 0、0 error、2条既有无关 warning；`frontend-lint-handoff.log`。
- `GOMAXPROCS=2 go build -p 1 ./internal/service` exit 0；`backend-service-build-confirmed.log`。
- 全部现役 service 生产文件加10个指定测试文件通过；`backend-focused-p1-final-command.json` 保存精确命令，输出在 `backend-focused-p1-final.log`。这不是标准 Service 包全测。
- 分层、架构、goroutine、gorm 与环境覆盖检查通过；`workbench-architecture.log`、`workbench-goroutines.log`、`workbench-gorm.log`。
- ego 固定本地空间访问本分支18211静态产物，转到登录页并提示后端响应异常；`local-workbench-browser.txt`。没有执行真实 API 保存或更改生产配置，页面已 finish 收口。

## Deviations from Assessment

依赖修复按独立根因清除退役方法，并迁移其旧测试。完整生产编译进一步暴露桥接协议字段缺失，标准测试暴露 SageX 等旧接口缺失，均保留诊断交主控，未恢复退役接口或扩大到第9项。

## Follow-ups

主控集成处理基线编译阻断后，运行标准后端测试、真实 router Setup、`make audit-rbac-surface` 和完整 audit，并在本分支 API 上完成真实保存与刷新验收。当前只提交供审查，未合主、推送或发布；评分50是固定执行下限，未声称是用户确认的可配置阈值。

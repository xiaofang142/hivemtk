# Bug Assessment: 线索工作台仍继承已下线的全局配置

- **Slug**: lead-workbench-legacy-inheritance-20261203
- **Created**: 2026-12-03
- **Source**: 用户任务1：线索发掘工作台，去掉全局默认兜底，前后端
- **Verdict**: valid
- **Severity**: high

## Report

保留明确有效的账号与智能体配置，取消全局默认及静默回退；未配置时提供操作指引，不删除真实数据。施工分支只做开发、验证和定向提交，主控负责审查、合并与发布。

## Symptom

当前 master 已移除全局配置接口与规则回退，但冻结配置仍读取旧单例的模型、要求和评分阈值；合并快照时空关键词不能清除旧关键词，旧标签也保留。工作台把停用的账号规则当作生效来源，遮挡后端实际继承的启用渠道规则。

## Reproduction

1. 配置启用的账号规则与有效线索智能体，并在旧单例中保留不同模型、要求、标签和关键词。
2. 将账号规则关键词留空、智能体模型留空，解析配置并传给判定器：旧模型、要求、关键词和标签仍可进入本次分析。
3. 账号规则停用、渠道规则启用时，后端选择渠道，AccountMatrix 仍展示停用账号规则。
4. 本轮未修改基线的 service 测试编译失败，日志见外部证据目录 backend-baseline.log；因此后端完整运行验证目前受阻。

## Suspected Code Paths

- `user-server/internal/service/lead_rule.go`: Resolve 读取 legacy 单例，缺智能体仍可生成启用快照。
- `user-server/internal/service/lead_mining.go`: applyLeadMiningSnapshotToConfig 克隆旧配置且仅非空覆盖。
- `user-server/internal/service/lead_analysis_cycle.go`: 新分析加载旧配置，解析器缺失时静默跳过快照。
- `user-web/src/views/leadMining/AccountMatrix.vue`: activeRuleFor 未按 enabled 筛选。
- `user-web/src/views/leads/Rules.vue`: 页面仍标为三粒度，历史全局行的 enabled 容易误认为仍生效。

## Root Cause Hypothesis

置信度高。此前仅移除了 global 规则优先级与配置入口，仍将旧单例当成参数来源，并通过克隆合并保留未覆盖字段。真实主链的账号闸门已拒绝缺绑定账号；解析器自身缺绑定放行属于契约漏洞，不能据此声称生产账号闸门已失效。

## Proposed Remediation

**Preferred**: 新周期仅使用显式启用的账号/渠道规则与有效绑定智能体；解析器不再读取旧单例。固定保留评分下限50作为执行安全阈值，模型留空时沿既有调度器选择，不继承旧模型。构造独立执行配置，空字段保持为空，不带旧标签或渠道列表。缺规则、智能体或解析器均拒绝新分析。已完成周期的持久化结果与历史行保留。

旧未完成周期沿仓储既有 Claim 契约恢复已冻结的 PolicyJSON，不重新构造或改写其配置，也不回读旧全局单例；旧格式可没有 Agent 快照，仍校验绑定 AgentID、规则及配置。已有周期的冻结值可能包含历史全局参数，仅用于完成该存量周期；后续新建周期始终使用新显式配置。此兼容边界需在测试与交付中明确。

前端来源按第一条启用的账号/渠道规则展示；缺规则、缺智能体给出编辑或规则配置入口提示；编辑继续读取明确绑定与账号规则，不把渠道规则复制为账号规则。历史全局规则保留并标为不参与发掘。

**Alternatives**:

- 只修关键词覆盖与来源展示：改动更小，但仍违背移除全局参数兜底的任务要求。
- 删除旧单例或迁移清空数据：会损失历史配置，无必要且不采用。

**Files likely to change**:

- 上述五个源码文件及 `lead_mining_config.go`（纯快照转执行配置）。
- `lead_mining_config_snapshot_test.go`、`lead_agent_snapshot_test.go`、`lead_analysis_cycle_test.go` 及依赖共享夹具的 lead 测试。
- 前端规则来源回归用例及对应 i18n 文案。

**Tests to add or update**:

- 有明确规则仍不能继承旧模型/要求/关键词/标签；缺规则/缺绑定/失效绑定拒绝。
- 持久周期无解析器不判定，有效绑定与规则保持，租户隔离与恢复行为保持。
- 停用账号规则继承启用渠道；两级无启用规则不展示生效关键词；历史全局不参与。

## Risks & Considerations

- 旧租户自定义阈值、标签和表单要求不再影响新分析，这是移除隐藏全局配置的明确行为变化。
- 基线本身缺符号而无法编译；不得把文件级隔离测试说成完整服务验证。
- 线上后端源码为 fd7a8989f91e81015699dfaf42af8aaf9da4cfdd，SPA 为8d76332a0-1796111128595；仅作为历史现状，不等同当前 master。
- 不改主仓未提交微信测试，不动其他工作树，不自行发布。

## Open Questions

无产品决策待确认；完整后端验收依赖主控处理基线编译阻塞。

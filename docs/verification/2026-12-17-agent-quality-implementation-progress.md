# 三类智能体质量整改实施进展

- 日期：2026-12-17
- 审计基线：`hivemtk-user` `master` `07b4e9c1c`
- 实施分支：`feat/agent-quality-implementation-20261217`
- 工作树：`/Users/xiaofang/worktrees/hivemtk-agent-quality-impl-20261217`

## 1. 已实施批次

| 提交 | 内容 |
|---|---|
| `69bfe39ca` | 画像证据批次读取 `SubjectProgress` 失败改为阻断重试，不再 fail-open；`beforeProfileBatchCommit` 与 `CommitProfileBatch` 非租约错误安排批次退避重试并保留已验证成员；删除无生产调用的群名推断标签残留 `persistGroupMemberTags` / `findGroupMemberCustomer` / `customer_group_tags*`；新增 `AgentQualityPolicyRepository.CutoverBlockers`，切流前校验活跃线索周期、未过期画像批次租约、活跃回复批次；补充对应测试 |
| `f3c60f8eb` | 新增前端策略控制面 API 与 `AgentQualityPolicyPanel.vue`，在 `account-manage.vue` 管理员页展示并操作 `observe/paused/enforce`、阈值/有效期/批次窗口、版本与切流提示；补齐中英文 i18n、组件注册与前端测试 |
| `dd130bed6` | 线索通知改为按稳定需求事件生成 `DemandID` / `NoticeEventID` / 收件人摘要与幂等键；通知 go-outbox 抑制同事件旧格式重复行；补充需求修订去重测试 |
| `4131c52c4` | 策略接口返回切流阻塞明细，前端策略面板展示具体阻塞原因 |
| `e90d00680` | 回复澄清待决仅统计最近 30 分钟已派发决定，派发新澄清时清理旧 `clarification_key`；旧画像 transcript 不再拼接群名称，并收敛群聊只保留当前客户本人与客服发言，避免把其他群成员发言归因给当前客户 |
| `501203c07` | 线索通知服务接入 `LeadNoticeEventRepository`，按需求事件+渠道冻结收件人集合与摘要，后续路由/负责人变化不能追加已冻结事件的收件人；通知事件状态随 outbox 投递推进 `pending/sent/blocked`；运行装配注入持久化仓储并补测试 |
| `1650a32ad` | 线索归档的客户创建、群属性、标签、线索、需求证据写入收敛到 `CustomerRepository.WithTransaction` 单事务；线索关联回写与通知 outbox 入队在事务提交后执行，避免跨表部分写入和事务内触发通知；修复测试桩事务委托并补验证 |

## 2. 验证记录

- 本地测试库口令通过 `docker exec mtk-postgres-test printenv POSTGRES_PASSWORD` 注入，不写入仓库。
- 定向 Go 测试通过：
  - `TestProfileBatchService*`、`TestAgentQualityPolicy*`、`TestAgentQualityReceipt*`
  - `TestReplyAuthorization*`、`TestLeadNotify*`、`TestBuildProfileTranscript`、`TestCustomerProfileTranscript`
  - `TestLeadAnalysisProcess*`、`TestLeadAnalysisCycle*`、`TestLeadSubjectStream*`
- `go vet ./internal/service ./internal/repository ./internal/app` 通过。
- `go build ./...` 通过。
- 前端策略面板相关 Vitest、ESLint、vite build、i18n strict 校验已在 `f3c60f8eb` 批次通过。
- 既有基线失败说明：`TestLeadMiningConfigFromSnapshot_*` 与 `TestLeadMiningTenant_DurableCyclesIgnoreLegacyConfigAndRemainIsolated` 在当前基线上仍报告已下线的 `MinIntentScore` 字段断言失败，与本轮改动无关；本轮只修复了该测试桩因新增事务调用产生的空指针。

## 3. 尚未完成的设计级事项

以下事项涉及产品策略、数据模型/迁移或运营决策，未在本分支擅自改变默认生产行为：

1. 默认 `observe` 模式下的旧链路退出策略与新链路强制切换节奏（需要结合线上租户逐账号确认，避免默认切 `enforce` 造成业务中断）。
2. 回复语义场景分类器/human-in-the-loop 审批与静默结算看板（当前为群授权 topic/help 关键词规则 + 明文澄清状态机）。
3. 同一主体批次内多独立需求的自动拆分/强制 review 判定（当前已按发送者主体隔离并逐成员记录 outcome，但单周期只归档一个 subject）。
4. 线索评分 fit + intent 双维度权重配置与人工校准闭环。
5. 画像标签来源类型、TTL、旧证据缺失状态、同意/隐私字段驱动过滤及客户 360 标签完整追溯展示。
6. 历史 `ProfileRun` 游标迁移到主体进度并在切流时冻结/回放的完整数据迁移方案。

## 4. 推送与发布状态

- 分支已推送 `upstream` 与 `gitee-upstream`，尚未合入共享 `master`；主仓存在其他会话未提交改动，集成需由集成入口在干净工作树复核后执行。
- 文档与代码变更尚未触发线上部署；需按仓库发布链（后端链 A、前端链 D）在合入后执行。

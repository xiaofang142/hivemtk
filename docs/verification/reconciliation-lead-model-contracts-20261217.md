# 线索、CRM 与模型契约有限修复（2026-12-17）

## 归属与边界

本子会话独占分支 `fix/reconciliation-lead-model-contracts-20261217`，工作树 `~/worktrees/hivemtk-reconciliation-lead-model-contracts-20261217`，基线 `40b8d5536059a9b5672de77a6ecaead24771dfbb`。主会话负责集成及唯一重型验证槽。本轮不运行 Go、数据库、build、vet，不发起生产请求、消息、重放、部署或推送。

认领文件为 `user-server/internal/service/lead_mining_config.go`、`lead_analysis_cycle_test.go`、`lead_qualification_test.go`、`import_job_scope_test.go`，以及 `user-server/internal/model/customer_origin_repair.go`、`module_tables.go`、必要的新独立测试和本文。派单中的 `customer_import_job_scope_test.go` 在基线不存在，实际目标为 `import_job_scope_test.go`；`customer_import_job_contract_test.go` 仅只读参考。

已完整阅读认领的现有文件及 AGENTS、CLAUDE、后端、测试、Git 和 AI 编辑器契约。基线没有 `graphify-out/`。本报告承担本轮已有故障评估的方案比较与实现交接，不另建超出认领范围的任务文件。

## 修复前论证与方案决策

| 问题 | 已核实根因 | 比较与决策 | 必须保留的断言 |
|---|---|---|---|
| R8 执行阈值 | `leadMiningConfigFromSnapshot` 把快照中的弃用阈值复制进新执行配置；两个既有配置测试要求执行值为 0 | 仅删除该字段复制。修改快照会改变冻结身份；改质量阈值会放松守卫，两者均不采用 | 新周期 Config 为 0，Agent 快照仍为 50；已有周期冻结 Config=73 兼容测试不改 |
| R9 fixture 隔离 | `NewTestDB` 在进程内共享 schema，只清理本次声明的表；cycle fixture 装配真实质量仓库却未声明策略、收据、调度槽、需求证据和通知事件 | 在共同 fixture 补足真实依赖，不移除仓库、不以关闭质量守卫绕过 enforce | 原有消费、重试、回滚、身份防漂移断言保留；增加 enforce fixture 后新 fixture 的空表与旧会话计数验证 |
| R9 本人阈值 | `cycleServiceMessage` 的 id 1/2 分别为 member-1/member-2；enforce 按 sender 形成 subject stream | candidate 正例构造同 sender，新增不同 sender 负例；保持生产 subject 隔离实现 | 同 sender 达阈值并得到 candidate/50/none；不同 sender 不触发判定、无正式业务写入 |
| CRM 分页 | `ListScoped` 要求 actor 与 `scope.UserID` 一致；旧 fixture 未填 UserID | 仅补测试作用域，生产权限不改 | 租户隔离、创建者分页、管理员分页、actor=0 原断言保留 |
| CRM 重试 | failed 重试要求合法预检报告、retry 动作和最新 UpdatedAt；旧用例直接 Execute 且报告缺失 | 通过真实 `PrecheckScoped` 准备有效行，`ExecuteScoped` 携最新确认重试；旧快照走 CAS 竞争失败 | 旧快照不能覆盖 running/completed/failed；缺确认、旧确认被拒绝；成功重试后结果不被迟到请求覆盖 |
| CustomerID 宽度 | `CustomerOriginRepairItem.CustomerID` 标签仍为 varchar(64)，违反既有 AST 的 128 契约 | 仅扩 CustomerID 至 128，BatchID 和 batch 主键保留 64；增加真实 PG 写入及回读测试 | 原扫描守卫保留，128 字符逐字往返并核对 PG 列宽 |
| 表归属 | model 的 TableName 与登记表只读差集得到 21 张唯一缺失表，两个 profile 类型映射共享质量表 | 逐表核对消费者后补归属，不把全部表归 core，不修改或跳过既有扫描测试 | 所有模型有 owner、无重复登记、owner 合法；新增明确归属回归 |

## 21 张表逐项归属依据

模型位置均为 `user-server/internal/model/`，消费者位置相对于 `user-server/internal/`。

| TableName | 模型文件 | owner | 已核实消费者与生命周期 |
|---|---|---|---|
| agent_quality_policies | agent_quality_policy.go；profile_tag_evidence.go 的同表映射 | core | `service/agent_quality_policy.go` 和 `service/agent_quality_receipt.go` 同时管理 reply/lead/profile；渠道配置与入站共用 |
| agent_quality_receipts | agent_quality_receipt.go；profile_tag_evidence.go 的同表映射 | core | `service/agent_quality_receipt.go` 为每条入站生成 reply/lead/profile 三类收据，随消息基座保留 |
| agent_quality_reviews | agent_quality_review.go | core | `repository/agent_work_failure.go`、`customer_profile_task.go` 与 lead cycle 隔离共用，管理员审查接口不隶属单一业务 |
| agent_quality_samples | agent_quality_sample.go | core | `service/agent_quality_sample.go` 同时抽 reply/lead/profile 的质量样本 |
| agent_review_verdicts | agent_quality_sample.go | core | `service/agent_quality_review.go` 管理上述三类样本的评审结论 |
| agent_work_failures | agent_work_failure.go | core | `service/agent_work_failure.go` 同时扫描 lead cycle 和 profile task，统一失败与隔离账本 |
| employee_notify_preferences | employee_notify.go | core | `router/system_user_routes.go` 的系统员工设置；`service/lead_notify.go` 消费订阅，不是线索执行记录 |
| tenant_notify_senders | employee_notify.go | core | 同系统员工设置与跨渠道发送账号配置，`service/employee_notify.go` 管理，账号清理使用同一仓库 |
| customer_origin_repair_batches | customer_origin_repair.go | customer | `repository/customer_origin.go` 的来源修复批次与回滚历史，随客户主数据治理 |
| customer_origin_repair_items | customer_origin_repair.go | customer | 同来源修复批次的逐客户变更快照 |
| lead_demand_evidence | lead_demand_evidence.go | customer | `service/lead_analysis_archive.go` 归档需求直接证据，随线索／客户数据 |
| lead_notice_events | lead_notice_event.go | customer | `repository/lead_notice_event.go`、线索通知管理需求事件去重和状态 |
| agent_scheduler_slots | agent_scheduler.go | customer | `service/agent_scheduler.go`、`repository/agent_scheduler.go` 当前生产实现与调用均来自 lead subject stream 的 claim／rotation；泛型接口不构成跨模块生产使用证据 |
| profile_batches | profile_batch.go | customer | `service/profile_batch.go`、`repository/profile_batch.go` 执行客户画像批次 |
| profile_batch_members | profile_batch.go | customer | 同画像批次成员与逐消息执行结果 |
| profile_subject_progress | profile_subject_progress.go | customer | `repository/profile_subject_progress.go`、`customer_profile_task.go` 保存画像主体已结算水位 |
| profile_tag_evidence | profile_tag_evidence.go | customer | `service/customer_360.go` 读取客户标签证据，画像执行仓库写入 |
| profile_tag_suggestions | profile_tag_evidence.go | customer | `router/customer_profile_agent_routes.go` 装配画像标签建议审查，属于画像产物 |
| profile_tag_vocabulary | profile_tag_evidence.go | customer | `repository/profile_tag_evidence.go`、画像批次读写账号画像词汇版本 |
| reply_group_grants | reply_authorization.go | inbox | `service/reply_authorization.go`、渠道账号回复群授权接口，限定自动回复能力 |
| reply_dispatch_decisions | reply_authorization.go | inbox | `repository/reply_authorization.go` 的 `RecordReplyDispatch` 要求已验证的回复批次、来源、policy 与 grant；消息发送回执结算对应回复裁决，生命周期与 reply receipt/batch 一致 |

选择结果为 core 8 张、customer 11 张、inbox 2 张。登记只表达归属，不新增模块闸门或修改生产权限。共享消息基座中的 `message_hub`、disposition、recovery 继续归 core。

## 验证状态与主会话执行入口

实施前：源码论证已核对；本子会话没有执行故障复现或 Go／PG 测试，动态结论为 `not-run`。主会话此前提供的失败证据是修复输入，不作为本分支通过证据。

候选实施后，已执行 `gofmt -w` 和 `gofmt -l`，覆盖下面 8 个 Go 文件；后者无输出、退出码 0。`git diff --check` 退出码 0。只读 Python 差异核对输出如下，不属于 Go AST 测试或数据库验收：

```text
model_tables=408
registered_tables=430->451
added_owners=21
missing=[] removed=[] reassigned=[] duplicate=[]
added_by_owner={'coreOwnedTables': 8, 'customerOwnedTables': 11, 'inboxOwnedTables': 2}
frozen_policy_73_test=unchanged
edited_go_files_explanatory_comments=0
```

扫描方法为：从基线及候选 `module_tables.go` 的各 `OwnedTables` 切片提取表名，比较新增、删除、改归属与重复；再与非测试 model 文件的 `TableName` 字面量做差集。另逐字比较 `TestLeadAnalysisProcess_ExistingCycleRetainsFrozenPolicy` 函数。全部检查为只读，未执行 Go 编译或连接数据库。说明性注释按完整文件阅读结果手工删除，没有使用脚本批删。

具名暂存后执行 `git diff --cached --check`，退出码 0；`python3 scripts/check-md-links-offline.py .` 扫描 402 个 Markdown 文件，断链 0 处、退出码 0。本地 Git 仅配置 commit-msg 与 pre-push 钩子，提交不会隐式启动 Go 任务。

最终提交范围为以下 9 个文件：

- `user-server/internal/service/lead_mining_config.go`
- `user-server/internal/service/lead_analysis_cycle_test.go`
- `user-server/internal/service/lead_qualification_test.go`
- `user-server/internal/service/import_job_scope_test.go`
- `user-server/internal/model/customer_origin_repair.go`
- `user-server/internal/model/customer_origin_repair_test.go`（新增）
- `user-server/internal/model/module_tables.go`
- `user-server/internal/model/module_tables_contract_test.go`（新增）
- `docs/verification/reconciliation-lead-model-contracts-20261217.md`（本文，新增）

新增的真实 PG 往返用例通过现有安全测试入口建表，写入 64 字符 batch ID 与 128 字符 CustomerID，按租户和完整 ID 回读，并读取数据库列元信息确认 64／128。它验证新建测试 schema；本子会话未运行该用例，也未执行存量数据库迁移。

主会话可在已配置的测试环境、唯一重型槽内执行以下选择，随后按组合差异扩到既有完整检查。本子会话未运行下面命令，结果仍为 `not-run`：

```bash
cd user-server
GOMAXPROCS=2 go test -p 1 ./internal/service -run 'TestLeadMiningConfigFromSnapshot|TestLeadMiningConfigResolver_EmptyExplicitFieldsNeverInheritLegacy|TestLeadAnalysisProcess_|TestLeadQualification_|TestImportScope|TestImportJobConcurrentExecutionKeepsFirstResult|TestCustomerImportJob_' -count=1
GOMAXPROCS=2 go test -p 1 ./internal/model -run 'TestCustomerIDGuard|TestEveryModelTableHasModuleOwner|TestTableOwnersPointToRealModules|TestNoTableBelongsToTwoModules|TestModuleTableOwners_|TestCustomerOriginRepairItem_' -count=1
```

动态验证必须由主会话针对最终组合串行执行；不得把本文、gofmt 或静态扫描记为 Go／PG 通过。`customer_import_job_contract_test.go` 的 SingleWinner 实现保持不变，本轮仅复用它的合成写入失败计数替身，保留既有并发竞争覆盖。

## 追加：PostgreSQL 存量升级兼容测试

主会话已反馈 `6376117eb` 纳入主候选 `6cacd234b`，Model 完整包真实通过，耗时 3.086s，证据位置为 `temp/contact-action-model-full-20261217.log`。该反馈只覆盖追加前版本；本子会话没有将其作为新增升级测试的通过证据。Service 仍由主会话等待唯一重型槽，原监测保持 paused，无生产写。

在原独立候选 `6376117eb` 上，仅追加 `customer_origin_repair_test.go` 与本文。完整重读测试和生产模型后，比较了新建空表往返、在独立命名表迁移、以及同名真实旧表原地升级三种方案，采用第三种：旧版完整 GORM 模型映射到 `customer_origin_repair_items`，CustomerID 和 BatchID 均为 varchar(64)，其余列与旧模型一致。

`NewTestDB` 用旧映射准备表；因同进程 schema 缓存可能已见当前映射，在写入合成记录前用 GORM `AlterColumn` 明确恢复旧 CustomerID=64，并读取 PG 列元信息确认 64／64。随后插入含非空原始／应用快照、证据、原因、回滚原因及固定创建／更新／回滚时间的旧记录，回读完整基线，再仅调用当前 `CustomerOriginRepairItem` 的 `AutoMigrate`。升级后核对列宽为 128／64、旧记录所有字段逐项值保持一致；继续写入并回读新的 128 字符 CustomerID，检查自增 ID 递增且新旧记录共两条。

整个升级用例没有 DropTable、ResetSchema、原生 SQL、Exec 或 Raw，不通过重新建表完成升级。清理仅调用当前模型 `AutoMigrate`，使早期断言失败时也能恢复共享测试表的当前列宽，不删除数据。原新建表往返测试保持原样，生产模型、生产 migration 与其他 owner 文件不改。

新增用例名为 `TestCustomerOriginRepairItem_UpgradePreservesExistingRecords`。本轮不执行 Go／DB／build／vet，动态结果为 `not-run`；主会话需在最终组合上统一运行该用例及 Model 包。下面命令只作交接，未执行：

```bash
cd user-server
GOMAXPROCS=2 go test -p 1 ./internal/model -run '^TestCustomerOriginRepairItem_' -count=1
```

追加后的静态证据：目标测试文件 `gofmt -l` 无输出，`git diff --check` 退出码 0；只读字段比较核对旧映射 13 个字段、与当前模型唯一 GORM 差异为 CustomerID varchar64→128、BatchID 保持 varchar64。原 `TestCustomerOriginRepairItem_CustomerID128RoundTrip` 函数与 `6376117eb` 逐字一致；目标文件原生 SQL／Exec／Raw／DropTable／ResetSchema 调用为 0，说明性注释为 0。具名暂存后 `git diff --cached --check` 退出码 0；离线文档门扫描 402 个 Markdown 文件、断链 0 处。

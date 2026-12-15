# CRM 客户可信与销售协作 Implementation Plan

> **For agentic workers** · 使用 `executing-plans` 逐项执行。每项按复现、修复、验证、定向提交记录结果。

**目标** 先保证微信客户的来源与编号正确，再让授权员工完成可回查的跟进，最终支持个人助手创建任务。

**架构** 沿用路由、控制器、服务、仓储和模型五层。权限与身份在服务层统一判定，事务由仓储承接。界面只展示服务端返回的范围。

**技术栈** Go、GORM、PostgreSQL、Vue、Vitest。依据[九项设计](../specs/2026-12-15-crm-customer-trust-design.md)。

---

首批由客户可信分支 `fix/crm-customer-trust` 负责，基线 `0029ebaca`。下文 Go 路径相对 `user-server/internal/`。画像质量和 CRM 在途分支共用 `service/customer_profile.go`、`service/inbox.go`、`service/lead_analysis_archive.go`，集成时逐处核对身份、来源及证据，使用组合后的文件树重跑测试。

### Task 1: 重新归档时同步两种编号（需求 4）

- [ ] 在 `service/lead_analysis_mining_conversion_test.go` 复用 `miningConversionFixture`，预置带失效客户号和旧统一编号的候选线索，走完整分析周期后回读主档、线索、商机。先验证旧编号仍被写入。
- [ ] 在 `service/lead_analysis_archive.go` 的 `UpdateByID` 同一次更新中加入 `"one_id": clue.OneID`，与 `"customer_id": clue.CustomerID` 配对。
- [ ] 运行 `-run '^TestMining' ./internal/service`。检查旧线索编号保持不变，客户主键和统一编号均取新主档，幂等与失败回滚用例通过后提交。

### Task 2: 微信按来源账号识别（需求 1）

- [ ] 新增 `service/personal_wechat_identity_test.go`，用 101、102 两个账号输入同名甲，再重放 101。断言有两份主档，分别回读对应的消息。预置旧键，验证同号复用、异号分离、未知来源拒绝认领。
- [ ] 新增 `service/personal_wechat_identity.go`，校验租户、渠道别名、非空账号及发送者。用版本化的摘要键查询，未命中才按完整归属核验旧键。新建、更新和读取都使用同一解析规则。
- [ ] 接入 `service/inbox.go`、`service/lead_analysis_archive.go`、`service/customer_profile.go`、`service/customer_360_messages.go`、`service/clue_archive.go`，核对 `service/lead_mining.go` 的渠道分支。补齐 `service/customer_group_tags_dispatch_test.go` 的账号归属及反例。
- [ ] 运行 `-run '^Test(PersonalWechat|LeadIdentity|Mining|PersistGroupMemberTags|Customer360|ClueArchive|CustomerProfile)' ./internal/service`，确认无串档、同号稳定、旧档仍能回看后提交。

### Task 3: 来源修复（需求 2）

- [ ] 在 `service/customer_origin_test.go` 重放时间倒序的两条入站、跨账号同名、仅有自身消息、来源冲突四组。预期仅首组可以重建可靠首末触达。
- [ ] 在 `service/customer_origin.go` 统一事件时间与来源选择，`repository/customer_origin.go` 按租户和主档游标分页读证据，输出原值、建议值、依据与冲突原因。预演后用相同输入验证二次差异为零。
- [ ] 分别统计来源完整、原消息匹配、时间可信数量。核对撤销时的并发保护，存量写入独立于发版执行。

### Task 4: 事务合并和存量编号（需求 3、4）

- [ ] 在 `service/crm_merge_snapshot_test.go` 给次档挂主公司及线索商机。合并后断言主档能查到公司，次档没有有效关系，线索与商机两键正确。
- [ ] 在 `service/customer.go` 的合并事务内调用 `repository/company_repo.go`、`repository/clue.go` 和 `repository/opportunity.go` 的归属迁移，锁顺序按客户主键排序，关系去重后更新缓存，补全审计。
- [ ] 在 `service/opportunity_convert.go` 核对已转换商机。预演同客户编号纠偏，归属冲突只列复核。运行 `-run '^Test(MergeSnapshot|Opportunity|S015Company)' ./internal/service ./internal/repository`，验证回滚和重复执行。

### Task 5: 双员工和双账号（需求 5）

- [ ] 在 `service/crm_pair_paths_test.go`、`controller/company_scope_test.go` 扩展甲乙各有一个同名微信客户的矩阵。先验证本人可读写，再交换账号、行业和只读角色，记录每次返回及写入前后差异。
- [ ] 对照 `service/customer_permission.go` 的同条授权规则收口列表、详情、合并、导出及新增入口。执行 `-run '^Test(CRMAccountPairs|AccountRulePairing|CompanyController_RelationScope)' ./internal/service ./internal/controller`。
- [ ] 对两个真实员工视角逐元素操作，保存每个结果的快照或 HTTP 状态，并单独记录登录环境、账号配置及不可验证项。

### Task 6: 分类和检索（需求 6）

- [ ] 在 `service/customer_import_export_test.go` 对同步、批次两个入口导入三种字典编码。回读详情并执行跨账号组合搜索，断言只有获权且三维命中的记录。
- [ ] 在 `service/customer_import_export.go`、`controller/crm.go`、`service/cross_account_search.go` 与对应仓储接入关联写入和过滤，核对迁移回放和字典停用。管理端同步表单、筛选、接口类型、引导及双语文案。
- [ ] 复测重复导入、非法编码、分页总数、关联供应商和导出。运行 `python3 scripts/check_model_migration.py` 与 `python3 scripts/audit_api_contract.py --strict`。

### Task 7: 画像质量和等待时间（需求 7）

- [ ] 沿用[智能体质量计划](2026-12-15-agent-quality.md)的本人证据、失败隔离和任务分流。在 `service/customer_profile.go` 的场景中构造触发者发言后其他群成员连续 81 条消息。
- [ ] 回读引用的消息编号、个人标签、群标签和跳过原因。本人缺证据时不写个人结论，旧任务与实时任务均需取得处理机会。按固定时窗记录等待分布和积压变化。

### Task 8: 销售跟进与导出（需求 8）

- [ ] 从 `service/customer_ai.go` 产生可引用的建议，在 `service/ai_insight_draft.go` 确认后按唯一动作编号创建提醒，通过 `router/business_routes.go` 对应的跟进接口完成并回读。
- [ ] 将 `service/report.go` 的画像报告连接到授权数据源。用一项已完成和一项待处理任务核对 CSV、XLSX、界面总数和归属，拒绝权限外导出。验证重复确认、撤权与失败回滚。

### Task 9: 真实员工助手（需求 9）

- [ ] 为 `service/crm_assistant.go` 装配真实模型、带员工权限的只读工具和持久化审计，经 `router/crm_routes.go`、控制器与员工入口调用。测试同问题两员工返回各自客户证据。
- [ ] 行动清单确认复用第 8 项任务服务。按请求编号重放两次，回读一条任务和对应审计，核对拒绝、超时、缺引用及撤权的零写入。保留脱敏模型运行证据。

## 检查方法

服务测试从仓根使用 `Makefile` 的 `test-service-fast` 环境和认证门，专用库为 `127.0.0.1:8217/user_db_test`。在 `user-server` 中执行 `$(GO_BUDGET_RUNNER) test -tags=integration -count=1 -p 1 -timeout 8m` 并附各任务参数。重型命令串行。按实际修改范围执行构建、静态检查和依赖方测试。暂存后检查 `git diff --cached --check`，文档运行 `python3 scripts/check-md-links-offline.py .`。每项以回读结果、测试命令、被测版本和未覆盖范围为准。

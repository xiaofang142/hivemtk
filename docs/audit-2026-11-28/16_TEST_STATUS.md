# 16_TEST_STATUS — 2026-11-29 权限/消息旅程修复后的测试状态

- 时间：2026-11-29 14:50
- 代码：工作区当前未提交改动（含本轮修复与并行改动）
- 测试库：`127.0.0.1:8217 / user_db_test`（`POSTGRES_TEST_*` 已显式导出）

## 1. 构建

| 命令 | 结果 | 说明 |
|---|---|---|
| `go build ./cmd/api` | **PASS** | 运行服务二进制可构建 |
| `go build ./...` | **PASS** | 2026-11-29 14:47 重新全量构建通过（期间并行改动导致的 email/seed/retrieval/llm 编译断点已按最小改动补齐） |

> 说明：构建通过只代表语法/类型闭合，不等于业务测试全绿。

## 2. 本轮目标测试（全部 PASS）

### 2.1 service

```text
go test ./internal/service -run 'Test(Inbox|Assign|AutoAssign|RoundRobin|List|Stats|StatusTransitions|BatchAssign|CRMAccountPairs|GetMessagesByConversation|NormalizeAssignToUser|ChannelBinding|CRMAccountRulePairAllowsWrite)' -count=1
=> ok  hivemtk-user/internal/service  119.082s
```

覆盖：

- `TestCRMAccountRulePairAllowsWrite`（含 `viewer_role_denied`、`writer_role_allowed`、`business_read_only_denied`、`business_write_union_allowed`）
- `TestNormalizeAssignToUser`
- `TestGetMessagesByConversation_MergesAISessionMessages`
- `TestGetMessagesByConversation_DedupesAIEchoAfterAck`（新增）
- `TestChannelBinding_LoadAgentForChannel`
- `TestChannelBinding_LoadAgentForChannel_AccountAutoReplyAgentFallback`（新增）
- `TestCRMAccountPairs_PublicReadWriteExportDedupe`（viewer 只读期望已更新）
- `TestCRMAccountPairs_ProductionResolveRotationAndRevoke`（owner 可写、viewer 只读）
- inbox 分配/统计/分页/自动分配/轮询分配/历史记录全部通过（测试夹具已补 `system_users`）

### 2.2 repository

```text
go test ./internal/repository -run 'TestLookupRowOwner|TestListCustomerPageByAccounts|TestClueQuery_ScopesBySourceAccountIDs' -count=1
=> ok
```

### 2.3 controller

```text
go test ./internal/controller -run 'TestCustomerRecordEndpoints_EnforceCRMPermission|TestInbox' -count=1
=> ok
```

## 3. 全量 `internal/service` 结果与分类

2026-11-29 14:25 启动的全量运行：

```text
go test ./internal/service -count=1
=> FAIL  hivemtk-user/internal/service  542.636s
```

失败分类：

| 类别 | 用例 | 根因 | 本轮处理 |
|---|---|---|---|
| 本轮分配归一引入 | `TestList_FilterAssignedTo`、`TestAssign_Human`、`TestAssign_Reassign`、`TestAutoAssign_PickMinLoad`、`TestRoundRobinAssign`、`TestBatchAssign`、`TestListAssignments*`、`TestStats_*`、`TestStatusTransitions`、`TestAssign_HistoryRecorded`、`TestRelease_History`、`TestAutoAssign_CacheHit`、`TestListAssignments_Page` | 测试夹具未建 `system_users`，归一校验拒绝 `staff-1/s1/staff-A` 等用户名 | **已修测试夹具**；上述用例目标集 PASS |
| 本轮 read/write 语义 | `TestCRMAccountPairs_PublicReadWriteExportDedupe`、`TestCRMAccountPairs_ProductionResolveRotationAndRevoke` | 旧断言要求 viewer 可写；新契约 viewer 只读 | **已更新断言**（owner 可写、viewer 拒绝、管理员可写）；目标集 PASS |
| 并行/既有问题（非本轮） | `TestArchServiceNoNewGormDB`（`ops/service/ab_experiment.go` 句柄/事务超快照）、`TestDefaultParamDefsCount`（289 vs 288）、`TestSmartCS01/03_*`（httptest `http://` 被新的 https-only 出站校验拒绝）、`TestLeadReactDispatcherJudge_*`（同上）、`TestHandoffApplyRuleIsIdempotent`（`sess-1 record not found` 夹具） | 并行改动/安全策略收紧后的测试夹具未同步 | **未修**；与权限/消息旅程无直接关系，需并行 owner 统一处理 |

> 结论：**不能宣称全量 service 绿**。本轮涉及的权限、收件箱、消息合并、账号级智能体用例已全部通过；剩余失败集中在并行 LLM 出站安全策略与架构/参数计数测试。

## 4. 构建期解除的并行断点（非业务修复）

为恢复可验证状态，对并行改动造成的编译断点做了最小补齐：

- `internal/aiagent/rag/retrieval/rag_retrieval.go`：`clearCacheForKB` 调用补 `ctx`
- `internal/aiagent/rag/retrieval/translation_cache.go`：补 `tenant`/`strconv` import 与 `translationCacheInvalidateBatch`
- `internal/aiagent/llm/dispatcher_persistence.go`：补 `fmt` import
- `internal/aiagent/agent/tooluse/business_tools.go`：恢复 `hasResolvedIdentity` 局部变量
- `internal/aiagent/agent/tooluse/decorator_approval.go`：`checker` 改为接口值，去掉 `*ApprovalChecker`
- `internal/aiagent/knowledge/service/rag_searcher.go`：`cacheRedisAdapter` 补 `Delete`/`ScanKeys`
- `internal/service/email/email.go`：补 `ensureRecipientContactable`（退订名单 strict 查询，fail-closed）
- `cmd/seed/main.go`：`SeedContext` 补 `SupportAgentID`
- 测试夹具：`mfa_test.go`/`mfa_setup_reauth_test.go`/`intent_chain_identity_resolution_test.go` 随并行签名变更同步

这些改动只解除编译/夹具阻塞，不代表对并行业务语义的认可。

## 5. 结论

- 本轮新增/修改代码：**目标测试 PASS，构建 PASS**
- 端到端：TikTok/网页客服/人工回复/outbox/ack/线索通知：**PASS**（见 `15_STEP4_MESSAGE_BUS_JOURNEY.md`）
- 全量 service：**FAIL（有明确分类）**，剩余失败与本轮改动无直接关系，需并行 owner 收口

# 12_STAFF_DATA_SCOPE — 工作人员数据权限专项核对与修复

- 时间：2026-11-29
- 对象：cs01（`customer_service`，data_scope=self，user_id=2）、staff01（`staff`，data_scope=self，user_id=5）
- 结论：**统一为“账号数据授权 = CustomerPermissionService”后，客户 360/线索/GDPR 已收敛；收件箱仍按分配人；渠道账号列表已加账号过滤。`channel_accounts.data_scope` 仍是预留字段，不参与访问控制。**

## 1. 决策：统一数据权限解析器

| 决策 | 结论 | 依据 |
|---|---|---|
| 客户/线索/CRM 用哪套 | **`CustomerPermissionService` 唯一解析** | 已合并 `business_account_authorizations` + `channel_account_authorizations`（账号/行业/owner），CRM 与 `/manage/leads` 已在用 |
| 收件箱用哪套 | **保持 `assigned_to=username`** | 客服工作台按分配人认领，与 CRM 主数据是不同域；强行绑定会造成“分配了却看不到” |
| 客户 360 列表口径 | **改为账号授权，不再按处理人+未分配池** | 与 `/customer/360/:id`、CRM、GDPR 统一；避免列表能看到、详情 403/404 |
| 线索挖掘口径 | **从 BusinessScopeService 改为 CustomerPermissionService** | 原口径漏掉 Phase2 账号授权，同一员工在 `/lead-mining` 与 `/manage/leads` 看到不同数据 |
| 渠道账号列表 | **非超管按授权账号过滤** | `owner_user_ids` 只是通知人；真正的数据权限是业务账号授权 |
| `owner_user_ids` | **明确为通知收件人，不作为数据权限** | `LeadNotifyService` 唯一消费点；本轮把账号 1 设为 `["2"]`，线索通知可送达 cs01 |
| `channel_accounts.data_scope` | **保留为预留配置，不参与访问控制** | 全仓无消费点；避免把任意 JSON 当 ACL 造成不可审计的授权 |

## 2. 本轮修复

### 2.1 行级隔离 NULL 归属误判（通用缺陷）

- 文件：`user-server/internal/repository/data_scope_owner.go::LookupRowOwner`
- 根因：`var owner *string` 扫描 NULL 时得到 nil，与“零行”不可区分；`AllowUnowned=true` 的客户/会话对非超管一律 404。
- 修复：扫进切片，`len(rows)` 判是否存在，`Owner==nil` 判 NULL 归属并返回 `found=true, owner=""`。
- 测试：`internal/repository/data_scope_owner_test.go::TestLookupRowOwner_NullOwnerIsFound` **RED→GREEN**。
- 效果：cs01 打开未分配客户 360 不再被 DataScopeGuard 404；后续由 CRM 权限决定放行/拒绝。

### 2.2 客户 360 列表/详情统一

- 新增 `CustomerSessionRepository.ListCustomerPageByAccounts`：按 `tenant_id + account_id IN (授权账号)` 分页客户。
- 新增 `Customer360Service.GetCustomerListScoped`：`CustomerPermissionService.Resolve` → 管理员全量；受限仅授权账号；零授权返回空。
- Controller `/api/customer-360/list` 改用 scoped 方法。
- `/api/customer/360/:id` 继续走 CRM 权限（既有测试 `TestCustomerRecordEndpoints_EnforceCRMPermission` 保持不弱化）。
- 测试：`customer_session_account_scope_test.go::TestListCustomerPageByAccounts` **PASS**。

### 2.3 线索列表/统计按账号收敛

- `ClueQuery` 增加 `SourceAccountIDs`，SQL 过滤 `source_account_id IN ?`。
- 新增 `GetClueStatisticsFiltered`、`GetLeadMiningStatsScopedWithRange`；修正原 `leadMiningStatsFiltered` 误用 `account`（客户统一键）的问题。
- `ClueService.ListWithQueryScoped` / `GetClueStatisticsScoped` / `GetClueStatisticsWithRangeScoped` 复用 `CustomerPermissionService`；零授权返回空，不回退全量。
- Controller `/api/clues/list`、`/api/clues/statistics`、`/api/clues/statistics/range` 改为 scoped。
- 测试：`clue_scope_query_test.go::TestClueQuery_ScopesBySourceAccountIDs` **PASS**。

### 2.4 GDPR DSAR 导出补客户权限

- 新增 `DataExportService.ExportJSONForUser`：先 `CustomerPermissionService.Resolve + GetByIDScoped`，再导出。
- Controller `Export` 改用该方法；越权映射 403。
- 实测：修复前 cs01 200 + 23KB PII；修复后无授权 403，授权账号 1 后 200，账号 999 仍 403。

### 2.5 线索挖掘与管理列表统一授权源

- `controller/lead_mining.go::leadMiningAccountScope` 从 `BusinessScopeService` 改为 `LeadScopedListService.ResolveScope`（即 `CustomerPermissionService`）。
- 影响 `/api/lead-mining/judgements`、`/judgements/:id`、`/clue-stats`、`/quality-stats`、通知路由读口。
- 结果：业务账号授权与 Phase2 账号授权同时生效，不再出现“CRM 能看、线索挖掘看不到”。

### 2.6 渠道账号列表/详情按授权过滤

- `controller/channel_account.go`
  - `Options/List`：非超管按 `CustomerPermissionService.AccountIDs` 过滤；零授权返回空；解析失败 fail-closed。
  - `Get`：非授权账号返回 403。
- `owner_user_ids` 仍只用于通知；本轮把账号 1 的 owner 设为 `["2"]`，`lead_notify_outbox` 的 “account ownership revoked” 不再出现。

## 3. 最终实测矩阵（cs01）

| 场景 | 零授权 | 授权 `tiktok/1 read` | admin |
|---|---|---|---|
| `GET /api/customer-360/list` | **0** | **26** | 66 |
| `GET /api/customer/360/<账号1客户>` | 403 | **200** | 200 |
| `GET /api/customer/360/<账号999客户>` | 403 | **403** | 200 |
| `GET /api/clues/list` | **0** | **13**（仅 source_account_id=1） | 46 |
| `GET /api/clues/statistics` | 空 | 仅账号 1 | 全量 |
| `GET /api/gdpr/export/<账号1客户>` | 403 | **200** | 200 |
| `GET /api/gdpr/export/<账号999客户>` | 403 | **403** | 200 |
| `GET /api/inbox/conversations` | cs01=1（assigned），staff01=0 | 同左（不随账号授权变化） | 45 |

> 账号 999 是合成的隔离夹具（`clues.source_account_id=999` / `customers.source_account_id=999`），用于证明过滤不是“全有/全无”。

## 4. 测试与构建（2026-11-29 14:20 更新）

- `TestLookupRowOwner_NullOwnerIsFound`：PASS
- `TestListCustomerPageByAccounts`：PASS
- `TestClueQuery_ScopesBySourceAccountIDs`：PASS
- `TestCRMAccountRulePairAllowsWrite`（viewer/writer/read/union）：PASS
- `TestNormalizeAssignToUser`：PASS
- `TestCustomerRecordEndpoints_EnforceCRMPermission`：保留（未弱化），PASS
- `TestGetMessagesByConversation_MergesAISessionMessages`：PASS
- `TestGetMessagesByConversation_DedupesAIEchoAfterAck`：PASS（新增，ACK 后 AI 回复去重）
- `TestChannelBinding_LoadAgentForChannel_AccountAutoReplyAgentFallback`：PASS（新增，账号级客服智能体）
- `go build ./...`：PASS
- 管理员/客服真实 UI 旅程：见 `14_STEP3_STAFF_UI_JOURNEY.md`
- 用户消息/消息总线全链路：见 `15_STEP4_MESSAGE_BUS_JOURNEY.md`

### 4.1 真实 UI 复测（关键数字）

- 撤销 cs01 授权后：客户 360=0、线索=0、客户详情 403、GDPR 403。
- 重新授权 `tiktok/1 read` 后：客户 360=26（后续新增客户后 28）、线索=13（后续新增线索后 15）、详情/GDPR=200；账号 999 仍 403。
- 管理员把新会话按数字 `user_id=2` 分配给 cs01：`to_user_id` 落 `cs01`；cs01 收件箱 1→2，可打开线程（2 条消息，无重复）。
- cs01 `/system/users` 深链 403；菜单无用户/角色入口。

## 5. 剩余说明（非数据权限缺陷）

1. **`channel_accounts.data_scope` 仍是预留字段**：不参与访问控制；真正的账号数据授权入口是「业务账号授权」。
2. **`channel_account_authorizations`（Phase2）无前端入口**：后端已接入 `CustomerPermissionService`，但管理 UI 目前只暴露业务账号授权。
3. **收件箱与 CRM 是不同域**：分配到人不自动授予客户 PII/CRM 权限；管理员需在「业务账号授权」授予账号，才可看客户 360/线索/GDPR。
4. **真实平台送达**仍与数据权限无关，属于另一条未闭合项（见 11/09）。

## 6. 判定

- 收件箱：**PASS（assigned_to）**
- 客户 360 列表/详情：**FIXED（统一账号授权）**
- 线索列表/统计/线索挖掘：**FIXED（统一 CustomerPermissionService）**
- GDPR 导出：**FIXED（补客户权限）**
- 渠道账号列表：**FIXED（代码层过滤；菜单未授权，未做 UI 走查）**
- 通知收件人：**FIXED（账号 owner 配置为 cs01）**
- 整体：**PASS（数据权限链路）**；`data_scope` 预留字段与 Phase2 UI 作为已知产品待办。

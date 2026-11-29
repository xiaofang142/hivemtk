# 13_PERMISSION_SCHEME_EVAL — 数据权限方案评估、行业对照与字段审计

- 时间：2026-11-29
- 范围：工作人员角色/菜单/账号数据/收件箱/线索/通知/坐席；不涉及平台侧运营权限
- 结论：**“角色权限”与“数据范围”分离的主方向正确；需要补齐 read/write 语义、身份归一、授权源统一和字段消费闭环。**

## 1. 当前方案（一句话）

```text
菜单/RBAC 决定“能不能进功能”；
业务账号授权决定“能看哪些渠道账号的数据”；
收件箱分配决定“待办会话归谁”；
owner_user_ids 只决定“线索通知发给谁”。
```

## 2. 行业对照

| 系统 | 角色 vs 数据范围 | 关键机制 | 对本项目的启示 |
|---|---|---|---|
| **Zendesk** | 角色决定动作；ticket scope 决定可见范围 | assigned / own groups / groups+public / all；brand scope；group 是访问边界与派单目标；自定义角色可克隆；管理员能力不可下放 | 我们的“菜单 = 动作、账号授权 = 数据范围、收件箱分配 = assigned”方向一致；缺 group/team 分层与 view-only group |
| **Freshdesk** | 角色与 ticket scope **独立配置** | All tickets / Group tickets / Assigned tickets；组可 view-only；scope 与 role 必须同时配置 | 我们的 `scope=read/write/manage` 应对应“view-only vs editable”；本轮已把 read 授权写入拒绝，但还缺“组”这一层 |
| **企业微信客户联系** | 应用可见范围 + 成员客户联系功能 | 只能读“应用可见范围内、且开通客户联系功能的成员”的客户；营销应用更窄 | 我们的 tenant + channel_account 双重范围方向一致；缺“成员可见范围/部门”这一层（system_users.data_scope department/team 目前按 self 收口） |
| Salesforce（公开资料常见模型） | Profile/Permission Set + OWD + Role Hierarchy + Sharing Rules + FLS | 对象级、记录级、字段级三层分离；默认私有 + 显式共享 | 我们只有对象/记录级（账号），没有字段级与共享规则；当前量级可接受，但需在文档中明确边界 |

### 2.1 对照结论

1. **角色≠数据范围**：Zendesk/Freshdesk 都明确分离；本项目一致，不应把菜单授权当数据授权。
2. **“只读”必须是独立写闸门**：Freshdesk 的 view-only group 是独立能力；本项目 `business_account_authorizations.scope=read` 之前未参与 `AllowsWrite`，本轮已修。
3. **收件箱 assigned 与 CRM 数据范围是两条线**：Freshdesk 的 ticket scope 与 CRM 主数据也是不同域；本项目保留分离是合理的，但必须在 UI 上说明。
4. **缺组/团队层**：Zendesk/Freshdesk 用 group 做访问边界与派单；本项目目前只有账号级 + 个人分配。当前规模可接受，若要多团队隔离，需要引入 `team/group` 维度，不应继续往 `owner_user_ids` 塞语义。
5. **字段级权限缺失**：手机号/邮箱等 PII 在客户 360 中随记录权限一起返回；若要“只读但脱敏”，需要 FLS 层。当前先靠 `scope=read` 禁止写，不假装已有字段级。

## 3. 字段级审计（逐字段/逐消费点）

| 表.字段 | 语义 | 当前消费点 | 状态 |
|---|---|---|---|
| `system_users.role` | admin/customer_service/staff/viewer | JWT claim；`RoutePolicyGuard`；`BusinessScopeService` | ✅ |
| `system_users.data_scope` | all/self/department/team | `BusinessScopeService`：admin/all→全量；department/team 无成员事实源，按 self | ⚠️ 已知限制 |
| `system_users.status/enabled/tenant_id` | 登录/分配/租户 | Auth、`normalizeAssignToUser`、通知授权 | ✅ |
| `role_menu_permissions.menu_keys` | 角色可见菜单 | `GET /api/menus`、`RoutePolicyGuard`（60s 缓存） | ✅ |
| `business_account_authorizations.user_id/channel/account_id` | 员工↔渠道账号 | `BusinessScopeService` → `CustomerPermissionService` | ✅ |
| `business_account_authorizations.scope` | read/write/manage | **本轮前未消费**；现写入 `WriteAccountIDs`，`AllowsWrite` 拒绝 read | ✅ 本轮修复 |
| `channel_account_authorizations.role` | viewer/owner | `CustomerPermissionService`；viewer 读、owner 可写（且在 owner 范围内） | ✅ 本轮补写闸门 |
| `channel_account_authorizations.visible_industry_scope` | 行业范围 | `parseVisibleIndustries`；非法/空按规则处理 | ✅ |
| `channel_account_authorizations.owner_user_id` | 账号内负责人收敛 | `CustomerAccountRule.OwnerUserID` → `CanAccess` | ✅ |
| `channel_accounts.owner_user_ids` | 负责人/通知人 | `LeadNotifyService` 收件人 + 授权校验 | ✅ 仅通知 |
| `channel_accounts.data_scope` | 账号级 JSON | 仅存取/回显 | ⚠️ 预留，不参与 ACL |
| `channel_accounts.tenant_id/channel_id/status` | 归属/渠道/启停 | 账号解析、出站闸门 | ✅ |
| `inbox_conversations.assigned_to` | 收件箱处理人 | `InboxScope.visible`；`InboxService.ListScoped` | ✅ 本轮新增数字 user_id→username 归一 |
| `customer_sessions.agent_id` | 会话处理人（数字 user id） | `SessionScope`、DataScopeGuard | ✅ |
| `agent_statuses.agent_id` | 坐席号（=system_users.id） | `/agents/me`、接管 | ✅ 但和 username 是双身份 |
| `customers.owner_agent_id` | 客户归属（数字 user id） | DataScopeRow、CRM `CanAccess` | ✅ 需注意与 `owner_user_id` 并存 |
| `customers.owner_user_id` | 旧负责人字段 | CRM 列表/写入 | ⚠️ 与 owner_agent_id 双字段，需统一口径 |
| `customers.source_account_id` | 来源渠道账号 | CRM/360/线索/GDPR 过滤 | ✅ |
| `clues.source_account_id` | 来源账号 | 线索列表/统计/挖掘统计 | ✅ 本轮统一 |
| `clues.owner_account` | 账号 ID（历史） | 部分查询/展示 | ⚠️ 与 source_account_id 并存 |
| `clues.account` | `platform:customer` 客户键 | 客户 360 线索、去重 | ✅ 不作为账号 ACL |
| `lead_mining_judgements.account_id` | 渠道账号 ID | `ListScoped` | ✅ |
| `lead_mining_notify_routes.scope/account_id/notify_user_ids` | 通知路由 | `LeadNotifyService` | ✅ |
| `lead_notify_outbox.recipient` | 用户 ID | 通知授权：同租户/启用/角色/owner | ✅ |
| `customer_sessions.account_id` | 渠道账号 ID | 客户 360 列表按账号过滤 | ✅ 本轮新增 |
| `data_scope`（系统用户）department/team | 部门/团队 | 无成员事实源，按 self | ⚠️ 产品限制 |

## 4. 本轮发现并修复的字段/逻辑问题

1. **read 授权可写**：`business_account_authorizations.scope` 未参与 `AllowsWrite`；已加 `WriteAccountIDs`，read 只读。
2. **Phase2 viewer 可写**：`channel_account_authorizations.role=viewer` 未区分写；`AllowsWrite` 现要求匹配规则中至少一条非 viewer。
3. **NULL owner 404**：`LookupRowOwner` 把 NULL 归属当不存在；已修三态。
4. **分配数字 user_id 导致 403**：`assigned_to` 存 username；`normalizeAssignToUser` 支持数字/用户名并校验租户/启用/角色。
5. **线索统计过滤错列**：`leadMiningStatsFiltered` 用 `account`（客户键）而非 `source_account_id`；已修。
6. **线索列表/统计无账号过滤**：已加 `SourceAccountIDs`。
7. **线索挖掘授权源不一致**：`leadMiningAccountScope` 已改 `CustomerPermissionService`。
8. **客户 360 列表/详情口径不一致**：列表改账号授权；详情保留 CRM 权限。
9. **渠道账号列表无过滤**：Options/List 按账号授权过滤；Get 越权 403。
10. **通知 owner 为空**：账号 1 owner 设为 `["2"]`；否则 outbox 全部 `account ownership revoked`。
11. **账号级客服智能体不生效**：`LoadAgentForChannel` 只读 `channel_agent_bindings`，未读 `channel_accounts.auto_reply_agent_id`；已改为账号列优先（chat 精确绑定仍最优先），实测 `ai_agent=seed-deploy-consult-01`。
12. **ACK 后收件箱 AI 回复重复**：`isHubEcho` 只比 `sent_at`，ACK 改写送达时间导致去重失效；已同时比不可变 `created_at`。

## 5. 测试与验证状态（2026-11-29 14:20 更新）

- 已通过：
  - `TestLookupRowOwner_NullOwnerIsFound`
  - `TestListCustomerPageByAccounts`
  - `TestClueQuery_ScopesBySourceAccountIDs`
  - `TestCRMAccountRulePairAllowsWrite`（含 `viewer_role_denied`、`writer_role_allowed`、`business_read_only_denied`、`business_write_union_allowed`）
  - `TestNormalizeAssignToUser`
  - `TestCustomerRecordEndpoints_EnforceCRMPermission`（未弱化）
  - `TestAssertSessionsVisible`
  - `TestInboxReplyDelayedStatus`
  - `TestGetMessagesByConversation_MergesAISessionMessages`
  - `TestGetMessagesByConversation_DedupesAIEchoAfterAck`（新增，ACK 后 AI 回复去重）
  - `TestChannelBinding_LoadAgentForChannel`
  - `TestChannelBinding_LoadAgentForChannel_AccountAutoReplyAgentFallback`（新增，账号级智能体绑定）
- 构建：`go test ./internal/service`/`repository`/`controller` 目标集 PASS；`go build ./...` PASS。
- 全量 `go test ./internal/service` 的独立结果见 `16_TEST_STATUS.md`；不以“代码已改”代替测试结论。

### 5.1 2026-11-29 真实 UI 旅程补充

- 管理员在「业务账号授权」页删除 cs01 的 `tiktok/1 read` 后，cs01 客户 360=0、线索=0、详情/GDPR=403；重新新增同一授权后恢复 26 客户/13 线索、详情与导出 200。
- 管理员用数字 `user_id=2` 分配新会话，后端归一为 `cs01`；cs01 收件箱可见并打开线程（2 条消息，无重复）。
- cs01 深链 `/system/users` 得到 403 页面；菜单无系统用户/角色入口。
- 只读写拒绝受 cs01 无 CRM 菜单限制，端到端由 API 菜单门 403；read/write 语义由上述单元测试覆盖。
- 详见 `14_STEP3_STAFF_UI_JOURNEY.md`。

## 6. 需要产品确认的边界

1. 是否引入 **team/group** 维度（Zendesk/Freshdesk 的 group 访问边界）？
2. 客户 360 的“只读”是否需要对手机/邮箱做字段级脱敏（FLS）？
3. `owner_agent_id` 与 `owner_user_id` 是否统一为一个字段？
4. Phase2 `channel_account_authorizations` 是否补前端管理页（行业/owner 粒度）？
5. `channel_accounts.data_scope` 是删除、隐藏，还是接入 ACL（不建议接任意 JSON）？

## 7. 判定（2026-11-29 14:20 更新）

- 方案方向：**与 Zendesk/Freshdesk 的“角色 vs 数据范围分离”一致，PASS**
- 当前实现：**PASS（有界）**；read/write、分配归一、客户/线索/GDPR/线索挖掘/渠道账号过滤均有代码与目标测试，管理员↔cs01 UI 旅程已实测。
- 主要缺口：team/group 层、字段级脱敏、双 owner 字段、Phase2 UI、`channel_accounts.data_scope` 预留字段；`channel_account_authorizations` 无前端入口。
- 新增修复：账号级客服智能体绑定不生效（`ai_agent=unknown`）已修并实测；收件箱 AI 回复在出站 ACK 后重复已修并回归。

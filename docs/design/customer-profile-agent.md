# 客户画像（标签）智能体设计方案

## 1. 需求映射

消息总线旅程的三件事：自动回复、线索发掘、客户画像。前两件已落地，本方案补齐第三件，并保持三者互不阻塞：入站消息落库后，画像链路的入队与 LLM 调用都在独立 worker 内异步执行，任何失败只记录日志与运行行，不影响消息入库、自动回复和线索发掘。

| 需求 | 落地 |
|---|---|
| 客户智能体管理（列表/修改/删除/画像池/关键词/语义关键词/人设/系统提示词/状态） | 复用 `ai_agents`，`agent_type='customer_profile'`；专用规则表 `customer_profile_rules`；管理页 `/customer360/profile-agents`（仅左侧菜单进入，客户管理页不设按钮），后端 `/api/manage/customer-profile-agents` |
| 渠道账号绑定画像智能体，分别开启群聊和单聊画像 | `AccountMessageGate` 的 `profile` 模块检查账号、绑定与对应开关，有新消息时整理 |
| 消息总线异步调用 | `InboxIngressService` 持久化成功后 `CustomerProfileService.Enqueue(hub)`，独立队列与 worker |
| 提取双方聊天、发言者名字、群聊名称 | `MessageHistoryReader` 读取同会话双向历史；每条消息带发言者；群聊名称取 hub.Extra["group_name"] |
| LLM 判定：多轮上下文、人设、系统提示词、画像标签池 | 系统提示词由智能体人设/系统提示词 + 规则描述 + 画像池 + 输出契约拼装；历史按时间顺序作为对话消息 |
| 只保存有对话证据的具体标签 | 清洗结果为空时重试一次。两轮均无有效标签时保留空结果。判定失败时记录错误并保留上次成功游标。 |
| customerImportJob 导入用户与画像标签 | 模板新增 `profile_tags` 列；导入时同时写 `customers.tags` 与 `customer_tag_assignments`（source=import） |

## 2. 数据模型

### 2.1 智能体

- `ai_agents.agent_type = 'customer_profile'`（`model.AgentTypeCustomerProfile`）。
- 人设、系统提示词、模型、状态沿用 `ai_agents` 现有列。
- 新增 `customer_profile_rules`，与 `lead_mining_rules` 同构，按 `scope='agent'`、`scope_id=ai_agents.id` 存：
  - `tag_pool`（画像池）
  - `keywords`（关键词）
  - `semantic_keywords`（语义关键词）
  - `system_description`（规则描述）
  - `enabled`
- 唯一键：`(tenant_id, scope, scope_id)`。

### 2.2 渠道账号

`channel_accounts` 新增：

- `customer_profile_agent_id`（绑定用户智能体）
- `group_profile_enabled` 和 `private_profile_enabled` 分别控制群聊和单聊画像。
- `group_profile_message_threshold` 和 `private_profile_message_threshold` 是历史字段。自 `45bf39a26` 起，画像执行不再检查这两个值。

### 2.3 运行游标

`customer_profile_runs` 每个「渠道账号 + 会话」一行，既是游标也是最近一次结果：

- `tenant_id`, `channel_account_id`, `conversation_id`, `platform`, `is_group`
- `customer_id`, `agent_id`
- `last_message_id`（已消化的最大 MessageHub ID）
- `message_count`（本次触发时窗口内消息数）
- `status`（completed/failed/skipped）、`tags`、`summary`、`error`
- `last_run_at`

唯一索引 `(channel_account_id, conversation_id)`，由租户索引规范化补成三列。

## 3. 后端接口

### 3.1 客户智能体管理

`/api/manage/customer-profile-agents`

- `GET ""` / `GET /:id`：登录即可读
- `POST ""` / `PUT /:id` / `DELETE /:id`：管理员

入参除 `ai_agents` 常用字段外，带 `tag_pool`、`keywords`、`semantic_keywords`、`system_description`、`rule_enabled`。写操作强制 `agent_type=customer_profile`，`agent_code` 创建时生成 `cp_<unixnano>`。

### 3.2 渠道账号

`ChannelAccountSave`、`ChannelAccountDetail` 和账号下拉视图保留原有字段。管理页只提交绑定和画像开关，编辑时不覆盖历史画像条数。

## 4. 画像执行流程

1. `Enqueue`：只接受入站、非 AI 回复、文本非空、有租户的 hub；队列满只告警丢弃，不阻塞。
2. worker：以系统作用域读出 hub，再用 `tenant.OnlyTenant` 处理。
3. `AccountMessageGate.Decide(scope, profile)`：账号启用、状态正常、绑定了智能体才继续。
4. 会话键：群聊用 `group_id`，单聊用 `conversation_id`；读取游标。
5. 跳过已处理过的任务，统计游标之后的消息数。有新增消息即可整理，失败退避期内跳过判定。
6. 解析客户：`leadMiningUnifiedIDFor(platform, account_id, sender_id)` → `GetByUnifiedID`；不存在则按渠道身份字段创建。群聊画像对象始终是当前发言人，群只作为语境。
7. 读取当前会话最近 80 条双向历史消息，并据此拼装画像提示词。
8. `llm.Dispatcher.DispatchStructured` 输出：
   `{ "tags": [{"tag": "...", "category": "behavioral", "confidence": 0.8}], "summary": "..." }`
9. 标签清洗：去空白与 `#` 前缀、长度 2–20、拒绝纯数字/标点/换行、拒绝泛词黑名单、拒绝与客户名或发言者名相同；分类限定在 demographic/behavioral/transactional/psychographic。
10. 清洗后为空则重试一次。关键词和语义命中仅用于提供候选，重试成功但仍无标签时不写新标签。重试出错时按失败处理。
11. 持久化：`customer_tag_assignments` 逐条 Upsert（source=ai_profile），`Customer.Tags` 用 `ApplyTagChange` 原子合并。
12. 成功/失败都 Upsert 游标行，失败写 error 并把游标停在原处，下一条消息自然重试。

## 5. 前端

- 新增 `user-web/src/api/customerProfileAgent.js`。
- 新增 `user-web/src/views/customer360/ProfileAgents.vue`，交互对齐 `leads/MiningAgents.vue`：列表、新增/编辑弹窗（画像池、关键词、语义关键词、规则描述、人设、系统提示词、模型、状态）、删除确认、绑定账号展示。
- `customer360/List.vue` 不再提供进入本页的入口（客户管理页不出现「客户智能体管理」按钮）；本页只能从左侧菜单「客户与销售 → 客户智能体」进入。
- `channels/account-manage.vue` 提供画像智能体绑定和群聊、单聊开关，说明新消息触发条件。
- 路由模块 `customer360.js` 增加 `/customer360/profile-agents`。
- 菜单模型增加对应菜单项与 i18n 中英文键。

## 6. 客户导入

`customerImportColumns` 增加 `profile_tags`（逗号分隔）。`applyCustomerRecord` 在写客户标签后，对每个标签执行 `CustomerTagAssignmentRepository.Upsert`（source=import，confidence 1.0，category=import）。模板示例行同步补充。

## 7. 验证

- 单测覆盖标签清洗、泛词过滤、空结果与失败重试、画像开关、新消息触发、游标推进、导入标签落归属表。
- 架构门禁：`bash scripts/check-architecture.sh`、`check_naked_goroutine.sh`、`check-gorm-only.sh`。
- 构建：`go build ./... && go vet ./...`。
- 前端：`npm run lint:check`（或至少 eslint 目标文件）。
- 端到端使用开启画像的测试账号输入新消息，确认有依据的标签写入 `customer_tag_assignments` 与 `customers.tags`，并核对自动回复和线索链路。

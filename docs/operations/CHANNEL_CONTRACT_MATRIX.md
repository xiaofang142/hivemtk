# 渠道契约矩阵与历史 SageX 出站清理手册

## 1. 三层契约边界

| 词汇 | 边界 | 典型字段/入口 | 规范 |
| --- | --- | --- | --- |
| raw channel | 外部协议、桥接扩展、实际投递渠道 | `bridge` 入站/出站平台、`message_hub.extra.source_channel`、`msg_id` 的 `-out-` 前缀 | 保留原始渠道语义；SageX 渠道组出站必须能确定非空且不是 `sagex` 的 raw channel |
| canonical group | 内部分组、能力、权限、退订/同意、能力开关、出站认领 | `message_hub.group_code`、`channel_accounts.group_code`、`channel_groups.code`、`customer_do_not_contact.group_code`、`contact_consent_events.group_code`、`contact_preferences.group_code` | 内置 raw 通过 `sourcechannel.Normalize`/`sourcechannel.GroupCode` 映射到 canonical group；持久化分组使用小写 canonical code |
| `channel_type` | 对外协议、推理 API、模板与公共 DTO 契约 | 既有 API DTO、模板、推理请求中的 `channel_type` | 保持既有外部契约，不作为 bridge outbox 平台推导或 SQL 出站认领的 raw 渠道 |

内置分组注册以 `internal/pkg/channelgroup` 的只读种子为单一事实源。`sourcechannel.GroupCode` 只接受已知 raw 别名和已知 canonical group；无法归类的非空值返回空串。`sourcechannel.GroupMatches` 要求两侧分组均非空且规范化为同一分组。

数据库定义的自定义分组由 `channel_groups` 管理，码值必须为规范小写。业务服务在解析已持久化分组时使用 `normalizeKnownOrStoredGroupCode`（已知 raw/canonical 优先，否则按存储码小写规整）；模型 `BeforeSave` 保留自定义分组码的小写规范值，不把未知值静默清空。创建自定义分组仍禁止与内置种子或 raw 别名冲突。

通知与集成域使用独立词汇：`IntegrationAccount`、`SyncLog`、`ExternalCustomer`、`LeadNotify*` 等 `group_code` 是集成业务分组，只做小写规整，不参与渠道组能力匹配；`TenantNotifySender` 同样按集成分组处理。

## 2. 出站投递约束

- 入站 SageX 事件保留真实 `extra.source_channel`，不得用 `sagex` 覆盖。
- SQL 出站认领资格对 `message_hub.group_code = 'sagex'` 要求 `LOWER(COALESCE(BTRIM(extra.source_channel), '')) NOT IN ('', 'sagex')`；缺少该字段或值为 `sagex` 的记录不会被认领。
- bridge outbox 平台优先取 `extra.source_channel`，缺失时从本次 `msg_id` 的 `-out-` 前缀推导，仍为空且持久化 `group_code` 为非 `sagex` 的已登记分组时回退 `channelgw.NormalizeChannel(group_code)`；拒绝空值、`sagex`、跨分组不匹配。无法确定平台时不写 outbox 文件。
- DNC、同意与合规规则按 canonical group 共享评估：同一分组下的 raw 渠道（例如 `qq`、`douyin`、`xiaohongshu` 与 `sagex`）共享分组级退订/同意事实。`group_code = ''` 分别表示全渠道退订或全局同意作用域，必须保持其既有语义，不得由未知非空渠道误写入。
- 非空未知渠道在 DNC 写入/查询/解除、同意记录/偏好写入/发送检查中显式拒绝对话或按已拦截处理，禁止折叠为全渠道记录。DNC `IsBlockedStrict` 返回错误，`IsBlocked` 按已拦截处理；同意检查返回 `unavailable` 且不信任。

## 3. 未知值 fail-closed 清单

- `sourcechannel.GroupCode(unknown) == ""`；`GroupMatches(unknown, ...) == false`。
- 能力查询、webhook 账号分组解析失败、AI 触发分组未知均拒绝，不回退到 raw channel 默认能力。
- 自定义分组只通过 `channel_groups` 持久码生效；未知 raw 渠道不得隐式映射到自定义分组。
- 已退役渠道符号由 `scripts/check-retired-channel-symbols.py` 扫描，`Makefile audit` 包含自测与扫描，防止清理过的符号回潮。

## 4. 历史 SageX pending 清理（v3.226.0）

迁移 `v3.226.0` 将部署整改版本前缺少有效 raw `source_channel` 的 SageX 出站 pending 标记为过期：

- 范围：`direction = 'outbound'`、`status = 'pending'`、`deleted_at IS NULL`、`group_code = 'sagex'`、`created_at < '2026-12-27 02:37:28+00'`、`LOWER(COALESCE(BTRIM(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel'), '')) IN ('', 'sagex')`。
- 结果：`status = 'expired'`，`push_error = 'outbound_historical_pending_expired'`。
- `Down` 为安全 no-op，不自动恢复或重放真实客户消息。

部署前只读盘点（不读取消息正文）：

```sql
SELECT group_code, account_id,
       COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel' AS source_channel,
       count(*) AS pending_rows
FROM message_hub
WHERE direction = 'outbound'
  AND status = 'pending'
  AND deleted_at IS NULL
  AND group_code = 'sagex'
  AND created_at < '2026-12-27 02:37:28+00'
  AND LOWER(COALESCE(BTRIM(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel'), '')) IN ('', 'sagex')
GROUP BY group_code, account_id, source_channel
ORDER BY account_id, source_channel;
```

迁移后核验：

```sql
SELECT status, push_error, count(*) AS rows
FROM message_hub
WHERE direction = 'outbound'
  AND deleted_at IS NULL
  AND group_code = 'sagex'
  AND created_at < '2026-12-27 02:37:28+00'
  AND LOWER(COALESCE(BTRIM(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel'), '')) IN ('', 'sagex')
GROUP BY status, push_error
ORDER BY status, push_error;
```

定向回滚（仅在明确批准后执行，不触发重放）：

```sql
UPDATE message_hub
SET status = 'pending', push_error = ''
WHERE direction = 'outbound'
  AND status = 'expired'
  AND push_error = 'outbound_historical_pending_expired'
  AND deleted_at IS NULL
  AND group_code = 'sagex'
  AND created_at < '2026-12-27 02:37:28+00'
  AND LOWER(COALESCE(BTRIM(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel'), '')) IN ('', 'sagex');
```

## 5. 部署后私信巡检

以下查询仅做聚合，不读取 `content`、`request_body` 或凭据：

```sql
SELECT direction, status, push_error,
       COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'source_channel' AS source_channel,
       count(*) AS rows
FROM message_hub
WHERE group_code = 'sagex'
  AND is_group = false
  AND created_at >= now() - interval '24 hours'
GROUP BY direction, status, push_error, source_channel
ORDER BY direction, status, source_channel;
```

巡检判据：新 SageX 私信入站保留非空且不是 `sagex` 的 `extra.source_channel`；新 SageX 私信出站不出现 `platform = 'sagex'` 或无法推导 raw 渠道的记录；历史 `sagex-out-%` 无 raw 来源的 pending 不再新增，旧记录由批准后的迁移处理。同时核对部署日志无 panic/fatal、健康检查正常、迁移记录均为 completed。

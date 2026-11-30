-- 收件箱自然序号回执归一化（v3.122.0）
-- 与 user-server/internal/migration/migrations/v3_122_0_inbox_order_normalize.go 等价。
-- v3.121.0 派生的序号会盖过 SageX 上报的真实序号；按 message_hub 最新消息重算。
-- 可重复执行。

UPDATE inbox_conversations AS ic
SET last_message_seq = CASE
    WHEN mh.client_seq IS NOT NULL AND mh.seq_derived = false AND mh.client_seq > 0
        THEN mh.client_seq
    ELSE NULL
END
FROM (
    SELECT DISTINCT ON (tenant_id, platform, account_id, conversation_id)
           tenant_id, platform, account_id, conversation_id, client_seq, seq_derived
    FROM message_hub
    WHERE deleted_at IS NULL
    ORDER BY tenant_id, platform, account_id, conversation_id,
             COALESCE(occurred_at, sent_at) DESC, COALESCE(client_seq, 0) DESC, id DESC
) AS mh
WHERE ic.tenant_id = mh.tenant_id
  AND ic.platform = mh.platform
  AND ic.account_id = mh.account_id
  AND ic.conversation_id = mh.conversation_id;

-- 与迁移 105 同口径：超过 10 分钟仍 pending 的历史台账统一收敛为 skipped。
UPDATE conversation_message_dispositions
SET status = 'skipped',
    reason = 'stale_pending_reconciled',
    version = version + 1,
    updated_at = now()
WHERE status = 'pending'
  AND created_at < now() - interval '10 minutes';

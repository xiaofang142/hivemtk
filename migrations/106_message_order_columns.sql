-- 消息自然序号与发生时刻列（v3.121.0）
-- 与 user-server/internal/migration/migrations/v3_121_0_message_order_columns.go 等价。
-- 所有列先可空添加，再回填，最后建索引；可重复执行。

ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS occurred_at timestamptz;
ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS client_seq bigint;
ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS conversation_key varchar(190);
ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS reply_to_event_id varchar(190);
ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS reply_to_seq bigint;
ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS seq_derived boolean NOT NULL DEFAULT false;
ALTER TABLE inbox_conversations ADD COLUMN IF NOT EXISTS last_message_seq bigint;

UPDATE message_hub
SET occurred_at = COALESCE(sent_at, created_at)
WHERE occurred_at IS NULL;

WITH ranked AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY tenant_id, platform, account_id,
                            COALESCE(NULLIF(conversation_key, ''), conversation_id)
               ORDER BY COALESCE(sent_at, created_at), id
           ) AS rn
    FROM message_hub
    WHERE client_seq IS NULL AND deleted_at IS NULL
)
UPDATE message_hub AS m
SET client_seq = r.rn, seq_derived = true
FROM ranked AS r
WHERE m.id = r.id AND m.client_seq IS NULL;

UPDATE inbox_conversations AS ic
SET last_message_seq = s.max_seq
FROM (
    SELECT tenant_id, platform, account_id, conversation_id, MAX(client_seq) AS max_seq
    FROM message_hub
    WHERE client_seq IS NOT NULL AND deleted_at IS NULL
    GROUP BY tenant_id, platform, account_id, conversation_id
) AS s
WHERE ic.tenant_id = s.tenant_id
  AND ic.platform = s.platform
  AND ic.account_id = s.account_id
  AND ic.conversation_id = s.conversation_id
  AND ic.last_message_seq IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_mh_client_seq
    ON message_hub (tenant_id, platform, account_id,
                    COALESCE(NULLIF(conversation_key, ''), conversation_id), client_seq)
    WHERE client_seq IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_mh_occurred_at ON message_hub (occurred_at DESC);
CREATE INDEX IF NOT EXISTS idx_inbox_conv_last_msg_seq
    ON inbox_conversations (last_message_seq DESC)
    WHERE last_message_seq IS NOT NULL;

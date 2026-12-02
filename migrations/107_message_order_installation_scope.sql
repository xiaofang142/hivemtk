BEGIN;

ALTER TABLE message_hub ADD COLUMN IF NOT EXISTS installation_id varchar(100);

DROP INDEX IF EXISTS uk_mh_client_seq;
CREATE UNIQUE INDEX uk_mh_client_seq
    ON message_hub (tenant_id, platform, account_id,
                    COALESCE(NULLIF(conversation_key, ''), conversation_id),
                    COALESCE(NULLIF(installation_id, ''), ''), client_seq)
    WHERE client_seq IS NOT NULL AND deleted_at IS NULL;

COMMIT;

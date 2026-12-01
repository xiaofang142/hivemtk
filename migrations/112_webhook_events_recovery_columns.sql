-- 112_webhook_events_recovery_columns.sql
--
-- Webhook 恢复扫描需要持久化失败次数、最后错误与死信时间。
-- 存量库的 webhook_events 来自早期 007 迁移，缺少这三列；此处幂等补齐。

ALTER TABLE webhook_events
    ADD COLUMN IF NOT EXISTS recovery_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_error text,
    ADD COLUMN IF NOT EXISTS dead_lettered_at timestamptz;

CREATE INDEX IF NOT EXISTS idx_webhook_events_dead_lettered_at
    ON webhook_events (dead_lettered_at);

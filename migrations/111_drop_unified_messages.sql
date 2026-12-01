-- 111_drop_unified_messages.sql
--
-- 删除旧版统一消息/回复表。生产读写链路已迁移到 message_hub，
-- 此处只做物理清理，不再保留历史数据。

DROP TABLE IF EXISTS unified_replies;
DROP TABLE IF EXISTS unified_messages;

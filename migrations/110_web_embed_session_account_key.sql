-- 110_web_embed_session_account_key.sql
--
-- 把 web_embed 的 account_id 从 chat_channels.channel_id（UUID）
-- 统一到 channel_accounts.id（十进制串）。
--
-- 背景：
--   四条入站链路统一用「账号识别码 → channel_accounts」识别账号。
--   访客链此前把 chat_channels.channel_id（UUID）写进 customer_sessions.account_id
--   与 inbox_conversations.account_id，导致同一条渠道在 message_hub 里出现两种
--   account_id 口径：
--     - Bridge/SageX/Webhook：channel_accounts.id（数字）
--     - WebEmbed：chat_channels.channel_id（UUID）
--   既无法按账号聚合，也无法用识别码解析回同一个账号。
--
-- 代码侧已同步（service/chat_visitor.go 的 visitorAccountKey）：
--   新会话一律写 channel_accounts.id，缺失 linked_account_id 直接报错不回落。
--
-- 本迁移负责把**存量行**搬到新口径，否则升级后老访客查不到自己的历史会话。
--
-- 幂等：只更新仍能匹配到 chat_channels.channel_id 的行；跑第二遍时已无匹配。

-- 1) 客户会话
UPDATE customer_sessions cs
SET account_id = cc.linked_account_id::text
FROM chat_channels cc
WHERE cs.platform = 'web_embed'
  AND cc.channel_id = cs.account_id
  AND cc.linked_account_id IS NOT NULL
  AND cs.account_id <> cc.linked_account_id::text;

-- 2) 收件箱会话
UPDATE inbox_conversations ic
SET account_id = cc.linked_account_id::text
FROM chat_channels cc
WHERE ic.platform = 'web_embed'
  AND cc.channel_id = ic.account_id
  AND cc.linked_account_id IS NOT NULL
  AND ic.account_id <> cc.linked_account_id::text;

-- 3) 消息总线已落库的行（message_hub.account_id 在 extra 之外还有独立列）
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'message_hub' AND column_name = 'account_id'
    ) THEN
        UPDATE message_hub mh
        SET account_id = cc.linked_account_id::text
        FROM chat_channels cc
        WHERE mh.platform = 'web_embed'
          AND cc.channel_id = mh.account_id
          AND cc.linked_account_id IS NOT NULL
          AND mh.account_id <> cc.linked_account_id::text;
    END IF;
END $$;

-- 4) 自检：迁移后不应再有 web_embed 行的 account_id 长得像 UUID
DO $$
DECLARE
    leftover bigint;
BEGIN
    SELECT count(*) INTO leftover
    FROM customer_sessions cs
    JOIN chat_channels cc ON cc.channel_id = cs.account_id
    WHERE cs.platform = 'web_embed';

    IF leftover > 0 THEN
        RAISE NOTICE '仍有 % 条 web_embed 会话的 account_id 未迁移（对应 chat_channels 未关联账号，请先跑迁移 108）', leftover;
    END IF;
END $$;

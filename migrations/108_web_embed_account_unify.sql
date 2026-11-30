-- 108_web_embed_account_unify.sql
--
-- R2：web_embed 账号并入统一账号目录 channel_accounts。
--
-- 背景与决策（新项目未发布，不做数据兼容）：
--   过去 web_embed 的账号在 chat_channels 表，与其他三个渠道（Bridge/SageX/Webhook）
--   的 channel_accounts 是两套账号目录，导致「识别码一账号一码全局唯一」无法成立。
--
-- 本迁移做**账号目录统一**，但**不合并两张表**，因为它们职责不同：
--   channel_accounts  —— 身份与运营归属（识别码、负责人、AI 绑定、数据范围）
--   chat_channels     —— widget 展示配置（外观、欢迎语、域名白名单、阈值）
--
-- 统一方式：chat_channels 增加 linked_account_id 指向 channel_accounts.id，
-- 由 channel_accounts 承担全部身份职责，chat_channels 只承载展示配置。
--
-- 识别码只有一处：channel_accounts.identify_code（全局唯一）。
-- chat_channels 不再有任何识别码列，也不再有 app_key 参与身份识别。

-- 1) 关联列：chat_channels → channel_accounts
ALTER TABLE chat_channels ADD COLUMN IF NOT EXISTS linked_account_id BIGINT;

CREATE INDEX IF NOT EXISTS idx_chat_channels_linked_account
    ON chat_channels (linked_account_id)
    WHERE linked_account_id IS NOT NULL;

COMMENT ON COLUMN chat_channels.linked_account_id IS
    '关联的渠道账号（channel_accounts.id）。身份职责全在该账号行，本表只承载 widget 展示配置。';

-- 2) web_embed 渠道行：确保 channels 目录里有它（100 号迁移已有，这里兜底）
INSERT INTO channels (tenant_id, name, code, type, enabled, remark)
VALUES (0, '网页', 'web_embed', 'dm', true, '')
ON CONFLICT (code) DO NOTHING;

-- 3) 为每个 chat_channels 行建对应的 channel_accounts 行
--
-- 字段映射：
--   channel_accounts.channel_id  ← channels.id（code='web_embed'）
--   channel_accounts.name        ← chat_channels.channel_name
--   channel_accounts.identify_code ← 新生成（18 字节随机，与 channel_accounts 同一算法）
--   channel_accounts.type        ← 'dm'
--   channel_accounts.status      ← 1（active）/ 0（disabled，按 ChatChannel.Status 映射）
DO $$
DECLARE
    web_embed_channel_id BIGINT;
    r RECORD;
    new_code text;
    raw_bytes bytea;
    new_account_id BIGINT;
BEGIN
    SELECT id INTO web_embed_channel_id FROM channels WHERE code = 'web_embed' LIMIT 1;
    IF web_embed_channel_id IS NULL THEN
        RAISE EXCEPTION 'channels 表中缺少 code=web_embed 的渠道行，迁移中止';
    END IF;

    FOR r IN
        SELECT * FROM chat_channels WHERE linked_account_id IS NULL
    LOOP
        -- 生成 18 字节随机识别码（144 bit），与 Go 侧 generateIdentifyCode 同强度。
        -- pgcrypto 缺失时退回 sha256 派生（熵略低，但仅用于新项目初始化，可后续轮换）。
        BEGIN
            raw_bytes := gen_random_bytes(18);
        EXCEPTION WHEN undefined_function THEN
            raw_bytes := digest(md5(random()::text || r.id::text || clock_timestamp()::text), 'sha256');
        END;
        new_code := 'cid_' || rtrim(translate(encode(raw_bytes, 'base64'), E'+/', '-_'), '=');

        INSERT INTO channel_accounts (
            tenant_id, channel_id, name, remark, type,
            identify_code, status, created_at, updated_at
        ) VALUES (
            r.tenant_id,
            web_embed_channel_id,
            r.channel_name,
            '由 chat_channel #' || r.id || ' 迁移',
            'dm',
            new_code,
            CASE WHEN r.status = 'active' THEN 1 ELSE 0 END,
            now(), now()
        )
        RETURNING id INTO new_account_id;

        -- 回填关联
        UPDATE chat_channels SET linked_account_id = new_account_id WHERE id = r.id;
    END LOOP;
END $$;

-- 4) 关联列收紧为非空（迁移后每行都该有账号）
--    用 DO 块判断，避免重复执行时报错。
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM chat_channels WHERE linked_account_id IS NULL
    ) THEN
        RAISE NOTICE '仍有 chat_channels 行未关联账号，跳过 NOT NULL 约束';
    ELSE
        ALTER TABLE chat_channels ALTER COLUMN linked_account_id SET NOT NULL;
    END IF;
END $$;

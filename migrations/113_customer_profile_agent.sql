ALTER TABLE channel_accounts
    ADD COLUMN IF NOT EXISTS customer_profile_agent_id bigint,
    ADD COLUMN IF NOT EXISTS group_profile_enabled boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS group_profile_message_threshold integer NOT NULL DEFAULT 500,
    ADD COLUMN IF NOT EXISTS private_profile_enabled boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS private_profile_message_threshold integer NOT NULL DEFAULT 50;

CREATE INDEX IF NOT EXISTS idx_channel_accounts_customer_profile_agent
    ON channel_accounts (customer_profile_agent_id);

CREATE TABLE IF NOT EXISTS customer_profile_rules (
    id bigserial PRIMARY KEY,
    tenant_id bigint NOT NULL DEFAULT 1,
    scope varchar(16) NOT NULL DEFAULT 'global',
    scope_id bigint NOT NULL DEFAULT 0,
    tag_pool jsonb,
    keywords jsonb,
    semantic_keywords jsonb,
    system_description text,
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz,
    updated_at timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uni_customer_profile_rules_scope
    ON customer_profile_rules (tenant_id, scope, scope_id);
CREATE INDEX IF NOT EXISTS idx_customer_profile_rules_tenant
    ON customer_profile_rules (tenant_id);

CREATE TABLE IF NOT EXISTS customer_profile_runs (
    id bigserial PRIMARY KEY,
    tenant_id bigint NOT NULL DEFAULT 1,
    channel_account_id bigint NOT NULL DEFAULT 0,
    conversation_id varchar(100) NOT NULL DEFAULT '',
    platform varchar(30) DEFAULT '',
    is_group boolean NOT NULL DEFAULT false,
    customer_id varchar(128) DEFAULT '',
    agent_id bigint NOT NULL DEFAULT 0,
    last_message_id bigint NOT NULL DEFAULT 0,
    message_count integer NOT NULL DEFAULT 0,
    status varchar(20) DEFAULT '',
    tags text,
    summary text,
    error text,
    last_run_at timestamptz,
    created_at timestamptz,
    updated_at timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uni_customer_profile_run_conversation
    ON customer_profile_runs (tenant_id, channel_account_id, conversation_id);
CREATE INDEX IF NOT EXISTS idx_customer_profile_runs_tenant
    ON customer_profile_runs (tenant_id);

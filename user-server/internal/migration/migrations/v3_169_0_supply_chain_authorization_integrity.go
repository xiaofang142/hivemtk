package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainAuthorizationIntegrityMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainAuthorizationIntegrityMigration)(nil)

func NewSupplyChainAuthorizationIntegrityMigration(database *gorm.DB) *SupplyChainAuthorizationIntegrityMigration {
	return &SupplyChainAuthorizationIntegrityMigration{db: database}
}

func (*SupplyChainAuthorizationIntegrityMigration) Version() string { return "v3.169.0" }

func (*SupplyChainAuthorizationIntegrityMigration) Name() string {
	return "供应链授权完整性与版本冻结"
}

func (*SupplyChainAuthorizationIntegrityMigration) Description() string {
	return "供应链任务冻结智能体版本、活动撮合范围唯一、定义修订与拒绝审计"
}

func (migration *SupplyChainAuthorizationIntegrityMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain authorization integrity migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.AutoMigrate(&model.SupplyChainAgentRevision{}); err != nil {
		return fmt.Errorf("migrate supply-chain agent revisions: %w", err)
	}
	for _, statement := range []string{
		`ALTER TABLE supply_chain_tasks ADD COLUMN IF NOT EXISTS agent_version bigint NOT NULL DEFAULT 0`,
		`UPDATE supply_chain_tasks t SET agent_version = a.version FROM supply_chain_agents a WHERE a.tenant_id = t.tenant_id AND a.id = t.agent_id AND t.agent_version = 0 AND a.version > 0`,
		`WITH ranked AS (SELECT id, tenant_id, ROW_NUMBER() OVER (PARTITION BY tenant_id, granted_to_group_id ORDER BY version DESC, created_at DESC, id DESC) AS rn FROM supply_chain_match_scope_authorizations WHERE status = 'active' AND granted_to_group_id <> '') UPDATE supply_chain_match_scope_authorizations s SET status = 'revoked', version = s.version + 1 FROM ranked r WHERE s.tenant_id = r.tenant_id AND s.id = r.id AND r.rn > 1`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_scope_active_group ON supply_chain_match_scope_authorizations (tenant_id, granted_to_group_id) WHERE status = 'active'`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_agent_revision ON supply_chain_agent_revisions (tenant_id, agent_id, version)`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_agent_revision_agent_tenant') THEN ALTER TABLE supply_chain_agent_revisions ADD CONSTRAINT fk_supply_chain_agent_revision_agent_tenant FOREIGN KEY (tenant_id, agent_id) REFERENCES supply_chain_agents (tenant_id, id); END IF; END $$`,
		`ALTER TABLE supply_chain_config_audits DROP CONSTRAINT IF EXISTS ck_supply_chain_config_audit_entity`,
		`ALTER TABLE supply_chain_config_audits ADD CONSTRAINT ck_supply_chain_config_audit_entity CHECK (entity_type IN ('agent', 'binding', 'scope', 'group'))`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain authorization integrity statement: %w", err)
		}
	}
	return nil
}

func (*SupplyChainAuthorizationIntegrityMigration) Down(context.Context) error {
	return nil
}

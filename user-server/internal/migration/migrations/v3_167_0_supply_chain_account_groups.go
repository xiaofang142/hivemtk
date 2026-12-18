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

type SupplyChainAccountGroupsMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainAccountGroupsMigration)(nil)

func NewSupplyChainAccountGroupsMigration(database *gorm.DB) *SupplyChainAccountGroupsMigration {
	return &SupplyChainAccountGroupsMigration{db: database}
}

func (*SupplyChainAccountGroupsMigration) Version() string { return "v3.167.0" }

func (*SupplyChainAccountGroupsMigration) Name() string { return "供应链账号通知组" }

func (*SupplyChainAccountGroupsMigration) Description() string {
	return "供应链账号通知组及不可变成员版本快照"
}

func (migration *SupplyChainAccountGroupsMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil {
		return errors.New("supply-chain account groups migration: db is nil")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.AutoMigrate(&model.SupplyChainAccountNotificationGroup{}, &model.SupplyChainAccountGroupAssignment{}, &model.SupplyChainAccountGroupSnapshot{}, &model.SupplyChainAccountGroupAudit{}); err != nil {
		return fmt.Errorf("migrate supply-chain account groups: %w", err)
	}
	for _, statement := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_notification_group_tenant_group ON supply_chain_account_notification_groups (tenant_id, group_id)`,
		`DROP INDEX IF EXISTS uq_supply_chain_group_snapshot`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_group_snapshot ON supply_chain_account_group_snapshots (tenant_id, channel_account_id, group_id, group_version, employee_user_id, identity_source)`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_group_assignment_group_tenant') THEN ALTER TABLE supply_chain_account_group_assignments ADD CONSTRAINT fk_supply_chain_group_assignment_group_tenant FOREIGN KEY (tenant_id, group_id) REFERENCES supply_chain_account_notification_groups (tenant_id, group_id); END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_group_snapshot_group_tenant') THEN ALTER TABLE supply_chain_account_group_snapshots ADD CONSTRAINT fk_supply_chain_group_snapshot_group_tenant FOREIGN KEY (tenant_id, group_id) REFERENCES supply_chain_account_notification_groups (tenant_id, group_id); END IF; END $$`,
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_supply_chain_group_audit_group_tenant') THEN ALTER TABLE supply_chain_account_group_audits ADD CONSTRAINT fk_supply_chain_group_audit_group_tenant FOREIGN KEY (tenant_id, group_id) REFERENCES supply_chain_account_notification_groups (tenant_id, group_id); END IF; END $$`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			return fmt.Errorf("apply supply-chain account-group constraint: %w", err)
		}
	}
	if err := database.Exec(`CREATE OR REPLACE FUNCTION supply_chain_reject_group_audit_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'supply-chain account-group audit records are immutable'; END $$`).Error; err != nil {
		return fmt.Errorf("create supply-chain account-group audit trigger function: %w", err)
	}
	if err := database.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'tr_supply_chain_group_audit_immutable' AND tgrelid = 'supply_chain_account_group_audits'::regclass) THEN CREATE TRIGGER tr_supply_chain_group_audit_immutable BEFORE UPDATE OR DELETE ON supply_chain_account_group_audits FOR EACH ROW EXECUTE FUNCTION supply_chain_reject_group_audit_mutation(); END IF; END $$`).Error; err != nil {
		return fmt.Errorf("create supply-chain account-group audit trigger: %w", err)
	}
	return nil
}

func (*SupplyChainAccountGroupsMigration) Down(context.Context) error {
	return nil
}

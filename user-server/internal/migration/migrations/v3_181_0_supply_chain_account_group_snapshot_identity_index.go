package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainAccountGroupSnapshotIdentityIndexMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainAccountGroupSnapshotIdentityIndexMigration)(nil)

func NewSupplyChainAccountGroupSnapshotIdentityIndexMigration(database *gorm.DB) *SupplyChainAccountGroupSnapshotIdentityIndexMigration {
	return &SupplyChainAccountGroupSnapshotIdentityIndexMigration{db: database}
}

func (*SupplyChainAccountGroupSnapshotIdentityIndexMigration) Version() string {
	return "v3.181.0"
}

func (*SupplyChainAccountGroupSnapshotIdentityIndexMigration) Name() string {
	return "供应链通知组快照身份来源唯一索引"
}

func (*SupplyChainAccountGroupSnapshotIdentityIndexMigration) Description() string {
	return "修复通知组成员快照唯一索引缺少身份来源导致多渠道成员保存冲突"
}

func (migration *SupplyChainAccountGroupSnapshotIdentityIndexMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain account-group snapshot identity index migration unavailable")
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	if err := database.Transaction(func(transaction *gorm.DB) error {
		if err := transaction.Exec(`DROP INDEX IF EXISTS uq_supply_chain_group_snapshot`).Error; err != nil {
			return err
		}
		return transaction.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_group_snapshot ON supply_chain_account_group_snapshots (tenant_id, channel_account_id, group_id, group_version, employee_user_id, identity_source)`).Error
	}); err != nil {
		return fmt.Errorf("repair supply-chain account-group snapshot identity index: %w", err)
	}
	return nil
}

func (*SupplyChainAccountGroupSnapshotIdentityIndexMigration) Down(context.Context) error {
	return nil
}

package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainOutboxClaimLeaseMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainOutboxClaimLeaseMigration)(nil)

func NewSupplyChainOutboxClaimLeaseMigration(db *gorm.DB) *SupplyChainOutboxClaimLeaseMigration {
	return &SupplyChainOutboxClaimLeaseMigration{db: db}
}

func (*SupplyChainOutboxClaimLeaseMigration) Version() string { return "v3.186.0" }

func (*SupplyChainOutboxClaimLeaseMigration) Name() string {
	return "供应链通知投递认领租约"
}

func (*SupplyChainOutboxClaimLeaseMigration) Description() string {
	return "为供应链通知投递增加认领令牌与租约列，并恢复仍有待发送收件人的通知事件状态"
}

func (migration *SupplyChainOutboxClaimLeaseMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil {
		return errors.New("supply-chain outbox claim lease migration unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	return database.Transaction(func(transaction *gorm.DB) error {
		for _, statement := range []string{
			`ALTER TABLE supply_chain_outbox_deliveries ADD COLUMN IF NOT EXISTS claim_token varchar(64) NOT NULL DEFAULT ''`,
			`ALTER TABLE supply_chain_outbox_deliveries ADD COLUMN IF NOT EXISTS lease_until timestamptz`,
			`CREATE INDEX IF NOT EXISTS idx_supply_chain_outbox_lease ON supply_chain_outbox_deliveries (tenant_id, status, lease_until)`,
			`UPDATE supply_chain_notification_events event SET status = 'pending' WHERE event.status NOT IN ('failed', 'pending') AND EXISTS (SELECT 1 FROM supply_chain_notification_recipients r JOIN supply_chain_outbox_deliveries d ON d.tenant_id = r.tenant_id AND d.recipient_id = r.id WHERE r.tenant_id = event.tenant_id AND r.notification_id = event.id AND d.status = 'pending')`,
		} {
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("apply supply-chain outbox claim lease migration: %w", err)
			}
		}
		return nil
	})
}

func (*SupplyChainOutboxClaimLeaseMigration) Down(context.Context) error {
	return nil
}

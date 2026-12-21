package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SupplyChainNotificationTemplateCreateActionMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainNotificationTemplateCreateActionMigration)(nil)

func NewSupplyChainNotificationTemplateCreateActionMigration(database *gorm.DB) *SupplyChainNotificationTemplateCreateActionMigration {
	return &SupplyChainNotificationTemplateCreateActionMigration{db: database}
}

func (*SupplyChainNotificationTemplateCreateActionMigration) Version() string { return "v3.187.0" }

func (*SupplyChainNotificationTemplateCreateActionMigration) Name() string {
	return "供应链通知模板创建审计"
}

func (*SupplyChainNotificationTemplateCreateActionMigration) Description() string {
	return "扩展供应链通知模板发布审计动作约束以允许草稿创建记录"
}

func (migration *SupplyChainNotificationTemplateCreateActionMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil {
		return errors.New("supply-chain notification template create action migration unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	database := migration.db.WithContext(tenant.WithSystemScope(ctx))
	return database.Transaction(func(transaction *gorm.DB) error {
		for _, statement := range []string{
			`ALTER TABLE supply_chain_notification_template_releases DROP CONSTRAINT IF EXISTS ck_supply_chain_template_release_action`,
			`ALTER TABLE supply_chain_notification_template_releases ADD CONSTRAINT ck_supply_chain_template_release_action CHECK (action IN ('create', 'publish', 'rollback', 'disable'))`,
		} {
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("apply supply-chain notification template create action migration: %w", err)
			}
		}
		return nil
	})
}

func (*SupplyChainNotificationTemplateCreateActionMigration) Down(context.Context) error {
	return nil
}

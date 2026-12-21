package migrations

import (
	"context"
	"errors"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var _ migration.Migration = (*SupplyChainOwnerScopeRebindMigration)(nil)

type SupplyChainOwnerScopeRebindMigration struct {
	db *gorm.DB
}

func NewSupplyChainOwnerScopeRebindMigration(db *gorm.DB) *SupplyChainOwnerScopeRebindMigration {
	return &SupplyChainOwnerScopeRebindMigration{db: db}
}

func (m *SupplyChainOwnerScopeRebindMigration) Version() string {
	return "v3.184.0"
}

func (m *SupplyChainOwnerScopeRebindMigration) Name() string {
	return "供应链自动负责人授权重绑"
}

func (m *SupplyChainOwnerScopeRebindMigration) Description() string {
	return "把既有供应链配对和任务从不活跃的手工授权重绑到租户隐式负责人组当前活跃授权"
}

func (m *SupplyChainOwnerScopeRebindMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return errors.New("supply chain owner scope rebind migration database unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return m.db.WithContext(systemCtx).Transaction(func(tx *gorm.DB) error {
		var tenantIDs []uint
		if err := tx.Table("supply_chain_account_bindings").
			Where("tenant_id > 0").
			Distinct("tenant_id").
			Order("tenant_id ASC").
			Pluck("tenant_id", &tenantIDs).Error; err != nil {
			return fmt.Errorf("list supply chain rebind tenants: %w", err)
		}
		for _, tenantID := range tenantIDs {
			autoGroupID := fmt.Sprintf("auto-tenant-%d", tenantID)
			var activeScope struct {
				ID      string
				Version uint
			}
			err := tx.Table("supply_chain_match_scope_authorizations").
				Select("id, version").
				Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", tenantID, autoGroupID, "active").
				Order("id ASC").
				Take(&activeScope).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("load active auto owner scope for tenant %d: %w", tenantID, err)
			}
			if err := tx.Exec(
				"UPDATE supply_chain_match_pairs SET match_scope_id = ?, match_scope_version = ? WHERE tenant_id = ? AND (match_scope_id IS NULL OR match_scope_id <> ? OR match_scope_version IS NULL OR match_scope_version <> ?)",
				activeScope.ID, activeScope.Version, tenantID, activeScope.ID, activeScope.Version,
			).Error; err != nil {
				return fmt.Errorf("rebind supply chain pairs for tenant %d: %w", tenantID, err)
			}
			if err := tx.Exec(
				"UPDATE supply_chain_tasks SET account_group_id = ?, account_group_version = ?, authorization_id = ?, authorization_version = ? WHERE tenant_id = ? AND (account_group_id <> ? OR account_group_version <> ? OR authorization_id <> ? OR authorization_version <> ?)",
				autoGroupID, activeScope.Version, activeScope.ID, activeScope.Version, tenantID,
				autoGroupID, activeScope.Version, activeScope.ID, activeScope.Version,
			).Error; err != nil {
				return fmt.Errorf("rebind supply chain tasks for tenant %d: %w", tenantID, err)
			}
		}
		return nil
	})
}

func (m *SupplyChainOwnerScopeRebindMigration) Down(context.Context) error {
	return nil
}

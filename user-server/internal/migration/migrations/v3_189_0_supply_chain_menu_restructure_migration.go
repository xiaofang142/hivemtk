package migrations

import (
	"context"
	"fmt"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SupplyChainMenuRestructureMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainMenuRestructureMigration)(nil)

func NewSupplyChainMenuRestructureMigration(db *gorm.DB) *SupplyChainMenuRestructureMigration {
	return &SupplyChainMenuRestructureMigration{db: db}
}

func (m *SupplyChainMenuRestructureMigration) Version() string { return "v3.189.0" }

func (m *SupplyChainMenuRestructureMigration) Name() string {
	return "供应链菜单结构重构与旧授权清理"
}

func (m *SupplyChainMenuRestructureMigration) Description() string {
	return "清理 role_menu_permissions 中已移除的 permissionManage/businessAccountAuth/supplyChain 分配行，" +
		"并为既有角色补齐 customer360SupplyChain/supplyChainWorkspace 授权"
}

var legacyRemovedMenuKeys = []string{"permissionManage", "businessAccountAuth", "supplyChain"}

var supplyChainMenuGrantsByRole = map[string][]string{
	model.SystemRoleCodeCustomerService: {"customer360SupplyChain", "supplyChainWorkspace"},
	model.SystemRoleCodeStaff:           {"customer360SupplyChain", "supplyChainWorkspace"},
}

type roleMenuGrantHolder struct {
	RoleCode string `gorm:"column:role_code"`
	TenantID uint   `gorm:"column:tenant_id"`
}

func (m *SupplyChainMenuRestructureMigration) Up(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("db is nil")
	}
	db := m.db.WithContext(ctx)
	if !db.Migrator().HasTable("role_menu_permissions") {
		return nil
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var rowCount int64
		if err := tx.Model(&model.RoleMenuPermission{}).Count(&rowCount).Error; err != nil {
			return fmt.Errorf("count role_menu_permissions: %w", err)
		}
		if rowCount == 0 {
			return nil
		}
		roles := make([]string, 0, len(supplyChainMenuGrantsByRole))
		for role := range supplyChainMenuGrantsByRole {
			roles = append(roles, role)
		}
		var holders []roleMenuGrantHolder
		if err := tx.Table("role_menu_permissions").
			Select("DISTINCT role_code, tenant_id").
			Where("role_code IN ?", roles).
			Scan(&holders).Error; err != nil {
			return fmt.Errorf("list role menu grant holders: %w", err)
		}
		if err := tx.Where("menu_key IN ?", legacyRemovedMenuKeys).
			Delete(&model.RoleMenuPermission{}).Error; err != nil {
			return fmt.Errorf("delete legacy menu grants: %w", err)
		}
		for _, holder := range holders {
			for _, key := range supplyChainMenuGrantsByRole[holder.RoleCode] {
				row := model.RoleMenuPermission{
					TenantID: holder.TenantID,
					RoleCode: holder.RoleCode,
					MenuKey:  key,
				}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
					return fmt.Errorf("grant %s to %s: %w", key, holder.RoleCode, err)
				}
			}
		}
		return nil
	})
}

func (m *SupplyChainMenuRestructureMigration) Down(ctx context.Context) error {
	if m == nil || m.db == nil {
		return fmt.Errorf("db is nil")
	}
	declineColumnDrop(m.Version(), "role_menu_permissions(menu_key in permissionManage/businessAccountAuth/supplyChain)")
	return nil
}

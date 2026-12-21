package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SupplyChainOwnerGroupMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainOwnerGroupMigration)(nil)

func NewSupplyChainOwnerGroupMigration(database *gorm.DB) *SupplyChainOwnerGroupMigration {
	return &SupplyChainOwnerGroupMigration{db: database}
}

func (*SupplyChainOwnerGroupMigration) Version() string { return "v3.183.0" }

func (*SupplyChainOwnerGroupMigration) Name() string {
	return "供应链账号负责人通知组迁移"
}

func (*SupplyChainOwnerGroupMigration) Description() string {
	return "把既有账号绑定统一转换为按租户隐式负责人组，移除手工通知组与授权版本配置依赖"
}

func (migration *SupplyChainOwnerGroupMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain owner group migration unavailable")
	}
	systemCtx := tenant.WithSystemScope(ctx)
	return migration.db.WithContext(systemCtx).Transaction(func(transaction *gorm.DB) error {
		var tenantIDs []uint
		if err := transaction.Table("supply_chain_account_bindings").
			Where("tenant_id > 0").Distinct("tenant_id").Pluck("tenant_id", &tenantIDs).Error; err != nil {
			return fmt.Errorf("list supply-chain binding tenants: %w", err)
		}
		now := time.Now().UTC()
		for _, tenantID := range tenantIDs {
			var adminIDs []uint
			if err := transaction.Table("system_users").
				Where("tenant_id = ? AND role = ? AND status = 1 AND enabled = ?", tenantID, "admin", true).
				Order("id ASC").Limit(1).Pluck("id", &adminIDs).Error; err != nil {
				return fmt.Errorf("find tenant admin for supply-chain owner migration: %w", err)
			}
			if len(adminIDs) == 0 {
				continue
			}
			autoGroupID := fmt.Sprintf("auto-tenant-%d", tenantID)
			if err := transaction.Exec(
				`INSERT INTO supply_chain_account_notification_groups (tenant_id, group_id, version, created_by, created_at, updated_at)
				 VALUES (?, ?, 1, ?, ?, ?)
				 ON CONFLICT (tenant_id, group_id) DO UPDATE SET version = 1`,
				tenantID, autoGroupID, adminIDs[0], now, now,
			).Error; err != nil {
				return fmt.Errorf("upsert supply-chain auto owner group: %w", err)
			}
			if err := transaction.Exec(
				`UPDATE supply_chain_account_bindings SET account_group_id = ?, account_group_version = 1 WHERE tenant_id = ?`,
				autoGroupID, tenantID,
			).Error; err != nil {
				return fmt.Errorf("attach supply-chain bindings to auto owner group: %w", err)
			}
			var enabledAccountIDs []string
			if err := transaction.Table("supply_chain_account_bindings").
				Where("tenant_id = ? AND enabled = ?", tenantID, true).
				Pluck("channel_account_id", &enabledAccountIDs).Error; err != nil {
				return fmt.Errorf("list enabled supply-chain accounts: %w", err)
			}
			sort.Strings(enabledAccountIDs)
			if err := transaction.Exec(`DELETE FROM supply_chain_account_group_assignments WHERE tenant_id = ?`, tenantID).Error; err != nil {
				return fmt.Errorf("clear legacy supply-chain group assignments: %w", err)
			}
			for _, accountID := range enabledAccountIDs {
				if err := transaction.Exec(
					`INSERT INTO supply_chain_account_group_assignments (tenant_id, channel_account_id, group_id, group_version, created_at, updated_at)
					 VALUES (?, ?, ?, 1, ?, ?)`,
					tenantID, accountID, autoGroupID, now, now,
				).Error; err != nil {
					return fmt.Errorf("insert supply-chain auto owner assignment: %w", err)
				}
			}
			if err := transaction.Exec(
				`UPDATE supply_chain_match_scope_authorizations
				 SET status = 'revoked', version = version + 1
				 WHERE tenant_id = ? AND status = 'active' AND granted_to_group_id <> ?`,
				tenantID, autoGroupID,
			).Error; err != nil {
				return fmt.Errorf("revoke legacy supply-chain match scopes: %w", err)
			}
			var activeAutoScopeIDs []string
			if err := transaction.Table("supply_chain_match_scope_authorizations").
				Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", tenantID, autoGroupID, "active").
				Order("id ASC").Pluck("id", &activeAutoScopeIDs).Error; err != nil {
				return fmt.Errorf("list supply-chain auto scopes: %w", err)
			}
			if len(enabledAccountIDs) == 0 {
				for _, scopeID := range activeAutoScopeIDs {
					if err := transaction.Exec(
						`UPDATE supply_chain_match_scope_authorizations SET status = 'revoked', version = version + 1
						 WHERE tenant_id = ? AND id = ? AND status = 'active'`,
						tenantID, scopeID,
					).Error; err != nil {
						return fmt.Errorf("revoke empty supply-chain auto scope: %w", err)
					}
				}
				continue
			}
			accountJSON, err := json.Marshal(enabledAccountIDs)
			if err != nil {
				return err
			}
			if len(activeAutoScopeIDs) == 0 {
				if err := transaction.Exec(
					`INSERT INTO supply_chain_match_scope_authorizations
					 (id, tenant_id, granted_by_user_id, granted_to_group_id, group_version, account_ids_json, version, status, effective_at, audit_correlation_id, created_at)
					 VALUES (?, ?, ?, ?, 1, ?, 1, 'active', ?, ?, ?)`,
					uuid.NewString(), tenantID, adminIDs[0], autoGroupID, string(accountJSON), now, uuid.NewString(), now,
				).Error; err != nil {
					return fmt.Errorf("insert supply-chain auto scope: %w", err)
				}
				continue
			}
			if err := transaction.Exec(
				`UPDATE supply_chain_match_scope_authorizations
				 SET account_ids_json = ?, group_version = 1
				 WHERE tenant_id = ? AND id = ?`,
				string(accountJSON), tenantID, activeAutoScopeIDs[0],
			).Error; err != nil {
				return fmt.Errorf("update supply-chain auto scope accounts: %w", err)
			}
			for _, scopeID := range activeAutoScopeIDs[1:] {
				if err := transaction.Exec(
					`UPDATE supply_chain_match_scope_authorizations SET status = 'revoked', version = version + 1
					 WHERE tenant_id = ? AND id = ? AND status = 'active'`,
					tenantID, scopeID,
				).Error; err != nil {
					return fmt.Errorf("revoke duplicate supply-chain auto scope: %w", err)
				}
			}
		}
		return nil
	})
}

func (*SupplyChainOwnerGroupMigration) Down(context.Context) error {
	return nil
}

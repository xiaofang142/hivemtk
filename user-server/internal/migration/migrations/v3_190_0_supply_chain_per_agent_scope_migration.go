package migrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type SupplyChainPerAgentScopeMigration struct {
	db *gorm.DB
}

var _ migration.Migration = (*SupplyChainPerAgentScopeMigration)(nil)

func NewSupplyChainPerAgentScopeMigration(database *gorm.DB) *SupplyChainPerAgentScopeMigration {
	return &SupplyChainPerAgentScopeMigration{db: database}
}

func (*SupplyChainPerAgentScopeMigration) Version() string { return "v3.190.0" }

func (*SupplyChainPerAgentScopeMigration) Name() string {
	return "供应链按智能体拆分撮合授权"
}

func (*SupplyChainPerAgentScopeMigration) Description() string {
	return "为撮合授权增加智能体与显式账号字段，迁移绑定到智能体独立通知组并按智能体拆分旧活动授权"
}

func (migration *SupplyChainPerAgentScopeMigration) Up(ctx context.Context) error {
	if migration == nil || migration.db == nil || ctx == nil {
		return errors.New("supply-chain per-agent scope migration unavailable")
	}
	return migration.db.WithContext(tenant.WithSystemScope(ctx)).Transaction(func(transaction *gorm.DB) error {
		for _, statement := range []string{
			`ALTER TABLE supply_chain_match_scope_authorizations ADD COLUMN IF NOT EXISTS agent_id bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE supply_chain_match_scope_authorizations ADD COLUMN IF NOT EXISTS explicit_account_ids_json jsonb NOT NULL DEFAULT '[]'`,
			`ALTER TABLE supply_chain_match_scope_audit_events ADD COLUMN IF NOT EXISTS agent_id bigint NOT NULL DEFAULT 0`,
			`ALTER TABLE supply_chain_match_scope_audit_events ADD COLUMN IF NOT EXISTS explicit_account_ids_json jsonb NOT NULL DEFAULT '[]'`,
			`CREATE UNIQUE INDEX IF NOT EXISTS uq_supply_chain_scope_active_agent ON supply_chain_match_scope_authorizations (tenant_id, agent_id) WHERE status = 'active' AND agent_id > 0`,
		} {
			if err := transaction.Exec(statement).Error; err != nil {
				return fmt.Errorf("apply supply-chain per-agent scope schema: %w", err)
			}
		}
		if !transaction.Migrator().HasTable(&model.SupplyChainAccountBinding{}) ||
			!transaction.Migrator().HasTable(&model.SupplyChainAccountNotificationGroup{}) ||
			!transaction.Migrator().HasTable(&model.SupplyChainMatchScopeAuthorization{}) ||
			!transaction.Migrator().HasTable(&model.SupplyChainMatchScopeAuditEvent{}) {
			return nil
		}
		var tenantIDs []uint
		if err := transaction.Table("supply_chain_account_bindings").
			Where("tenant_id > 0 AND agent_id > 0").
			Distinct("tenant_id").
			Order("tenant_id ASC").
			Pluck("tenant_id", &tenantIDs).Error; err != nil {
			return fmt.Errorf("list supply-chain per-agent migration tenants: %w", err)
		}
		now := time.Now().UTC()
		for _, tenantID := range tenantIDs {
			if err := migrateSupplyChainTenantScopesToAgents(transaction, tenantID, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func migrateSupplyChainTenantScopesToAgents(transaction *gorm.DB, tenantID uint, now time.Time) error {
	var bindings []model.SupplyChainAccountBinding
	if err := transaction.Where("tenant_id = ?", tenantID).Order("id ASC").Find(&bindings).Error; err != nil {
		return fmt.Errorf("load supply-chain bindings for tenant %d: %w", tenantID, err)
	}
	if len(bindings) == 0 {
		return nil
	}
	agentIDSet := make(map[uint64]struct{})
	agentIDs := make([]uint64, 0)
	for _, binding := range bindings {
		if binding.AgentID == 0 {
			continue
		}
		if _, exists := agentIDSet[binding.AgentID]; exists {
			continue
		}
		agentIDSet[binding.AgentID] = struct{}{}
		agentIDs = append(agentIDs, binding.AgentID)
	}
	if len(agentIDs) == 0 {
		return nil
	}
	sort.Slice(agentIDs, func(left, right int) bool { return agentIDs[left] < agentIDs[right] })
	agentsByID := make(map[uint64]model.SupplyChainAgent)
	if transaction.Migrator().HasTable(&model.SupplyChainAgent{}) {
		var agents []model.SupplyChainAgent
		if err := transaction.Where("tenant_id = ? AND id IN ?", tenantID, agentIDs).Find(&agents).Error; err != nil {
			return fmt.Errorf("load supply-chain agents for tenant %d: %w", tenantID, err)
		}
		for _, agent := range agents {
			if agent.TenantID == tenantID && agent.ID > 0 {
				agentsByID[agent.ID] = agent
			}
		}
	}
	actorUserID := supplyChainMigrationAuditorID(transaction, tenantID)
	channelAccountsAvailable := transaction.Migrator().HasTable(&model.ChannelAccount{})
	activeChannelAccountIDs := make(map[string]struct{})
	if channelAccountsAvailable {
		accountIDs := make([]string, 0, len(bindings))
		for _, binding := range bindings {
			if canonical, ok := canonicalSupplyChainMigrationAccountID(binding.ChannelAccountID); ok {
				accountIDs = append(accountIDs, canonical)
			}
		}
		if len(accountIDs) > 0 {
			var accounts []model.ChannelAccount
			if err := transaction.Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, accountIDs, 1).Find(&accounts).Error; err != nil {
				return fmt.Errorf("load supply-chain channel accounts for tenant %d: %w", tenantID, err)
			}
			for _, account := range accounts {
				if account.TenantID == tenantID && account.Status == 1 {
					activeChannelAccountIDs[strconv.FormatUint(uint64(account.ID), 10)] = struct{}{}
				}
			}
		}
	}
	for _, binding := range bindings {
		if binding.AgentID == 0 {
			continue
		}
		if _, exists := agentsByID[binding.AgentID]; !exists {
			continue
		}
		accountID, ok := canonicalSupplyChainMigrationAccountID(binding.ChannelAccountID)
		if !ok {
			continue
		}
		groupID := fmt.Sprintf("auto-tenant-%d-agent-%d", tenantID, binding.AgentID)
		if err := transaction.Exec(
			`INSERT INTO supply_chain_account_notification_groups (tenant_id, group_id, version, created_by, created_at, updated_at)
			 VALUES (?, ?, 1, ?, ?, ?)
			 ON CONFLICT (tenant_id, group_id) DO UPDATE SET version = 1, updated_at = EXCLUDED.updated_at`,
			tenantID, groupID, actorUserID, now, now,
		).Error; err != nil {
			return fmt.Errorf("upsert supply-chain agent notification group for tenant %d agent %d: %w", tenantID, binding.AgentID, err)
		}
		if err := transaction.Exec(
			`UPDATE supply_chain_account_bindings SET account_group_id = ?, account_group_version = 1 WHERE tenant_id = ? AND id = ?`,
			groupID, tenantID, binding.ID,
		).Error; err != nil {
			return fmt.Errorf("move supply-chain binding %s to agent group: %w", binding.ChannelAccountID, err)
		}
		if binding.Enabled && transaction.Migrator().HasTable(&model.SupplyChainAccountGroupAssignment{}) {
			if err := transaction.Exec(
				`INSERT INTO supply_chain_account_group_assignments (tenant_id, channel_account_id, group_id, group_version, created_at, updated_at)
				 VALUES (?, ?, ?, 1, ?, ?)
				 ON CONFLICT (tenant_id, channel_account_id) DO UPDATE SET group_id = EXCLUDED.group_id, group_version = 1, updated_at = EXCLUDED.updated_at`,
				tenantID, accountID, groupID, now, now,
			).Error; err != nil {
				return fmt.Errorf("upsert supply-chain agent group assignment: %w", err)
			}
		} else if transaction.Migrator().HasTable(&model.SupplyChainAccountGroupAssignment{}) {
			if err := transaction.Exec(
				`DELETE FROM supply_chain_account_group_assignments WHERE tenant_id = ? AND channel_account_id = ?`,
				tenantID, accountID,
			).Error; err != nil {
				return fmt.Errorf("delete disabled supply-chain agent group assignment: %w", err)
			}
		}
	}
	legacyGroupID := fmt.Sprintf("auto-tenant-%d", tenantID)
	var legacyScope model.SupplyChainMatchScopeAuthorization
	err := transaction.
		Where("tenant_id = ? AND granted_to_group_id = ? AND status = ? AND agent_id = 0", tenantID, legacyGroupID, model.SupplyChainStatusActive).
		Order("created_at ASC, id ASC").
		First(&legacyScope).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load legacy active supply-chain scope for tenant %d: %w", tenantID, err)
	}
	legacyAccounts := make(map[string]struct{})
	var rawLegacyAccounts []string
	if err := json.Unmarshal([]byte(legacyScope.AccountIDsJSON), &rawLegacyAccounts); err != nil {
		return nil
	}
	for _, raw := range rawLegacyAccounts {
		if canonical, ok := canonicalSupplyChainMigrationAccountID(raw); ok {
			legacyAccounts[canonical] = struct{}{}
		}
	}
	if len(legacyAccounts) == 0 {
		return nil
	}
	enabledBindingsByAgent := make(map[uint64]map[string]struct{})
	for _, binding := range bindings {
		if !binding.Enabled || binding.AgentID == 0 {
			continue
		}
		if _, exists := agentsByID[binding.AgentID]; !exists {
			continue
		}
		accountID, ok := canonicalSupplyChainMigrationAccountID(binding.ChannelAccountID)
		if !ok {
			continue
		}
		if channelAccountsAvailable {
			if _, active := activeChannelAccountIDs[accountID]; !active {
				continue
			}
		}
		if enabledBindingsByAgent[binding.AgentID] == nil {
			enabledBindingsByAgent[binding.AgentID] = make(map[string]struct{})
		}
		enabledBindingsByAgent[binding.AgentID][accountID] = struct{}{}
	}
	for _, agentID := range agentIDs {
		agent, exists := agentsByID[agentID]
		if !exists || agent.Status == model.SupplyChainStatusRevoked {
			continue
		}
		groupID := fmt.Sprintf("auto-tenant-%d-agent-%d", tenantID, agentID)
		var existingCount int64
		if err := transaction.Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND agent_id = ? AND status = ?", tenantID, agentID, model.SupplyChainStatusActive).
			Count(&existingCount).Error; err != nil {
			return fmt.Errorf("check existing agent supply-chain scope: %w", err)
		}
		if existingCount > 0 {
			continue
		}
		intersection := make([]string, 0)
		for accountID := range enabledBindingsByAgent[agentID] {
			if _, inLegacy := legacyAccounts[accountID]; inLegacy {
				intersection = append(intersection, accountID)
			}
		}
		if len(intersection) == 0 {
			continue
		}
		sort.Strings(intersection)
		accountJSON, err := json.Marshal(intersection)
		if err != nil {
			return err
		}
		scopeID := uuid.NewString()
		correlationID := uuid.NewString()
		if err := transaction.Exec(
			`INSERT INTO supply_chain_match_scope_authorizations
			 (id, tenant_id, agent_id, granted_by_user_id, granted_to_group_id, group_version, explicit_account_ids_json, account_ids_json, version, status, effective_at, expires_at, audit_correlation_id, created_at)
			 VALUES (?, ?, ?, ?, ?, 1, '[]', ?, 1, 'active', ?, ?, ?, ?)`,
			scopeID, tenantID, agentID, legacyScope.GrantedByUserID, groupID, string(accountJSON),
			legacyScope.EffectiveAt, legacyScope.ExpiresAt, correlationID, now,
		).Error; err != nil {
			return fmt.Errorf("insert supply-chain agent scope for tenant %d agent %d: %w", tenantID, agentID, err)
		}
		if err := transaction.Exec(
			`INSERT INTO supply_chain_match_scope_audit_events
			 (id, tenant_id, authorization_id, agent_id, group_id, account_ids_json, explicit_account_ids_json, actor_user_id, action, reason, scope_version, group_version, occurred_at, audit_correlation_id)
			 VALUES (?, ?, ?, ?, ?, ?, '[]', ?, 'grant', 'migrated_from_legacy_scope', 1, 1, ?, ?)`,
			uuid.NewString(), tenantID, scopeID, agentID, groupID, string(accountJSON),
			legacyScope.GrantedByUserID, now, correlationID,
		).Error; err != nil {
			return fmt.Errorf("insert supply-chain agent scope migration audit: %w", err)
		}
	}
	return nil
}

func supplyChainMigrationAuditorID(transaction *gorm.DB, tenantID uint) uint {
	if transaction == nil || !transaction.Migrator().HasTable(&model.SystemUser{}) {
		return 0
	}
	var adminIDs []uint
	if err := transaction.Table("system_users").
		Where("tenant_id = ? AND role = ? AND status = 1 AND enabled = ?", tenantID, model.SystemUserRoleAdmin, true).
		Order("id ASC").Limit(1).Pluck("id", &adminIDs).Error; err != nil || len(adminIDs) == 0 {
		return 0
	}
	return adminIDs[0]
}

func canonicalSupplyChainMigrationAccountID(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false
	}
	if parsed, err := strconv.ParseUint(trimmed, 10, 32); err == nil && parsed > 0 {
		return strconv.FormatUint(parsed, 10), true
	}
	return trimmed, true
}

func (*SupplyChainPerAgentScopeMigration) Down(context.Context) error {
	return nil
}

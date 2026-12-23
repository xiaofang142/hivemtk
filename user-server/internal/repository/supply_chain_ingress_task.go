package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errSupplyChainTaskSchemaIncomplete = errors.New("supply-chain task schema incomplete")

type SupplyChainTaskWriter interface {
	FindSupplyChainTaskAuthorization(context.Context, uint, string) (*model.SupplyChainAccountBinding, *model.SupplyChainMatchScopeAuthorization, uint, error)
	EnqueueSupplyChainTask(context.Context, uint, string, uint, *model.SupplyChainAccountBinding, *model.SupplyChainMatchScopeAuthorization) error
}

type supplyChainTaskTransactionWriter struct {
	transaction *gorm.DB
}

func (r *MessageHubRepository) WithSupplyChainTaskEnqueue(ctx context.Context, eligible func(context.Context, *model.MessageHub, SupplyChainTaskWriter) error) *MessageHubRepository {
	if r == nil || r.db == nil || ctx == nil || eligible == nil {
		return r
	}
	return r.withAfterInboundCreate(func(transactionContext context.Context, transaction *gorm.DB, hub *model.MessageHub) error {
		if hub == nil || hub.ID == 0 || hub.Direction != "inbound" {
			return nil
		}
		return eligible(transactionContext, hub, supplyChainTaskTransactionWriter{transaction: transaction})
	})
}

func (writer supplyChainTaskTransactionWriter) EnqueueSupplyChainTask(ctx context.Context, tenantID uint, eventID string, systemMessageID uint, binding *model.SupplyChainAccountBinding, authorization *model.SupplyChainMatchScopeAuthorization) error {
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || tenant.IsSystemScope(ctx) || contextTenantID != tenantID {
		return fmt.Errorf("supply-chain task tenant context invalid")
	}
	if writer.transaction == nil || tenantID == 0 || eventID == "" || systemMessageID == 0 || binding == nil || authorization == nil ||
		binding.TenantID != tenantID || binding.ChannelAccountID == "" || binding.ChannelAccountID == "default" || binding.AgentID == 0 || binding.Version == 0 || !binding.Enabled ||
		authorization.TenantID != tenantID || authorization.ID == "" || authorization.Version == 0 || authorization.GrantedToGroupID == "" || authorization.GroupVersion == 0 ||
		authorization.Status != model.SupplyChainStatusActive || authorization.GroupVersion != binding.AccountGroupVersion {
		return fmt.Errorf("supply-chain task identity invalid")
	}
	if binding.AccountGroupID != authorization.GrantedToGroupID {
		return fmt.Errorf("supply-chain task authorization mismatch")
	}
	transaction := writer.transaction.WithContext(ctx)
	if _, err := loadSupplyChainEnabledChannelAccount(transaction, tenantID, binding.ChannelAccountID); err != nil {
		return fmt.Errorf("supply-chain task account unavailable: %w", err)
	}
	var agent model.SupplyChainAgent
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).
		First(&agent).Error; err != nil {
		return fmt.Errorf("supply-chain task agent unavailable: %w", err)
	}
	if agent.TenantID != tenantID || agent.Version == 0 {
		return fmt.Errorf("supply-chain task agent version invalid")
	}
	var activeScopes []model.SupplyChainMatchScopeAuthorization
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", tenantID, binding.AccountGroupID, model.SupplyChainStatusActive).
		Find(&activeScopes).Error; err != nil {
		return err
	}
	now := time.Now().UTC()
	if len(activeScopes) != 1 || activeScopes[0].ID != authorization.ID || activeScopes[0].Version != authorization.Version ||
		activeScopes[0].GroupVersion != binding.AccountGroupVersion ||
		(activeScopes[0].EffectiveAt != nil && now.Before(*activeScopes[0].EffectiveAt)) ||
		(activeScopes[0].ExpiresAt != nil && !now.Before(*activeScopes[0].ExpiresAt)) {
		return fmt.Errorf("supply-chain task scope not current")
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &accountIDs); err != nil {
		return fmt.Errorf("supply-chain task scope accounts invalid")
	}
	accountAuthorized := false
	for _, accountID := range accountIDs {
		if accountID == binding.ChannelAccountID {
			accountAuthorized = true
			break
		}
	}
	if !accountAuthorized {
		return fmt.Errorf("supply-chain task account outside scope")
	}
	identity, err := json.Marshal([3]any{tenantID, eventID, systemMessageID})
	if err != nil {
		return err
	}
	key := sha256.Sum256(identity)
	task := model.SupplyChainTask{
		ID:                   hex.EncodeToString(key[:]),
		TenantID:             tenantID,
		EventID:              eventID,
		SystemMessageID:      uint64(systemMessageID),
		ChannelAccountID:     binding.ChannelAccountID,
		AgentID:              binding.AgentID,
		AgentVersion:         agent.Version,
		ConfigurationVersion: binding.Version,
		AuthorizationID:      authorization.ID,
		AuthorizationVersion: authorization.Version,
		AccountGroupID:       binding.AccountGroupID,
		AccountGroupVersion:  binding.AccountGroupVersion,
		Status:               "pending",
	}
	return transaction.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "event_id"}, {Name: "system_message_id"}},
		DoNothing: true,
	}).Create(&task).Error
}
func (writer supplyChainTaskTransactionWriter) FindSupplyChainTaskAuthorization(ctx context.Context, tenantID uint, accountID string) (*model.SupplyChainAccountBinding, *model.SupplyChainMatchScopeAuthorization, uint, error) {
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || tenant.IsSystemScope(ctx) || contextTenantID != tenantID {
		return nil, nil, 0, fmt.Errorf("supply-chain task tenant context invalid")
	}
	if writer.transaction == nil || tenantID == 0 || accountID == "" || accountID == "default" {
		return nil, nil, 0, fmt.Errorf("supply-chain task account identity invalid")
	}
	available, err := supplyChainTaskSchemaAvailable(writer.transaction.WithContext(ctx))
	if errors.Is(err, errSupplyChainTaskSchemaIncomplete) {
		return nil, nil, 0, nil
	}
	if err != nil {
		return nil, nil, 0, err
	}
	if !available {
		return nil, nil, 0, nil
	}
	binding, authorization, err := supplyChainTaskAuthorization(writer.transaction.WithContext(ctx), tenantID, accountID, time.Now())
	if err == gorm.ErrRecordNotFound {
		return nil, nil, 0, nil
	}
	if err != nil || binding == nil || authorization == nil {
		return binding, authorization, 0, err
	}
	var agent model.SupplyChainAgent
	if err := writer.transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).First(&agent).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil, 0, nil
		}
		return nil, nil, 0, err
	}
	return binding, authorization, binding.Version, nil
}

func supplyChainTaskSchemaAvailable(transaction *gorm.DB) (bool, error) {
	if transaction == nil {
		return false, fmt.Errorf("supply-chain task transaction unavailable")
	}
	tableNames := []string{
		"supply_chain_account_bindings",
		"supply_chain_match_scope_authorizations",
		"supply_chain_agents",
		"supply_chain_tasks",
		"supply_chain_account_notification_groups",
		"supply_chain_account_group_assignments",
	}
	availableTables := 0
	for _, tableName := range tableNames {
		var tableCount int64
		if err := transaction.Table("information_schema.tables").
			Where("table_schema = CURRENT_SCHEMA() AND table_name = ?", tableName).
			Count(&tableCount).Error; err != nil {
			return false, err
		}
		if tableCount > 0 {
			availableTables++
		}
	}
	if err := validateSupplyChainTaskSchemaTables(availableTables, len(tableNames)); err != nil {
		return false, err
	}
	return availableTables == len(tableNames), nil
}

func validateSupplyChainTaskSchemaTables(availableTables, requiredTables int) error {
	if availableTables < 0 || requiredTables <= 0 || availableTables > requiredTables {
		return fmt.Errorf("supply-chain task schema table count invalid")
	}
	if availableTables != 0 && availableTables != requiredTables {
		return fmt.Errorf("%w: found %d of %d required tables", errSupplyChainTaskSchemaIncomplete, availableTables, requiredTables)
	}
	return nil
}

func supplyChainTaskAuthorization(transaction *gorm.DB, tenantID uint, accountID string, now time.Time) (*model.SupplyChainAccountBinding, *model.SupplyChainMatchScopeAuthorization, error) {
	var binding model.SupplyChainAccountBinding
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND channel_account_id = ? AND enabled AND account_group_id <> ''", tenantID, accountID).First(&binding).Error; err != nil {
		return nil, nil, err
	}
	if _, err := loadSupplyChainEnabledChannelAccount(transaction, tenantID, accountID); err != nil {
		return nil, nil, err
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND group_id = ? AND version = ?", tenantID, binding.AccountGroupID, binding.AccountGroupVersion).First(&group).Error; err != nil {
		return nil, nil, err
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?", tenantID, accountID, binding.AccountGroupID, binding.AccountGroupVersion).First(&assignment).Error; err != nil {
		return nil, nil, err
	}
	var agent model.SupplyChainAgent
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).First(&agent).Error; err != nil {
		return nil, nil, err
	}
	if agent.Version == 0 {
		return nil, nil, gorm.ErrRecordNotFound
	}
	var activeScopes []model.SupplyChainMatchScopeAuthorization
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", tenantID, binding.AccountGroupID, model.SupplyChainStatusActive).
		Find(&activeScopes).Error; err != nil {
		return nil, nil, err
	}
	if len(activeScopes) != 1 {
		return nil, nil, gorm.ErrRecordNotFound
	}
	authorization := activeScopes[0]
	if authorization.GroupVersion != binding.AccountGroupVersion ||
		(authorization.EffectiveAt != nil && now.Before(*authorization.EffectiveAt)) ||
		(authorization.ExpiresAt != nil && !now.Before(*authorization.ExpiresAt)) {
		return nil, nil, gorm.ErrRecordNotFound
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &accountIDs); err != nil {
		return nil, nil, err
	}
	for _, authorizedAccountID := range accountIDs {
		if authorizedAccountID == accountID {
			return &binding, &authorization, nil
		}
	}
	return nil, nil, gorm.ErrRecordNotFound
}

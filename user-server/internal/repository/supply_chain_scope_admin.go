package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrSupplyChainScopeUnavailable = errors.New("supply-chain scope repository unavailable")
var ErrSupplyChainScopeNotFound = errors.New("supply-chain scope not found")
var ErrSupplyChainScopeVersionConflict = errors.New("supply-chain scope version conflict")
var ErrSupplyChainScopeAdminForbidden = errors.New("supply-chain scope administrator forbidden")

type SupplyChainScopeAdminRepository interface {
	IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error)
	Grant(ctx context.Context, grant model.SupplyChainMatchScopeAuthorization, audit model.SupplyChainMatchScopeAuditEvent) (*model.SupplyChainMatchScopeAuthorization, error)
	Revoke(ctx context.Context, tenantID uint, id string, actorUserID uint, reason string, version uint) (*model.SupplyChainMatchScopeAuthorization, error)
	List(ctx context.Context, tenantID uint, agentID uint64) ([]model.SupplyChainMatchScopeAuthorization, error)
	FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error)
	ListBindings(ctx context.Context, tenantID uint) ([]model.SupplyChainAccountBinding, error)
	FindAgent(ctx context.Context, tenantID uint, agentID uint64) (*model.SupplyChainAgent, error)
	EnsureAgentNotificationGroup(ctx context.Context, tenantID uint, agentID uint64, actorUserID uint) (*model.SupplyChainAccountNotificationGroup, error)
}

type SupplyChainMatchScopeRepository interface {
	FindScope(ctx context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error)
	FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error)
	FindAssignments(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountGroupAssignment, error)
	FindNotificationGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error)
	FindAgent(ctx context.Context, tenantID uint, agentID uint64) (*model.SupplyChainAgent, error)
}

type supplyChainScopeAdminRepository struct {
	db *gorm.DB
}

func NewSupplyChainScopeAdminRepository() SupplyChainScopeAdminRepository {
	return NewSupplyChainScopeAdminRepositoryWithDB(_db.GetDB())
}

func NewSupplyChainScopeAdminRepositoryWithDB(database *gorm.DB) SupplyChainScopeAdminRepository {
	return &supplyChainScopeAdminRepository{db: database}
}

func (repository *supplyChainScopeAdminRepository) IsTenantAdmin(ctx context.Context, tenantID, userID uint) (bool, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || userID == 0 {
		return false, ErrSupplyChainScopeUnavailable
	}
	var count int64
	err := repository.db.WithContext(ctx).Model(&model.SystemUser{}).
		Where("tenant_id = ? AND id = ? AND role = ? AND status = ? AND enabled = ?", tenantID, userID, "admin", 1, true).
		Count(&count).Error
	return count == 1, err
}

func (repository *supplyChainScopeAdminRepository) Grant(ctx context.Context, grant model.SupplyChainMatchScopeAuthorization, audit model.SupplyChainMatchScopeAuditEvent) (*model.SupplyChainMatchScopeAuthorization, error) {
	if repository == nil || repository.db == nil {
		return nil, ErrSupplyChainScopeUnavailable
	}
	if !supplyChainScopeTenantAllowed(ctx, grant.TenantID) {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var created model.SupplyChainMatchScopeAuthorization
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainTenantAdmin(transaction, ctx, grant.TenantID, grant.GrantedByUserID); err != nil {
			return err
		}
		if err := verifyCurrentSupplyChainScopeGroupBindings(transaction, grant); err != nil {
			return err
		}
		var superseded []model.SupplyChainMatchScopeAuthorization
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND agent_id = ? AND status = ?", grant.TenantID, grant.AgentID, model.SupplyChainStatusActive).
			Find(&superseded).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		for index := range superseded {
			if superseded[index].ID == grant.ID {
				continue
			}
			if _, err := revokeSupplyChainScopeCascade(transaction, grant.TenantID, &superseded[index], grant.GrantedByUserID, "superseded_by_grant", now); err != nil {
				return err
			}
		}
		if err := transaction.Create(&grant).Error; err != nil {
			return err
		}
		if audit.AgentID == 0 {
			audit.AgentID = grant.AgentID
		}
		if audit.ExplicitAccountIDsJSON == "" {
			audit.ExplicitAccountIDsJSON = grant.ExplicitAccountIDsJSON
		}
		if audit.GroupID == "" {
			audit.GroupID = grant.GrantedToGroupID
		}
		if audit.AccountIDsJSON == "" {
			audit.AccountIDsJSON = grant.AccountIDsJSON
		}
		if audit.GroupVersion == 0 {
			audit.GroupVersion = grant.GroupVersion
		}
		if audit.ScopeVersion == 0 {
			audit.ScopeVersion = grant.Version
		}
		if err := transaction.Create(&audit).Error; err != nil {
			return err
		}
		created = grant
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
			_ = recordSupplyChainRejectedAction(repository.db, ctx, grant.TenantID, "scope", grant.GrantedToGroupID, grant.GrantedByUserID, "grant", "forbidden")
		}
		return nil, err
	}
	return &created, nil
}

func verifyCurrentSupplyChainScopeGroupBindings(transaction *gorm.DB, grant model.SupplyChainMatchScopeAuthorization) error {
	if transaction == nil || grant.TenantID == 0 || grant.AgentID == 0 || grant.GrantedToGroupID == "" || grant.GroupVersion == 0 {
		return ErrSupplyChainScopeVersionConflict
	}
	if grant.GrantedToGroupID != SupplyChainAgentAutoGroupID(grant.TenantID, grant.AgentID) {
		return ErrSupplyChainScopeVersionConflict
	}
	var agent model.SupplyChainAgent
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ?", grant.TenantID, grant.AgentID).First(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainScopeVersionConflict
		}
		return err
	}
	if agent.TenantID != grant.TenantID || agent.ID != grant.AgentID || agent.Version == 0 || agent.Status == model.SupplyChainStatusRevoked {
		return ErrSupplyChainScopeVersionConflict
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(grant.AccountIDsJSON), &accountIDs); err != nil || len(accountIDs) == 0 {
		return ErrSupplyChainScopeVersionConflict
	}
	accountIDs = uniqueSortedSupplyChainAgentScopeAccounts(accountIDs)
	if len(accountIDs) == 0 {
		return ErrSupplyChainScopeVersionConflict
	}
	effectiveAccounts := make(map[string]struct{}, len(accountIDs))
	for _, accountID := range accountIDs {
		effectiveAccounts[accountID] = struct{}{}
		if _, err := loadSupplyChainEnabledChannelAccount(transaction, grant.TenantID, accountID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainScopeVersionConflict
			}
			return err
		}
	}
	explicitAccounts := parseSupplyChainAgentScopeAccountList(grant.ExplicitAccountIDsJSON)
	for _, accountID := range explicitAccounts {
		if _, exists := effectiveAccounts[accountID]; !exists {
			return ErrSupplyChainScopeVersionConflict
		}
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND group_id = ?", grant.TenantID, grant.GrantedToGroupID).First(&group).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainScopeVersionConflict
		}
		return err
	}
	if group.Version != grant.GroupVersion {
		return ErrSupplyChainScopeVersionConflict
	}
	var bindings []model.SupplyChainAccountBinding
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND channel_account_id IN ?", grant.TenantID, accountIDs).Find(&bindings).Error; err != nil {
		return err
	}
	enabledAccountIDs := make(map[string]struct{})
	for _, binding := range bindings {
		if !binding.Enabled {
			continue
		}
		if binding.AgentID != grant.AgentID || binding.AccountGroupID != grant.GrantedToGroupID ||
			binding.AccountGroupVersion != grant.GroupVersion || binding.Version == 0 {
			return ErrSupplyChainScopeVersionConflict
		}
		enabledAccountIDs[binding.ChannelAccountID] = struct{}{}
	}
	for _, accountID := range explicitAccounts {
		if _, bound := enabledAccountIDs[accountID]; bound {
			return ErrSupplyChainScopeVersionConflict
		}
	}
	var agentBindings []model.SupplyChainAccountBinding
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND agent_id = ? AND enabled = ?", grant.TenantID, grant.AgentID, true).
		Find(&agentBindings).Error; err != nil {
		return err
	}
	for _, binding := range agentBindings {
		accountID, ok := canonicalSupplyChainAgentScopeAccountID(binding.ChannelAccountID)
		if !ok {
			continue
		}
		if _, included := effectiveAccounts[accountID]; !included {
			return ErrSupplyChainScopeVersionConflict
		}
		if binding.AccountGroupID != grant.GrantedToGroupID || binding.AccountGroupVersion != grant.GroupVersion {
			return ErrSupplyChainScopeVersionConflict
		}
	}
	return nil
}

func (repository *supplyChainScopeAdminRepository) Revoke(ctx context.Context, tenantID uint, id string, actorUserID uint, reason string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	if repository == nil || repository.db == nil {
		return nil, ErrSupplyChainScopeUnavailable
	}
	if !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var revoked model.SupplyChainMatchScopeAuthorization
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		if err := requireSupplyChainTenantAdmin(transaction, ctx, tenantID, actorUserID); err != nil {
			return err
		}
		var current model.SupplyChainMatchScopeAuthorization
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, id).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainScopeNotFound
			}
			return err
		}
		if current.Version != version {
			return ErrSupplyChainScopeVersionConflict
		}
		next, err := revokeSupplyChainScopeCascade(transaction, tenantID, &current, actorUserID, reason, time.Now().UTC())
		if err != nil {
			return err
		}
		revoked = next
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainScopeAdminForbidden) {
			_ = recordSupplyChainRejectedAction(repository.db, ctx, tenantID, "scope", id, actorUserID, "revoke", "forbidden")
		}
		return nil, err
	}
	return &revoked, nil
}

func requireSupplyChainTenantAdmin(transaction *gorm.DB, ctx context.Context, tenantID, userID uint) error {
	if transaction == nil || userID == 0 || !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return ErrSupplyChainScopeUnavailable
	}
	var administrator model.SystemUser
	result := transaction.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND role = ? AND status = ? AND enabled = ?", tenantID, userID, model.SystemUserRoleAdmin, 1, true).
		First(&administrator)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return ErrSupplyChainScopeAdminForbidden
	}
	return result.Error
}

func (repository *supplyChainScopeAdminRepository) List(ctx context.Context, tenantID uint, agentID uint64) ([]model.SupplyChainMatchScopeAuthorization, error) {
	if repository == nil || repository.db == nil {
		return nil, ErrSupplyChainScopeUnavailable
	}
	if !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainScopeUnavailable
	}
	query := repository.db.WithContext(ctx).Where("tenant_id = ?", tenantID)
	if agentID > 0 {
		query = query.Where("agent_id = ?", agentID)
	}
	var grants []model.SupplyChainMatchScopeAuthorization
	if err := query.Order("created_at DESC, id DESC").Find(&grants).Error; err != nil {
		return nil, err
	}
	agentIDs := make([]uint64, 0)
	seen := make(map[uint64]struct{})
	for _, grant := range grants {
		if grant.AgentID == 0 {
			continue
		}
		if _, exists := seen[grant.AgentID]; exists {
			continue
		}
		seen[grant.AgentID] = struct{}{}
		agentIDs = append(agentIDs, grant.AgentID)
	}
	if len(agentIDs) > 0 {
		var agents []model.SupplyChainAgent
		if err := repository.db.WithContext(ctx).
			Where("tenant_id = ? AND id IN ?", tenantID, agentIDs).
			Find(&agents).Error; err != nil {
			return nil, err
		}
		names := make(map[uint64]string, len(agents))
		for _, agent := range agents {
			if agent.TenantID == tenantID {
				names[agent.ID] = agent.Name
			}
		}
		for index := range grants {
			if name, exists := names[grants[index].AgentID]; exists {
				grants[index].AgentName = name
			}
		}
	}
	return grants, nil
}

func (repository *supplyChainScopeAdminRepository) FindScope(ctx context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || scopeID == "" || version == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var authorization model.SupplyChainMatchScopeAuthorization
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND version = ?", tenantID, scopeID, version).First(&authorization).Error; err != nil {
		return nil, err
	}
	if authorization.Status == model.SupplyChainStatusActive {
		var active []model.SupplyChainMatchScopeAuthorization
		activeQuery := repository.db.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id = ? AND status = ?", tenantID, model.SupplyChainStatusActive)
		if authorization.AgentID > 0 {
			activeQuery = activeQuery.Where("agent_id = ?", authorization.AgentID)
		} else {
			activeQuery = activeQuery.Where("granted_to_group_id = ?", authorization.GrantedToGroupID)
		}
		if err := activeQuery.Find(&active).Error; err != nil {
			return nil, err
		}
		if len(active) != 1 || active[0].ID != authorization.ID || active[0].Version != authorization.Version {
			return nil, ErrSupplyChainScopeNotFound
		}
	}
	return &authorization, nil
}

func (repository *supplyChainScopeAdminRepository) FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || len(accountIDs) == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	for _, accountID := range accountIDs {
		if _, err := loadSupplyChainEnabledChannelAccount(repository.db.WithContext(ctx), tenantID, accountID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrSupplyChainScopeUnavailable
			}
			return nil, err
		}
	}
	var bindings []model.SupplyChainAccountBinding
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND channel_account_id IN ?", tenantID, accountIDs).Order("channel_account_id ASC").Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (repository *supplyChainScopeAdminRepository) ListBindings(ctx context.Context, tenantID uint) ([]model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || tenantID == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var bindings []model.SupplyChainAccountBinding
	if err := repository.db.WithContext(ctx).
		Where("tenant_id = ?", tenantID).
		Order("channel_account_id ASC").
		Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
}

func (repository *supplyChainScopeAdminRepository) FindAgent(ctx context.Context, tenantID uint, agentID uint64) (*model.SupplyChainAgent, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || tenantID == 0 || agentID == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var agent model.SupplyChainAgent
	if err := repository.db.WithContext(ctx).
		Where("tenant_id = ? AND id = ?", tenantID, agentID).
		First(&agent).Error; err != nil {
		return nil, err
	}
	return &agent, nil
}

func (repository *supplyChainScopeAdminRepository) EnsureAgentNotificationGroup(ctx context.Context, tenantID uint, agentID uint64, actorUserID uint) (*model.SupplyChainAccountNotificationGroup, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || tenantID == 0 || agentID == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var group *model.SupplyChainAccountNotificationGroup
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		ensured, err := ensureSupplyChainAgentNotificationGroup(ctx, transaction, tenantID, agentID, actorUserID)
		if err != nil {
			return err
		}
		group = ensured
		return nil
	})
	if err != nil {
		return nil, err
	}
	return group, nil
}

func (repository *supplyChainScopeAdminRepository) FindAssignments(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountGroupAssignment, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || len(accountIDs) == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var assignments []model.SupplyChainAccountGroupAssignment
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND channel_account_id IN ?", tenantID, accountIDs).Order("channel_account_id ASC").Find(&assignments).Error; err != nil {
		return nil, err
	}
	return assignments, nil
}

func (repository *supplyChainScopeAdminRepository) FindNotificationGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || groupID == "" {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND group_id = ?", tenantID, groupID).First(&group).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

func verifySupplyChainBindingAgentsActive(database *gorm.DB, tenantID uint, bindings []model.SupplyChainAccountBinding) error {
	if len(bindings) == 0 {
		return nil
	}
	agentIDs := make(map[uint64]struct{}, len(bindings))
	for _, binding := range bindings {
		if binding.AgentID == 0 {
			return ErrSupplyChainScopeVersionConflict
		}
		agentIDs[binding.AgentID] = struct{}{}
	}
	ids := make([]uint64, 0, len(agentIDs))
	for id := range agentIDs {
		ids = append(ids, id)
	}
	var agents []model.SupplyChainAgent
	if err := database.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id IN ? AND status = ?", tenantID, ids, model.SupplyChainStatusActive).
		Find(&agents).Error; err != nil {
		return err
	}
	if len(agents) != len(agentIDs) {
		return ErrSupplyChainScopeVersionConflict
	}
	for _, agent := range agents {
		if agent.TenantID != tenantID || agent.Status != model.SupplyChainStatusActive || agent.Version == 0 {
			return ErrSupplyChainScopeVersionConflict
		}
	}
	return nil
}

func loadSupplyChainEnabledChannelAccount(database *gorm.DB, tenantID uint, accountID string) (*model.ChannelAccount, error) {
	if database == nil || tenantID == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if err != nil || parsed == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var account model.ChannelAccount
	if err := database.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, uint(parsed), 1).
		First(&account).Error; err != nil {
		return nil, err
	}
	if account.TenantID != tenantID || account.Status != 1 {
		return nil, gorm.ErrRecordNotFound
	}
	return &account, nil
}

func revokeSupplyChainScopeCascade(transaction *gorm.DB, tenantID uint, scope *model.SupplyChainMatchScopeAuthorization, actorUserID uint, reason string, now time.Time) (model.SupplyChainMatchScopeAuthorization, error) {
	if transaction == nil || scope == nil || scope.TenantID != tenantID || scope.ID == "" || scope.Version == 0 {
		return model.SupplyChainMatchScopeAuthorization{}, ErrSupplyChainScopeUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	nextVersion := scope.Version + 1
	result := transaction.Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ? AND version = ?", tenantID, scope.ID, scope.Version).
		Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": nextVersion})
	if result.Error != nil {
		return model.SupplyChainMatchScopeAuthorization{}, result.Error
	}
	if result.RowsAffected != 1 {
		return model.SupplyChainMatchScopeAuthorization{}, ErrSupplyChainScopeVersionConflict
	}
	audit := model.SupplyChainMatchScopeAuditEvent{
		ID: uuid.NewString(), TenantID: tenantID, AuthorizationID: scope.ID,
		AgentID: scope.AgentID, GroupID: scope.GrantedToGroupID,
		AccountIDsJSON: scope.AccountIDsJSON, ExplicitAccountIDsJSON: scope.ExplicitAccountIDsJSON,
		ActorUserID: actorUserID, Action: "revoke", Reason: reason,
		ScopeVersion: nextVersion, GroupVersion: scope.GroupVersion, AuditCorrelationID: scope.AuditCorrelationID,
	}
	if err := transaction.Create(&audit).Error; err != nil {
		return model.SupplyChainMatchScopeAuthorization{}, err
	}
	hasPairs := transaction.Migrator().HasTable(&model.SupplyChainMatchPair{})
	if hasPairs {
		if err := transaction.Model(&model.SupplyChainMatchPair{}).
			Where("tenant_id = ? AND match_scope_id = ? AND status <> ?", tenantID, scope.ID, "invalidated").
			Updates(map[string]any{"status": "invalidated", "invalidated_at": now, "updated_at": now}).Error; err != nil {
			return model.SupplyChainMatchScopeAuthorization{}, err
		}
	}
	if transaction.Migrator().HasTable(&model.SupplyChainTask{}) {
		if err := transaction.Model(&model.SupplyChainTask{}).
			Where("tenant_id = ? AND authorization_id = ? AND status IN ?", tenantID, scope.ID, []string{model.SupplyChainStatusPending, model.SupplyChainStatusRunning}).
			Updates(map[string]any{"status": "cancelled", "failure_code": "authorization_revoked", "lease_token": "", "lease_until": nil, "updated_at": now}).Error; err != nil {
			return model.SupplyChainMatchScopeAuthorization{}, err
		}
	}
	if hasPairs && transaction.Migrator().HasTable(&model.SupplyChainOutboxDelivery{}) &&
		transaction.Migrator().HasTable(&model.SupplyChainNotificationRecipient{}) && transaction.Migrator().HasTable(&model.SupplyChainNotificationEvent{}) {
		var pairIDs []string
		if err := transaction.Model(&model.SupplyChainMatchPair{}).
			Where("tenant_id = ? AND match_scope_id = ?", tenantID, scope.ID).Pluck("id", &pairIDs).Error; err != nil {
			return model.SupplyChainMatchScopeAuthorization{}, err
		}
		var eventIDs []string
		if len(pairIDs) > 0 {
			if err := transaction.Model(&model.SupplyChainNotificationEvent{}).
				Where("tenant_id = ? AND pair_id IN ?", tenantID, pairIDs).Pluck("id", &eventIDs).Error; err != nil {
				return model.SupplyChainMatchScopeAuthorization{}, err
			}
		}
		var recipients []model.SupplyChainNotificationRecipient
		if len(eventIDs) > 0 {
			if err := transaction.Model(&model.SupplyChainNotificationRecipient{}).
				Where("tenant_id = ? AND notification_id IN ?", tenantID, eventIDs).Find(&recipients).Error; err != nil {
				return model.SupplyChainMatchScopeAuthorization{}, err
			}
		}
		recipientIDs := make([]uint64, 0, len(recipients))
		eventIDByRecipientID := make(map[uint64]string, len(recipients))
		for _, recipient := range recipients {
			recipientIDs = append(recipientIDs, recipient.ID)
			eventIDByRecipientID[recipient.ID] = recipient.NotificationID
		}
		var pendingOutbox []model.SupplyChainOutboxDelivery
		if len(recipientIDs) > 0 {
			if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("tenant_id = ? AND recipient_id IN ? AND status = ? AND claim_token = ''", tenantID, recipientIDs, "pending").
				Find(&pendingOutbox).Error; err != nil {
				return model.SupplyChainMatchScopeAuthorization{}, err
			}
		}
		stoppedEventIDs := make([]string, 0)
		for _, delivery := range pendingOutbox {
			update := transaction.Model(&model.SupplyChainOutboxDelivery{}).
				Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ''", tenantID, delivery.ID, "pending").
				Updates(map[string]any{"status": "failed", "failure_code": "authorization_revoked", "next_attempt_at": nil, "updated_at": now})
			if update.Error != nil {
				return model.SupplyChainMatchScopeAuthorization{}, update.Error
			}
			if update.RowsAffected != 1 {
				continue
			}
			history := model.SupplyChainOutboxDeliveryHistory{
				TenantID: tenantID, DeliveryID: delivery.ID, RecipientID: delivery.RecipientID,
				Outcome: "permanent", PreviousStatus: "pending", NextStatus: "failed",
				Attempts: delivery.AttemptCount, FailureCode: "authorization_revoked",
				AuditAction: "delivery_cancelled_scope_revoked", Reason: reason,
				ActorUserID: actorUserID, OccurredAt: now,
			}
			if err := transaction.Create(&history).Error; err != nil {
				return model.SupplyChainMatchScopeAuthorization{}, err
			}
			if eventID := eventIDByRecipientID[delivery.RecipientID]; eventID != "" {
				stoppedEventIDs = append(stoppedEventIDs, eventID)
			}
		}
		if len(stoppedEventIDs) > 0 {
			if err := transaction.Model(&model.SupplyChainNotificationEvent{}).
				Where("tenant_id = ? AND id IN ? AND status IN ?", tenantID, stoppedEventIDs, []string{"pending", "queued"}).
				Update("status", "failed").Error; err != nil {
				return model.SupplyChainMatchScopeAuthorization{}, err
			}
		}
	}
	scope.Status = model.SupplyChainStatusRevoked
	scope.Version = nextVersion
	return *scope, nil
}

func (repository *supplyChainScopeAdminRepository) RecordRejectedAction(ctx context.Context, tenantID uint, entityType, entityID string, actorUserID uint, action, code string) error {
	if repository == nil || repository.db == nil {
		return ErrSupplyChainScopeUnavailable
	}
	return recordSupplyChainRejectedAction(repository.db, ctx, tenantID, entityType, entityID, actorUserID, action, code)
}

func supplyChainScopeTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID == tenantID
}

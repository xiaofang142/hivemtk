package repository

import (
	"context"
	"encoding/json"
	"errors"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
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
	List(ctx context.Context, tenantID uint) ([]model.SupplyChainMatchScopeAuthorization, error)
	FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error)
}

type SupplyChainMatchScopeRepository interface {
	FindScope(ctx context.Context, tenantID uint, scopeID string, version uint) (*model.SupplyChainMatchScopeAuthorization, error)
	FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error)
	FindAssignments(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountGroupAssignment, error)
	FindNotificationGroup(ctx context.Context, tenantID uint, groupID string) (*model.SupplyChainAccountNotificationGroup, error)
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
		if err := transaction.Create(&grant).Error; err != nil {
			return err
		}
		if err := transaction.Create(&audit).Error; err != nil {
			return err
		}
		created = grant
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

func verifyCurrentSupplyChainScopeGroupBindings(transaction *gorm.DB, grant model.SupplyChainMatchScopeAuthorization) error {
	if transaction == nil || grant.TenantID == 0 || grant.GrantedToGroupID == "" || grant.GroupVersion == 0 {
		return ErrSupplyChainScopeVersionConflict
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(grant.AccountIDsJSON), &accountIDs); err != nil || len(accountIDs) == 0 {
		return ErrSupplyChainScopeVersionConflict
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
	if len(bindings) != len(accountIDs) {
		return ErrSupplyChainScopeVersionConflict
	}
	bindingIDs := make(map[string]struct{}, len(bindings))
	for _, binding := range bindings {
		if !binding.Enabled || binding.AccountGroupID != grant.GrantedToGroupID || binding.AccountGroupVersion != grant.GroupVersion {
			return ErrSupplyChainScopeVersionConflict
		}
		bindingIDs[binding.ChannelAccountID] = struct{}{}
	}
	var assignments []model.SupplyChainAccountGroupAssignment
	if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND channel_account_id IN ? AND group_id = ? AND group_version = ?", grant.TenantID, accountIDs, grant.GrantedToGroupID, grant.GroupVersion).Find(&assignments).Error; err != nil {
		return err
	}
	if len(assignments) != len(bindingIDs) {
		return ErrSupplyChainScopeVersionConflict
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
		if err := transaction.Where("tenant_id = ? AND id = ?", tenantID, id).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainScopeNotFound
			}
			return err
		}
		if current.Version != version {
			return ErrSupplyChainScopeVersionConflict
		}
		result := transaction.Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ? AND version = ?", tenantID, id, version).
			Updates(map[string]any{"status": model.SupplyChainStatusRevoked, "version": version + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrSupplyChainScopeVersionConflict
		}
		audit := model.SupplyChainMatchScopeAuditEvent{
			ID: uuid.NewString(), TenantID: tenantID, AuthorizationID: id,
			GroupID: current.GrantedToGroupID, AccountIDsJSON: current.AccountIDsJSON,
			ActorUserID: actorUserID, Action: "revoke", Reason: reason,
			ScopeVersion: version + 1, GroupVersion: current.GroupVersion, AuditCorrelationID: current.AuditCorrelationID,
		}
		if err := transaction.Create(&audit).Error; err != nil {
			return err
		}
		current.Status = model.SupplyChainStatusRevoked
		current.Version = version + 1
		revoked = current
		return nil
	})
	if err != nil {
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

func (repository *supplyChainScopeAdminRepository) List(ctx context.Context, tenantID uint) ([]model.SupplyChainMatchScopeAuthorization, error) {
	if repository == nil || repository.db == nil {
		return nil, ErrSupplyChainScopeUnavailable
	}
	if !supplyChainScopeTenantAllowed(ctx, tenantID) {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var grants []model.SupplyChainMatchScopeAuthorization
	if err := repository.db.WithContext(ctx).Where("tenant_id = ?", tenantID).Order("created_at DESC, id DESC").Find(&grants).Error; err != nil {
		return nil, err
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
	return &authorization, nil
}

func (repository *supplyChainScopeAdminRepository) FindBindings(ctx context.Context, tenantID uint, accountIDs []string) ([]model.SupplyChainAccountBinding, error) {
	if repository == nil || repository.db == nil || !supplyChainScopeTenantAllowed(ctx, tenantID) || len(accountIDs) == 0 {
		return nil, ErrSupplyChainScopeUnavailable
	}
	var bindings []model.SupplyChainAccountBinding
	if err := repository.db.WithContext(ctx).Where("tenant_id = ? AND channel_account_id IN ?", tenantID, accountIDs).Order("channel_account_id ASC").Find(&bindings).Error; err != nil {
		return nil, err
	}
	return bindings, nil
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

func newSupplyChainScopeID() string {
	return uuid.NewString()
}

func supplyChainScopeTenantAllowed(ctx context.Context, tenantID uint) bool {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return false
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	return ok && contextTenantID == tenantID
}

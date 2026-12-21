package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

var ErrSupplyChainTaskUnavailable = errors.New("supply-chain task repository unavailable")
var ErrSupplyChainTaskAuthorizationRevoked = errors.New("supply-chain task authorization revoked")

type SupplyChainTaskRepository interface {
	ClaimSupplyChainTask(context.Context, uint, string, time.Time, time.Duration) (*model.SupplyChainTask, error)
	RevalidateSupplyChainTaskLease(context.Context, uint, string, string, time.Time) error
}

type supplyChainTaskRepository struct {
	db *gorm.DB
}

func NewSupplyChainTaskRepository() SupplyChainTaskRepository {
	return NewSupplyChainTaskRepositoryWithDB(db.GetDB())
}

func NewSupplyChainTaskRepositoryWithDB(database *gorm.DB) SupplyChainTaskRepository {
	return &supplyChainTaskRepository{db: database}
}

func (repository *supplyChainTaskRepository) ClaimSupplyChainTask(ctx context.Context, tenantID uint, taskID string, now time.Time, lease time.Duration) (*model.SupplyChainTask, error) {
	if repository == nil || repository.db == nil || ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 || strings.TrimSpace(taskID) == "" || lease <= 0 {
		return nil, ErrSupplyChainTaskUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID != tenantID {
		return nil, ErrSupplyChainTaskUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	var claimed *model.SupplyChainTask
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", tenantID, taskID).First(&task).Error; err != nil {
			return err
		}
		expiredLease := task.Status == model.SupplyChainStatusRunning && task.LeaseUntil != nil && !task.LeaseUntil.After(now)
		if task.Status != model.SupplyChainStatusPending && !expiredLease {
			return nil
		}
		binding, authorization, agent, err := loadSupplyChainTaskAuthorization(transaction, tenantID, task.ChannelAccountID, task.AuthorizationID, now)
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (binding == nil || authorization == nil || agent == nil) {
			if err := cancelSupplyChainTask(transaction, tenantID, &task, expiredLease, "authorization_revoked"); err != nil {
				return err
			}
			claimed = &task
			return nil
		}
		if err != nil {
			return err
		}
		if !supplyChainTaskAuthorizationCurrent(task, binding, authorization, agent) {
			if err := cancelSupplyChainTask(transaction, tenantID, &task, expiredLease, "authorization_changed"); err != nil {
				return err
			}
			claimed = &task
			return nil
		}
		task.Status = model.SupplyChainStatusRunning
		task.Attempts++
		task.LeaseToken = strings.ReplaceAll(uuid.NewString(), "-", "")
		leaseUntil := now.Add(lease)
		task.LeaseUntil = &leaseUntil
		claim := transaction.Model(&model.SupplyChainTask{}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, task.ID, model.SupplyChainStatusPending)
		if expiredLease {
			claim = transaction.Model(&model.SupplyChainTask{}).Where("tenant_id = ? AND id = ? AND status = ? AND lease_until <= ?", tenantID, task.ID, model.SupplyChainStatusRunning, now)
		}
		if err := claim.Updates(map[string]any{
			"status": task.Status, "attempts": task.Attempts, "lease_token": task.LeaseToken, "lease_until": task.LeaseUntil,
		}).Error; err != nil {
			return err
		}
		claimed = &task
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim supply-chain task: %w", err)
	}
	return claimed, nil
}

func (repository *supplyChainTaskRepository) RevalidateSupplyChainTaskLease(ctx context.Context, tenantID uint, taskID, leaseToken string, now time.Time) error {
	if repository == nil || repository.db == nil || ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 || strings.TrimSpace(taskID) == "" || strings.TrimSpace(leaseToken) == "" {
		return ErrSupplyChainTaskUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID != tenantID {
		return ErrSupplyChainTaskUnavailable
	}
	if now.IsZero() {
		now = time.Now()
	}
	authorizationRevoked := false
	err := repository.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var task model.SupplyChainTask
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ? AND lease_until > ?", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken, now).First(&task).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrSupplyChainTaskUnavailable
			}
			return err
		}
		binding, authorization, agent, err := loadSupplyChainTaskAuthorization(transaction, tenantID, task.ChannelAccountID, task.AuthorizationID, now)
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (binding == nil || authorization == nil || agent == nil) {
			if err := cancelSupplyChainRunningTask(transaction, tenantID, task.ID, leaseToken, "authorization_revoked"); err != nil {
				return err
			}
			authorizationRevoked = true
			return nil
		}
		if err != nil {
			return err
		}
		if !supplyChainTaskAuthorizationCurrent(task, binding, authorization, agent) {
			if err := cancelSupplyChainRunningTask(transaction, tenantID, task.ID, leaseToken, "authorization_changed"); err != nil {
				return err
			}
			authorizationRevoked = true
			return nil
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("revalidate supply-chain task lease: %w", err)
	}
	if authorizationRevoked {
		return ErrSupplyChainTaskAuthorizationRevoked
	}
	return nil
}

func cancelSupplyChainTask(transaction *gorm.DB, tenantID uint, task *model.SupplyChainTask, expiredLease bool, failureCode string) error {
	if transaction == nil || task == nil {
		return ErrSupplyChainTaskUnavailable
	}
	task.Status = "cancelled"
	task.FailureCode = failureCode
	updates := map[string]any{"status": task.Status, "failure_code": task.FailureCode, "lease_token": "", "lease_until": nil}
	query := transaction.Model(&model.SupplyChainTask{}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, task.ID, model.SupplyChainStatusPending)
	if expiredLease {
		previousLeaseUntil := task.LeaseUntil
		task.LeaseToken = ""
		task.LeaseUntil = nil
		query = transaction.Model(&model.SupplyChainTask{}).Where("tenant_id = ? AND id = ? AND status = ? AND lease_until = ?", tenantID, task.ID, model.SupplyChainStatusRunning, previousLeaseUntil)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrSupplyChainTaskUnavailable
	}
	return nil
}

func cancelSupplyChainRunningTask(transaction *gorm.DB, tenantID uint, taskID, leaseToken, failureCode string) error {
	result := transaction.Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND lease_token = ?", tenantID, taskID, model.SupplyChainStatusRunning, leaseToken).
		Updates(map[string]any{"status": "cancelled", "failure_code": failureCode, "lease_token": "", "lease_until": nil})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrSupplyChainTaskUnavailable
	}
	return nil
}

func supplyChainTaskAuthorizationCurrent(
	task model.SupplyChainTask,
	binding *model.SupplyChainAccountBinding,
	authorization *model.SupplyChainMatchScopeAuthorization,
	agent *model.SupplyChainAgent,
) bool {
	if binding == nil || authorization == nil || agent == nil {
		return false
	}
	if task.ConfigurationVersion != binding.Version || task.AgentID != binding.AgentID ||
		task.AgentVersion != 0 && task.AgentVersion != agent.Version ||
		task.AuthorizationID != authorization.ID || task.AuthorizationVersion != authorization.Version {
		return false
	}
	if authorization.AgentID > 0 {
		return authorization.AgentID == binding.AgentID &&
			authorization.GrantedToGroupID == binding.AccountGroupID &&
			authorization.GroupVersion == binding.AccountGroupVersion &&
			task.AccountGroupID == binding.AccountGroupID &&
			task.AccountGroupVersion == binding.AccountGroupVersion
	}
	return task.AccountGroupID == authorization.GrantedToGroupID &&
		task.AccountGroupVersion == authorization.GroupVersion
}

func loadSupplyChainTaskAuthorization(transaction *gorm.DB, tenantID uint, accountID, authorizationID string, now time.Time) (*model.SupplyChainAccountBinding, *model.SupplyChainMatchScopeAuthorization, *model.SupplyChainAgent, error) {
	var binding model.SupplyChainAccountBinding
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND channel_account_id = ? AND enabled AND account_group_id <> ''", tenantID, accountID).First(&binding).Error; err != nil {
		return nil, nil, nil, err
	}
	if _, err := loadSupplyChainEnabledChannelAccount(transaction, tenantID, accountID); err != nil {
		return nil, nil, nil, err
	}
	var group model.SupplyChainAccountNotificationGroup
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND group_id = ? AND version = ?", tenantID, binding.AccountGroupID, binding.AccountGroupVersion).First(&group).Error; err != nil {
		return nil, nil, nil, err
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?", tenantID, accountID, binding.AccountGroupID, binding.AccountGroupVersion).First(&assignment).Error; err != nil {
		return nil, nil, nil, err
	}
	var agent model.SupplyChainAgent
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).First(&agent).Error; err != nil {
		return nil, nil, nil, err
	}
	if agent.Version == 0 {
		return nil, nil, nil, gorm.ErrRecordNotFound
	}
	var authorization model.SupplyChainMatchScopeAuthorization
	accountIDJSON, err := json.Marshal([]string{accountID})
	if err != nil {
		return nil, nil, nil, err
	}
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND account_ids_json @> ?::jsonb AND status = ? AND (effective_at IS NULL OR effective_at <= ?) AND (expires_at IS NULL OR expires_at > ?)",
			tenantID, authorizationID, string(accountIDJSON), model.SupplyChainStatusActive, now, now).
		First(&authorization).Error; err != nil {
		return nil, nil, nil, err
	}
	if authorization.AgentID > 0 {
		if authorization.AgentID != binding.AgentID {
			return nil, nil, nil, gorm.ErrRecordNotFound
		}
		if authorization.GrantedToGroupID != binding.AccountGroupID ||
			authorization.GroupVersion != binding.AccountGroupVersion ||
			authorization.GrantedToGroupID != SupplyChainAgentAutoGroupID(tenantID, authorization.AgentID) {
			return nil, nil, nil, gorm.ErrRecordNotFound
		}
	} else if strings.TrimSpace(authorization.GrantedToGroupID) == "" || authorization.GroupVersion == 0 {
		return nil, nil, nil, gorm.ErrRecordNotFound
	}
	var activeScopes []model.SupplyChainMatchScopeAuthorization
	activeQuery := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND status = ?", tenantID, model.SupplyChainStatusActive)
	if authorization.AgentID > 0 {
		activeQuery = activeQuery.Where("agent_id = ?", authorization.AgentID)
	} else {
		activeQuery = activeQuery.Where("granted_to_group_id = ?", authorization.GrantedToGroupID)
	}
	if err := activeQuery.Find(&activeScopes).Error; err != nil {
		return nil, nil, nil, err
	}
	if len(activeScopes) != 1 || activeScopes[0].ID != authorization.ID || activeScopes[0].Version != authorization.Version {
		return nil, nil, nil, gorm.ErrRecordNotFound
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(authorization.AccountIDsJSON), &accountIDs); err != nil {
		return nil, nil, nil, err
	}
	for _, authorizedAccountID := range accountIDs {
		if authorizedAccountID == accountID {
			return &binding, &authorization, &agent, nil
		}
	}
	return nil, nil, nil, gorm.ErrRecordNotFound
}

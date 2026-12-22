package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrSupplyChainMatchItemTriggerUnavailable = errors.New("supply-chain match item trigger unavailable")
	ErrSupplyChainMatchItemTriggerInvalid     = errors.New("supply-chain match item trigger invalid")
	ErrSupplyChainMatchItemBindingUnavailable = errors.New("supply-chain match item binding unavailable")
	ErrSupplyChainMatchItemScopeUnavailable   = errors.New("supply-chain match item scope unavailable")
	ErrSupplyChainMatchItemRevisionStale      = errors.New("supply-chain match item trigger revision stale")
	ErrSupplyChainMatchItemNotCurrent         = errors.New("supply-chain match item not current")
)

const supplyChainMatchItemTriggerLeaseDuration = 2 * time.Minute

type SupplyChainMatchItemAuthorization struct {
	TenantID        uint
	ItemID          string
	ItemRevision    uint
	AgentID         uint64
	AgentVersion    uint
	SourceAccountID string
	Binding         model.SupplyChainAccountBinding
	Group           model.SupplyChainAccountNotificationGroup
	Scope           model.SupplyChainMatchScopeAuthorization
}

type SupplyChainMatchItemTriggerRepository interface {
	ClaimDueSupplyChainMatchItemTriggers(context.Context, uint, int, time.Time) ([]model.SupplyChainMatchItemTrigger, error)
	ResolveSupplyChainMatchItemAuthorization(context.Context, uint, string, uint, time.Time) (*SupplyChainMatchItemAuthorization, error)
	RecordSupplyChainMatchItemTriggerOutcome(context.Context, uint, string, uint, uint, string, string, time.Time) (bool, error)
}

func (repository *supplyChainMatchRunRepository) ClaimDueSupplyChainMatchItemTriggers(ctx context.Context, tenantID uint, limit int, now time.Time) ([]model.SupplyChainMatchItemTrigger, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || limit <= 0 {
		return nil, ErrSupplyChainMatchItemTriggerInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	leaseUntil := now.Add(supplyChainMatchItemTriggerLeaseDuration)
	claimed := make([]model.SupplyChainMatchItemTrigger, 0)
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var due []model.SupplyChainMatchItemTrigger
		if err := transaction.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where(
				"tenant_id = ? AND (status = ? OR (status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)))",
				tenantID, model.SupplyChainMatchItemTriggerStatusPending,
				model.SupplyChainMatchItemTriggerStatusRetryable, now,
			).
			Order("next_retry_at IS NOT NULL ASC").
			Order("next_retry_at ASC").
			Order("id ASC").
			Limit(limit).
			Find(&due).Error; err != nil {
			return err
		}
		for _, trigger := range due {
			result := transaction.Model(&model.SupplyChainMatchItemTrigger{}).
				Where(
					"tenant_id = ? AND id = ? AND status = ? AND attempts = ?",
					tenantID, trigger.ID, trigger.Status, trigger.Attempts,
				).
				Updates(map[string]any{
					"attempts":      trigger.Attempts + 1,
					"status":        model.SupplyChainMatchItemTriggerStatusRetryable,
					"next_retry_at": leaseUntil,
					"updated_at":    now,
				})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				continue
			}
			trigger.Attempts++
			trigger.Status = model.SupplyChainMatchItemTriggerStatusRetryable
			trigger.NextRetryAt = &leaseUntil
			trigger.UpdatedAt = now
			claimed = append(claimed, trigger)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("claim supply-chain match item triggers: %w", err)
	}
	sort.Slice(claimed, func(left, right int) bool {
		if claimed[left].ItemID != claimed[right].ItemID {
			return claimed[left].ItemID < claimed[right].ItemID
		}
		return claimed[left].ID < claimed[right].ID
	})
	return claimed, nil
}

func (repository *supplyChainMatchRunRepository) ResolveSupplyChainMatchItemAuthorization(ctx context.Context, tenantID uint, itemID string, expectedRevision uint, now time.Time) (*SupplyChainMatchItemAuthorization, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) || !validSupplyChainMatchRunIdentifier(itemID, 64) || expectedRevision == 0 {
		return nil, ErrSupplyChainMatchItemTriggerUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	var resolved *SupplyChainMatchItemAuthorization
	err := repository.database.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		var item model.SupplyChainItem
		err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
			Where("tenant_id = ? AND id = ?", tenantID, itemID).First(&item).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrSupplyChainMatchRunNotFound
		}
		if err != nil {
			return err
		}
		visibleRevision := SupplyChainItemVisibleRevision(item)
		if visibleRevision == 0 {
			return ErrSupplyChainMatchRunInvalid
		}
		if visibleRevision != expectedRevision {
			return ErrSupplyChainMatchItemRevisionStale
		}
		sourceAccountID := strings.TrimSpace(item.SourceAccountID)
		if item.TenantID != tenantID || item.ID != itemID || sourceAccountID == "" || sourceAccountID == "default" {
			return ErrSupplyChainMatchItemNotCurrent
		}
		binding, group, scope, agentID, agentVersion, resolveErr := resolveSupplyChainMatchItemAuthorization(transaction, tenantID, sourceAccountID, now)
		if resolveErr != nil {
			return resolveErr
		}
		resolved = &SupplyChainMatchItemAuthorization{
			TenantID: tenantID, ItemID: item.ID, ItemRevision: visibleRevision,
			AgentID: agentID, AgentVersion: agentVersion,
			SourceAccountID: sourceAccountID, Binding: *binding, Group: *group, Scope: *scope,
		}
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrSupplyChainMatchRunNotFound) || errors.Is(err, ErrSupplyChainMatchRunInvalid) ||
			errors.Is(err, ErrSupplyChainMatchItemBindingUnavailable) || errors.Is(err, ErrSupplyChainMatchItemScopeUnavailable) ||
			errors.Is(err, ErrSupplyChainMatchItemRevisionStale) || errors.Is(err, ErrSupplyChainMatchItemNotCurrent) {
			return nil, err
		}
		return nil, fmt.Errorf("resolve supply-chain match item authorization: %w", err)
	}
	return resolved, nil
}

func resolveSupplyChainMatchItemAuthorization(transaction *gorm.DB, tenantID uint, accountID string, now time.Time) (*model.SupplyChainAccountBinding, *model.SupplyChainAccountNotificationGroup, *model.SupplyChainMatchScopeAuthorization, uint64, uint, error) {
	var binding model.SupplyChainAccountBinding
	err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND channel_account_id = ? AND enabled AND account_group_id <> ''", tenantID, accountID).
		First(&binding).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
	}
	if err != nil {
		return nil, nil, nil, 0, 0, err
	}
	if binding.TenantID != tenantID || binding.ChannelAccountID != accountID || !binding.Enabled ||
		binding.Version == 0 || binding.AgentID == 0 || strings.TrimSpace(binding.AccountGroupID) == "" || binding.AccountGroupVersion == 0 {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
	}
	if _, err := loadSupplyChainEnabledChannelAccount(transaction, tenantID, accountID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrSupplyChainScopeUnavailable) {
			return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
		}
		return nil, nil, nil, 0, 0, err
	}
	var group model.SupplyChainAccountNotificationGroup
	err = transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND group_id = ? AND version = ?", tenantID, binding.AccountGroupID, binding.AccountGroupVersion).
		First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
	}
	if err != nil {
		return nil, nil, nil, 0, 0, err
	}
	var assignment model.SupplyChainAccountGroupAssignment
	err = transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?", tenantID, accountID, binding.AccountGroupID, binding.AccountGroupVersion).
		First(&assignment).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
	}
	if err != nil {
		return nil, nil, nil, 0, 0, err
	}
	var agent model.SupplyChainAgent
	err = transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, binding.AgentID, model.SupplyChainStatusActive).
		First(&agent).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
	}
	if err != nil {
		return nil, nil, nil, 0, 0, err
	}
	if agent.TenantID != tenantID || agent.ID != binding.AgentID || agent.Version == 0 || agent.Status != model.SupplyChainStatusActive {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemBindingUnavailable
	}
	var activeScopes []model.SupplyChainMatchScopeAuthorization
	if err := transaction.Clauses(clause.Locking{Strength: "SHARE"}).
		Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", tenantID, binding.AccountGroupID, model.SupplyChainStatusActive).
		Find(&activeScopes).Error; err != nil {
		return nil, nil, nil, 0, 0, err
	}
	if len(activeScopes) != 1 {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemScopeUnavailable
	}
	scope := activeScopes[0]
	if scope.TenantID != tenantID || strings.TrimSpace(scope.ID) == "" || scope.Version == 0 || scope.GrantedByUserID == 0 ||
		scope.GrantedToGroupID != binding.AccountGroupID || scope.GroupVersion != binding.AccountGroupVersion ||
		scope.GroupVersion != group.Version || scope.Status != model.SupplyChainStatusActive ||
		scope.AgentID == 0 || scope.AgentID != binding.AgentID ||
		scope.GrantedToGroupID != SupplyChainAgentAutoGroupID(tenantID, scope.AgentID) ||
		(scope.EffectiveAt != nil && now.Before(*scope.EffectiveAt)) ||
		(scope.ExpiresAt != nil && !now.Before(*scope.ExpiresAt)) {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemScopeUnavailable
	}
	var accountIDs []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &accountIDs); err != nil || len(accountIDs) == 0 {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemScopeUnavailable
	}
	authorized := false
	for _, rawAccountID := range accountIDs {
		trimmed := strings.TrimSpace(rawAccountID)
		if trimmed == "" {
			return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemScopeUnavailable
		}
		if trimmed == accountID {
			authorized = true
		}
	}
	if !authorized {
		return nil, nil, nil, 0, 0, ErrSupplyChainMatchItemScopeUnavailable
	}
	return &binding, &group, &scope, agent.ID, agent.Version, nil
}

func (repository *supplyChainMatchRunRepository) RecordSupplyChainMatchItemTriggerOutcome(ctx context.Context, tenantID uint, itemID string, itemRevision uint, claimedAttempts uint, status string, failureCode string, now time.Time) (bool, error) {
	if repository == nil || repository.database == nil || !supplyChainMatchRunTenantContext(ctx, tenantID) ||
		!validSupplyChainMatchRunIdentifier(itemID, 64) || itemRevision == 0 || claimedAttempts == 0 {
		return false, ErrSupplyChainMatchItemTriggerInvalid
	}
	failureCode = strings.TrimSpace(failureCode)
	if len(failureCode) > 64 {
		return false, ErrSupplyChainMatchItemTriggerInvalid
	}
	if status != model.SupplyChainMatchItemTriggerStatusCompleted &&
		status != model.SupplyChainMatchItemTriggerStatusRetryable &&
		status != model.SupplyChainMatchItemTriggerStatusExhausted {
		return false, ErrSupplyChainMatchItemTriggerInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	finalStatus := status
	if finalStatus == model.SupplyChainMatchItemTriggerStatusCompleted {
		failureCode = ""
	}
	if finalStatus == model.SupplyChainMatchItemTriggerStatusRetryable && claimedAttempts >= model.SupplyChainMatchItemTriggerMaxAttempts {
		finalStatus = model.SupplyChainMatchItemTriggerStatusExhausted
	}
	var nextRetryAt *time.Time
	if finalStatus == model.SupplyChainMatchItemTriggerStatusRetryable {
		deadline := now.Add(supplyChainMatchTaskStateRetryDelay(claimedAttempts))
		nextRetryAt = &deadline
	}
	result := repository.database.WithContext(ctx).
		Model(&model.SupplyChainMatchItemTrigger{}).
		Where("tenant_id = ? AND item_id = ? AND item_revision = ? AND attempts = ? AND status = ?",
			tenantID, itemID, itemRevision, claimedAttempts, model.SupplyChainMatchItemTriggerStatusRetryable).
		Updates(map[string]any{
			"status":        finalStatus,
			"failure_code":  failureCode,
			"next_retry_at": nextRetryAt,
			"updated_at":    now,
		})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected != 1 {
		return false, nil
	}
	return true, nil
}

func upsertSupplyChainMatchItemTrigger(transaction *gorm.DB, tenantID uint, item *model.SupplyChainItem, now time.Time) error {
	if transaction == nil || item == nil || item.TenantID != tenantID || tenantID == 0 || strings.TrimSpace(item.ID) == "" {
		return ErrSupplyChainMatchItemTriggerUnavailable
	}
	revision := SupplyChainItemVisibleRevision(*item)
	if revision == 0 {
		return ErrSupplyChainMatchItemTriggerInvalid
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	trigger := model.SupplyChainMatchItemTrigger{
		TenantID: tenantID, ItemID: item.ID, ItemRevision: revision,
		Status: model.SupplyChainMatchItemTriggerStatusPending, Attempts: 0,
		FailureCode: "", NextRetryAt: nil, CreatedAt: now, UpdatedAt: now,
	}
	return transaction.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "item_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"item_revision": revision,
			"status":        model.SupplyChainMatchItemTriggerStatusPending,
			"attempts":      0,
			"failure_code":  "",
			"next_retry_at": nil,
			"updated_at":    now,
		}),
	}).Create(&trigger).Error
}

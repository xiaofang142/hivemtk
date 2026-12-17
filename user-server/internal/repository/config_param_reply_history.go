package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ReplyRecoveryHistoryGroup = "smart_cs"
	ReplyRecoveryHistoryKey   = "reply_recovery_history_boundary"
)

var ErrReplyRecoveryHistoryBoundary = errors.New("reply recovery history boundary unavailable or held")

type ReplyRecoveryHistoryBoundary struct {
	Version  int    `json:"version"`
	Phase    string `json:"phase"`
	MaxHubID string `json:"max_hub_id"`
}

func parseReplyRecoveryHistoryBoundary(value string) (*ReplyRecoveryHistoryBoundary, error) {
	var boundary ReplyRecoveryHistoryBoundary
	if err := json.Unmarshal([]byte(value), &boundary); err != nil || boundary.Version != 1 || (boundary.Phase != "hold" && boundary.Phase != "frozen") {
		return nil, ErrReplyRecoveryHistoryBoundary
	}
	maximum, err := strconv.ParseUint(boundary.MaxHubID, 10, 63)
	if err != nil || strconv.FormatUint(maximum, 10) != boundary.MaxHubID || boundary.Phase == "hold" && maximum != 0 {
		return nil, ErrReplyRecoveryHistoryBoundary
	}
	return &boundary, nil
}

func replyRecoveryBoundaryTenant(ctx context.Context, tenantID uint) error {
	actual, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || actual != tenantID || tenant.IsSystemScope(ctx) {
		return ErrTenantParamContextMissing
	}
	return nil
}

func (r *TenantConfigParamRepository) ReadReplyRecoveryHistoryBoundary(ctx context.Context, tenantID uint) (*ReplyRecoveryHistoryBoundary, error) {
	if err := replyRecoveryBoundaryTenant(ctx, tenantID); err != nil {
		return nil, err
	}
	row, err := r.GetByGroupKey(ctx, tenantID, ReplyRecoveryHistoryGroup, ReplyRecoveryHistoryKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseReplyRecoveryHistoryBoundary(row.Value)
}

func auditReplyRecoveryBoundary(tx *gorm.DB, tenantID, actorID uint, oldValue, newValue, action string) error {
	oldEncrypted, newEncrypted := encryptAuditValues(oldValue, newValue)
	return tx.Create(&model.TenantConfigParamAuditLog{TenantID: tenantID, ParamGroup: ReplyRecoveryHistoryGroup,
		ParamKey: ReplyRecoveryHistoryKey, OldValue: oldEncrypted, NewValue: newEncrypted, Action: action, ActorID: actorID}).Error
}

func (r *TenantConfigParamRepository) HoldReplyRecoveryHistory(ctx context.Context, tenantID, actorID uint) (*ReplyRecoveryHistoryBoundary, error) {
	if !r.Available() {
		return nil, ErrConfigParamStoreUnavailable
	}
	if err := replyRecoveryBoundaryTenant(ctx, tenantID); err != nil {
		return nil, err
	}
	var boundary *ReplyRecoveryHistoryBoundary
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := model.TenantConfigParam{TenantID: tenantID, Group: ReplyRecoveryHistoryGroup, Key: ReplyRecoveryHistoryKey,
			Value: `{"version":1,"phase":"hold","max_hub_id":"0"}`, UpdatedBy: actorID}
		created := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "param_group"}, {Name: "key"}}, DoNothing: true}).Create(&row)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 1 {
			if err := auditReplyRecoveryBoundary(tx, tenantID, actorID, "", row.Value, "history_hold"); err != nil {
				return err
			}
		}
		var err error
		boundary, err = NewTenantConfigParamRepository(tx).ReadReplyRecoveryHistoryBoundary(ctx, tenantID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return boundary, err
}

func (r *TenantConfigParamRepository) FreezeReplyRecoveryHistory(ctx context.Context, tenantID, actorID uint) (*ReplyRecoveryHistoryBoundary, error) {
	if !r.Available() {
		return nil, ErrConfigParamStoreUnavailable
	}
	if err := replyRecoveryBoundaryTenant(ctx, tenantID); err != nil {
		return nil, err
	}
	var boundary *ReplyRecoveryHistoryBoundary
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row model.TenantConfigParam
		if err := tx.Where("tenant_id = ? AND param_group = ? AND key = ?", tenantID, ReplyRecoveryHistoryGroup, ReplyRecoveryHistoryKey).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row).Error; err != nil {
			return err
		}
		var err error
		boundary, err = parseReplyRecoveryHistoryBoundary(row.Value)
		if err != nil || boundary.Phase == "frozen" {
			return err
		}
		var maximum uint64
		if err := tx.Unscoped().Model(&model.MessageHub{}).Where("tenant_id = ?", tenantID).Select("COALESCE(MAX(id), 0)").Scan(&maximum).Error; err != nil {
			return err
		}
		boundary = &ReplyRecoveryHistoryBoundary{Version: 1, Phase: "frozen", MaxHubID: strconv.FormatUint(maximum, 10)}
		encoded, err := json.Marshal(boundary)
		if err != nil {
			return err
		}
		updated := tx.Model(&model.TenantConfigParam{}).Where("tenant_id = ? AND id = ? AND param_value = ?", tenantID, row.ID, row.Value).
			Updates(map[string]any{"param_value": string(encoded), "updated_by": actorID})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrReplyRecoveryHistoryBoundary
		}
		return auditReplyRecoveryBoundary(tx, tenantID, actorID, row.Value, string(encoded), "history_freeze")
	})
	if err != nil {
		return nil, err
	}
	return boundary, err
}

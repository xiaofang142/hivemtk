package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/dbencrypt"
)

func (r *TenantConfigParamRepository) CheckReplyRecoveryHistoryAudit(ctx context.Context, tenantID uint, expected *ReplyRecoveryHistoryBoundary, actorID uint) error {
	if !r.Available() {
		return ErrConfigParamStoreUnavailable
	}
	if err := replyRecoveryBoundaryTenant(ctx, tenantID); err != nil {
		return err
	}
	if expected == nil || expected.Version != 1 || expected.Phase != "hold" && expected.Phase != "frozen" {
		return ErrReplyRecoveryHistoryBoundary
	}
	action := "history_hold"
	if expected.Phase == "frozen" {
		action = "history_freeze"
	}
	var audit model.TenantConfigParamAuditLog
	if err := r.db.WithContext(ctx).Select("new_value", "actor_id").
		Where("tenant_id = ? AND param_group = ? AND param_key = ? AND action = ?", tenantID, ReplyRecoveryHistoryGroup, ReplyRecoveryHistoryKey, action).
		Order("id DESC").Take(&audit).Error; err != nil {
		return err
	}
	actual, err := parseReplyRecoveryHistoryBoundary(dbencrypt.Decrypt(audit.NewValue))
	if err != nil || *actual != *expected || audit.ActorID == 0 || actorID != 0 && audit.ActorID != actorID {
		return errors.New("history boundary audit unavailable or mismatched")
	}
	return nil
}

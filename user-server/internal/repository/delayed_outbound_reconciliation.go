package repository

import (
	"context"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"

	"gorm.io/gorm"
)

type DelayedOutboundUnknownRow struct {
	ID             uint       `json:"id"`
	Platform       string     `json:"platform"`
	AccountID      string     `json:"account_id"`
	ConversationID string     `json:"conversation_id"`
	CorrelationID  string     `json:"correlation_id"`
	Kind           string     `json:"kind"`
	Attempts       int        `json:"attempts"`
	SendAt         time.Time  `json:"send_at"`
	ClaimedAt      *time.Time `json:"claimed_at"`
}

func (r *DelayedOutboundRepository) ListUnknownForReconciliation(ctx context.Context, limit, offset int) ([]DelayedOutboundUnknownRow, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrDBNotReady
	}
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) {
		return nil, 0, utils.ErrUnauthorized
	}
	query := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND status = ?", tenantID, model.DelayedStatusUnknown)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 50
	}
	rows := make([]DelayedOutboundUnknownRow, 0)
	err := query.Select("id, group_code AS platform, account_id, conversation_id, correlation_id, kind, attempts, send_at, claimed_at").
		Order("send_at ASC, id ASC").Limit(clampBatchLimit(limit)).Offset(max(0, offset)).Find(&rows).Error
	return rows, total, err
}

func (r *DelayedOutboundRepository) ReconcileUnknownWithEvidence(ctx context.Context, id uint, target string, resolvedAt time.Time, operatorID uint, operator, evidence string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrDBNotReady
	}
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) {
		return 0, utils.ErrUnauthorized
	}
	var affected int64
	err := r.db.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
		query := transaction.Where("tenant_id = ?", tenantID)
		reconciled, err := resolveDelayedUnknown(query, id, target, resolvedAt, operator+": "+evidence)
		if err != nil || reconciled == 0 {
			return err
		}
		audit := &model.OperationLog{
			TenantID: tenantID, UserID: operatorID, Username: truncateForColumn(operator, 50),
			Action: "reconcile", Module: "inbox", Resource: "delayed_outbound",
			ResourceID: strconv.FormatUint(uint64(id), 10), Detail: evidence,
			OldValue: model.DelayedStatusUnknown, NewValue: target,
		}
		if err := NewOperationLogRepositoryWithDB(transaction).Create(ctx, audit); err != nil {
			return err
		}
		affected = reconciled
		return nil
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}

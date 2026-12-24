package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const OutboundDeliveryPageSize = 64

type OutboundDeliveryPage struct {
	Platform, AccountID  string
	ID, AfterID          uint64
	DueBefore, AgeBefore time.Time
	Reclaim              bool
}

func (r *MessageHubRepository) outboundDeliveryQuery(ctx context.Context) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, ErrDBNotReady
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return nil, errors.New("outbound delivery requires tenant scope")
	}
	return r.db.WithContext(ctx).Where("tenant_id = ? AND direction = 'outbound'", tenantID).Session(&gorm.Session{}), nil
}

const outboundDuePredicate = "(status = 'pending' OR (status = 'inflight' AND claimed_at < ?))"

func outboundPageCandidates(query *gorm.DB, page OutboundDeliveryPage) *gorm.DB {
	if page.Reclaim {
		due := "push_attempts >= ? OR (status = 'inflight' AND " + outboundReplySourcePredicate("message_hub") + ")"
		args := []any{page.DueBefore, page.DueBefore, MaxOutboundPushAttempts}
		if !page.AgeBefore.IsZero() {
			due += " OR created_at < ?"
			args = append(args, page.AgeBefore)
		}
		return query.Where("((status = 'committing' AND updated_at < ? AND "+outboundDeliveryPredicate("message_hub")+") OR ("+
			outboundDuePredicate+" AND "+outboundQueuePredicate("message_hub")+" AND ("+due+")))", args...)
	}
	query = query.Where(outboundDeliveryEligibilityPredicate("message_hub"))
	if !page.DueBefore.IsZero() {
		return query.Where(outboundDuePredicate, page.DueBefore)
	}
	if page.ID != 0 {
		return query.Where("status IN ('pending', 'inflight')")
	}
	return query.Where("status = 'pending' AND push_attempts < ?", MaxOutboundPushAttempts)
}

func (r *MessageHubRepository) WithOutboundDeliveryPage(ctx context.Context, page OutboundDeliveryPage, decide func([]model.MessageHub) []uint, apply func(*MessageHubRepository) error) (uint64, error) {
	return r.WithOutboundCapabilityPage(ctx, page, func(rows []model.MessageHub, _ CapabilityEvidenceRepository) ([]uint, error) {
		return decide(rows), nil
	}, apply)
}

func (r *MessageHubRepository) WithOutboundCapabilityPage(ctx context.Context, page OutboundDeliveryPage, decide func([]model.MessageHub, CapabilityEvidenceRepository) ([]uint, error), apply func(*MessageHubRepository) error) (uint64, error) {
	if r == nil || r.db == nil {
		return 0, ErrDBNotReady
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return 0, errors.New("outbound delivery requires tenant scope")
	}
	var next uint64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q := outboundPageCandidates(tx.Where("tenant_id = ? AND direction = 'outbound'", tenantID), page)
		if page.ID != 0 {
			q = q.Where("id = ?", page.ID)
		}
		if page.Platform != "" || page.AccountID != "" {
			q = q.Scopes(messageHubGroupScope(page.Platform)).Where("account_id = ?", page.AccountID)
		}
		if page.AfterID != 0 {
			q = q.Where("id > ?", page.AfterID)
		}
		var rows []model.MessageHub
		if err := q.Order("id ASC").Limit(OutboundDeliveryPageSize).Clauses(clause.Locking{Strength: "UPDATE"}).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if len(rows) == OutboundDeliveryPageSize {
			next = uint64(rows[len(rows)-1].ID)
		}
		locked := make(map[uint]struct{}, len(rows))
		for i := range rows {
			locked[rows[i].ID] = struct{}{}
		}
		approved, err := decide(rows, &capabilityEvidenceRepository{db: tx, lock: true})
		if err != nil {
			return err
		}
		var ids []uint
		for _, id := range approved {
			if _, ok := locked[id]; !ok {
				return errors.New("outbound delivery ID outside locked page")
			}
			ids = append(ids, id)
		}
		if len(ids) == 0 || apply == nil {
			return nil
		}
		return apply(&MessageHubRepository{db: tx.Where("id IN ? AND tenant_id = ?", ids, tenantID), deliveryPage: true})
	})
	return next, err
}

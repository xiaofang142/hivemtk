package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func (r *MessageHubRepository) ListGroupSummaryMessages(ctx context.Context, tenantID uint, platform, accountID, groupIdentity string, start, until time.Time, limit int) ([]*model.MessageHub, int64, error) {
	contextTenant, present := tenant.FromContext(ctx)
	if !present || contextTenant != tenantID || tenantID == 0 {
		return nil, 0, errors.New("group summary tenant scope is required")
	}
	if r == nil || r.db == nil || platform == "" || accountID == "" || groupIdentity == "" || !start.Before(until) || limit <= 0 || limit > 200 {
		return nil, 0, errors.New("invalid group summary query")
	}
	query := inboxGroupThreadScope(r.db.WithContext(ctx).Model(&model.MessageHub{}).Table("message_hub AS mh"), tenantID, platform, accountID, groupIdentity).
		Where("mh.sent_at >= ? AND mh.sent_at < ?", start, until)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var messages []*model.MessageHub
	if err := query.Order("mh.sent_at DESC, mh.id DESC").Limit(limit).Find(&messages).Error; err != nil {
		return nil, 0, err
	}
	return messages, total, nil
}

package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
)

func (r *MessageHubRepository) CountWeComCSRepliesSince(ctx context.Context, accountID, customerID string, since time.Time) (int64, error) {
	if _, err := platformAccountTenant(ctx); err != nil {
		return 0, err
	}
	var count int64
	err := r.inMessageAccount(ctx, model.ChannelWeComCS, accountID).db.Model(&model.MessageHub{}).
		Where("conversation_id = ? AND receiver_id = ? AND direction = ?", customerID, customerID, "outbound").
		Where("sent_at >= ? AND status IN ?", since, []string{"sent", "delivered", "unknown"}).
		Count(&count).Error
	return count, err
}

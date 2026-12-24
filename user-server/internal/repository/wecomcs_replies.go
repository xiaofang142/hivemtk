package repository

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const WeComCSReplyReservation = "wecomcs_reply_reserved"

var ErrWeComCSReplyClaimed = errors.New("微信客服出站记录已有其他投递或结算")

func (r *MessageHubRepository) CountWeComCSRepliesSince(ctx context.Context, accountID, customerID string, since time.Time) (int64, error) {
	if _, err := platformAccountTenant(ctx); err != nil {
		return 0, err
	}
	var count int64
	err := r.inMessageAccount(ctx, model.ChannelWeComCS, accountID).db.Model(&model.MessageHub{}).
		Where("conversation_id = ? AND receiver_id = ? AND direction = ?", customerID, customerID, "outbound").
		Where("sent_at >= ?", since).
		Where("status IN ? OR (status = 'pending' AND NULLIF(extra, '')::jsonb ->> ? IS NOT NULL)", []string{"sent", "delivered", "unknown"}, WeComCSReplyReservation).
		Count(&count).Error
	return count, err
}

func (r *MessageHubRepository) ReserveWeComCSReply(ctx context.Context, row *model.MessageHub, checkWindow func(*model.MessageHub, int64) error) error {
	tenantID, err := platformAccountTenant(ctx)
	if err != nil || row == nil || row.ID == 0 || row.TenantID != tenantID || row.GroupCode != model.ChannelWeComCS ||
		row.AccountID == "" || row.ConversationID == "" || row.ReceiverID != row.ConversationID || row.Direction != "outbound" ||
		hubOutboundCorrelationID(row.Extra) == "" || checkWindow == nil {
		return ErrPlatformAccountIdentity
	}
	lockKey := fnv.New64a()
	_, _ = fmt.Fprintf(lockKey, "wecomcs:reply:%d:%s:%s", tenantID, row.AccountID, row.ConversationID)
	reservation := uuid.NewString()
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dbutil.AcquireAdvisoryXactLock(ctx, tx, int64(lockKey.Sum64()), 5*time.Second); err != nil {
			return err
		}
		messages := NewMessageHubRepositoryWithDB(tx)
		scope := messages.inMessageAccount(ctx, model.ChannelWeComCS, row.AccountID).db
		var current model.MessageHub
		if err := scope.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND conversation_id = ? AND receiver_id = ? AND direction = 'outbound'", row.ID, row.ConversationID, row.ReceiverID).
			First(&current).Error; err != nil {
			return err
		}
		if current.Status != "pending" || current.Extra[WeComCSReplyReservation] != nil || current.RecalledAt != nil || current.PlatformMsgID != "" ||
			hubOutboundCorrelationID(current.Extra) != hubOutboundCorrelationID(row.Extra) || current.Content != row.Content {
			return ErrWeComCSReplyClaimed
		}
		latest, err := messages.GetLastInboundInScope(ctx, model.ChannelWeComCS, row.AccountID, row.ConversationID)
		if err != nil {
			return err
		}
		count, err := messages.CountWeComCSRepliesSince(ctx, row.AccountID, row.ConversationID, latest.SentAt)
		if err != nil {
			return err
		}
		if err := checkWindow(latest, count); err != nil {
			return err
		}
		current.Extra[WeComCSReplyReservation] = reservation
		updated := scope.Model(&model.MessageHub{}).Where("id = ?", current.ID).
			Updates(map[string]any{"extra": current.Extra, "sent_at": time.Now()})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrWeComCSReplyClaimed
		}
		return nil
	})
	if err == nil {
		row.Extra[WeComCSReplyReservation] = reservation
	}
	return err
}

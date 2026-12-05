package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func (r *MessageHubRepository) CreateWithInboxTx(

	ctx context.Context,

	hub *model.MessageHub,

	inboxRepo *InboxConversationRepository,

	input UpsertFromMessageInput,

) error {
	if r == nil || r.db == nil {
		return nil
	}
	if inboxRepo == nil {
		return r.Create(ctx, hub)
	}

	if hub.MsgID != "" {
		if _, err := r.GetByMessageIdentity(ctx, hub); err == nil {
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(hub).Error; err != nil {
			return err
		}
		input.LastMessageID = hub.ID
		return inboxRepo.UpsertFromMessageTx(ctx, tx, input)
	})
	return r.ResolveMessageCreateError(ctx, hub, err)
}

func (r *MessageHubRepository) MarkReadByID(ctx context.Context, id uint) error {
	now := time.Now()
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", id).
		Updates(map[string]any{
			"is_read": true,
			"read_at": now,
		}).Error
}

func (r *MessageHubRepository) UpdateMsgID(ctx context.Context, id uint, platformMsgID string) error {
	if r == nil || r.db == nil || platformMsgID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ? AND direction = ?", id, "outbound").
		Update("msg_id", platformMsgID).Error
}

func (r *MessageHubRepository) GetOutgoingByPlatformMsgID(ctx context.Context, platform, accountID, msgID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || msgID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND direction = ? AND platform_msg_id = ?",
			platform, accountID, "outbound", msgID).
		First(&existing).Error
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	err = r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND direction = ? AND msg_id = ?",
			platform, accountID, "outbound", msgID).
		First(&existing).Error
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

func (r *MessageHubRepository) GetOutgoingByPlatformMsgIDInConv(ctx context.Context, platform, accountID, conversationID, msgID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || msgID == "" || conversationID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND direction = ? AND conversation_id = ? AND platform_msg_id = ?",
			platform, accountID, "outbound", conversationID, msgID).
		First(&existing).Error
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	err = r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND direction = ? AND conversation_id = ? AND msg_id = ?",
			platform, accountID, "outbound", conversationID, msgID).
		First(&existing).Error
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

func (r *MessageHubRepository) MarkOutboundSendFailed(ctx context.Context, id uint, extra model.JSONMap) error {
	if r == nil || r.db == nil || id == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ? AND direction = ?", id, "outbound").
		Updates(map[string]any{
			"status": "send_failed",
			"extra":  extra,
		}).Error
}

func (r *MessageHubRepository) UpdateDeliveryStatus(ctx context.Context, platform, accountID, msgID, status string, failureReason string) error {
	if r == nil || r.db == nil || msgID == "" || status == "" {
		return nil
	}
	row, err := r.GetOutgoingByPlatformMsgID(ctx, platform, accountID, msgID)
	if err != nil {
		return err
	}

	if row.Status == "send_failed" && status != "failed" {
		return nil
	}
	updates := map[string]any{}
	switch status {
	case "read":
		updates["is_read"] = true
		updates["read_at"] = time.Now()
	case "failed":
		updates["status"] = "send_failed"
		if failureReason != "" {
			updates["extra"] = mergeHubExtra(row.Extra, map[string]any{"delivery_error": failureReason})
		}
	case "sent", "delivered":
		updates["status"] = status
	default:
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", row.ID).Updates(updates).Error
}

func mergeHubExtra(existing model.JSONMap, patch map[string]any) model.JSONMap {
	out := model.JSONMap{}
	for k, v := range existing {
		out[k] = v
	}
	for k, v := range patch {
		out[k] = v
	}
	return out
}

func (r *MessageHubRepository) MarkReadByIDs(ctx context.Context, ids []uint) error {
	if r == nil || r.db == nil || len(ids) == 0 {
		return nil
	}
	now := time.Now()
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).Where("id IN ?", ids).
		Updates(map[string]any{
			"is_read": true,
			"read_at": now,
		}).Error
}

func (r *MessageHubRepository) UpdateMediaURL(ctx context.Context, id uint, mediaURL string) error {
	if r == nil || r.db == nil || id == 0 || mediaURL == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).Where("id = ?", id).
		Update("media_url", mediaURL).Error
}

func (r *MessageHubRepository) UpdateMediaURLByMsgID(ctx context.Context, platform, msgID, mediaURL string) error {
	if r == nil || r.db == nil || platform == "" || msgID == "" || mediaURL == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("platform = ? AND msg_id = ?", platform, msgID).
		Update("media_url", mediaURL).Error
}

func (r *MessageHubRepository) BackfillMediaByRowKey(ctx context.Context, platform, accountID, rowKey, mediaURL string, mediaURLs []string) (found bool, err error) {
	if r == nil || r.db == nil || rowKey == "" {
		return false, nil
	}
	var hub model.MessageHub
	if err := r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND msg_id = ?", platform, accountID, rowKey).
		First(&hub).Error; err != nil {
		return false, nil
	}
	extra := hub.Extra
	if extra == nil {
		extra = model.JSONMap{}
	}
	extra["media_urls"] = mediaURLs
	fields := map[string]any{"extra": extra}
	if mediaURL != "" {
		fields["media_url"] = mediaURL
	}
	if err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", hub.ID).
		Updates(fields).Error; err != nil {
		return false, err
	}
	return true, nil
}

func (r *MessageHubRepository) BackfillMediaByRowKeyExtra(ctx context.Context, platform, accountID, rowKey, mediaURL string, extraPatch model.JSONMap) (found bool, err error) {
	if r == nil || r.db == nil || rowKey == "" {
		return false, nil
	}
	var hub model.MessageHub
	if err := r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ? AND msg_id = ?", platform, accountID, rowKey).
		First(&hub).Error; err != nil {
		return false, nil
	}
	extra := hub.Extra
	if extra == nil {
		extra = model.JSONMap{}
	}
	for k, v := range extraPatch {
		extra[k] = v
	}
	fields := map[string]any{"extra": extra}
	if mediaURL != "" {
		fields["media_url"] = mediaURL
	}
	if err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", hub.ID).
		Updates(fields).Error; err != nil {
		return false, err
	}
	return true, nil
}

func (r *MessageHubRepository) UpdateExtra(ctx context.Context, id uint, extra model.JSONMap) error {
	if r == nil || r.db == nil || id == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", id).
		Update("extra", extra).Error
}

func (r *MessageHubRepository) UpdatePlatformMsgID(ctx context.Context, id uint, platformMsgID string) error {
	if r == nil || r.db == nil || id == 0 || platformMsgID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", id).
		Update("platform_msg_id", platformMsgID).Error
}

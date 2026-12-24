package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

var errWebEmbedRepoUnavailable = errors.New("message hub repository not ready")

type WebEmbedDeliveryInput struct {
	MsgID       uint
	Extra       model.JSONMap
	SessionID   uint
	ChatSession string
	Content     string
	ContentType model.MessageType
	MediaURL    string
	SenderID    string
	SenderName  string
}

func (r *MessageHubRepository) DeliverWebEmbedOutboundTx(ctx context.Context, in WebEmbedDeliveryInput) (*model.SessionMessage, error) {
	message := &model.SessionMessage{
		SessionID:   in.ChatSession,
		Content:     in.Content,
		ContentType: in.ContentType,
		MediaURL:    in.MediaURL,
		SenderType:  "agent",
		SenderID:    in.SenderID,
		SenderName:  in.SenderName,
	}
	now := time.Now()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(message).Error; err != nil {
			return err
		}
		extra := in.Extra
		if extra == nil {
			extra = model.JSONMap{}
		}
		extra["web_embed_delivered_at"] = now.Format(time.RFC3339)
		extra["web_embed_session_id"] = in.ChatSession
		if err := tx.Model(&model.CustomerSession{}).Where("id = ?", in.SessionID).Updates(map[string]any{
			"last_message":      in.Content,
			"last_message_by":   "agent",
			"last_message_at":   now,
			"human_reply_count": gorm.Expr("human_reply_count + 1"),
		}).Error; err != nil {
			return err
		}
		return tx.Model(&model.MessageHub{}).Where("id = ?", in.MsgID).Updates(map[string]any{
			"status": "delivered",
			"extra":  extra,
		}).Error
	})
	if err != nil {
		return nil, err
	}
	return message, nil
}

func (r *SessionMessageRepository) MarkDeliveredAt(ctx context.Context, messageID uint, at time.Time) error {
	return r.db.WithContext(ctx).Model(&model.SessionMessage{}).
		Where("id = ?", messageID).Update("delivered_at", &at).Error
}

func (r *MessageHubRepository) FindDeliverableWebEmbedSession(ctx context.Context, conversationID, accountID string) (*model.CustomerSession, error) {
	if r == nil || r.db == nil {
		return nil, errWebEmbedRepoUnavailable
	}
	if conversationID == "" || accountID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var session model.CustomerSession
	err := r.db.WithContext(ctx).
		Scopes(messageHubGroupScope(string(model.PlatformWebEmbed))).Where("session_id = ? AND account_id = ?", conversationID, accountID).
		First(&session).Error
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *MessageHubRepository) UpdateHubExtra(ctx context.Context, msgID uint, extra model.JSONMap) error {
	if r == nil || r.db == nil {
		return errWebEmbedRepoUnavailable
	}
	extraJSON, err := json.Marshal(extra)
	if err != nil {
		return err
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("id = ?", msgID).Update("extra", string(extraJSON)).Error
}

func (r *MessageHubRepository) MarkSessionMessageDeliveredAt(ctx context.Context, messageID uint, at time.Time) error {
	if r == nil || r.db == nil {
		return errWebEmbedRepoUnavailable
	}
	return r.db.WithContext(ctx).Model(&model.SessionMessage{}).
		Where("id = ?", messageID).Update("delivered_at", &at).Error
}

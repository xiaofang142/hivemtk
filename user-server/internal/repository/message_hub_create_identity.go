package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func (r *MessageHubRepository) inMessageAccount(ctx context.Context, platform, accountID string) *MessageHubRepository {
	scoped := *r
	scoped.db = r.db.WithContext(ctx).
		Where("tenant_id = ? AND platform = ? AND account_id = ?", tenant.WriteTenantID(ctx), platform, accountID).
		Session(&gorm.Session{})
	return &scoped
}

func (r *MessageHubRepository) GetByEventIDInScope(ctx context.Context, platform, accountID, conversationID, msgID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || msgID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.inMessageAccount(ctx, platform, accountID).db.
		Where("conversation_id = ? AND msg_id = ?", conversationID, msgID).First(&existing).Error
	return &existing, err
}

func (r *MessageHubRepository) GetByContentHashInAccount(ctx context.Context, platform, accountID, hash, conversationID string, since time.Time) (*model.MessageHub, error) {
	return r.inMessageAccount(ctx, platform, accountID).GetByContentHash(ctx, hash, conversationID, since)
}

func (r *MessageHubRepository) GetByContentInAccount(ctx context.Context, platform, accountID, content, conversationID string, since time.Time) (*model.MessageHub, error) {
	return r.inMessageAccount(ctx, platform, accountID).GetByPlatformContent(ctx, platform, content, conversationID, since)
}

func (r *MessageHubRepository) GetByNormalizedContentInAccount(ctx context.Context, platform, accountID, content, conversationID string, since time.Time) (*model.MessageHub, error) {
	return r.inMessageAccount(ctx, platform, accountID).GetByPlatformContentNormalized(ctx, platform, content, conversationID, since)
}

func (r *MessageHubRepository) GetByMessageIdentity(ctx context.Context, message *model.MessageHub) (*model.MessageHub, error) {
	if r == nil || r.db == nil || message == nil || message.MsgID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var existing model.MessageHub
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND direction = ? AND msg_id = ?",
			tenant.WriteTenantID(ctx), message.Platform, message.AccountID, message.ConversationID, message.Direction, message.MsgID).
		First(&existing).Error
	if err != nil {
		return nil, err
	}
	return &existing, nil
}

func (r *MessageHubRepository) ResolveMessageCreateError(ctx context.Context, message *model.MessageHub, createErr error) error {
	if !isDuplicateKeyErr(createErr) {
		return createErr
	}
	if _, err := r.GetByMessageIdentity(ctx, message); err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return errors.Join(createErr, err)
	}
	return createErr
}

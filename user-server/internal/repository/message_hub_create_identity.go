package repository

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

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

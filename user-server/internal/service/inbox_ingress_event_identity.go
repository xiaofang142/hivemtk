package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
)

func (s *InboxIngressService) findIngressEvent(ctx context.Context, event *model.MessageEvent, msgID string) (*model.MessageHub, error) {
	existing, err := s.hubRepo.GetByEventIDInScope(ctx, event.GroupCode, resolveAccountID(event), event.ConversationID, msgID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return existing, err
}

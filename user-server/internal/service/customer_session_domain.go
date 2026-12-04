package service

import (
	"context"
	"hivemtk-user/internal/model"
)

func (s *CustomerSessionService) GetSessionsByStatusStr(ctx context.Context, statusStr string, page, pageSize int) ([]*model.CustomerSession, int64, error) {
	return s.GetSessions(ctx, model.SessionStatus(statusStr), page, pageSize)
}

func (s *CustomerSessionService) UpdateSessionStatusByStr(ctx context.Context, sessionID uint, statusStr string) error {
	return s.UpdateSessionStatus(ctx, sessionID, model.SessionStatus(statusStr))
}

func (s *CustomerSessionService) CloseSessionByID(ctx context.Context, sessionID uint) error {
	return s.UpdateSessionStatus(ctx, sessionID, model.SessionStatusClosed)
}

package service

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

func (s *Service) recoverLeadMessages(ctx context.Context, afterHubID, throughHubID uint, limit int) (uint, error) {
	if s == nil || s.cycleRepo == nil || !tenant.IsSystemScope(ctx) || limit < 1 || limit > 1000 {
		return afterHubID, repository.ErrLeadAnalysisIdentity
	}
	rows, err := s.cycleRepo.RecoveryPage(ctx, afterHubID, throughHubID, limit)
	if err != nil {
		return afterHubID, err
	}
	cursor := afterHubID
	for _, hub := range rows {
		if err := ctx.Err(); err != nil {
			return cursor, err
		}
		select {
		case s.queue <- &model.MessageHub{ID: hub.ID}:
			cursor = hub.ID
		default:
			return cursor, nil
		}
	}
	if len(rows) < limit || cursor >= throughHubID {
		return 0, nil
	}
	return cursor, nil
}

func (s *Service) recoverLeadLoop(ctx context.Context) {
	defer s.wg.Done()
	if s.cycleRepo == nil {
		return
	}
	system := tenant.WithSystemScope(ctx)
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var cursor, ceiling uint
	for {
		if ctx.Err() != nil {
			return
		}
		var err error
		if ceiling == 0 {
			ceiling, err = s.cycleRepo.RecoveryCeiling(system)
		}
		if err == nil && ceiling != 0 {
			cursor, err = s.recoverLeadMessages(system, cursor, ceiling, 256)
			if err == nil && cursor == 0 {
				ceiling = 0
			}
		}
		if err != nil && ctx.Err() == nil {
			logger.Warnf("[lead-mining] 持久恢复扫描失败: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

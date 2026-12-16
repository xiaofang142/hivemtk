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
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var cursor, ceiling uint
	var lastExpire time.Time
	for {
		if ctx.Err() != nil {
			return
		}
		var err error
		if now := time.Now(); lastExpire.IsZero() || now.Sub(lastExpire) >= time.Minute {
			lastExpire = now
			if expired, expireErr := s.cycleRepo.ExpireStalePendingReceipts(system, now.Add(-InboxAnalysisWindow)); expireErr != nil {
				logger.Warnf("[lead-mining] 过期 pending 分析收据回收失败: %v", expireErr)
			} else if expired > 0 {
				logger.Infof("[lead-mining] 已关闭超过分析窗口的 pending 收据 %d 条", expired)
			}
		}
		// 每轮先补最新，再回填存量：
		// 内存队列满时 Enqueue 会丢新消息，若恢复扫描只从最老积压往前推，
		// 新消息会被老积压无限期饿死（线上实测 3081 条积压时，
		// 新发的抖音消息始终拿不到分析收据，AI 回复有了但线索永远不产出）。
		// 用 enqueueFresh 而不是直接塞 channel：满队列时它会挤掉最老一条，
		// 保证「刚发生的事情」一定能被看见；存量仍由下面的分页扫描慢慢消化。
		if latest, lerr := s.cycleRepo.RecoveryLatest(system, 64); lerr == nil {
			for _, hub := range latest {
				s.enqueueFresh(&model.MessageHub{ID: hub.ID, TenantID: hub.TenantID})
			}
		} else if err == nil {
			err = lerr
		}
		if due, derr := s.cycleRepo.RecoveryDue(system, 128); derr == nil {
			for _, hub := range due {
				s.enqueueFresh(&model.MessageHub{ID: hub.ID, TenantID: hub.TenantID})
			}
		} else if err == nil {
			err = derr
		}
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

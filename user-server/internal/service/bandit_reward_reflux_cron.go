package service

import (
	"context"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	feedbackloop "hivemtk-user/internal/service/feedback_loop"
)

func (c *FeedbackLoopCron) runBanditRewardReflux(ctx context.Context) {
	defer c.wg.Done()
	cursors := make(map[uint]time.Time)
	for {
		select {
		case <-c.stopCh:
			return
		case <-time.After(time.Hour):
		}
		now := time.Now()
		runTenant := func(tctx context.Context, tenantID uint) {
			if c.components == nil || c.components.Bandit == nil || !repository.DBReady() {
				return
			}
			since, ok := cursors[tenantID]
			if !ok {
				since = now.Add(-time.Hour)
			}
			wctx, cancel := context.WithTimeout(tctx, utils.CronShortTimeout)
			stats, err := feedbackloop.NewBanditRewardRefluxDefault(c.components.Bandit).RefluxOnce(wctx, since, now)
			cancel()
			if err != nil {
				logger.Ctx(tctx).Error().Err(err).Msg("[cron] bandit reward reflux failed")
				return
			}
			cursors[tenantID] = now
			logger.Ctx(tctx).Info().
				Int("scanned", stats.Scanned).
				Int("refluxed", stats.Refluxed).
				Int("skipped", stats.Skipped).
				Int("duped", stats.Duped).
				Int("failed", stats.Failed).
				Msg("[cron] bandit reward reflux done")
		}
		if tenant.IsMultiTenant() {
			_, _ = tenant.Fanout(ctx, nil, func(tctx context.Context, tenantID uint) (int64, error) {
				runTenant(tctx, tenantID)
				return 0, nil
			})
			continue
		}
		runTenant(ctx, 0)
	}
}

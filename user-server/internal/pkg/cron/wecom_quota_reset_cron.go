package cron

import (
	"context"
	"fmt"
	"hivemtk-user/internal/pkg/tenant"
	"runtime/debug"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/service"
)

// WeComQuotaResetCron 企微账号日配额每日重置定时任务。
type WeComQuotaResetCron struct {
	svc *service.AdapterAccountHealthService

	executeFn func(ctx context.Context) (int64, error)

	stop      chan struct{}
	stopOnce  sync.Once
	wg        sync.WaitGroup
	startOnce sync.Once
}

// NewWeComQuotaResetCron 构造（svc 为 nil 时回退全局实例）
func NewWeComQuotaResetCron(svc *service.AdapterAccountHealthService) *WeComQuotaResetCron {
	if svc == nil {
		svc = service.GetAdapterAccountHealthService()
	}
	return &WeComQuotaResetCron{svc: svc, stop: make(chan struct{})}
}

// Start 启动每日调度（幂等：重复调用仅启动一次）
func (c *WeComQuotaResetCron) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		c.wg.Add(1)
		go c.loop(ctx)
		logger.Info("[WeComQuotaResetCron] 已启动（每日 00:05 CST 全量重置企微日配额）")
	})
}

// Stop 停止（幂等：重复或并发调用安全返回）
func (c *WeComQuotaResetCron) Stop(_ context.Context) {
	// 审计 F-S002-17：check-then-close 在并发 Stop 下会 double close 直接 panic。
	c.stopOnce.Do(func() { close(c.stop) })
	c.wg.Wait()
	logger.Info("[WeComQuotaResetCron] 已停止")
}

func (c *WeComQuotaResetCron) loop(ctx context.Context) {
	defer c.wg.Done()
	for {
		next := nextDailyTick(time.Now(), 0, 5, cronLocation)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-c.stop:
			timer.Stop()
			return
		case <-timer.C:
			n, err := c.runOnce(ctx)
			if err != nil {
				logger.Ctx(ctx).Error().Err(err).Int64("reset", n).
					Msg("[WeComQuotaResetCron] 日配额全量重置失败")
			} else {
				logger.Ctx(ctx).Info().Int64("reset", n).
					Msg("[WeComQuotaResetCron] 日配额全量重置完成")
			}
		}
	}
}

func (c *WeComQuotaResetCron) runOnce(ctx context.Context) (n int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[WeComQuotaResetCron] panic: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("日配额重置 panic: %v", r)
		}
	}()
	fn := c.executeFn
	if fn == nil {
		// 日配额重置按租户扇出
		fn = func(ctx context.Context) (int64, error) {
			return tenant.Fanout(ctx, nil, func(ctx context.Context, _ uint) (int64, error) {
				return c.svc.ResetAllDailyQuotas(ctx)
			})
		}
	}
	return fn(ctx)
}

func nextDailyTick(now time.Time, hour, minute int, loc *time.Location) time.Time {
	n := now.In(loc)
	next := time.Date(n.Year(), n.Month(), n.Day(), hour, minute, 0, 0, loc)
	if !next.After(n) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

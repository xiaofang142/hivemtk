package trace_learning

import (
	"context"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

type Cron struct {
	svc    *Service
	ticker *time.Ticker
	stop   chan struct{}
}

func NewCron(svc *Service) *Cron {
	return &Cron{svc: svc, stop: make(chan struct{})}
}

func (c *Cron) Start(ctx context.Context) {
	c.ticker = time.NewTicker(1 * time.Hour)

	utils.SafeGo(ctx, "trace_learning.cron", func(ctx context.Context) {
		select {
		case <-time.After(5 * time.Minute):
		case <-c.stop:
			return
		}
		for {
			select {
			case <-c.stop:
				return
			case <-c.ticker.C:
				if tenant.IsMultiTenant() {
					_, _ = tenant.Fanout(ctx, nil, func(ctx context.Context, _ uint) (int64, error) {
						c.runBatchTenant(ctx)
						return 0, nil
					})
				} else {
					c.runBatchTenant(ctx)
				}
			}
		}
	})
}

func (c *Cron) runBatchTenant(ctx context.Context) {
	res, err := c.svc.RunBatch(ctx, 0, 0, false)
	if err != nil {
		logger.Warnf("[trace_learning] cron 批量评估失败: %v", err)
		return
	}
	n := 0
	if res != nil {
		n = res.Processed
	}
	logger.Infof("[trace_learning] cron 批量评估完成 processed=%d", n)
}

func (c *Cron) Stop(ctx context.Context) {
	if c.ticker != nil {
		c.ticker.Stop()
	}
	select {
	case <-c.stop:
	default:
		close(c.stop)
	}
}

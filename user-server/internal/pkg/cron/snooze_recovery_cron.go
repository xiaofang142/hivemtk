package cron

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

// SnoozeRecoveryCron 会话暂缓到期恢复定时任务
type SnoozeRecoveryCron struct {
	interval  time.Duration
	executeFn func(ctx context.Context) (int64, error)

	stop      chan struct{}
	stopOnce  sync.Once
	wg        sync.WaitGroup
	startOnce sync.Once
}

// NewSnoozeRecoveryCron 构造（executeFn 由装配处注入：service 层 RecoverSnoozed）
func NewSnoozeRecoveryCron(executeFn func(ctx context.Context) (int64, error)) *SnoozeRecoveryCron {
	return &SnoozeRecoveryCron{interval: 5 * time.Minute, executeFn: executeFn, stop: make(chan struct{})}
}

// Start 幂等启动
func (c *SnoozeRecoveryCron) Start() {
	c.startOnce.Do(func() {
		c.wg.Add(1)
		// 用 SafeGo 收口：裸 go 站点会被 bare-go / naked-goroutine 两道门拦住，
		// 且这里需要在 goroutine 边界兜底 recover（runOnce 内还有逐轮 recover）。
		utils.SafeGo(context.Background(), "cron.snooze_recovery", func(_ context.Context) {
			defer c.wg.Done()
			ticker := time.NewTicker(c.interval)
			defer ticker.Stop()
			for {
				select {
				case <-c.stop:
					return
				case <-ticker.C:
					n, err := c.runOnce(context.Background())
					if err != nil {
						logger.Warnf("[SnoozeCron] 到期恢复失败: %v", err)
						continue
					}
					if n > 0 {
						logger.Infof("[SnoozeCron] 已恢复 %d 个暂缓会话", n)
					}
				}
			}
		})
	})
}

// runOnce 执行一次恢复任务，并把 panic 隔离在**本轮**内。
//
// 审计 F-S002-01：原来的 recover 挂在 goroutine 外层，panic 会展开整个 for 循环 ——
// 进程还在、日志只留一行，而这个 ticker 已经永久死了（四个生产装配点共用本类型）。
// 隔离粒度改成"每 tick 一次"：本轮失败下一轮照常，与 WeComQuotaResetCron 同形。
func (c *SnoozeRecoveryCron) runOnce(ctx context.Context) (n int64, err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[SnoozeCron] panic 隔离: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("暂缓恢复 panic: %v", r)
		}
	}()
	if c.executeFn == nil {
		return 0, fmt.Errorf("executeFn 未注入")
	}
	return c.executeFn(ctx)
}

// Stop 停止（幂等；并发调用安全）
func (c *SnoozeRecoveryCron) Stop() {
	// 审计 F-S002-17：check-then-close 在并发 Stop 下会 double close 直接 panic。
	c.stopOnce.Do(func() { close(c.stop) })
	c.wg.Wait()
}

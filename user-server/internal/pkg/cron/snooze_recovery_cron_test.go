// snooze_recovery_cron_test.go 覆盖 S002 审计的三条并发/时区缺陷：
//   - F-S002-01：单次 panic 不得让 ticker 永久死亡；
//   - F-S002-17：并发 Stop 不得 double close panic；
//   - F-S002-10：cron spec 必须按显式 Asia/Shanghai(+8) 解释。
package cron

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robfig/cron/v3"
)

// TestSnoozeRecoveryCronSurvivesPanicTick 审计 F-S002-01 的回归腿：
// 第 1 轮 panic、第 2 轮正常返回 ⇒ 第 2 轮必须真的跑到。
// 修复前 recover 在 for 外层，panic 之后 goroutine 直接结束，本腿会等到超时。
func TestSnoozeRecoveryCronSurvivesPanicTick(t *testing.T) {
	var calls int32
	c := &SnoozeRecoveryCron{
		interval: 10 * time.Millisecond,
		executeFn: func(context.Context) (int64, error) {
			if atomic.AddInt32(&calls, 1) == 1 {
				panic("synthetic tick panic")
			}
			return 1, nil
		},
		stop: make(chan struct{}),
	}
	c.Start()
	defer c.Stop()

	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(&calls) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&calls); got < 2 {
		t.Fatalf("panic 之后 ticker 不再运行：executeFn 只执行 %d 次（期望 ≥2）", got)
	}
}

// TestSnoozeRecoveryCronStopConcurrent 审计 F-S002-17：并发 Stop 不得 panic。
func TestSnoozeRecoveryCronStopConcurrent(t *testing.T) {
	c := &SnoozeRecoveryCron{
		interval:  time.Hour,
		executeFn: func(context.Context) (int64, error) { return 0, nil },
		stop:      make(chan struct{}),
	}
	c.Start()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Stop()
		}()
	}
	wg.Wait()
}

// TestWeComQuotaResetCronStopConcurrent 审计 F-S002-17（同形缺陷的第二处）。
func TestWeComQuotaResetCronStopConcurrent(t *testing.T) {
	c := &WeComQuotaResetCron{
		executeFn: func(context.Context) (int64, error) { return 0, nil },
		stop:      make(chan struct{}),
	}
	c.Start(context.Background())

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Stop(context.Background())
		}()
	}
	wg.Wait()
}

// TestCronSchedulesUseExplicitLocation 审计 F-S002-10：调度器时区必须钉死，
// 且 `0 30 3 * * *` 在 UTC 宿主上解析出的下一次运行时刻必须是 03:30 CST
// （= 前一日 19:30 UTC），不是 03:30 UTC。
func TestCronSchedulesUseExplicitLocation(t *testing.T) {
	tm := GetTaskManager()
	if got, want := tm.cron.Location().String(), cronLocation.String(); got != want {
		t.Fatalf("cron 调度器时区 = %q，期望 %q（未设置 WithLocation 时会跟随 time.Local，容器里通常是 UTC）", got, want)
	}

	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	sched, err := parser.Parse("0 30 3 * * *")
	if err != nil {
		t.Fatalf("解析 cron spec 失败: %v", err)
	}
	// 基准取「调度时区的 00:00」：若取 00:00 UTC，换算到 CST 是 08:00，
	// 下一次 03:30 自然落到次日，会把正确实现判红。
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, cronLocation)
	next := sched.Next(base)
	want := time.Date(2026, 1, 1, 3, 30, 0, 0, cronLocation)
	if !next.Equal(want) {
		t.Fatalf("下一次运行 = %v（%v），期望 %v（03:30 CST）", next, next.Location(), want)
	}
	if got := next.UTC(); !got.Equal(time.Date(2025, 12, 31, 19, 30, 0, 0, time.UTC)) {
		t.Fatalf("03:30 CST 应等于前一日 19:30 UTC，实际 = %v", got)
	}
}

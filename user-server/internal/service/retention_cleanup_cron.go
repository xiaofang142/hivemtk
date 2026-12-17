package service

import (
	"context"
	"runtime/debug"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type RetentionCleanupTask struct {
	cleaner      *RetentionCleaner
	initialDelay time.Duration
	runInterval  time.Duration
	stopContext  context.Context
	cancelStop   context.CancelFunc
	stopCh       chan struct{}
	stopOnce     sync.Once
	wg           sync.WaitGroup
}

func NewRetentionCleanupTask(cleaner *RetentionCleaner) *RetentionCleanupTask {
	stopContext, cancelStop := context.WithCancel(context.Background())
	return &RetentionCleanupTask{
		cleaner:      cleaner,
		initialDelay: 2 * time.Minute,
		runInterval:  time.Hour,
		stopContext:  stopContext,
		cancelStop:   cancelStop,
		stopCh:       make(chan struct{}),
	}
}

func (t *RetentionCleanupTask) RunOnce(ctx context.Context) []RetentionTableResult {
	if t == nil || t.cleaner == nil {
		return nil
	}
	runContext, cancelRun := context.WithCancel(ctx)
	detachStop := context.AfterFunc(t.stopContext, cancelRun)
	defer detachStop()
	defer cancelRun()
	if t.stopContext.Err() != nil {
		cancelRun()
	}
	return t.cleaner.RunOnce(runContext)
}

func (t *RetentionCleanupTask) Start(ctx context.Context) {
	if t == nil || t.cleaner == nil {
		return
	}
	t.wg.Add(1)
	utils.SafeGo(ctx, "retention_cleanup_cron.run", t.run)
}

func (t *RetentionCleanupTask) run(ctx context.Context) {
	defer t.wg.Done()
	delay := t.initialDelay
	if delay < 0 {
		delay = 0
	}
	interval := t.runInterval
	if interval <= 0 {
		interval = time.Hour
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.stopCh:
			return
		case <-timer.C:
			t.trigger(ctx)
		}
		if ctx.Err() != nil || t.stopContext.Err() != nil {
			return
		}
		timer.Reset(interval)
	}
}

func (t *RetentionCleanupTask) trigger(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			logger.Errorf("[retention_cleanup_cron] panic: %v\n%s", r, debug.Stack())
		}
	}()
	results := t.RunOnce(ctx)
	for _, r := range results {
		if r.Err != nil {
			logger.Errorf("[retention_cleanup_cron] %s failed: deleted=%d err=%v", r.Table, r.Deleted, r.Err)
		} else if r.Skipped != "" {
			logger.Warnf("[retention_cleanup_cron] %s skipped: %s", r.Table, r.Skipped)
		}
	}
}

func (t *RetentionCleanupTask) Stop(ctx context.Context) {
	if t == nil {
		return
	}
	t.stopOnce.Do(func() {
		t.cancelStop()
		close(t.stopCh)
	})
	done := make(chan struct{})
	utils.SafeGo(ctx, "retention_cleanup_cron.stop_wait", func(_ context.Context) {
		t.wg.Wait()
		close(done)
	})
	select {
	case <-done:
	case <-ctx.Done():
	}
}

var retentionCleanupCron *RetentionCleanupTask

func init() {
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepo(), retentionTableSpecs())
	retentionCleanupCron = NewRetentionCleanupTask(cleaner)
	retentionCleanupCron.Start(context.Background())
}

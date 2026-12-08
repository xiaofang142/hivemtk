package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
)

const (
	visitorIngressOutboxMaxAttempts   = 12
	visitorIngressOutboxInitialDelay  = time.Minute
	visitorIngressOutboxRetryBase     = 30 * time.Second
	visitorIngressOutboxRetryCap      = 30 * time.Minute
	visitorIngressOutboxClaimLease    = 2 * time.Minute
	visitorIngressOutboxBatchSize     = 20
	visitorIngressOutboxInterval      = 15 * time.Second
	visitorIngressOutboxReplayTimeout = 30 * time.Second
)

type VisitorIngressOutboxRecorder interface {
	Enqueue(ctx context.Context, event *model.MessageEvent, maxAttempts int, nextAttemptAt time.Time) error
	MarkDeliveredByEventID(ctx context.Context, eventID string, now time.Time) error
}

type VisitorIngressOutboxStore interface {
	VisitorIngressOutboxRecorder
	ReclaimExpired(ctx context.Context, now time.Time) (int64, error)
	ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.VisitorIngressOutbox, error)
	MarkDelivered(ctx context.Context, row *model.VisitorIngressOutbox, now time.Time) error
	ScheduleRetry(ctx context.Context, row *model.VisitorIngressOutbox, nextAttemptAt time.Time, lastError string) error
}

type VisitorIngressOutboxReplayer func(context.Context, *model.MessageEvent) error

func InboxIngressReplayer(ingress *InboxIngressService) VisitorIngressOutboxReplayer {
	return func(ctx context.Context, event *model.MessageEvent) error {
		_, err := ingress.HandleIngressMessage(ctx, event)
		return err
	}
}

type VisitorIngressOutboxWorker struct {
	store     VisitorIngressOutboxStore
	replay    VisitorIngressOutboxReplayer
	execution sync.Mutex
	lifecycle sync.Mutex
	started   bool
	stopped   bool
	cancel    context.CancelFunc
	done      chan struct{}
}

func NewVisitorIngressOutboxWorker(store VisitorIngressOutboxStore, replay VisitorIngressOutboxReplayer) *VisitorIngressOutboxWorker {
	return &VisitorIngressOutboxWorker{store: store, replay: replay}
}

func visitorIngressOutboxBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := visitorIngressOutboxRetryBase << (attempt - 1)
	if delay <= 0 || delay > visitorIngressOutboxRetryCap {
		return visitorIngressOutboxRetryCap
	}
	return delay
}

func (w *VisitorIngressOutboxWorker) RunTenant(ctx context.Context) (int64, error) {
	if w == nil || w.store == nil || w.replay == nil || ctx == nil {
		return 0, errors.New("visitor ingress outbox worker dependencies unavailable")
	}
	w.lifecycle.Lock()
	stopped := w.stopped
	w.lifecycle.Unlock()
	if stopped {
		return 0, errors.New("visitor ingress outbox worker instance stopped")
	}
	if !w.execution.TryLock() {
		return 0, nil
	}
	defer w.execution.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := time.Now()
	if _, err := w.store.ReclaimExpired(ctx, now); err != nil {
		logger.Warnf("[VisitorIngress] 过期认领回收失败：%v", err)
	}
	rows, err := w.store.ClaimDue(ctx, now, visitorIngressOutboxClaimLease, visitorIngressOutboxBatchSize)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	var delivered int64
	for i := range rows {
		if err := w.deliver(ctx, &rows[i]); err != nil {
			logger.Warnf("[VisitorIngress] 入站重试未完成 event=%s attempts=%d/%d: %v", rows[i].EventID, rows[i].Attempts, rows[i].MaxAttempts, err)
			continue
		}
		delivered++
	}
	return delivered, nil
}

func (w *VisitorIngressOutboxWorker) deliver(ctx context.Context, row *model.VisitorIngressOutbox) error {
	var event model.MessageEvent
	if err := json.Unmarshal([]byte(row.EventJSON), &event); err != nil {
		return w.scheduleRetry(ctx, row, fmt.Errorf("事件载荷解析失败: %w", err))
	}
	replayCtx, cancel := context.WithTimeout(ctx, visitorIngressOutboxReplayTimeout)
	err := w.replaySafely(WithChannelOwnedAITrigger(replayCtx), &event)
	cancel()
	if err != nil {
		return w.scheduleRetry(ctx, row, err)
	}
	return w.store.MarkDelivered(ctx, row, time.Now())
}

func (w *VisitorIngressOutboxWorker) scheduleRetry(ctx context.Context, row *model.VisitorIngressOutbox, cause error) error {
	nextAttemptAt := time.Now().Add(visitorIngressOutboxBackoff(row.Attempts))
	if err := w.store.ScheduleRetry(ctx, row, nextAttemptAt, cause.Error()); err != nil {
		return fmt.Errorf("记录重试失败: %w", err)
	}
	return cause
}

func (w *VisitorIngressOutboxWorker) replaySafely(ctx context.Context, event *model.MessageEvent) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("入站重放 panic: %v", r)
		}
	}()
	return w.replay(ctx, event)
}

func (w *VisitorIngressOutboxWorker) Start(parent context.Context) error {
	if w == nil || w.store == nil || w.replay == nil || parent == nil {
		return errors.New("visitor ingress outbox worker lifecycle requires dependencies and context")
	}
	w.lifecycle.Lock()
	defer w.lifecycle.Unlock()
	if w.started || w.stopped {
		return errors.New("visitor ingress outbox worker instance already started or stopped")
	}
	ctx, cancel := context.WithCancel(parent)
	w.cancel, w.done, w.started = cancel, make(chan struct{}), true
	utils.SafeGo(ctx, "visitor-ingress-outbox", func(ctx context.Context) {
		defer close(w.done)
		ticker := time.NewTicker(visitorIngressOutboxInterval)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			if _, err := tenant.Fanout(ctx, nil, func(tenantCtx context.Context, _ uint) (int64, error) {
				return w.RunTenant(tenantCtx)
			}); err != nil && ctx.Err() == nil {
				logger.Ctx(ctx).Warn().Msg("visitor ingress outbox pass failed; persisted events retained")
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return nil
}

func (w *VisitorIngressOutboxWorker) Stop(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("visitor ingress outbox worker stop context unavailable")
	}
	w.lifecycle.Lock()
	w.stopped = true
	cancel, done := w.cancel, w.done
	w.lifecycle.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

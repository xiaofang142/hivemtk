package service

import (
	"context"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

type DialogueEvalCron struct {
	svc *DialogueEvalService

	runFn func(ctx context.Context) error

	stop      chan struct{}
	wg        sync.WaitGroup
	startOnce sync.Once
}

func NewDialogueEvalCron() *DialogueEvalCron {
	c := &DialogueEvalCron{
		svc:  NewDialogueEvalService(GlobalBadCaseService()),
		stop: make(chan struct{}),
	}
	c.runFn = c.runOnce
	return c
}

func (c *DialogueEvalCron) runOnce(ctx context.Context) error {
	_, err := tenant.Fanout(ctx, nil, func(ctx context.Context, _ uint) (int64, error) {
		runs, err := c.svc.RunGoldEvaluation(ctx, "dialogue_gold_"+time.Now().Format("20060102"), 20)
		if err != nil {
			return 0, err
		}
		persisted, selfcheck := 0, 0
		for _, r := range runs {
			if r == nil {
				continue
			}
			if r.Ephemeral || r.Mode == model.DialogueEvalModeSelfCheck {
				selfcheck++
				continue
			}
			persisted++
		}
		logger.Ctx(ctx).Info().
			Int("persisted_runs", persisted).
			Int("selfcheck_markers", selfcheck).
			Msg("[dialogue_eval_cron] 本轮完成（selfcheck 表示没有候选、未产生评测分）")
		return int64(persisted), nil
	})
	return err
}

func (c *DialogueEvalCron) Start(ctx context.Context) {
	c.startOnce.Do(func() {
		c.wg.Add(1)
		go c.loop(ctx)
	})
}

func (c *DialogueEvalCron) Stop(_ context.Context) {
	select {
	case <-c.stop:
	default:
		close(c.stop)
	}
	c.wg.Wait()
}

func (c *DialogueEvalCron) loop(_ context.Context) {
	defer c.wg.Done()
	for {
		next := nextRagEvalRun(3, 55)
		select {
		case <-c.stop:
			return
		case <-time.After(time.Until(next)):
		}
		if !AllowWorker(context.Background(), "dialogue_eval") {
			logger.Info("[dialogue_eval_cron] aiagent 模块无任何租户开通，跳过本轮对话评测")
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		if err := c.runFn(ctx); err != nil {
			logger.Ctx(ctx).Error().Err(err).Msg("[dialogue_eval_cron] daily dialogue evaluation failed")
		} else {
			logger.Ctx(ctx).Info().Msg("[dialogue_eval_cron] daily dialogue evaluation done")
		}
		cancel()
	}
}

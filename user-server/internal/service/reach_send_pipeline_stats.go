package service

import (
	"context"
	"sync"
)

type SendPipelineStats struct {
	TotalSends          int64
	SuccessSends        int64
	FailedSends         int64
	RateLimited         int64
	DoNotContactSkipped int64
	QuietHoursDeferred  int64
	FallbackUsed        int64
	TotalRetries        int64
	TotalCost           float64
}

type countedSendPipeline struct {
	inner SendPipeline
	stats SendPipelineStats
	mu    sync.RWMutex
}

func NewCountedSendPipeline(inner SendPipeline) SendPipeline {
	return &countedSendPipeline{inner: inner}
}

func (p *countedSendPipeline) Send(ctx context.Context, req *ReachSendRequest) *SendResponse {
	resp := p.inner.Send(ctx, req)
	p.mu.Lock()
	p.stats.TotalSends++
	if resp.Success {
		p.stats.SuccessSends++
	} else {
		p.stats.FailedSends++
	}
	if resp.FallbackUsed {
		p.stats.FallbackUsed++
	}
	if resp.Deferred {
		p.stats.QuietHoursDeferred++
	}
	p.stats.TotalRetries += int64(resp.RetryCount)
	for _, step := range resp.StepResults {
		if !step.Success {
			switch step.Step {
			case SendStepRateLimit:
				p.stats.RateLimited++
			case SendStepPermission:

				if step.Error == ErrSendDoNotContact.Error() {
					p.stats.DoNotContactSkipped++
				}
			}
		}
	}
	p.mu.Unlock()
	return resp
}

func (p *countedSendPipeline) Stats(ctx context.Context) SendPipelineStats {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.stats
}

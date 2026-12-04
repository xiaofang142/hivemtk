package service

import (
	"context"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type OutboundReclaimTask struct {
	repo         *repository.MessageHubRepository
	claimTimeout time.Duration
	staleAfter   time.Duration
	authorizer   BridgeCapabilityAuthorizer
}

const OutboundStaleAfterDefault = 7 * 24 * time.Hour

func NewOutboundReclaimTask(repo *repository.MessageHubRepository, authorizers ...BridgeCapabilityAuthorizer) *OutboundReclaimTask {
	t := &OutboundReclaimTask{
		repo:         repo,
		claimTimeout: InboxOutboundClaimTimeout,
		staleAfter:   OutboundStaleAfterDefault,
	}
	if len(authorizers) == 1 {
		t.authorizer = authorizers[0]
	}
	return t
}

func (t *OutboundReclaimTask) RunOnce(ctx context.Context) (reclaimed, exhausted, aged int64, err error) {
	if t == nil || t.repo == nil {
		return 0, 0, 0, nil
	}
	return NewOutboundDeliveryService(t.repo, t.authorizer).ReclaimOutbound(ctx, t.claimTimeout, t.staleAfter)
}

var outboundReclaimDisabledOnce sync.Once

func ReportOutboundReclaimDisabled() {
	outboundReclaimDisabledOnce.Do(func() {
		logger.GetLogger().Warn().Str("reason_code", "outbound_reclaim_evidence_source_missing").
			Msg("[OutboundReclaim] automatic reclaim disabled")
	})
}

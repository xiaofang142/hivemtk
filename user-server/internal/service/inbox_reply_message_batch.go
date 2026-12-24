package service

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type replyMessageBatchClaimContextKey struct{}

type replyMessageBatchClaim struct {
	repository     repository.ReplyMessageBatchRepository
	identity       repository.ReplyMessageBatchIdentity
	batch          *model.ReplyMessageBatch
	timeoutFlushed bool
	consumed       atomic.Bool
	released       atomic.Bool
}

func (s *InboxIngressService) replyMessageBatchIdentity(ctx context.Context, event *model.MessageEvent) (repository.ReplyMessageBatchIdentity, AccountMessageDecision, error) {
	if s == nil || event == nil || s.replyMessageBatches == nil {
		return repository.ReplyMessageBatchIdentity{}, AccountMessageDecision{}, nil
	}
	accountID := strings.TrimSpace(resolveAccountID(event))
	policyScope := messagePolicyScope(event.GroupCode, accountID, event.IsGroup, event.Extra)
	gate := NewAccountMessageGate()
	if s.autoReplySvc != nil && s.autoReplySvc.gate != nil {
		gate = s.autoReplySvc.gate
	}
	decision, err := gate.Decide(ctx, policyScope, AccountMessageReply)
	if err != nil {
		return repository.ReplyMessageBatchIdentity{}, AccountMessageDecision{}, err
	}
	conversationID := event.ConversationID
	if event.IsGroup {
		conversationID = event.GroupID
	}
	identity := repository.ReplyMessageBatchIdentity{
		CanonicalAccountID: decision.Account.ID,
		GroupCode:          normalizeServiceGroupCode(event.GroupCode),
		Namespace:          strings.ToLower(strings.TrimSpace(policyScope.Namespace)),
		AccountID:          accountID,
		ConversationID:     strings.TrimSpace(conversationID),
		IsGroup:            event.IsGroup,
	}
	return identity, decision, nil
}

func replyMessageEventEligible(event *model.MessageEvent) bool {
	if event == nil || (event.SenderType != "customer" && event.SenderType != "user") || event.IsAIReply ||
		strings.TrimSpace(event.EventID) == "" || strings.TrimSpace(event.ConversationID) == "" ||
		strings.TrimSpace(event.Content) == "" || isNonTextMessage(event) || isPlaceholderOnlyMessage(event) ||
		inboundDirectionUnverified(event) {
		return false
	}
	if channelHasGroupCapability(event.GroupCode, groupCapabilityWeComApplicationEligible) && !weComApplicationReplyEligible(event) {
		return false
	}
	if event.IsGroup && strings.TrimSpace(event.GroupID) == "" {
		return false
	}
	if event.Extra == nil || strings.TrimSpace(resolveAccountID(event)) == "" {
		return false
	}
	for _, key := range []string{"event_id_untrusted", "time_untrusted", "history_only", "backfill", "is_backfill"} {
		if event.Extra[key] == true {
			return false
		}
	}
	messageTime := event.OccurredAt
	if messageTime.IsZero() {
		messageTime = event.Timestamp
	}
	if messageTime.IsZero() || time.Since(messageTime) > InboxReplyWindow || messageTime.After(time.Now().Add(InboxBackfillFutureTolerance)) {
		return false
	}
	return true
}

func (s *InboxIngressService) registerReplyMessage(ctx context.Context, event *model.MessageEvent, hubID int64) {
	if s == nil || s.replyMessageBatches == nil || !replyMessageEventEligible(event) {
		return
	}
	if decision := ResolveChannelAutoReplyPolicy(event); !decision.Allowed {
		return
	}
	identity, decision, err := s.replyMessageBatchIdentity(ctx, event)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("event_id", event.EventID).Msg("[Inbox] reply message batch registration skipped: policy unresolved")
		return
	}
	if !decision.Enabled {
		return
	}
	if hubID <= 0 {
		hub, err := s.findIngressEvent(ctx, event, event.EventID)
		if err != nil || hub == nil {
			logger.Ctx(ctx).Warn().Err(err).Str("event_id", event.EventID).Msg("[Inbox] reply message batch registration skipped: persisted message not found")
			return
		}
		hubID = int64(hub.ID)
	}
	if err := s.replyMessageBatches.Register(ctx, identity, hubID); err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("event_id", event.EventID).Msg("[Inbox] reply message batch registration failed")
	}
}

func (s *InboxIngressService) claimReplyMessageBatch(ctx context.Context, event *model.MessageEvent) (*replyMessageBatchClaim, error) {
	if s == nil || s.replyMessageBatches == nil {
		return nil, nil
	}
	identity, decision, err := s.replyMessageBatchIdentity(ctx, event)
	if err != nil {
		return nil, err
	}
	if !decision.Enabled {
		return nil, nil
	}
	batch, err := s.replyMessageBatches.Claim(ctx, identity, decision.Threshold, replyMessageBatchLease(ctx))
	if err != nil || batch == nil {
		return nil, err
	}
	timeoutFlushed := len(batch.MessageIDs) < decision.Threshold
	if timeoutFlushed {
		logger.Ctx(ctx).Info().Str("batch_id", batch.BatchID).Int("members", len(batch.MessageIDs)).Int("threshold", decision.Threshold).Msg("[Inbox] reply threshold wait timeout flush")
	}
	return &replyMessageBatchClaim{repository: s.replyMessageBatches, identity: identity, batch: batch, timeoutFlushed: timeoutFlushed}, nil
}

func replyMessageBatchLease(ctx context.Context) time.Duration {
	lease := time.Duration(webhookAITimeoutSeconds(ctx)) * time.Second
	if lease < time.Minute {
		lease = time.Minute
	}
	if semaphoreTimeout := replySemTimeout(); lease < semaphoreTimeout {
		lease = semaphoreTimeout
	}
	return lease + time.Minute
}

func replyMessageBatchClaimFromContext(ctx context.Context) *replyMessageBatchClaim {
	if ctx == nil {
		return nil
	}
	claim, _ := ctx.Value(replyMessageBatchClaimContextKey{}).(*replyMessageBatchClaim)
	return claim
}

func (claim *replyMessageBatchClaim) release(ctx context.Context) error {
	if claim == nil || claim.batch == nil || claim.repository == nil || claim.consumed.Load() {
		return nil
	}
	if !claim.released.CompareAndSwap(false, true) {
		return nil
	}
	return claim.repository.Release(ctx, claim.identity, claim.batch.BatchID, claim.batch.LeaseToken)
}

type replyMessageBatchSkipper interface {
	Skip(ctx context.Context, identity repository.ReplyMessageBatchIdentity, batchID, leaseToken string) error
}

func (claim *replyMessageBatchClaim) skip(ctx context.Context) error {
	if claim == nil || claim.batch == nil || claim.repository == nil || claim.consumed.Load() {
		return nil
	}
	skipper, ok := claim.repository.(replyMessageBatchSkipper)
	if !ok {
		return nil
	}
	if err := skipper.Skip(ctx, claim.identity, claim.batch.BatchID, claim.batch.LeaseToken); err != nil {
		return err
	}
	claim.consumed.Store(true)
	claim.released.Store(true)
	return nil
}

func (claim *replyMessageBatchClaim) consume(ctx context.Context) error {
	if claim == nil || claim.batch == nil || claim.repository == nil {
		return nil
	}
	if claim.consumed.Load() {
		return nil
	}
	if err := claim.repository.Consume(ctx, claim.identity, claim.batch.BatchID, claim.batch.LeaseToken); err != nil {
		return err
	}
	claim.consumed.Store(true)
	claim.released.Store(true)
	return nil
}

type replyMessageBatchLeaseRenewer interface {
	RenewLease(ctx context.Context, identity repository.ReplyMessageBatchIdentity, batchID, leaseToken string, lease time.Duration) error
}

func (claim *replyMessageBatchClaim) startLeaseHeartbeat(ctx context.Context) func() {
	if claim == nil || claim.repository == nil || claim.batch == nil {
		return func() {}
	}
	renewer, ok := claim.repository.(replyMessageBatchLeaseRenewer)
	if !ok {
		return func() {}
	}
	stopCh := make(chan struct{})
	utils.SafeGo(ctx, "inbox.reply-batch-lease-heartbeat", func(ctx context.Context) {
		ticker := time.NewTicker(45 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if claim.consumed.Load() || claim.released.Load() {
					return
				}
				if err := renewer.RenewLease(ctx, claim.identity, claim.batch.BatchID, claim.batch.LeaseToken, 3*time.Minute); err != nil {
					logger.Ctx(ctx).Warn().Err(err).Str("batch_id", claim.batch.BatchID).Msg("[Inbox] 回复批次续租失败")
				}
			}
		}
	})
	return func() {
		select {
		case <-stopCh:
		default:
			close(stopCh)
		}
	}
}

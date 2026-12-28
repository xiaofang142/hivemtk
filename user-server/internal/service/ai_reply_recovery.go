package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/metrics"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

var aiReplyRecoveryExhaustedTotal = metrics.NewCounter(
	"ai_reply_recovery_exhausted_total",
	"AI reply recovery tasks exhausted at max attempts",
	nil,
)

const (
	aiReplyRecoveryReasonDebounceWindow = "debounce_window"
	aiReplyRecoveryReasonSemaphore      = "reply_semaphore_timeout"
	aiReplyRecoveryReasonContextCancel  = "context_cancelled"
	aiReplyRecoveryReasonClaimFailed    = "reply_message_batch_claim_failed"
	aiReplyRecoveryReasonBatchBusy      = "reply_message_batch_busy"

	aiReplyRecoveryInitialDelay    = time.Minute
	aiReplyRecoveryVerifyDelay     = 3 * time.Minute
	aiReplyRecoveryProcessingDelay = 2 * time.Minute
	aiReplyRecoveryRetryBase       = 30 * time.Second
	aiReplyRecoveryRetryCap        = 5 * time.Minute
	aiReplyRecoveryClaimLease      = 2 * time.Minute
	aiReplyRecoveryBatchSize       = 10
	aiReplyRecoveryInterval        = 20 * time.Second
)

type AIReplyRecoveryRecorder interface {
	Enqueue(ctx context.Context, task *model.AIReplyRecovery) error
}

type staleReplyReceiptEnqueuer interface {
	EnqueueStaleReplyReceipts(ctx context.Context, now time.Time, olderThan time.Duration, limit int) (int, error)
}

type pendingReplyReceiptSkipper interface {
	SkipPendingReplyReceipts(ctx context.Context, platform, accountID, conversationID string) (int64, error)
}

type staleReplyBatchExpirer interface {
	ExpireStaleReplyBatches(ctx context.Context, now time.Time, grace time.Duration) (int, error)
}

type terminalInboundDispositionChecker interface {
	HasTerminalInboundDisposition(ctx context.Context, platform, conversationID, groupID, senderID, messageID string) (bool, error)
}

type terminalAIResultChecker interface {
	HasTerminalAIResult(ctx context.Context, platform, accountID, conversationID, messageID string) (bool, error)
}

type AIReplyRecoveryStore interface {
	AIReplyRecoveryRecorder
	CheckReplyRecoveryHistoryBoundary(ctx context.Context) error
	IsolateHistoryReplySource(ctx context.Context, row *model.AIReplyRecovery, source *model.MessageHub, now time.Time) (bool, error)
	HasTerminalReplySource(ctx context.Context, source *model.MessageHub) (bool, error)
	ReclaimExpired(ctx context.Context, now time.Time) (reclaimed int64, exhausted int64, err error)
	ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.AIReplyRecovery, error)
	MarkDelivered(ctx context.Context, row *model.AIReplyRecovery, now time.Time) error
	ScheduleRetry(ctx context.Context, row *model.AIReplyRecovery, nextAttemptAt time.Time, lastError string) error
}

type AIReplyRecoveryWorker struct {
	store     AIReplyRecoveryStore
	ingress   *InboxIngressService
	execution sync.Mutex
	lifecycle sync.Mutex
	started   bool
	stopped   bool
	cancel    context.CancelFunc
	done      chan struct{}
}

func NewAIReplyRecoveryWorker(store AIReplyRecoveryStore, ingress *InboxIngressService) *AIReplyRecoveryWorker {
	return &AIReplyRecoveryWorker{store: store, ingress: ingress}
}

func aiReplyRecoveryBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := aiReplyRecoveryRetryBase << (attempt - 1)
	if delay <= 0 || delay > aiReplyRecoveryRetryCap {
		return aiReplyRecoveryRetryCap
	}
	return delay
}

func (s *InboxIngressService) SetAIReplyRecoveryRecorder(recorder AIReplyRecoveryRecorder) {
	if s == nil {
		return
	}
	s.replyRecovery = recorder
}

func (s *InboxIngressService) scheduleAIReplyRecovery(ctx context.Context, task *model.AIReplyRecovery, delay time.Duration) {
	if s == nil || s.replyRecovery == nil || task == nil || task.ConversationID == "" {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	task.NextAttemptAt = time.Now().Add(delay)
	if err := s.replyRecovery.Enqueue(ctx, task); err != nil {
		logger.Ctx(ctx).Warn().Err(err).
			Str("conv_id", task.ConversationID).
			Str("reason", task.Reason).
			Msg("[Inbox][Recovery] 持久补偿入队失败")
	}
}

func (s *WebhookService) scheduleAIReplyRecovery(ctx context.Context, channel WebhookChannel, accountID string, hubMsg *model.MessageHub, reason string) {
	if s == nil || s.ingressSvc == nil || hubMsg == nil || hubMsg.ConversationID == "" {
		return
	}
	s.ingressSvc.scheduleAIReplyRecovery(tenant.BackgroundWithTenant(ctx), &model.AIReplyRecovery{
		GroupCode:      string(channel),
		AccountID:      accountID,
		ConversationID: hubMsg.ConversationID,
		OriginKey:      hubMsg.MsgID,
		Reason:         reason,
	}, aiReplyRecoveryInitialDelay)
}

func (w *AIReplyRecoveryWorker) RunTenant(ctx context.Context) (int64, error) {
	if w == nil || w.store == nil || w.ingress == nil || ctx == nil {
		return 0, errors.New("ai reply recovery worker dependencies unavailable")
	}
	w.lifecycle.Lock()
	stopped := w.stopped
	w.lifecycle.Unlock()
	if stopped {
		return 0, errors.New("ai reply recovery worker instance stopped")
	}
	if !w.execution.TryLock() {
		return 0, nil
	}
	defer w.execution.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := w.store.CheckReplyRecoveryHistoryBoundary(ctx); err != nil {
		return 0, err
	}
	now := time.Now()
	if expirer, ok := w.store.(staleReplyBatchExpirer); ok {
		if expired, expireErr := expirer.ExpireStaleReplyBatches(ctx, now, 5*time.Minute); expireErr != nil {
			logger.Ctx(ctx).Warn().Err(expireErr).Msg("[AIReplyRecovery] 过期回复批次清理失败")
		} else if expired > 0 {
			logger.Ctx(ctx).Info().Int("expired", expired).Msg("[AIReplyRecovery] 已清理过期回复批次")
		}
	}
	if enqueuer, ok := w.store.(staleReplyReceiptEnqueuer); ok {
		if queued, enqueueErr := enqueuer.EnqueueStaleReplyReceipts(ctx, now, repository.ReplyBatchPendingTimeout, aiReplyRecoveryBatchSize); enqueueErr != nil {
			logger.Ctx(ctx).Warn().Err(enqueueErr).Msg("[AIReplyRecovery] 超时 pending 回复收据扫描失败")
			return 0, enqueueErr
		} else if queued > 0 {
			logger.Ctx(ctx).Info().Int("queued", queued).Msg("[AIReplyRecovery] 已登记超时 pending 回复收据补偿")
		}
	}
	reclaimed, exhausted, err := w.store.ReclaimExpired(ctx, now)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Msg("[AIReplyRecovery] 过期认领回收失败")
	}
	if exhausted > 0 {
		aiReplyRecoveryExhaustedTotal.WithLabel().Add(uint64(exhausted))
		logger.Ctx(ctx).Error().
			Int64("reclaimed", reclaimed).
			Int64("exhausted", exhausted).
			Msg("[AIReplyRecovery] 过期认领已达最大次数，转 exhausted，客户消息可能仍未回复")
	}
	rows, err := w.store.ClaimDue(ctx, now, aiReplyRecoveryClaimLease, aiReplyRecoveryBatchSize)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	var handled int64
	for i := range rows {
		if err := w.recover(ctx, &rows[i]); err != nil {
			logger.Ctx(ctx).Warn().Err(err).
				Str("conv_id", rows[i].ConversationID).
				Int("attempts", rows[i].Attempts).
				Msg("[AIReplyRecovery] 本轮补偿未完成")
			continue
		}
		handled++
	}
	return handled, nil
}

type unconditionalPendingReplyReceiptSkipper interface {
	SkipPendingReplyReceiptsForScope(ctx context.Context, platform, accountID, conversationID string, isGroup bool, groupID string) (int64, error)
}

type terminalReplyReceiptSkipper interface {
	SkipTerminalReplyReceipt(ctx context.Context, hubID uint) (int64, error)
}

func (w *AIReplyRecoveryWorker) skipPendingReceipts(ctx context.Context, row *model.AIReplyRecovery, last *model.MessageHub) error {
	if w == nil || row == nil || last == nil {
		return errors.New("recovery receipt identity unavailable")
	}
	skipper, ok := w.store.(unconditionalPendingReplyReceiptSkipper)
	if !ok {
		return errors.New("recovery receipt store unavailable")
	}
	conversationID, groupID, isGroup := last.ConversationID, last.GroupID, last.IsGroup
	if strings.TrimSpace(conversationID) == "" {
		conversationID = row.ConversationID
	}
	closed, err := skipper.SkipPendingReplyReceiptsForScope(ctx, row.GroupCode, row.AccountID, conversationID, isGroup, groupID)
	if err != nil {
		return err
	} else if closed > 0 {
		logger.Ctx(ctx).Info().Str("conv_id", row.ConversationID).Int64("closed", closed).Msg("[AIReplyRecovery] 关闭无需再处理的 pending 收据")
	}
	return nil
}

func (w *AIReplyRecoveryWorker) recover(ctx context.Context, row *model.AIReplyRecovery) error {
	if row == nil {
		return errors.New("ai reply recovery row unavailable")
	}
	now := time.Now()
	if err := w.store.CheckReplyRecoveryHistoryBoundary(ctx); err != nil {
		return err
	}
	ingress := w.ingress
	if ingress.hubRepo == nil {
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryRetryCap), "message hub repository unavailable")
	}
	scope := repository.MessageHubConversationScope{GroupCode: row.GroupCode, AccountID: row.AccountID}
	last, err := ingress.hubRepo.GetLastInboundInScope(ctx, row.GroupCode, row.AccountID, row.ConversationID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return w.scheduleBackoff(ctx, row, err)
	}
	if last == nil {
		return w.store.MarkDelivered(ctx, row, now)
	}
	terminal, err := w.inboundDispositionTerminal(ctx, last)
	if err != nil && !errors.Is(err, repository.ErrReplyRecoveryTerminalResultInvalid) {
		return w.scheduleBackoff(ctx, row, err)
	}
	terminalError := err
	if terminal {
		skipper, ok := w.store.(terminalReplyReceiptSkipper)
		if !ok {
			return w.scheduleBackoff(ctx, row, errors.New("recovery terminal receipt store unavailable"))
		}
		if _, err := skipper.SkipTerminalReplyReceipt(ctx, last.ID); err != nil {
			return w.scheduleBackoff(ctx, row, err)
		}
		return w.store.MarkDelivered(ctx, row, now)
	}
	if isolated, err := w.store.IsolateHistoryReplySource(ctx, row, last, now); err != nil {
		return w.scheduleBackoff(ctx, row, err)
	} else if isolated {
		return nil
	}
	if terminalError != nil {
		return w.scheduleBackoff(ctx, row, terminalError)
	}
	if row.Reason != "reply_message_threshold_wait" && w.replyAlreadyPending(ctx, row) {
		return w.store.MarkDelivered(ctx, row, now)
	}
	if w.aiGenerationInFlight(ctx, row) {
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryProcessingDelay), "ai generation in flight")
	}
	unreplied, withinWindow, err := ingress.hubRepo.HasUnrepliedCustomerMessage(ctx, row.ConversationID, InboxReplyWindow, scope)
	if err != nil {
		return w.scheduleBackoff(ctx, row, err)
	}
	if !unreplied {
		if skipper, ok := w.store.(pendingReplyReceiptSkipper); ok {
			if _, err := skipper.SkipPendingReplyReceipts(ctx, row.GroupCode, row.AccountID, last.ConversationID); err != nil {
				return w.scheduleBackoff(ctx, row, err)
			}
		}
		return w.store.MarkDelivered(ctx, row, now)
	}
	if row.Reason != "reply_message_threshold_wait" && !withinWindow {
		return w.store.MarkDelivered(ctx, row, now)
	}
	if hubDirectionUnverified(last) || hubIsBridgeHistoryRow(last) {
		if err := w.skipPendingReceipts(ctx, row, last); err != nil {
			return w.scheduleBackoff(ctx, row, err)
		}
		return w.store.MarkDelivered(ctx, row, now)
	}
	if w.sessionHumanLocked(ctx, last) {
		if err := w.skipPendingReceipts(ctx, row, last); err != nil {
			return w.scheduleBackoff(ctx, row, err)
		}
		return w.store.MarkDelivered(ctx, row, now)
	}
	outcome := ingress.attemptAITrigger(ctx, aiReplyRecoveryEvent(last), uuid.NewString())
	if outcome == aiTriggerBatchBusy {
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryRetryBase), aiReplyRecoveryReasonBatchBusy)
	}
	if outcome == aiTriggerClaimFailed {
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryBackoff(row.Attempts)), aiReplyRecoveryReasonClaimFailed)
	}
	if w.aiGenerationInFlight(ctx, row) {
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryVerifyDelay), "generation started; reply pending verification")
	}
	switch outcome {
	case aiTriggerPolicyDenied:
		if err := w.skipPendingReceipts(ctx, row, last); err != nil {
			return w.scheduleBackoff(ctx, row, err)
		}
		return w.store.MarkDelivered(ctx, row, now)
	case aiTriggerThresholdPending:
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryRetryBase), "reply_message_threshold_pending")
	case aiTriggerStarted:
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryVerifyDelay), "generation accepted; reply pending verification")
	default:
		return w.finishRetry(ctx, row, now.Add(aiReplyRecoveryRetryBase), "trigger did not start generation")
	}
}

func (w *AIReplyRecoveryWorker) inboundDispositionTerminal(ctx context.Context, last *model.MessageHub) (bool, error) {
	if w == nil || last == nil {
		return false, nil
	}
	checker, ok := w.store.(terminalInboundDispositionChecker)
	if ok {
		terminal, err := checker.HasTerminalInboundDisposition(ctx, last.GroupCode, last.ConversationID, last.GroupID, last.SenderID, last.MsgID)
		if err != nil {
			return false, err
		}
		if terminal {
			return w.store.HasTerminalReplySource(ctx, last)
		}
	}
	legacy, ok := w.store.(terminalAIResultChecker)
	if !ok {
		return false, nil
	}
	return legacy.HasTerminalAIResult(ctx, last.GroupCode, last.AccountID, last.ConversationID, last.MsgID)
}

func (w *AIReplyRecoveryWorker) sessionHumanLocked(ctx context.Context, last *model.MessageHub) bool {
	if w.ingress == nil || last == nil {
		return false
	}
	if channelHasGroupCapability(last.GroupCode, groupCapabilityMemberSessionLock) {
		locked, _ := w.ingress.IsSessionHumanLocked(ctx, inboxAISessionID(last.GroupCode, last.AccountID, last.SenderID), last.Content)
		return locked
	}
	if w.ingress.inboxSvc == nil || w.ingress.inboxSvc.sessionRepo == nil {
		return false
	}
	session, err := w.ingress.inboxSvc.sessionRepo.GetActiveByUserID(ctx, last.SenderID)
	if err != nil || session == nil {
		return false
	}
	locked, _ := w.ingress.IsSessionHumanLocked(ctx, session.SessionID, last.Content)
	return locked
}

func (w *AIReplyRecoveryWorker) replyAlreadyPending(ctx context.Context, row *model.AIReplyRecovery) bool {
	if w.ingress == nil || w.ingress.pendingOutbound == nil {
		return false
	}
	pending, err := w.ingress.pendingOutbound.HasPendingInConversation(ctx, row.GroupCode, row.AccountID, row.ConversationID)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("conv_id", row.ConversationID).Msg("[AIReplyRecovery] 查询待投回复失败，按无排队继续")
		return false
	}
	return pending
}

func (w *AIReplyRecoveryWorker) aiGenerationInFlight(ctx context.Context, row *model.AIReplyRecovery) bool {
	if w.ingress == nil || w.ingress.cache == nil {
		return false
	}
	key := inboxConversationKey(ctx, InboxAIProcessingKey, row.ConversationID,
		repository.MessageHubConversationScope{GroupCode: row.GroupCode, AccountID: row.AccountID})
	exists, err := w.ingress.cache.Exists(ctx, key)
	if err != nil {
		logger.Ctx(ctx).Warn().Err(err).Str("conv_id", row.ConversationID).Msg("[AIReplyRecovery] 查询 AI 处理标记失败，按未在处理继续")
		return false
	}
	return exists
}

func (w *AIReplyRecoveryWorker) scheduleBackoff(ctx context.Context, row *model.AIReplyRecovery, cause error) error {
	nextAttemptAt := time.Now().Add(aiReplyRecoveryBackoff(row.Attempts))
	if err := w.finishRetry(ctx, row, nextAttemptAt, cause.Error()); err != nil {
		return err
	}
	return cause
}

func (w *AIReplyRecoveryWorker) finishRetry(ctx context.Context, row *model.AIReplyRecovery, nextAttemptAt time.Time, reason string) error {
	if err := w.store.ScheduleRetry(ctx, row, nextAttemptAt, reason); err != nil {
		return err
	}
	if row.Attempts >= row.MaxAttempts {
		aiReplyRecoveryExhaustedTotal.WithLabel().Inc()
		logger.Ctx(ctx).Error().
			Str("conv_id", row.ConversationID).
			Str("group_code", row.GroupCode).
			Str("account_id", row.AccountID).
			Str("origin", row.Reason).
			Int("attempts", row.Attempts).
			Str("last_error", reason).
			Msg("[AIReplyRecovery] 重试耗尽，客户消息可能仍未回复")
	}
	return nil
}

func aiReplyRecoveryEvent(last *model.MessageHub) *model.MessageEvent {
	extra := model.JSONMap{
		"account_id":        last.AccountID,
		"account_namespace": AccountNamespaceChannel,
	}
	if last.Extra != nil {
		if ns, ok := last.Extra["account_namespace"].(string); ok && strings.TrimSpace(ns) != "" {
			extra["account_namespace"] = strings.TrimSpace(ns)
		}
		if groupName, ok := last.Extra["group_name"]; ok && groupName != nil {
			extra["group_name"] = groupName
		}
		copyRecoveryPolicyMetadata(extra, last.Extra)
	}
	event := &model.MessageEvent{
		EventID:        last.MsgID,
		GroupCode:      last.GroupCode,
		ConversationID: last.ConversationID,
		SenderID:       last.SenderID,
		SenderName:     last.SenderName,
		Content:        last.Content,
		MsgType:        last.MsgType,
		MediaURL:       last.MediaURL,
		IsGroup:        last.IsGroup,
		GroupID:        last.GroupID,
		Timestamp:      last.SentAt,
		Extra:          extra,
	}
	if channelHasGroupCapability(last.GroupCode, groupCapabilityMemberSessionLock) {
		event.SessionID = inboxAISessionID(last.GroupCode, last.AccountID, last.SenderID)
	}
	copyWeComApplicationIdentity(extra, last)
	copySageXSourceMarkers(extra, last.Extra)
	return event
}

func (w *AIReplyRecoveryWorker) Start(parent context.Context) error {
	if w == nil || w.store == nil || w.ingress == nil || parent == nil {
		return errors.New("ai reply recovery worker lifecycle requires dependencies and context")
	}
	w.lifecycle.Lock()
	defer w.lifecycle.Unlock()
	if w.started || w.stopped {
		return errors.New("ai reply recovery worker instance already started or stopped")
	}
	ctx, cancel := context.WithCancel(parent)
	w.cancel, w.done, w.started = cancel, make(chan struct{}), true
	utils.SafeGo(ctx, "ai-reply-recovery", func(ctx context.Context) {
		defer close(w.done)
		ticker := time.NewTicker(aiReplyRecoveryInterval)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			if _, err := tenant.Fanout(ctx, nil, func(tenantCtx context.Context, _ uint) (int64, error) {
				return w.RunTenant(tenantCtx)
			}); err != nil && ctx.Err() == nil {
				logger.Ctx(ctx).Warn().Msg("ai reply recovery pass failed; persisted tasks retained")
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

func (w *AIReplyRecoveryWorker) Stop(ctx context.Context) error {
	if w == nil {
		return nil
	}
	if ctx == nil {
		return errors.New("ai reply recovery worker stop context unavailable")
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

func copyRecoveryPolicyMetadata(extra model.JSONMap, source model.JSONMap) {
	if extra == nil || source == nil {
		return
	}
	for _, key := range []string{
		"ingress_entry", "ctx.mentioned", "ctx.at_me", "ctx.group_ai_enabled",
		"reply_authorization_checked", "reply_authorization_account_id", "reply_authorization_agent_id",
		"reply_authorization_policy_version", "reply_authorization_grant_id", "reply_authorization_grant_version",
		"reply_authorization_clarification", "reply_authorization_clarification_text", "reply_authorization_clarification_key",
	} {
		if value, ok := source[key]; ok {
			extra[key] = value
		}
	}
}

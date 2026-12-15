package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	customerProfileRecoveryInterval = 15 * time.Second
	customerProfileTaskClaimLease   = 10 * time.Minute
	customerProfileSettleTimeout    = 5 * time.Second
	customerProfileLockRetryDelay   = 30 * time.Second
	customerProfileTaskRetryBase    = 30 * time.Second
	customerProfileTaskRetryCap     = 30 * time.Minute
	customerProfileRecoveryBatch    = 20
	customerProfileRecoveryWorkers  = 8
)

func customerProfileSessionKey(hub *model.MessageHub) string {
	if hub == nil {
		return ""
	}
	conversationID := strings.TrimSpace(hub.ConversationID)
	if hub.IsGroup {
		conversationID = strings.TrimSpace(hub.GroupID)
		if conversationID == "" {
			conversationID = strings.TrimSpace(hub.ConversationID)
		}
	} else if conversationID == "" {
		conversationID = "sender:" + strings.TrimSpace(hub.SenderID)
	}
	session := strings.Join([]string{
		strings.TrimSpace(hub.Platform),
		strings.TrimSpace(hub.AccountID),
		fmt.Sprint(hub.IsGroup),
		conversationID,
	}, "\x00")
	sum := sha256.Sum256([]byte(session))
	return hex.EncodeToString(sum[:])
}

func customerProfileTaskRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := customerProfileTaskRetryBase
	for retry := 1; retry < attempt && delay < customerProfileTaskRetryCap; retry++ {
		delay *= 2
	}
	if delay > customerProfileTaskRetryCap {
		return customerProfileTaskRetryCap
	}
	return delay
}

func (s *CustomerProfileService) recoveryWorker(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(customerProfileRecoveryInterval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if _, err := tenant.Fanout(ctx, nil, func(tenantContext context.Context, _ uint) (int64, error) {
			if err := s.recoverProfileMessages(tenantContext, s.currentProfileTime(), customerProfileRecoveryBatch); err != nil {
				return 0, err
			}
			return 0, nil
		}); err != nil && ctx.Err() == nil {
			logger.Warnf("[customer-profile] 持久任务恢复扫描失败: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *CustomerProfileService) recoverProfileMessages(ctx context.Context, now time.Time, limit int) error {
	if s == nil || s.taskRepo == nil {
		return fmt.Errorf("customer profile task repository unavailable")
	}
	if now.IsZero() {
		now = time.Now()
	}
	batchRepo := s.profileBatchRepository()
	finished := make(chan struct{}, profileBatchTotalSlots*2)
	active := 0
	claimedTasks := 0
	var claimErr error
	for ctx.Err() == nil {
		if s.workFailures == nil {
			if current := time.Now(); current.After(now) {
				now = current
			}
		} else if current := s.currentProfileTime(); current.After(now) {
			now = current
		}
		if active >= profileBatchTotalSlots {
			<-finished
			active--
			continue
		}
		budget := profileBatchTotalSlots - active
		if limit > 0 {
			remaining := limit - claimedTasks
			if remaining <= 0 {
				if active == 0 {
					break
				}
				<-finished
				active--
				continue
			}
			if remaining < budget {
				budget = remaining
			}
		}
		claims, err := batchRepo.ClaimBatchDue(ctx, now, customerProfileTaskClaimLease, profileBatchLimits(), budget)
		if err != nil {
			claimErr = err
			break
		}
		if len(claims) == 0 {
			if active == 0 {
				break
			}
			<-finished
			active--
			continue
		}
		for _, claim := range claims {
			active++
			claimedTasks += len(claim.Tasks)
			claimed := claim
			utils.SafeGo(ctx, "customer-profile.recover-batch", func(ctx context.Context) {
				defer func() { finished <- struct{}{} }()
				s.processProfileBatch(ctx, claimed)
			})
		}
	}
	for active > 0 {
		<-finished
		active--
	}
	if claimErr != nil {
		return claimErr
	}
	return ctx.Err()
}

func (s *CustomerProfileService) processCustomerProfileTask(ctx context.Context, task *model.CustomerProfileTask) {
	if s == nil || s.taskRepo == nil || task == nil || task.LeaseUntil == nil || !task.LeaseUntil.After(s.currentProfileTime()) {
		return
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || tenantID != task.TenantID {
		return
	}
	tenantContext := tenant.OnlyTenant(ctx, tenantID)
	if err := s.validateProfileTaskClaim(tenantContext, task); err != nil {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.Errorf("[customer-profile] 持久任务 panic id=%d tenant=%d: %v", task.HubID, task.TenantID, recovered)
			if s.handleProfileTaskWorkFailure(tenantContext, task, nil, fmt.Errorf("profile task panic: %v", recovered)) {
				return
			}
			s.scheduleCustomerProfileTaskRetry(tenantContext, task, s.currentProfileTime().Add(customerProfileTaskRetryDelay(task.Attempts)), fmt.Sprint(recovered))
		}
	}()
	hub, err := s.hubRepo.GetByID(tenantContext, task.HubID)
	if repository.IsRecordNotFound(err) || (err == nil && hub == nil) {
		logger.Warnf("[customer-profile] 受理任务的源消息已不存在 id=%d tenant=%d", task.HubID, task.TenantID)
		s.completeCustomerProfileTask(tenantContext, task)
		return
	}
	if err != nil {
		logger.Warnf("[customer-profile] 读取持久任务消息失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
		if !s.handleProfileTaskWorkFailure(tenantContext, task, nil, err) {
			s.scheduleCustomerProfileTaskRetry(tenantContext, task, s.currentProfileTime().Add(customerProfileTaskRetryDelay(task.Attempts)), err.Error())
		}
		return
	}
	if hub.TenantID != task.TenantID {
		logger.Errorf("[customer-profile] 持久任务租户与消息不匹配 id=%d task_tenant=%d hub_tenant=%d", task.HubID, task.TenantID, hub.TenantID)
		s.completeCustomerProfileTask(tenantContext, task)
		return
	}
	if !customerProfileMessageEligible(hub) {
		s.completeCustomerProfileTask(tenantContext, task)
		return
	}
	completed, retryAt, processErr := s.processWithDisposition(tenantContext, hub, task)
	if processErr != nil {
		if errors.Is(processErr, repository.ErrCustomerProfileTaskClaimLost) {
			logger.Warnf("[customer-profile] 持久任务租约已失效 id=%d tenant=%d", task.HubID, task.TenantID)
			return
		}
		logger.Warnf("[customer-profile] 持久任务处理失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, processErr)
		if s.handleProfileTaskWorkFailure(tenantContext, task, hub, processErr) {
			return
		}
		if retryAt.IsZero() {
			retryAt = s.currentProfileTime().Add(customerProfileTaskRetryDelay(task.Attempts))
		}
		s.scheduleCustomerProfileTaskRetry(tenantContext, task, retryAt, processErr.Error())
		return
	}
	if !completed {
		if s.workFailures != nil {
			now := s.currentProfileTime()
			next := now.Add(customerProfileLockRetryDelay)
			finishCtx, cancel := context.WithTimeout(context.WithoutCancel(tenantContext), customerProfileSettleTimeout)
			defer cancel()
			if err := s.taskRepo.ScheduleFailureRetryAt(finishCtx, task, now, next, "画像会话暂不可处理", nil, nil, ""); err != nil && !errors.Is(err, repository.ErrCustomerProfileTaskClaimLost) {
				logger.Errorf("[customer-profile] 安排争锁让出失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
			}
			return
		}
		if retryAt.IsZero() || retryAt.Before(time.Now()) {
			retryAt = time.Now().Add(customerProfileLockRetryDelay)
		}
		s.scheduleCustomerProfileTaskRetry(tenantContext, task, retryAt, "画像会话暂不可处理")
		return
	}
	s.completeCustomerProfileTask(tenantContext, task)
}

func (s *CustomerProfileService) handleProfileTaskWorkFailure(ctx context.Context, task *model.CustomerProfileTask, hub *model.MessageHub, cause error) bool {
	if s == nil || s.workFailures == nil || s.taskRepo == nil || task == nil || cause == nil {
		return false
	}
	now := s.workFailures.now()
	workID := strconv.FormatUint(uint64(task.HubID), 10)
	memberID := ""
	if hub != nil {
		memberID = hub.SenderID
	}
	event := repository.AgentWorkFailureEvent{TenantID: task.TenantID, WorkType: model.AgentWorkTypeProfileTask,
		WorkID: workID, MemberID: memberID, Stage: model.AgentWorkStageAnalyse,
		InputDigest: profileTaskInputDigest(hub), StructureVersion: profileTaskStructureVersion,
		SettlementID: strconv.FormatUint(uint64(task.ID), 10) + ":" + strconv.Itoa(task.Generation),
		BlockBudget:  agentWorkBlockBudget, Now: now, Reason: cause.Error()}
	receiptResultCode := ""
	var reviewErr *profileReviewRequiredError
	if errors.As(cause, &reviewErr) {
		event.FailureClass = reviewErr.class
		event.ReasonCode = reviewErr.reasonCode
		receiptResultCode = reviewErr.receiptResultCode
	} else if isProfileParseFailure(cause) {
		event.FailureClass = model.AgentFailureClassParse
		event.ReasonCode = "invalid_structure"
		receiptResultCode = "invalid_structure"
	} else if isAgentWorkLockContention(cause) {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
		defer cancel()
		_ = s.taskRepo.ScheduleFailureRetryAt(finishCtx, task, now, now.Add(agentWorkLockRetryDelay), cause.Error(), nil, nil, "")
		return true
	} else {
		if class, reason, direct := leadAnalysisDirectReviewClass(cause); direct {
			event.FailureClass, event.ReasonCode = class, reason
		} else {
			event.FailureClass = classifyAgentToolFailure(cause)
			event.ReasonCode = event.FailureClass
		}
	}
	hint := extractAgentWorkRetryAfter(cause)
	plan, planErr := s.workFailures.planFailure(ctx, event, hint)
	if planErr != nil {
		return false
	}
	if plan.SkipRecord {
		return true
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
	defer cancel()
	if plan.Isolate {
		reasonCode := plan.ReasonCode
		if reasonCode == "" {
			reasonCode = event.ReasonCode
		}
		if _, isolateErr := s.taskRepo.IsolateTask(finishCtx, task.TenantID, task.HubID, task.ClaimToken, memberID,
			reasonCode, model.AgentWorkStageAnalyse, "{}", &event, receiptResultCode, now); isolateErr != nil {
			if !errors.Is(isolateErr, repository.ErrCustomerProfileTaskClaimLost) {
				logger.Errorf("[customer-profile] 隔离失败任务失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, isolateErr)
			}
		}
		return true
	}
	firstFailureAt := plan.FirstFailureAt
	blockDeadline := plan.BlockDeadline
	if err := s.taskRepo.ScheduleFailureRetryAt(finishCtx, task, now, plan.NextAttemptAt, cause.Error(), &firstFailureAt, &blockDeadline, event.FailureClass); err != nil {
		if !errors.Is(err, repository.ErrCustomerProfileTaskClaimLost) {
			logger.Errorf("[customer-profile] 安排失败任务重试失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
		}
		return true
	}
	if _, recordErr := s.workFailures.recordFailure(finishCtx, event, plan); recordErr != nil {
		logger.Errorf("[customer-profile] 登记画像任务失败失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, recordErr)
	}
	return true
}

func (s *CustomerProfileService) completeCustomerProfileTask(ctx context.Context, task *model.CustomerProfileTask) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
	defer cancel()
	if err := s.taskRepo.Complete(finishCtx, task, s.currentProfileTime()); err != nil {
		logger.Warnf("[customer-profile] 完成持久任务失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
		return
	}
	if s.workFailures != nil {
		_ = s.workFailures.resolveWork(finishCtx, model.AgentWorkTypeProfileTask, strconv.FormatUint(uint64(task.HubID), 10))
	}
}

func (s *CustomerProfileService) scheduleCustomerProfileTaskRetry(ctx context.Context, task *model.CustomerProfileTask, retryAt time.Time, lastError string) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
	defer cancel()
	if s.taskRepo == nil || task == nil {
		return
	}
	if s.workFailures != nil {
		now := s.workFailures.now()
		if retryAt.IsZero() || retryAt.Before(now) {
			retryAt = now.Add(customerProfileLockRetryDelay)
		}
		if err := s.taskRepo.ScheduleFailureRetryAt(finishCtx, task, now, retryAt, lastError, nil, nil, ""); err != nil {
			logger.Errorf("[customer-profile] 安排持久任务重试失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
		}
		return
	}
	if err := s.taskRepo.ScheduleRetry(finishCtx, task, retryAt, lastError); err != nil {
		logger.Errorf("[customer-profile] 安排持久任务重试失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
	}
}

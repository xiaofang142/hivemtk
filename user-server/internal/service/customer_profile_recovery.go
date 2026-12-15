package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
			if err := s.recoverProfileMessages(tenantContext, time.Now(), customerProfileRecoveryBatch); err != nil {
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
	finished := make(chan struct{}, customerProfileRecoveryWorkers)
	active := 0
	var claimErr error
	for limit > 0 && ctx.Err() == nil {
		if current := time.Now(); current.After(now) {
			now = current
		}
		available := min(limit, customerProfileRecoveryWorkers-active)
		tasks, err := s.taskRepo.ClaimDue(ctx, now, customerProfileTaskClaimLease, available)
		if err != nil {
			claimErr = err
			break
		}
		for i := range tasks {
			active++
			utils.SafeGo(ctx, "customer-profile.recover-task", func(ctx context.Context) {
				defer func() { finished <- struct{}{} }()
				s.processCustomerProfileTask(ctx, &tasks[i])
			})
		}
		limit -= len(tasks)
		if active == 0 {
			break
		}
		<-finished
		active--
	}
	for range active {
		<-finished
	}
	if claimErr != nil {
		return claimErr
	}
	return ctx.Err()
}

func (s *CustomerProfileService) processCustomerProfileTask(ctx context.Context, task *model.CustomerProfileTask) {
	if s == nil || s.taskRepo == nil || task == nil || task.LeaseUntil == nil || !task.LeaseUntil.After(time.Now()) {
		return
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || tenantID != task.TenantID {
		return
	}
	tenantContext := tenant.OnlyTenant(ctx, tenantID)
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.Errorf("[customer-profile] 持久任务 panic id=%d tenant=%d: %v", task.HubID, task.TenantID, recovered)
			s.scheduleCustomerProfileTaskRetry(tenantContext, task, time.Now().Add(customerProfileTaskRetryDelay(task.Attempts)), fmt.Sprint(recovered))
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
		s.scheduleCustomerProfileTaskRetry(tenantContext, task, time.Now().Add(customerProfileTaskRetryDelay(task.Attempts)), err.Error())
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
		if retryAt.IsZero() {
			retryAt = time.Now().Add(customerProfileTaskRetryDelay(task.Attempts))
		}
		s.scheduleCustomerProfileTaskRetry(tenantContext, task, retryAt, processErr.Error())
		return
	}
	if !completed {
		if retryAt.IsZero() || retryAt.Before(time.Now()) {
			retryAt = time.Now().Add(customerProfileLockRetryDelay)
		}
		s.scheduleCustomerProfileTaskRetry(tenantContext, task, retryAt, "画像会话暂不可处理")
		return
	}
	s.completeCustomerProfileTask(tenantContext, task)
}

func (s *CustomerProfileService) completeCustomerProfileTask(ctx context.Context, task *model.CustomerProfileTask) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
	defer cancel()
	if err := s.taskRepo.Complete(finishCtx, task, time.Now()); err != nil {
		logger.Warnf("[customer-profile] 完成持久任务失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
	}
}

func (s *CustomerProfileService) scheduleCustomerProfileTaskRetry(ctx context.Context, task *model.CustomerProfileTask, retryAt time.Time, lastError string) {
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), customerProfileSettleTimeout)
	defer cancel()
	if err := s.taskRepo.ScheduleRetry(finishCtx, task, retryAt, lastError); err != nil {
		logger.Errorf("[customer-profile] 安排持久任务重试失败 id=%d tenant=%d: %v", task.HubID, task.TenantID, err)
	}
}

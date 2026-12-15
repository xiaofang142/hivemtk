package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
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
	if now.IsZero() {
		now = time.Now()
	}
	batchRepo := s.profileBatchRepository()
	finished := make(chan struct{}, profileBatchTotalSlots*2)
	active := 0
	claimedTasks := 0
	var claimErr error
	for ctx.Err() == nil {
		if current := time.Now(); current.After(now) {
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

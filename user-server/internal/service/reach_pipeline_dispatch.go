package service

// reach_pipeline_dispatch.go 渠道投递：真实发送器注入、按渠道分发
// （sender 注入 / 未注入时只有 bridge 那几条还能出网，其余一律判失败）与发送结果跟踪写回。

import (
	"context"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

// ReachSender 真实触达发送器接口（由 router 注入）。
// 实现连接 tooluse.IntegrationReachAdapter（telegram/whatsapp/feishu/web/wecom/dingtalk/sms/email/card）
// 与 bridge.BridgeReachAdapter（douyin/kuaishou/xiaohongshu/tiktok），使调度器真正下发到渠道。
type ReachSender interface {
	SendReach(ctx context.Context, channel, accountID, to, content string) (messageID string, err error)
}

// SetReachSender 注入真实触达发送器（生产路径由 router 调用）。
func (s *ReachPipelineService) SetReachSender(sender ReachSender) {
	s.sender = sender
}

func (s *ReachPipelineService) dispatchOutbound(ctx context.Context, job *model.ReachJob) (string, error) {
	if job == nil {
		return "", fmt.Errorf("job is nil")
	}
	if !ReachChannels[job.GroupCode] {
		return "", fmt.Errorf("unsupported channel: %s", job.GroupCode)
	}
	if job.CustomerID == "" {
		return "", fmt.Errorf("customer_id is empty")
	}

	if s.sender != nil {
		content, cerr := s.prepareContent(ctx, job)
		if cerr != nil || strings.TrimSpace(content) == "" {
			content = fmt.Sprintf("[%s] 触达消息", job.GroupCode)
		}

		// FA-REACH-02 发送凭据协议：先看耐久凭据，杜绝恢复/双 worker 重复外发。
		cred := getReachSendCredential(job)
		if cred != nil {
			switch cred.State {
			case reachSendStateAccepted:
				// 已受理：复用 message_id，不调用真实发送器。
				applyAcceptedCredentialToLastSend(job, cred)
				return cred.MessageID, nil
			case reachSendStateSending, reachSendStateUnknown:
				// 崩溃窗口/对账未完成：结果未知，绝不盲重发。
				return "", ErrReachSendUnknown
			}
			// failed → 可安全重发（下方重新登记 sending 凭据）。
		}

		intentKey := reachSendIntentKey(job.TenantID, job.ID, job.GroupCode, job.AccountID, job.CustomerID, content)

		// 发送前先耐久登记 sending 凭据；落库失败则不发送（无凭据不出网）。
		sending := &reachSendCredential{
			IntentKey: intentKey,
			State:     reachSendStateSending,
			GroupCode: job.GroupCode,
		}
		setReachSendCredential(job, sending)
		if err := s.saveJob(ctx, job); err != nil {
			return "", fmt.Errorf("发送凭据登记失败（未发送）: %w", err)
		}

		mid, err := s.sender.SendReach(ctx, job.GroupCode, job.AccountID, job.CustomerID, content)
		if err != nil {
			// 明确失败：登记 failed 凭据（best-effort），下轮可安全重试。
			sending.State = reachSendStateFailed
			sending.Reason = err.Error()
			setReachSendCredential(job, sending)
			if e := s.saveJob(ctx, job); e != nil {
				logger.Warnf("[reach_pipeline] 发送失败凭据落库失败 jobID=%d: %v", job.ID, e)
			}
			return "", err
		}

		// 发送成功：登记 accepted + message_id + delivery 并立即耐久落库。
		// 若此落库失败，库内仍是 sending 凭据 → 恢复按"未知"处理，不重发。
		sending.State = reachSendStateAccepted
		sending.MessageID = mid
		sending.Delivery = reachSendDeliveryFor(job.GroupCode)
		setReachSendCredential(job, sending)
		if err := s.saveJob(ctx, job); err != nil {
			return "", fmt.Errorf("发送成功但凭据落库失败（不重发）: %w", err)
		}
		if job.Payload == nil {
			job.Payload = model.JSONMap{}
		}
		job.Payload["_last_send"] = map[string]any{
			"message_id": mid,
			"channel":    job.GroupCode,
			"delivery":   sending.Delivery,
			"sent_at":    time.Now().Format(time.RFC3339),
		}
		return mid, nil
	}

	now := time.Now().UnixNano()
	bridgeChannels := map[string]bool{
		"douyin": true, "kuaishou": true, "xiaohongshu": true,
		"tiktok": true, "xianyu": true,
	}
	if bridgeChannels[job.GroupCode] {
		content, _ := s.prepareContent(ctx, job)
		if strings.TrimSpace(content) == "" {
			content = fmt.Sprintf("[%s] 触达消息", job.GroupCode)
		}
		convID := func() string {
			if v, ok := job.Payload["conversation_id"].(string); ok {
				return v
			}
			return ""
		}()
		if convID == "" {
			convID = job.CustomerID
		}
		err := DeliverBridgeOutbound(ctx, job.GroupCode, job.AccountID, convID, "text", content, "")
		if err != nil {
			logger.Ctx(ctx).Warn().Err(err).Str("channel", job.GroupCode).Str("account", job.AccountID).Msg("bridge outbound failed (stub path)")
			return "", fmt.Errorf("bridge channel %s not ready: %w", job.GroupCode, err)
		}
		mid := fmt.Sprintf("bridge_%s_%s_%d", job.GroupCode, job.CustomerID, now)
		if job.Payload == nil {
			job.Payload = model.JSONMap{}
		}
		job.Payload["_last_send"] = map[string]any{
			"message_id": mid, "channel": job.GroupCode,
			"sent_at": time.Now().Format(time.RFC3339),
			"via":     "bridge",
		}
		return mid, nil
	}
	// 没装真实发送器时，只有上面那几条 bridge 渠道还能自己出网（走包级 DeliverBridgeOutbound，
	// 不依赖注入的 sender）；其余渠道在这里没有任何出口。
	// 若在这里编一个 "msg_渠道_客户_纳秒" 的假消息号并回成功：作业被记成已投递，
	// 假号还会被 trackSendResult 抄进 _tracking，运营台把它当平台回执看。
	// 没出网就不能说发过，这里必须失败，让作业停在可重跑的失败态。
	return "", fmt.Errorf("channel %s 没有装配真实发送器，本条没有出网", job.GroupCode)
}

func (s *ReachPipelineService) trackSendResult(ctx context.Context, job *model.ReachJob, _ StepResult) error {
	if job == nil {
		return fmt.Errorf("job is nil")
	}
	if job.Payload == nil {
		job.Payload = model.JSONMap{}
	}
	tracking, _ := job.Payload["_tracking"].(map[string]any)
	if tracking == nil {
		tracking = map[string]any{}
	}
	if last, ok := job.Payload["_last_send"].(map[string]any); ok {
		if mid, ok := last["message_id"]; ok {
			tracking["message_id"] = mid
		}
		if ch, ok := last["channel"]; ok {
			tracking["channel"] = ch
		}
		if sentAt, ok := last["sent_at"]; ok {
			tracking["sent_at"] = sentAt
		}
	}
	tracking["tracked_at"] = time.Now().Format(time.RFC3339)
	tracking["job_state"] = job.State
	job.Payload["_tracking"] = tracking
	return nil
}

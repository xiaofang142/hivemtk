package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestCustomerSessionDelivery_WebWriteNeedsVisitorReceipt(t *testing.T) {
	for _, platform := range []string{model.PlatformWeb, model.PlatformWebEmbed} {
		t.Run(platform, func(t *testing.T) {
			local := &faIM01Local{}
			dispatch := &faIM01Dispatch{}
			outbound := newFAIM01Svc(dispatch, local)
			request := faIM01Req(platform)
			ctx := tenant.WithTenantID(context.Background(), 71)
			delivery, message, err := outbound.Reply(ctx, request)
			if err != nil || message == nil || message.DeliveredAt != nil || local.calls != 1 || dispatch.calls != 0 {
				t.Fatalf("网页回复应仅保存一次并等待访客回执，实际本地写入=%d 外发=%d 消息=%+v 错误=%v", local.calls, dispatch.calls, message, err)
			}
			if delivery == nil || (delivery.Status != InboxReplyAccepted && delivery.Status != "local") || delivery.PlatformMsgID != "" {
				t.Fatalf("访客尚未确认收取，只能报告本地受理，实际=%+v", delivery)
			}
		})
	}
}

func customerSessionBridgeReplyRequest() *InboxReplyRequest {
	return &InboxReplyRequest{
		GroupCode:  model.PlatformDouyin,
		AccountID:  "41",
		SessionID:  "sess_douyin_41_buyer-a",
		AgentID:    17,
		SenderName: "合成坐席",
		Content:    "合成回复",
		Hub: &model.MessageHub{
			TenantID:           71,
			GroupCode:          "douyin",
			AccountID:          "41",
			ConversationID:     "channel-thread-a",
			SenderID:           "buyer-a",
			Direction:          "inbound",
			Visibility:         model.VisibilityPublic,
			AudienceJSON:       model.JSONStrings{"buyer-a"},
			VisibilityEvidence: model.JSONMap{"source": "channel_ingress"},
			Content:            "合成咨询",
		},
	}
}

func TestCustomerSessionDelivery_RejectsUnsafeExternalTargetBeforeSubmission(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		change func(*InboxReplyRequest)
	}{
		{"missing_hub", func(request *InboxReplyRequest) { request.Hub = nil }},
		{"wrong_tenant", func(request *InboxReplyRequest) { request.Hub.TenantID = 72 }},
		{"wrong_platform", func(request *InboxReplyRequest) { request.Hub.GroupCode = "telegram" }},
		{"wrong_account", func(request *InboxReplyRequest) { request.Hub.AccountID = "52" }},
		{"missing_conversation", func(request *InboxReplyRequest) { request.Hub.ConversationID = " " }},
		{"missing_recipient", func(request *InboxReplyRequest) { request.Hub.SenderID = "" }},
		{"outbound_target", func(request *InboxReplyRequest) { request.Hub.Direction = "outbound" }},
		{"missing_evidence", func(request *InboxReplyRequest) { request.Hub.VisibilityEvidence = nil }},
		{"wrong_audience", func(request *InboxReplyRequest) { request.Hub.AudienceJSON = model.JSONStrings{"buyer-b"} }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			request := customerSessionBridgeReplyRequest()
			scenario.change(request)
			local := &faIM01Local{}
			dispatch := &faIM01Dispatch{sent: true}
			ctx := tenant.WithTenantID(context.Background(), 71)
			delivery, message, err := newFAIM01Svc(dispatch, local).Reply(ctx, request)
			if dispatch.calls != 0 || local.calls != 0 || message != nil {
				t.Fatalf("目标不完整或不匹配应在写入前拒绝，实际本地写入=%d 外发=%d 结果=%+v", local.calls, dispatch.calls, delivery)
			}
			if err == nil && (delivery == nil || (delivery.Status != InboxReplyFailed && delivery.Status != InboxReplyNoRoute)) {
				t.Fatalf("目标不安全应明确拒绝，实际=%+v", delivery)
			}
		})
	}
}

func TestCustomerSessionDelivery_BridgeQueueIsNotPlatformConfirmation(t *testing.T) {
	request := customerSessionBridgeReplyRequest()
	ctx := tenant.WithTenantID(context.Background(), 71)
	var localWrites, submissions int
	var correlationID string
	outbound := &InboxReplyOutboundService{
		localSend: func(ctx context.Context, sessionID, content, senderID, senderName string) (*model.SessionMessage, error) {
			localWrites++
			correlationID = OutboundCorrelationFromContext(ctx)
			return &model.SessionMessage{
				ID:            81,
				SessionID:     sessionID,
				CorrelationID: correlationID,
				Content:       content,
				SenderID:      senderID,
				SenderName:    senderName,
			}, nil
		},
		dispatch: func(ctx context.Context, channel WebhookChannel, accountID, eventID, content string, hub *model.MessageHub) (bool, string, error) {
			submissions++
			if channel != WebhookChannel(normalizeServiceGroupCode(string(request.GroupCode))) || accountID != "41" || hub == nil || hub.ConversationID != "channel-thread-a" || hub.SenderID != "buyer-a" {
				t.Fatalf("应只向原渠道会话和客户提交，实际渠道=%s 账号=%s 目标=%+v", channel, accountID, hub)
			}
			if OutboundOriginFromContext(ctx) != OutboundOriginHuman || outboundSessionIDFromContext(ctx) != request.SessionID {
				t.Fatalf("人工回复应沿用原客服会话，实际来源=%q 会话=%q", OutboundOriginFromContext(ctx), outboundSessionIDFromContext(ctx))
			}
			if eventID == "" || content != request.Content || correlationID == "" || OutboundCorrelationFromContext(ctx) != correlationID {
				t.Fatalf("本地消息与出站应共享内容和关联标识，实际事件=%q 本地关联=%q 出站关联=%q", eventID, correlationID, OutboundCorrelationFromContext(ctx))
			}
			return true, "", nil
		},
	}
	delivery, message, err := outbound.Reply(ctx, request)
	if err != nil || localWrites != 1 || submissions != 1 || message == nil || message.ID != 81 || message.SessionID != request.SessionID {
		t.Fatalf("一次人工回复应仅保存一次、提交一次，实际本地写入=%d 提交=%d 消息=%+v 错误=%v", localWrites, submissions, message, err)
	}
	if delivery == nil || delivery.Status != "queued" || delivery.PlatformMsgID != "" || message.DeliveredAt != nil {
		t.Fatalf("桥接仅入队，未收到平台回执应返回 queued，实际=%+v", delivery)
	}
}

func TestCustomerSessionDelivery_UncertainSettlementMustNotInviteResubmission(t *testing.T) {
	request := customerSessionBridgeReplyRequest()
	ctx := tenant.WithTenantID(context.Background(), 71)
	local := &faIM01Local{}
	dispatch := &faIM01Dispatch{sent: true, err: context.DeadlineExceeded}
	delivery, message, err := newFAIM01Svc(dispatch, local).Reply(ctx, request)
	if err != nil || message == nil || local.calls != 1 || dispatch.calls != 1 {
		t.Fatalf("已交接后结算超时应保留原消息，实际本地写入=%d 提交=%d 错误=%v", local.calls, dispatch.calls, err)
	}
	if delivery == nil || delivery.Status != "unknown" {
		t.Fatalf("已交接后结算超时应标记 unknown 等待核对，实际=%+v", delivery)
	}
}

package service

import (
	"context"

	"hivemtk-user/internal/pkg/tracing"
)

type bridgeOutboxSender struct{ svc *WebhookService }

func (x *bridgeOutboxSender) Channel() WebhookChannel { return "" }

func (x *bridgeOutboxSender) Send(ctx context.Context, req *OutboundRequest) *OutboundResult {
	fail := outboundFailHandler(req)
	failUntracked := req.FailUntracked
	if failUntracked == nil {
		failUntracked = fail
	}
	sent := x.svc.outboundBridge(ctx, req.Channel, req.AccountID, req.Payload, req.Content, req.Hub, req.Cards, req.CardsFallbackCount, fail, failUntracked)
	if !sent {
		return &OutboundResult{}
	}
	beginRecordedEnqueue := outboundCanonicalFromContext(ctx) != nil
	if req.Hub != nil && !beginRecordedEnqueue {
		span := tracing.Start(ctx, tracing.NodeOutboundEnqueue).
			Input(map[string]any{"channel": string(req.Channel), "account_id": req.AccountID, "conv_id": req.Hub.ConversationID}).
			Expected("回复实际落库并进入可认领队列；不是平台送达").
			TraceID(req.Hub.TraceID).
			MsgID(req.Hub.MsgID).
			Direction("outbound")
		if !isDelayedReplay(ctx) && x.replyAlreadyQueued(ctx, req) {
			duplicateErr := &ChannelError{
				Channel:   string(req.Channel),
				Category:  CategoryBadRequest,
				Retryable: false,
				Raw:       "duplicate reply already delivered/pending (same conv+content); needs human follow-up",
			}
			span.Abnormal(duplicateErr.Raw)
			span.End(nil, duplicateErr)
			failUntracked(duplicateErr)
			return &OutboundResult{}
		}
		span.End(nil, nil)
	}
	return &OutboundResult{Queued: true}
}

func (x *bridgeOutboxSender) replyAlreadyQueued(ctx context.Context, req *OutboundRequest) bool {
	if x.svc.delayedRepo == nil || req.Hub == nil || req.Hub.ID == 0 || req.Hub.ConversationID == "" || req.Content == "" {
		return false
	}
	existing, err := x.svc.delayedRepo.FindDuplicateBridgeOutbound(ctx, req.Hub.TenantID, string(req.Channel), req.AccountID, req.Hub.ConversationID, req.Content, req.Hub.ID)
	return err == nil && existing != nil
}

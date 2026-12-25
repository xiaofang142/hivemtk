package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSendOutbound_BridgeChannel_ExtraMetadata_P1_4(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{}, &model.ChannelGroup{}, &model.ChannelAccount{})
	releaseReplyClaimForTest(t, "evt-p14-1")
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	const (
		platform = "douyin"
		conv     = "conv-p14-1"
	)
	account := seedCanonicalOutboundAccount(t, db, 1, platform, "acct-p14-real")
	hub := &model.MessageHub{
		MsgID:          "mh:in-p14-1",
		GroupCode:      platform,
		AccountID:      account,
		Direction:      "inbound",
		MsgType:        "text",
		SenderID:       "sender-1",
		SenderName:     "客户甲",
		Content:        "原始消息",
		ConversationID: conv,
		SentAt:         time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("pre-create inbound failed: %v", err)
	}
	p := &ParsedPayload{
		EventID: "evt-p14-1",
		Sender:  "sender-1",
		Content: "原始消息",
		ChatID:  conv,
	}

	result := &HandleResult{
		HandlerType: model.HandlerTypeAI,
		AIReplied:   true,
		Confidence:  0.86,
		Reply:       "您好，关于代码二开请查看 Gitee AGPL-3.0 协议。",
		IntentType:  "inquiry",
	}
	ctx := AgentIDToContext(HandleResultToContext(context.Background(), result), "sales-prod-v1")
	useLegacyBridgeFixture(t)
	ctx = localBridgeSubmitContext(t, ctx, platform, account, "text")
	svc.sendOutbound(ctx, ChannelDouyin, account, p, result.Reply, hub, nil)

	var out model.MessageHub
	err := db.Where("direction = ? AND conversation_id = ?", "outbound", conv).
		Order("id DESC").First(&out).Error
	if err != nil {
		t.Fatalf("query outbound failed: %v", err)
	}

	if out.Extra == nil {
		t.Fatalf("outbound.Extra must not be nil, got nil (P1-4 修复目标)")
	}
	if v, _ := out.Extra["dm_target"].(string); v != "conv" {
		t.Errorf("Extra.dm_target expected 'conv', got %q", v)
	}
	if v, _ := out.Extra["scenario"].(string); v != "auto_reply" {
		t.Errorf("Extra.scenario expected 'auto_reply', got %q", v)
	}
	if v, _ := out.Extra["triggered_by"].(string); v != "ai_dispatch" {
		t.Errorf("Extra.triggered_by expected 'ai_dispatch', got %q", v)
	}
	if v, _ := out.Extra["agent_id"].(string); v != "sales-prod-v1" {
		t.Errorf("Extra.agent_id expected 'sales-prod-v1' (from ctx), got %q", v)
	}
	if v, _ := out.Extra["confidence"].(float64); v != 0.86 {
		t.Errorf("Extra.confidence expected 0.86 (from HandleResult), got %v", v)
	}
	if v, _ := out.Extra["intent"].(string); v != "inquiry" {
		t.Errorf("Extra.intent expected 'inquiry' (from HandleResult.IntentType), got %q", v)
	}
	if v, _ := out.Extra["handler_type"].(string); v != string(model.HandlerTypeAI) {
		t.Errorf("Extra.handler_type expected %q, got %q", model.HandlerTypeAI, v)
	}
}

func TestSendOutbound_PlaceholderAccount_Undeliverable_P1_4(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{})
	releaseReplyClaimForTest(t, "evt-p14-undel")
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	const (
		platform = "douyin"
		conv     = "conv-p14-undel"
	)
	hub := &model.MessageHub{
		MsgID:          "mh:in-p14-undel",
		GroupCode:      platform,
		AccountID:      "douyin-unknown",
		Direction:      "inbound",
		MsgType:        "text",
		SenderID:       "sender-undel",
		Content:        "原始消息",
		ConversationID: conv,
		SentAt:         time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("pre-create inbound failed: %v", err)
	}
	p := &ParsedPayload{EventID: "evt-p14-undel", Sender: "sender-undel", Content: "原始消息", ChatID: conv}

	result := &HandleResult{
		HandlerType: model.HandlerTypeAI,
		AIReplied:   true,
		Confidence:  0.7,
		Reply:       "AI 回复（但账号不可达）",
	}
	ctx := HandleResultToContext(context.Background(), result)
	useLegacyBridgeFixture(t)
	ctx = localBridgeSubmitContext(t, ctx, platform, hub.AccountID, "text")
	sent, sendErr := svc.sendOutbound(ctx, ChannelDouyin, hub.AccountID, p, result.Reply, hub, nil)
	ce := AsChannelError(sendErr)
	if sent || ce == nil || ce.Category != CategoryBadRequest || ce.Retryable {
		t.Fatalf("占位账号应明确拒绝且不可重试：sent=%v err=%v", sent, sendErr)
	}
	var count int64
	if err := db.Model(&model.MessageHub{}).Where("direction = ? AND conversation_id = ?", "outbound", conv).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("占位账号不得产生出站行，实际=%d", count)
	}
}

func TestSendOutbound_NoCtxResult_StillFillsStableFields_P1_4(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{}, &model.ChannelGroup{}, &model.ChannelAccount{})
	releaseReplyClaimForTest(t, "evt-p14-noctx")
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	const (
		platform = "douyin"
		conv     = "conv-p14-noctx-1"
	)
	account := seedCanonicalOutboundAccount(t, db, 1, platform, "acct-p14-noctx")
	hub := &model.MessageHub{
		MsgID:          "mh:in-p14-noctx",
		GroupCode:      platform,
		AccountID:      account,
		Direction:      "inbound",
		MsgType:        "text",
		SenderID:       "sender-1",
		Content:        "原始消息",
		ConversationID: conv,
		SentAt:         time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("pre-create inbound failed: %v", err)
	}
	p := &ParsedPayload{EventID: "evt-p14-noctx", Sender: "sender-1", Content: "原始消息", ChatID: conv}

	useLegacyBridgeFixture(t)

	ctx := localBridgeSubmitContext(t, context.Background(), platform, account, "text")
	svc.sendOutbound(ctx, ChannelDouyin, account, p, "AI 回复（无 HandleResult）", hub, nil)

	var out model.MessageHub
	err := db.Where("direction = ? AND conversation_id = ?", "outbound", conv).
		Order("id DESC").First(&out).Error
	if err != nil {
		t.Fatalf("query outbound failed: %v", err)
	}
	if out.Extra == nil {
		t.Fatalf("outbound.Extra must not be nil even without ctx HandleResult")
	}
	for _, key := range []string{"dm_target", "scenario", "triggered_by"} {
		if _, ok := out.Extra[key]; !ok {
			t.Errorf("Extra.%s must exist even without ctx (stable field), got nil", key)
		}
	}
	if v, _ := out.Extra["agent_id"].(string); v != "unknown" {
		t.Errorf("Extra.agent_id expected 'unknown' (no ctx), got %q", v)
	}
}

func TestEnqueueDelayedOutbound(t *testing.T) {
	db := delayedReplayTestDB(t)
	svc := newOutboundParityService(t, db)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	hub := seedDelayedAIOutbound(t, db, ctx, ChannelXiaohongshu, "conv-h3-1", "延迟回复内容", model.DelayedKindQuietHours)
	ctx = OutboundCorrelationToContext(ctx, hubCorrelationID(hub.Extra))
	p := &ParsedPayload{EventID: "evt-h3-1", Sender: hub.ReceiverID, Content: "原始消息"}
	ok := svc.enqueueDelayedOutbound(ctx, ChannelXiaohongshu, hub.AccountID, p, hub.Content, hub, nil)
	if ok {
		t.Fatal("退役静默入口必须拒绝入队")
	}
	var taskCount int64
	if err := db.WithContext(ctx).Model(&DelayedOutboundReply{}).Count(&taskCount).Error; err != nil || taskCount != 0 {
		t.Fatalf("退役静默暂存必须回滚，不得留下可投递任务，数量 %d，错误 %v", taskCount, err)
	}
	stored := readOutboundParityRow(t, db, ChannelXiaohongshu, hubCorrelationID(hub.Extra))
	if stored.ID != hub.ID || stored.MsgID != hub.MsgID || stored.Content != hub.Content || stored.Status != OutboundStatusPending || stored.Extra["quiet_hours_hold"] != true || stored.PushAttempts != 0 {
		t.Fatal("拒绝退役静默入队不得篡改正式出站身份、隔离标记或投递预算")
	}
}

func TestDispatchDueDelayedOutbound(t *testing.T) {
	db := delayedReplayTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	svc := NewWebhookService()
	defer svc.Stop(ctx)
	original, due := seedPendingAIReplay(t, db, ctx, "conv-h3-d", "due", model.DelayedKindSendRetry, time.Now().Add(-time.Minute))
	futureOriginal, future := seedPendingAIReplay(t, db, ctx, "conv-h3-f", "future", model.DelayedKindSendRetry, time.Now().Add(time.Hour))
	seedReplayAISession(t, db, ctx, due)
	seedReplayAISession(t, db, ctx, future)
	installDelayedBridgeAuthorization(t, due)
	svc.dispatchDueDelayedOutbound(ctx)
	svc.dispatchDueDelayedOutbound(ctx)
	after := readDelayed(t, db, due.ID)
	if after.Status != model.DelayedStatusSent || after.SentAt == nil || after.Attempts != 0 || after.LeaseUntil != nil {
		t.Fatalf("到期回复应交接并结算一次，状态 %s，原因 %s", after.Status, after.LastError)
	}
	futAfter := readDelayed(t, db, future.ID)
	if futAfter.Status != model.DelayedStatusPending || futAfter.ClaimToken != "" || futAfter.Attempts != 0 {
		t.Errorf("未到期记录应保持 pending，got %q", futAfter.Status)
	}
	var count int64
	if err := db.WithContext(ctx).Model(&DelayedOutboundReply{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("重复派发不应产生额外任务，实际 %d 条，错误 %v", count, err)
	}
	assertDelayedBridgeClaim(t, db, ctx, original, true)
	assertDelayedBridgeClaim(t, db, ctx, futureOriginal, false)
}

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
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{}, &model.Channel{}, &model.ChannelAccount{})
	// -count=N 隔离：释放上一轮固定 EventID 的出站认领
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
		Platform:       platform,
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
		// MD-05：意图类型走批准输出字段（出站侧不再拆 SalesResponse 嵌套 nil 链）。
		IntentType: "inquiry",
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

// 占位账号（前端 getAccountId DOM 兜底失败 → account_id=*-unknown）必须被识别为
// 非法显式账号，在出站入库前拒绝，避免污染出库队列。
func TestSendOutbound_PlaceholderAccount_Undeliverable_P1_4(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{})
	// -count=N 隔离：释放上一轮固定 EventID 的出站认领
	releaseReplyClaimForTest(t, "evt-p14-undel")
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	const (
		platform = "douyin"
		conv     = "conv-p14-undel"
	)
	hub := &model.MessageHub{
		MsgID:          "mh:in-p14-undel",
		Platform:       platform,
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

// ctx 没有 HandleResult（异常路径,如 runAIGeneration panic 后兜底）时,Extra 仍要
// 有稳定的 dm_target/scenario/triggered_by，但 confidence/intent/handler_type 缺省
// 显式填空为 "unknown"（不允许 nil，否则 trace_learning group by key 漂移）。
func TestSendOutbound_NoCtxResult_StillFillsStableFields_P1_4(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &model.InboxConversation{}, &model.Channel{}, &model.ChannelAccount{})
	// -count=N 隔离：释放上一轮固定 EventID 的出站认领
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
		Platform:       platform,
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

// TestIsAIReplyQuietHours_Boundaries 静默窗口边界：22:59 放行 / 23:00 起 / 06:59 内 / 07:00 放行
func TestIsAIReplyQuietHours_Boundaries(t *testing.T) {
	cases := []struct {
		hour, minute int
		want         bool
	}{
		{22, 59, false},
		{23, 0, true},
		{23, 1, true},
		{0, 0, true},
		{6, 59, true},
		{7, 0, false},
		{12, 0, false},
	}
	for _, c := range cases {
		ts := time.Date(2026, 8, 20, c.hour, c.minute, 0, 0, cstZone)
		if got := isAIReplyQuietHours(ts); got != c.want {
			t.Errorf("isAIReplyQuietHours(%02d:%02d CST) = %v, want %v", c.hour, c.minute, got, c.want)
		}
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
	if !ok {
		t.Fatal("入队应成功")
	}
	var rec DelayedOutboundReply
	if err := db.WithContext(ctx).First(&rec).Error; err != nil {
		t.Fatalf("查询延迟记录失败: %v", err)
	}
	if rec.Status != "pending" {
		t.Errorf("status 应为 pending，got %q", rec.Status)
	}
	if rec.Platform != string(ChannelXiaohongshu) || rec.ConversationID != "conv-h3-1" || rec.Content != "延迟回复内容" {
		t.Errorf("字段不符: %+v", rec)
	}
	if rec.Kind != model.DelayedKindQuietHours || rec.TenantID != hub.TenantID || rec.AccountID != hub.AccountID || rec.SenderID != hub.ReceiverID ||
		rec.CorrelationID != hubCorrelationID(hub.Extra) || rec.HubExtra["quiet_hours_hold"] != true || rec.HubExtra["reply_message_batch_id"] != hub.Extra["reply_message_batch_id"] {
		t.Fatal("静默入队必须继承正式出站的租户、账号、接收人、关联键和批次")
	}
	assertDelayedBridgeClaim(t, db, ctx, hub, false)

	sendAtCST := rec.SendAt.In(cstZone)
	if !rec.SendAt.After(time.Now()) {
		t.Errorf("SendAt 应在未来，got %s", rec.SendAt)
	}
	if sendAtCST.Hour() != aiReplyQuietEndHour || sendAtCST.Minute() != 0 {
		t.Errorf("SendAt 应为 07:00 CST 首发点，got %s", sendAtCST)
	}
}

func TestDispatchDueDelayedOutbound(t *testing.T) {
	db := delayedReplayTestDB(t)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	svc := NewWebhookService()
	defer svc.Stop(ctx)
	original, due := seedPendingAIReplay(t, db, ctx, "conv-h3-d", "due", model.DelayedKindQuietHours, time.Now().Add(-time.Minute))
	futureOriginal, future := seedPendingAIReplay(t, db, ctx, "conv-h3-f", "future", model.DelayedKindQuietHours, time.Now().Add(time.Hour))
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

// TestDelayedReplayContext 重放标记 ctx 生效（防循环入队）
func TestDelayedReplayContext(t *testing.T) {
	ctx := context.Background()
	if isDelayedReplay(ctx) {
		t.Error("普通 ctx 不应为重放路径")
	}
	if !isDelayedReplay(DelayedReplayToContext(ctx)) {
		t.Error("标记后的 ctx 应为重放路径")
	}
}

func init() {
	storeAIReplyQuietHoursFn(func(time.Time) bool { return false })
}

// TestSendOutbound_QuietHoursDefersToQueue H-3 端到端：窗口内 AI 回复不直发，入延迟队列
func TestSendOutbound_QuietHoursDefersToQueue(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{}, &DelayedOutboundReply{}, &model.Channel{}, &model.ChannelAccount{})
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	orig := loadAIReplyQuietHoursFn()
	storeAIReplyQuietHoursFn(func(time.Time) bool { return true })
	defer func() { storeAIReplyQuietHoursFn(orig) }()

	const (
		platform = "douyin"
		conv     = "conv-h3-e2e"
	)
	account := seedCanonicalOutboundAccount(t, db, 1, platform, "acct-h3-e2e")
	hub := &model.MessageHub{
		MsgID: "mh:in-h3-e2e", Platform: platform, AccountID: account, Direction: "inbound",
		MsgType: "text", SenderID: "sender-h3", Content: "原始消息", ConversationID: conv, SentAt: time.Now(),
	}
	if err := db.Create(hub).Error; err != nil {
		t.Fatalf("pre-create inbound failed: %v", err)
	}
	p := &ParsedPayload{EventID: "evt-h3-e2e", Sender: "sender-h3", Content: "原始消息", ChatID: conv}

	useLegacyBridgeFixture(t)

	ctx := localBridgeSubmitContext(t, context.Background(), platform, account, "text")
	svc.sendOutbound(ctx, ChannelDouyin, account, p, "夜间回复", hub, nil)

	var cnt int64
	db.Model(&DelayedOutboundReply{}).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("quiet hours 内应入延迟队列 1 条，got %d", cnt)
	}
	var deliveredCnt int64
	db.Model(&model.MessageHub{}).Where("direction = ? AND conversation_id = ? AND status != ?", "outbound", conv, OutboundStatusPending).Count(&deliveredCnt)
	if deliveredCnt != 0 {
		t.Errorf("延迟期间不应产生已投递出站消息，got %d", deliveredCnt)
	}
	var pendingCnt int64
	db.Model(&model.MessageHub{}).Where("direction = ? AND conversation_id = ? AND status = ?", "outbound", conv, OutboundStatusPending).Count(&pendingCnt)
	if pendingCnt != 1 {
		t.Errorf("延迟期间应只保留 1 条 canonical pending 行供重放，got %d", pendingCnt)
	}
}

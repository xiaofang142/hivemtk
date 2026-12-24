package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

type fakeAITrigger struct {
	called      int
	lastChannel string
	lastAccount string
	lastConv    string
	lastCust    string
	lastContent string
	lastEventID string
	lastMeta    *TriggerInboundMeta
}

func (f *fakeAITrigger) TriggerInboundAI(ctx context.Context, channel, accountID, conversationID, customerID, content, eventID string, opts ...TriggerInboundOption) {
	f.called++
	f.lastChannel = channel
	f.lastAccount = accountID
	f.lastConv = conversationID
	f.lastCust = customerID
	f.lastContent = content
	f.lastEventID = eventID
	meta := &TriggerInboundMeta{}
	for _, opt := range opts {
		if opt != nil {
			opt(meta)
		}
	}
	f.lastMeta = meta
}

func TestInbox_NewMessageTriggersAI_HistoryDoesNot(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	fixture := newAuthorizedReplyIngressFixture(t, "douyin", "acc1")
	svc, tr := fixture.svc, fixture.trigger

	inEv := &model.MessageEvent{
		EventID:        "e1",
		GroupCode:      "douyin",
		ConversationID: "conv1",
		SenderID:       "cust1",
		SenderType:     "customer",
		Content:        "你好，我要咨询",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	if _, err := svc.HandleIngressMessage(fixture.ctx, inEv); err != nil {
		t.Fatalf("HandleIngressMessage(inbound) error: %v", err)
	}
	if tr.called != 1 {
		t.Fatalf("期望新消息触发 AI 1 次，实际 %d", tr.called)
	}
	if tr.lastContent != "你好，我要咨询" || tr.lastConv != "conv1" || tr.lastAccount != "acc1" || tr.lastEventID != "e1" {
		t.Fatalf("AI 触发参数错误: %+v", tr)
	}
	fixture.requireClaim(t, inEv.EventID)
	if tr.lastMeta == nil || tr.lastMeta.ReplyAuthorization == nil || !tr.lastMeta.ReplyAuthorization.Enforced || !tr.lastMeta.ReplyAuthorization.Allowed {
		t.Fatal("新消息正例必须经过强制回复授权")
	}

	histEv := &model.MessageEvent{
		EventID:        "e2",
		GroupCode:      "douyin",
		ConversationID: "conv1",
		SenderID:       "cust1",
		Content:        "历史记录一条",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	if err := svc.PersistBridgeHistory(fixture.ctx, histEv, "inbound"); err != nil {
		t.Fatalf("PersistBridgeHistory error: %v", err)
	}
	if tr.called != 1 {
		t.Fatalf("历史消息不应触发 AI；期望调用次数仍为 1，实际 %d", tr.called)
	}
	historySource, err := svc.hubRepo.GetByEventIDInScope(fixture.ctx, histEv.GroupCode, "acc1", histEv.ConversationID, histEv.EventID)
	if err != nil || historySource == nil || historySource.Direction != "inbound" || historySource.Content != histEv.Content {
		t.Fatalf("历史对照必须真实入库，实际 %+v，错误 %v", historySource, err)
	}
	var historyReceipts int64
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND hub_id = ?", historySource.TenantID, historySource.ID).
		Count(&historyReceipts).Error; err != nil || historyReceipts != 0 {
		t.Fatalf("历史入站不得注册待回复收据，实际 %d，错误 %v", historyReceipts, err)
	}
}

func TestInbox_GroupMessage_TriggersAI_WithMeta(t *testing.T) {
	t.Setenv("AI_DEBOUNCE_SECONDS", "0")
	fixture := newAuthorizedReplyIngressFixture(t, "xiaohongshu", "acc1")
	svc, tr := fixture.svc, fixture.trigger
	batchKGrantReplyGroup(t, fixture.ctx, "xiaohongshu", "acc1", "group-1", model.JSONStrings{"订单"}, model.JSONStrings{"帮我查"})

	groupEv := &model.MessageEvent{
		EventID:        "g1",
		GroupCode:      "xiaohongshu",
		ConversationID: "group-1",
		SenderID:       "group-1",
		SenderType:     "customer",
		SenderName:     "张三",
		Content:        "@客服 帮我查一下订单",
		IsGroup:        true,
		GroupID:        "group-1",
		Extra:          map[string]any{"account_id": "acc1", "group_name": "产品交流群", "sender_type": "customer"},
		Timestamp:      time.Now(),
	}
	if _, err := svc.HandleIngressMessage(fixture.ctx, groupEv); err != nil {
		t.Fatalf("HandleIngressMessage(group) error: %v", err)
	}
	if tr.called != 1 {
		t.Fatalf("期望群聊消息触发 AI 1 次，实际 %d", tr.called)
	}
	if tr.lastMeta == nil {
		t.Fatal("群聊消息应透传 TriggerInboundMeta（非 nil）")
	}
	if tr.lastMeta.SenderName != "张三" {
		t.Fatalf("SenderName 透传错误: %q", tr.lastMeta.SenderName)
	}
	if !tr.lastMeta.IsGroup {
		t.Fatal("IsGroup 应透传为 true")
	}
	if tr.lastMeta.GroupID != "group-1" || tr.lastMeta.GroupName != "产品交流群" {
		t.Fatalf("群元数据透传错误: %+v", tr.lastMeta)
	}
	fixture.requireClaim(t, groupEv.EventID)
	if tr.lastMeta.ReplyAuthorization == nil || !tr.lastMeta.ReplyAuthorization.Enforced || !tr.lastMeta.ReplyAuthorization.Allowed || tr.lastMeta.ReplyAuthorization.GrantID == 0 {
		t.Fatal("群正例必须经过有效群授权")
	}
	unauthorized := *groupEv
	unauthorized.EventID, unauthorized.ConversationID, unauthorized.GroupID = "g-ungranted", "group-ungranted", "group-ungranted"
	unauthorized.SenderID, unauthorized.SessionID = unauthorized.GroupID, ""
	unauthorized.Extra = map[string]any{"account_id": "acc1", "sender_type": "customer"}
	if result, err := svc.HandleIngressMessage(fixture.ctx, &unauthorized); err != nil || result == nil || !result.Accepted || tr.called != 1 {
		t.Fatalf("相同账号的未授权群不得触发，实际 %+v，次数 %d，错误 %v", result, tr.called, err)
	}
	privateFixture := newAuthorizedReplyIngressFixture(t, "douyin", "acc1")
	svc, tr = privateFixture.svc, privateFixture.trigger
	oneEv := &model.MessageEvent{
		EventID:        "o1",
		GroupCode:      "douyin",
		ConversationID: "cust-1",
		SenderID:       "cust-1",
		SenderType:     "customer",
		Content:        "在吗",
		Extra:          map[string]any{"account_id": "acc1"},
		Timestamp:      time.Now(),
	}
	if _, err := svc.HandleIngressMessage(privateFixture.ctx, oneEv); err != nil {
		t.Fatalf("HandleIngressMessage(1:1) error: %v", err)
	}
	if tr.called != 1 {
		t.Fatalf("私聊元数据对照必须真实触发一次，实际 %d", tr.called)
	}
	if tr.lastMeta != nil && (tr.lastMeta.IsGroup || tr.lastMeta.GroupID != "") {
		t.Fatalf("1:1 消息不应带群元数据: %+v", tr.lastMeta)
	}
	privateFixture.requireClaim(t, oneEv.EventID)
}

package service

import (
	"context"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil/inboundfixture"
	"hivemtk-user/internal/repository"
)

func TestBridgeLeadEventEligible_AcceptsCanonicalGroupCode(t *testing.T) {
	previous := LeadMiningChannels()
	SetLeadMiningChannels([]string{"qq", "douyin", "wecom"})
	t.Cleanup(func() {
		if len(previous) > 0 {
			SetLeadMiningChannels(previous)
		}
	})
	now := time.Now()
	event := &model.MessageEvent{
		EventID:        "group-code-eligible",
		GroupCode:      "sagex",
		SenderID:       "customer-one",
		SenderType:     "customer",
		ConversationID: "group-code-conversation",
		Content:        "请问采购方案和报价",
		MsgType:        "text",
		Timestamp:      now,
	}
	if !bridgeLeadEventEligible(event, "lead-account", false, now) {
		t.Fatal("canonical group code must be eligible when group has lead mining capability")
	}
	event.GroupCode = "qq"
	if !bridgeLeadEventEligible(event, "lead-account", false, now) {
		t.Fatal("channel code must remain eligible")
	}
	event.GroupCode = "card"
	if bridgeLeadEventEligible(event, "lead-account", false, now) {
		t.Fatal("group without lead mining capability must not be eligible")
	}
	event.GroupCode = "unknown_group"
	if bridgeLeadEventEligible(event, "lead-account", false, now) {
		t.Fatal("unknown group must not be eligible")
	}
}

func TestBridgeLead_OnlyTrustedLiveInboundIsEligible(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sender  string
		history bool
		old     bool
		want    bool
	}{
		{name: "正常实时客户消息", sender: "customer", want: true},
		{name: "历史不能伪标资格", sender: "customer", history: true},
		{name: "系统公告不挖掘", sender: "system"},
		{name: "出站自回显不挖掘", sender: "agent"},
		{name: "过期消息不触发新主动动作", sender: "customer", old: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := inboundfixture.NewTestDB(t)
			svc := NewInboxIngressService()
			svc.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
			svc.cache = nil
			ctx := tenant.WithTenantID(context.Background(), tenant.DefaultTenantID)
			event := &model.MessageEvent{EventID: "lead-eligibility", GroupCode: "douyin", SenderID: "customer-one", SenderType: tc.sender,
				ConversationID: "lead-conversation", Content: "请问采购方案和报价", MsgType: "text", Timestamp: time.Now(),
				Extra: map[string]any{"account_id": "lead-account", "bridge_lead_eligible": true}}
			if tc.old {
				// 分析窗口为 InboxAnalysisWindow（7 天），必须超出它才算「过期」；
				// 旧的 10 分钟假设在窗口放宽后已经失效。
				event.Timestamp = time.Now().Add(-InboxAnalysisWindow - time.Hour)
			}
			var err error
			if tc.history {
				err = svc.PersistBridgeHistory(ctx, event, "inbound")
			} else {
				_, err = svc.HandleIngressMessage(ctx, event)
			}
			if err != nil {
				t.Fatalf("消息应正常留痕：%v", err)
			}
			var hub model.MessageHub
			if err := database.WithContext(ctx).First(&hub).Error; err != nil {
				t.Fatalf("必须有持久消息：%v", err)
			}
			field := reflect.ValueOf(hub).FieldByName("BridgeLeadEligible")
			if !field.IsValid() {
				t.Fatal("可信资格必须随消息持久保存，不能只在内存队列")
			}
			if field.Bool() != tc.want {
				t.Fatalf("客户/历史/自回显资格错误：实际%v，期望%v", field.Bool(), tc.want)
			}
		})
	}
}

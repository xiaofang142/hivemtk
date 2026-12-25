package model

import (
	"context"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelRouteModelsFillGroupCodeFromLegacyFields(t *testing.T) {
	message := &MessageHub{GroupCode: "douyin"}
	if err := message.BeforeSave(nil); err != nil || message.GroupCode != "sagex" {
		t.Fatalf("message hub group code=%q err=%v", message.GroupCode, err)
	}
	conversation := &InboxConversation{GroupCode: "telegram"}
	if err := conversation.BeforeSave(nil); err != nil || conversation.GroupCode != "telegram" {
		t.Fatalf("inbox conversation group code=%q err=%v", conversation.GroupCode, err)
	}
	event := &WebhookEvent{GroupCode: "unknown_legacy"}
	if err := event.BeforeSave(nil); err != nil || event.GroupCode != "custom" {
		t.Fatalf("webhook event group code=%q err=%v", event.GroupCode, err)
	}
	binding := &ChannelAgentBinding{GroupCode: "xiaohongshu"}
	if err := binding.BeforeSave(nil); err != nil || binding.GroupCode != "sagex" {
		t.Fatalf("agent binding group code=%q err=%v", binding.GroupCode, err)
	}
	bridgeAccount := &BridgeAccount{GroupCode: "wecom_listener"}
	if err := bridgeAccount.BeforeSave(nil); err != nil || bridgeAccount.GroupCode != "sagex" {
		t.Fatalf("bridge account group code=%q err=%v", bridgeAccount.GroupCode, err)
	}
	platformAccount := &PlatformChannelAccount{GroupCode: "feishu"}
	if err := platformAccount.BeforeSave(nil); err != nil || platformAccount.GroupCode != "feishu" {
		t.Fatalf("platform channel account group code=%q err=%v", platformAccount.GroupCode, err)
	}
	delayed := &DelayedOutboundReply{GroupCode: "whatsapp"}
	if err := delayed.BeforeSave(nil); err != nil || delayed.GroupCode != "whatsapp" {
		t.Fatalf("delayed outbound group code=%q err=%v", delayed.GroupCode, err)
	}
}

func TestChannelRouteModelHooksPreserveExplicitAndEmptyValues(t *testing.T) {
	message := &MessageHub{GroupCode: "  SageX "}
	if err := message.BeforeSave(nil); err != nil || message.GroupCode != "sagex" {
		t.Fatalf("explicit group code=%q err=%v", message.GroupCode, err)
	}
	bridgeAccount := &BridgeAccount{}
	if err := bridgeAccount.BeforeSave(nil); err != nil || bridgeAccount.GroupCode != "" {
		t.Fatalf("empty group code=%q err=%v", bridgeAccount.GroupCode, err)
	}
	var nilMessage *MessageHub
	if err := nilMessage.BeforeSave(nil); err != nil {
		t.Fatalf("nil message hook error=%v", err)
	}
}

func TestChannelRouteModelHooksPreserveDatabaseCustomCodes(t *testing.T) {
	database := testutil.NewTestDB(t, &ChannelGroup{}, &ChannelAccount{}, &ChannelEventAudit{}, &IntegrationAccount{}, &CustomerSession{})
	ctx := tenant.WithSystemScope(context.Background())
	custom := ChannelGroup{Code: " Shop_Custom ", Name: "自定义分组", Enabled: true}
	if err := database.WithContext(ctx).Create(&custom).Error; err != nil {
		t.Fatalf("create custom group: %v", err)
	}
	if custom.Code != "shop_custom" {
		t.Fatalf("group code=%q want shop_custom", custom.Code)
	}
	account := ChannelAccount{TenantID: 1, GroupCode: "shop_custom", Name: "custom", IdentifyCode: "cid_custom", Status: 1, DataScope: "{}"}
	if err := database.WithContext(ctx).Create(&account).Error; err != nil {
		t.Fatalf("create custom account: %v", err)
	}
	var stored ChannelAccount
	if err := database.WithContext(ctx).Where("id = ?", account.ID).Take(&stored).Error; err != nil || stored.GroupCode != "shop_custom" {
		t.Fatalf("stored custom account=%+v err=%v", stored, err)
	}
	legacy := ChannelAccount{TenantID: 1, GroupCode: "qq", Name: "legacy", IdentifyCode: "cid_legacy", Status: 1, DataScope: "{}"}
	if err := database.WithContext(ctx).Create(&legacy).Error; err != nil {
		t.Fatalf("create legacy account: %v", err)
	}
	if legacy.GroupCode != "sagex" {
		t.Fatalf("legacy account group=%q want sagex", legacy.GroupCode)
	}
	unknown := ChannelEventAudit{TenantID: 1, GroupCode: "unknown_legacy", AccountID: "a", ChannelMsgID: "m", EventType: "message"}
	if err := unknown.BeforeSave(nil); err != nil || unknown.GroupCode != "custom" {
		t.Fatalf("unknown legacy audit group=%q err=%v", unknown.GroupCode, err)
	}
	audit := ChannelEventAudit{TenantID: 1, GroupCode: "douyin", AccountID: "a", ChannelMsgID: "m", EventType: "message"}
	if err := database.WithContext(ctx).Create(&audit).Error; err != nil {
		t.Fatalf("create audit: %v", err)
	}
	if audit.GroupCode != "sagex" {
		t.Fatalf("audit group=%q want sagex", audit.GroupCode)
	}
	integration := IntegrationAccount{GroupCode: "douyin", AccountName: "integration"}
	if err := database.WithContext(ctx).Create(&integration).Error; err != nil {
		t.Fatalf("create integration account: %v", err)
	}
	if integration.GroupCode != "douyin" {
		t.Fatalf("integration platform group=%q want douyin", integration.GroupCode)
	}
	integrationUnknown := IntegrationAccount{GroupCode: "ERP_Custom", AccountName: "erp"}
	if err := integrationUnknown.BeforeSave(nil); err != nil || integrationUnknown.GroupCode != "erp_custom" {
		t.Fatalf("integration unknown group=%q err=%v", integrationUnknown.GroupCode, err)
	}
	session := CustomerSession{SessionID: "s-hook-order", GroupCode: "chat", AccountID: "shop", UserID: "u-1"}
	if err := database.WithContext(ctx).Create(&session).Error; err != nil {
		t.Fatalf("create customer session after custom group lookup: %v", err)
	}
	if session.GroupCode != "custom" {
		t.Fatalf("unknown session group=%q want custom", session.GroupCode)
	}
}

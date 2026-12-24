package model

import "testing"

func TestChannelRouteModelsFillGroupCodeFromLegacyFields(t *testing.T) {
	message := &MessageHub{Platform: "douyin"}
	if err := message.BeforeSave(nil); err != nil || message.GroupCode != "sagex" {
		t.Fatalf("message hub group code=%q err=%v", message.GroupCode, err)
	}
	conversation := &InboxConversation{Platform: "telegram"}
	if err := conversation.BeforeSave(nil); err != nil || conversation.GroupCode != "telegram" {
		t.Fatalf("inbox conversation group code=%q err=%v", conversation.GroupCode, err)
	}
	event := &WebhookEvent{Platform: "unknown_legacy"}
	if err := event.BeforeSave(nil); err != nil || event.GroupCode != "custom" {
		t.Fatalf("webhook event group code=%q err=%v", event.GroupCode, err)
	}
	binding := &ChannelAgentBinding{ChannelType: "xiaohongshu"}
	if err := binding.BeforeSave(nil); err != nil || binding.GroupCode != "sagex" {
		t.Fatalf("agent binding group code=%q err=%v", binding.GroupCode, err)
	}
	bridgeAccount := &BridgeAccount{Channel: "wecom_listener"}
	if err := bridgeAccount.BeforeSave(nil); err != nil || bridgeAccount.GroupCode != "sagex" {
		t.Fatalf("bridge account group code=%q err=%v", bridgeAccount.GroupCode, err)
	}
	platformAccount := &PlatformChannelAccount{Platform: "feishu"}
	if err := platformAccount.BeforeSave(nil); err != nil || platformAccount.GroupCode != "feishu" {
		t.Fatalf("platform channel account group code=%q err=%v", platformAccount.GroupCode, err)
	}
	delayed := &DelayedOutboundReply{Platform: "whatsapp"}
	if err := delayed.BeforeSave(nil); err != nil || delayed.GroupCode != "whatsapp" {
		t.Fatalf("delayed outbound group code=%q err=%v", delayed.GroupCode, err)
	}
}

func TestChannelRouteModelHooksPreserveExplicitAndEmptyValues(t *testing.T) {
	message := &MessageHub{Platform: "douyin", GroupCode: "  SageX "}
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

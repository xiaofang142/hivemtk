package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

func TestLeadMiningChannelCapabilityProjection(t *testing.T) {
	SetLeadMiningChannels([]string{"personal_wx", "qq", "douyin"})
	defer SetLeadMiningChannels(nil)
	for _, ch := range []string{"personal_wx", "qq", "douyin"} {
		if !leadMiningChannelCapable(ch) {
			t.Fatalf("渠道 %s 应参与发掘", ch)
		}
	}
	if leadMiningChannelCapable("unknown_channel") {
		t.Fatal("未登记渠道不得参与发掘")
	}
}

func TestLeadMiningGroupCapabilityProjection(t *testing.T) {
	previous := LeadMiningChannels()
	SetLeadMiningChannels([]string{"qq", "douyin", "wecom"})
	t.Cleanup(func() {
		if len(previous) > 0 {
			SetLeadMiningChannels(previous)
		}
	})
	for _, group := range []string{"sagex", "qq", "douyin", "wecom"} {
		if !leadMiningGroupCapable(group) {
			t.Fatalf("分组 %s 下存在可发掘渠道，应参与发掘", group)
		}
	}
	for _, group := range []string{"card", "unknown_group", ""} {
		if leadMiningGroupCapable(group) {
			t.Fatalf("分组 %s 无发掘渠道，不得参与发掘", group)
		}
	}
}

func TestNotifyLeadMined_Gates(t *testing.T) {
	s := &WebhookService{}
	for _, hub := range []*model.MessageHub{
		nil,
		{},
		{Direction: "inbound", Content: ""},
		{Direction: "outbound", Content: "hi"},
		{Direction: "inbound", Content: "有货"},
	} {
		s.notifyLeadMined(context.Background(), hub)
	}
}

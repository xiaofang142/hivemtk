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

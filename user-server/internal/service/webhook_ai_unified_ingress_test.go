package service

import (
	"context"
	"testing"
)

func TestShouldTriggerAIForUnifiedIngress_ExplicitNamespace(t *testing.T) {
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	svc.SetSalesEngine(context.Background(), &SalesEngine{})

	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11", "channel") {
		t.Fatal("channel 命名空间应直接放行")
	}

	if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11", "platform") {
		t.Fatal("platform 命名空间不得回落到通道账号（qq_accounts 无行应拒绝）")
	}

	if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11", "") {
		t.Fatal("空命名空间不得推断账号归属")
	}

	for _, ns := range []string{"channel", "platform", ""} {
		if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "abc", ns) {
			t.Fatalf("非法账号 ID 不得放行 (ns=%s)", ns)
		}
	}

	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelDouyin, "12", AccountNamespaceChannel) {
		t.Fatal("无账号级 AI 开关的渠道不应被拦截")
	}

	if svc.shouldTriggerAI(context.Background(), ChannelQQ, "11") {
		t.Fatal("shouldTriggerAI 直连语义被放宽：平台账号缺失应返回 false")
	}
}

// A1：gateway 群消息没有官方「仅 @」语义，必须显式 mention/opt-in；
// 官方 webhook（无 ingress_entry=gateway）与桥接渠道保持原行为。
func TestGatewayGroupAIAllowed(t *testing.T) {
	cases := []struct {
		name    string
		channel string
		isGroup bool
		extra   map[string]any
		want    bool
	}{
		{"dm always allowed", "qq", false, map[string]any{"ingress_entry": "gateway"}, true},
		{"bridge group requires mention", "personal_wx", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"bridge group mention", "personal_wx", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, true},
		{"official path unaffected", "qq", true, map[string]any{}, true},
		{"gateway qq group default denied", "qq", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"gateway qq group mention bool", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, true},
		{"gateway qq group mention string", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": "TRUE"}, true},
		{"gateway qq group at_me", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.at_me": true}, true},
		{"gateway qq group opt-in", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.group_ai_enabled": "true"}, true},
		{"gateway feishu group denied", "feishu", true, map[string]any{"ingress_entry": "gateway"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := gatewayGroupAIAllowed(c.channel, c.isGroup, c.extra); got != c.want {
				t.Fatalf("gatewayGroupAIAllowed(%s, group=%v, %+v) = %v, want %v", c.channel, c.isGroup, c.extra, got, c.want)
			}
		})
	}
}

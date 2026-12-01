package service

import (
	"context"
	"testing"
)

// 2026-11-29 回归：统一入站（channelbus gateway / SageX）传的 accountID 是
// channel_accounts.id，不能先拿去 wecom/feishu/telegram/whatsapp/qq 的平台账号表里查。
// A2 进一步收紧：通道账号必须存在且渠道匹配时才按通道命名空间放行；否则回落平台账号开关，
// 避免两套自增 ID 碰撞时取错开关。
func TestShouldTriggerAIForUnifiedIngress_ExplicitNamespace(t *testing.T) {
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	svc.SetSalesEngine(context.Background(), &SalesEngine{})

	orig := channelAccountMatchesChannelFn
	t.Cleanup(func() { channelAccountMatchesChannelFn = orig })
	channelAccountMatchesChannelFn = func(context.Context, string, string) bool {
		return false // 显式 namespace 路径不得再查库推断
	}

	// channel 命名空间：入口已由识别码证明账号，不再查库/平台表。
	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11", "channel") {
		t.Fatal("channel 命名空间应直接放行")
	}

	// platform 命名空间：只认平台账号开关，不得回落到通道账号推断。
	channelAccountMatchesChannelFn = func(context.Context, string, string) bool { return true }
	if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11", "platform") {
		t.Fatal("platform 命名空间不得回落到通道账号（qq_accounts 无行应拒绝）")
	}

	// legacy 空命名空间：保留混合回落。
	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11", "") {
		t.Fatal("legacy 空命名空间应保留通道匹配回落")
	}

	// 非法账号 ID 在任何命名空间都拒绝。
	channelAccountMatchesChannelFn = func(context.Context, string, string) bool { return true }
	for _, ns := range []string{"channel", "platform", ""} {
		if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "abc", ns) {
			t.Fatalf("非法账号 ID 不得放行 (ns=%s)", ns)
		}
	}

	// 无账号级 AI 开关的渠道（桥接五端等）继续按默认语义放行。
	channelAccountMatchesChannelFn = func(context.Context, string, string) bool { return false }
	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelDouyin, "12", "") {
		t.Fatal("无账号级 AI 开关的渠道不应被拦截")
	}

	// 直连 webhook 路径语义不变：平台账号表查不到仍返回 false。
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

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

	for _, namespace := range []string{"channel", "platform", ""} {
		if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "abc", namespace) {
			t.Fatalf("非法账号 ID 不得放行 (namespace=%s)", namespace)
		}
		if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "0", namespace) {
			t.Fatalf("零账号 ID 不得放行 (namespace=%s)", namespace)
		}
	}

	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelDouyin, "12", AccountNamespaceChannel) {
		t.Fatal("无账号级 AI 开关的渠道不应被拦截")
	}

	if svc.shouldTriggerAI(context.Background(), ChannelQQ, "11") {
		t.Fatal("shouldTriggerAI 直连语义被放宽：平台账号缺失应返回 false")
	}
}

package service

import (
	"context"
	"testing"
)

// 2026-11-29 本地 E2E 回归：统一入站（channelbus gateway / SageX）传的 accountID 是
// channel_accounts.id，不能拿去 wecom/feishu/telegram/whatsapp/qq 的平台账号表里查。
// 查不到曾一律判「AI 已关闭」，导致 QQ（SageX 上报）触发决策全 ok、AI 调度 0 次。
func TestShouldTriggerAIForUnifiedIngress_NamespaceMismatch(t *testing.T) {
	svc := NewWebhookService()
	t.Cleanup(func() { svc.Stop(context.Background()) })
	// 销售引擎是硬前提（既有语义：未装配一律不触发）。
	svc.SetSalesEngine(context.Background(), &SalesEngine{})

	orig := channelAccountExistsFn
	t.Cleanup(func() { channelAccountExistsFn = orig })

	// 平台账号表（qq_accounts）没有 id=11 的行；channel_accounts 里有 → 统一入站必须放行。
	channelAccountExistsFn = func(context.Context, string) bool { return true }
	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11") {
		t.Fatal("channel_accounts 存在时统一入站被误判为 AI 关闭；QQ/SageX AI 链路会再次静默中断")
	}

	// 两边都查不到 → fail-closed。
	channelAccountExistsFn = func(context.Context, string) bool { return false }
	if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "11") {
		t.Fatal("平台账号与通道账号都不存在时必须拒绝")
	}

	// 直连 webhook 路径语义不变：平台账号表查不到仍返回 false。
	if svc.shouldTriggerAI(context.Background(), ChannelQQ, "11") {
		t.Fatal("shouldTriggerAI 直连语义被放宽：平台账号缺失应返回 false")
	}

	// 非法/空账号 ID 一律拒绝。
	channelAccountExistsFn = func(context.Context, string) bool { return true }
	if svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelQQ, "abc") {
		t.Fatal("非法账号 ID 不得放行")
	}

	// 无账号级 AI 开关的渠道（桥接五端等）继续直接放行。
	if !svc.shouldTriggerAIForUnifiedIngress(context.Background(), ChannelDouyin, "12") {
		t.Fatal("无账号级 AI 开关的渠道不应被拦截")
	}
}

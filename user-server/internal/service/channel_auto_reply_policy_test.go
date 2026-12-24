package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestChannelAutoReplyPolicy_DecidesByMarkerAndChannel(t *testing.T) {
	cases := []struct {
		name           string
		deniedMarkers  string
		deniedChannels string
		event          *model.MessageEvent
		wantAllowed    bool
		wantReason     string
		wantSource     string
	}{
		{
			name:          "default marker denylist blocks sagex event",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{GroupCode: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}},
			wantAllowed:   false,
			wantReason:    "sagex_notification",
			wantSource:    "marker:sagex",
		},
		{
			name:          "default marker denylist allows ctx sagex context metadata",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{GroupCode: "douyin", Extra: model.JSONMap{"ctx.sagex": true}},
			wantAllowed:   true,
			wantSource:    "default",
		},
		{
			name:          "default marker denylist blocks top-level sagex with ctx metadata",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{GroupCode: "personal_wx", Extra: model.JSONMap{"sagex": true, "ctx.sagex": true}},
			wantAllowed:   false,
			wantReason:    "sagex_notification",
			wantSource:    "marker:sagex",
		},
		{
			name:          "false ctx sagex is not a trusted source marker",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{GroupCode: "douyin", Extra: model.JSONMap{"ctx.sagex": false}},
			wantAllowed:   true,
		},
		{
			name:          "default marker denylist allows ordinary douyin event",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{GroupCode: "douyin", Extra: model.JSONMap{"account_namespace": "channel"}},
			wantAllowed:   true,
		},
		{
			name:          "empty marker denylist allows ctx sagex event",
			deniedMarkers: "",
			event:         &model.MessageEvent{GroupCode: "douyin", Extra: model.JSONMap{"ctx.sagex": true}},
			wantAllowed:   true,
		},
		{
			name:          "explicit ctx marker policy blocks its presence",
			deniedMarkers: "ctx.sagex",
			event:         &model.MessageEvent{GroupCode: "douyin", Extra: model.JSONMap{"ctx.sagex": false}},
			wantAllowed:   false,
			wantReason:    "ctx.sagex_notification",
			wantSource:    "marker:ctx.sagex",
		},
		{
			name:          "empty marker denylist allows sagex event",
			deniedMarkers: "",
			event:         &model.MessageEvent{GroupCode: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}},
			wantAllowed:   true,
		},
		{
			name:           "channel denylist blocks configured channel",
			deniedMarkers:  "",
			deniedChannels: "douyin",
			event:          &model.MessageEvent{GroupCode: "douyin", Extra: model.JSONMap{"account_id": "1"}},
			wantAllowed:    false,
			wantReason:     autoReplyReasonChannelPolicy,
		},
		{
			name:          "marker takes precedence over allowed channel",
			deniedMarkers: "sagex",
			event:         &model.MessageEvent{GroupCode: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}},
			wantAllowed:   false,
			wantReason:    "sagex_notification",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			policy := newChannelAutoReplyPolicy(tc.deniedMarkers, tc.deniedChannels)
			decision := policy.Decide(tc.event)
			if decision.Allowed != tc.wantAllowed {
				t.Fatalf("Allowed = %v, want %v (reason=%q)", decision.Allowed, tc.wantAllowed, decision.Reason)
			}
			if tc.wantReason != "" && decision.Reason != tc.wantReason {
				t.Fatalf("Reason = %q, want %q", decision.Reason, tc.wantReason)
			}
			if tc.wantSource != "" && decision.Source != tc.wantSource {
				t.Fatalf("Source = %q, want %q", decision.Source, tc.wantSource)
			}
		})
	}
}

func TestChannelAutoReplyPolicy_RecheckPreservesTopLevelNotificationSkip(t *testing.T) {
	restore := SetChannelAutoReplyPolicyForTest(autoReplyDefaultDeniedMarkers, "")
	t.Cleanup(restore)
	f := newReplyIngressFixture(t, "xiaohongshu", "acc-sagex")
	event := f.inbound("in-recheck-sagex", "conv-recheck-sagex", "请介绍产品", time.Now().Add(-time.Second))
	event.Extra[autoReplySageXMarker] = true
	event.Extra[autoReplySageXContextMarker] = true
	event.Extra[autoReplySageXSourcePackage] = "com.example.sagex"
	f.registerInbound(t, event)

	f.svc.RecheckUnrepliedAndTrigger(f.ctx, event.ConversationID, "", f.scope)
	if f.trigger.called != 0 {
		t.Fatalf("带顶层 sagex 标记的入站在补触发重建事件后仍不得触发 AI，实际调用 %d 次", f.trigger.called)
	}
}

func TestChannelAutoReplyPolicy_RecheckAllowsContextOnlyBridgeMessage(t *testing.T) {
	restore := SetChannelAutoReplyPolicyForTest(autoReplyDefaultDeniedMarkers, "")
	t.Cleanup(restore)
	f := newReplyIngressFixture(t, "xiaohongshu", "acc-sagex")
	event := f.inbound("in-recheck-ctx", "conv-recheck-ctx", "请介绍产品", time.Now().Add(-time.Second))
	event.Extra[autoReplySageXContextMarker] = true
	event.Extra[autoReplySageXSourcePackage] = "com.example.sagex"
	f.registerInbound(t, event)

	f.svc.RecheckUnrepliedAndTrigger(f.ctx, event.ConversationID, "", f.scope)
	if f.trigger.called == 0 {
		t.Fatal("仅带 ctx.sagex 上下文的桥接入站应允许补触发 AI")
	}
}

func TestChannelAutoReplyPolicy_RecoveryPreservesTopLevelNotificationSkip(t *testing.T) {
	restore := SetChannelAutoReplyPolicyForTest(autoReplyDefaultDeniedMarkers, "")
	t.Cleanup(restore)
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "conv-recovery-sagex", time.Now(), model.JSONMap{
		autoReplySageXMarker:        true,
		autoReplySageXContextMarker: true,
		autoReplySageXSourcePackage: "com.example.sagex",
	})
	f.seedTask(t, "conv-recovery-sagex")

	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatalf("SageX 补偿轮次失败：%v", err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("带顶层 sagex 标记的入站在补偿重建事件后仍不得触发 AI，实际调用 %d 次", f.trigger.called)
	}
	if row := f.loadRow(t, "conv-recovery-sagex"); row.Status != model.AIReplyRecoveryDelivered {
		t.Fatalf("被策略拒绝的补偿任务必须收口，实际状态 %s", row.Status)
	}
}

func TestChannelAutoReplyPolicy_ResolveUsesConfiguredPolicy(t *testing.T) {
	restore := SetChannelAutoReplyPolicyForTest("", "")
	t.Cleanup(restore)
	event := &model.MessageEvent{GroupCode: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}}
	if decision := ResolveChannelAutoReplyPolicy(event); !decision.Allowed {
		t.Fatalf("空 denylist 应放行，实际 reason=%q source=%q", decision.Reason, decision.Source)
	}
	ctxSageXEvent := &model.MessageEvent{GroupCode: "xiaohongshu", Extra: model.JSONMap{autoReplySageXContextMarker: true}}
	if decision := ResolveChannelAutoReplyPolicy(ctxSageXEvent); !decision.Allowed {
		t.Fatalf("空 denylist 应放行 ctx.sagex，实际 reason=%q source=%q", decision.Reason, decision.Source)
	}

	SetChannelAutoReplyPolicyForTest("sagex", "douyin")
	if decision := ResolveChannelAutoReplyPolicy(event); decision.Allowed || decision.Reason != "sagex_notification" {
		t.Fatalf("配置后应拒绝 sagex，实际 allowed=%v reason=%q", decision.Allowed, decision.Reason)
	}
	if decision := ResolveChannelAutoReplyPolicy(ctxSageXEvent); !decision.Allowed {
		t.Fatalf("配置 sagex 不应拒绝仅含 ctx.sagex 的上下文标记，实际 reason=%q source=%q", decision.Reason, decision.Source)
	}
	notification := &model.MessageEvent{GroupCode: "personal_wx", Extra: model.JSONMap{autoReplySageXMarker: true, autoReplySageXContextMarker: true}}
	if decision := ResolveChannelAutoReplyPolicy(notification); decision.Allowed || decision.Reason != "sagex_notification" || decision.Source != "marker:sagex" {
		t.Fatalf("配置后应拒绝顶层 sagex，实际 allowed=%v reason=%q source=%q", decision.Allowed, decision.Reason, decision.Source)
	}
	douyin := &model.MessageEvent{GroupCode: "douyin"}
	if decision := ResolveChannelAutoReplyPolicy(douyin); decision.Allowed || decision.Reason != autoReplyReasonChannelPolicy {
		t.Fatalf("配置后应拒绝 douyin，实际 allowed=%v reason=%q", decision.Allowed, decision.Reason)
	}
}

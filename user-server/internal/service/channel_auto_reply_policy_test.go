package service

import (
	"testing"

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
	}{
		{
			name:          "default marker denylist blocks sagex event",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{Channel: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}},
			wantAllowed:   false,
			wantReason:    "sagex_notification",
		},
		{
			name:          "default marker denylist allows ordinary douyin event",
			deniedMarkers: autoReplyDefaultDeniedMarkers,
			event:         &model.MessageEvent{Channel: "douyin", Extra: model.JSONMap{"account_namespace": "channel"}},
			wantAllowed:   true,
		},
		{
			name:          "empty marker denylist allows sagex event",
			deniedMarkers: "",
			event:         &model.MessageEvent{Channel: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}},
			wantAllowed:   true,
		},
		{
			name:           "channel denylist blocks configured channel",
			deniedMarkers:  "",
			deniedChannels: "douyin",
			event:          &model.MessageEvent{Channel: "douyin", Extra: model.JSONMap{"account_id": "1"}},
			wantAllowed:    false,
			wantReason:     autoReplyReasonChannelPolicy,
		},
		{
			name:          "marker takes precedence over allowed channel",
			deniedMarkers: "sagex",
			event:         &model.MessageEvent{Channel: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}},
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
		})
	}
}

func TestChannelAutoReplyPolicy_ResolveUsesConfiguredPolicy(t *testing.T) {
	restore := SetChannelAutoReplyPolicyForTest("", "")
	t.Cleanup(restore)
	event := &model.MessageEvent{Channel: "personal_wx", Extra: model.JSONMap{"sagex": "ctx"}}
	if decision := ResolveChannelAutoReplyPolicy(event); !decision.Allowed {
		t.Fatalf("空 denylist 应放行，实际 reason=%q source=%q", decision.Reason, decision.Source)
	}

	SetChannelAutoReplyPolicyForTest("sagex", "douyin")
	if decision := ResolveChannelAutoReplyPolicy(event); decision.Allowed || decision.Reason != "sagex_notification" {
		t.Fatalf("配置后应拒绝 sagex，实际 allowed=%v reason=%q", decision.Allowed, decision.Reason)
	}
	douyin := &model.MessageEvent{Channel: "douyin"}
	if decision := ResolveChannelAutoReplyPolicy(douyin); decision.Allowed || decision.Reason != autoReplyReasonChannelPolicy {
		t.Fatalf("配置后应拒绝 douyin，实际 allowed=%v reason=%q", decision.Allowed, decision.Reason)
	}
}

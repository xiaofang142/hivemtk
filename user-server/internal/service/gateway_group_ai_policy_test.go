package service

import "testing"

func TestGatewayGroupAIAllowed(t *testing.T) {
	cases := []struct {
		name     string
		channel  string
		isGroup  bool
		extra    map[string]any
		optIn    bool
		want     bool
	}{
		{"dm always allowed", "qq", false, map[string]any{"ingress_entry": "gateway"}, false, true},
		{"bridge group requires mention", "personal_wx", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"bridge group mention", "personal_wx", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, false, true},
		{"official path unaffected", "qq", true, map[string]any{}, false, true},
		{"gateway qq group default denied", "qq", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"gateway qq group mention bool", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, false, true},
		{"gateway qq group mention string", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": "TRUE"}, false, true},
		{"gateway qq group at_me", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.at_me": true}, false, true},
		{"gateway qq group opt-in", "qq", true, map[string]any{"ingress_entry": "gateway", "ctx.group_ai_enabled": "true"}, false, true},
		{"gateway wecom group denied", "wecom", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"gateway feishu group denied", "feishu", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"gateway telegram group denied", "telegram", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"gateway whatsapp group denied", "whatsapp", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"gateway douyin group denied", "douyin", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		{"gateway xiaohongshu group denied", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway"}, false, false},
		// 扩展 core/mention-signal.js 上报的键：命中 @ 才放行。
		{"gateway douyin group mentioned", "douyin", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, false, true},
		{"gateway xiaohongshu group mentioned", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, false, true},
		{"gateway douyin group mentioned false stays denied", "douyin", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": false}, false, false},
		{"gateway xiaohongshu group opt-in", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway", "ctx.group_ai_enabled": true}, false, true},
		// 账号级 opt-in（group_reply_enabled）：小红书没有 @ 功能，这是唯一放行通路。
		{"xiaohongshu group no mention but account opt-in", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway"}, true, true},
		{"douyin group no mention but account opt-in", "douyin", true, map[string]any{"ingress_entry": "gateway"}, true, true},
		{"opt-in does not affect dm", "xiaohongshu", false, map[string]any{"ingress_entry": "gateway"}, true, true},
		{"opt-in does not bypass official path", "qq", true, map[string]any{}, true, true},
		{"unknown channel unaffected", "unknown", true, map[string]any{"ingress_entry": "gateway"}, false, true},
		{"unlisted channel gateway group allowed", "unlisted", true, map[string]any{"ingress_entry": "gateway"}, false, true},
		{"noncanonical gateway marker is unaffected", "qq", true, map[string]any{"ingress_entry": "Gateway"}, false, true},
		{"nil extra unaffected", "qq", true, nil, false, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := gatewayGroupAIAllowed(testCase.channel, testCase.isGroup, testCase.extra, testCase.optIn); got != testCase.want {
				t.Fatalf("gatewayGroupAIAllowed(%s, group=%v, optIn=%v, extra=%+v) = %v, want %v",
					testCase.channel, testCase.isGroup, testCase.optIn, testCase.extra, got, testCase.want)
			}
		})
	}
}

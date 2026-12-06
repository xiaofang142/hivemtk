package service

import "testing"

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
		{"gateway wecom group denied", "wecom", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"gateway feishu group denied", "feishu", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"gateway telegram group denied", "telegram", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"gateway whatsapp group denied", "whatsapp", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"gateway douyin group denied", "douyin", true, map[string]any{"ingress_entry": "gateway"}, false},
		{"gateway xiaohongshu group denied", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway"}, false},
		// 扩展 core/mention-signal.js 上报的两种键：命中 @ 才放行。
		{"gateway douyin group mentioned", "douyin", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, true},
		{"gateway xiaohongshu group mentioned", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": true}, true},
		{"gateway douyin group mentioned false stays denied", "douyin", true, map[string]any{"ingress_entry": "gateway", "ctx.mentioned": false}, false},
		{"gateway xiaohongshu group opt-in", "xiaohongshu", true, map[string]any{"ingress_entry": "gateway", "ctx.group_ai_enabled": true}, true},
		{"unknown channel unaffected", "unknown", true, map[string]any{"ingress_entry": "gateway"}, true},
		{"unlisted channel gateway group allowed", "unlisted", true, map[string]any{"ingress_entry": "gateway"}, true},
		{"noncanonical gateway marker is unaffected", "qq", true, map[string]any{"ingress_entry": "Gateway"}, true},
		{"nil extra unaffected", "qq", true, nil, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := gatewayGroupAIAllowed(testCase.channel, testCase.isGroup, testCase.extra); got != testCase.want {
				t.Fatalf("gatewayGroupAIAllowed(%s, group=%v, extra=%+v) = %v, want %v", testCase.channel, testCase.isGroup, testCase.extra, got, testCase.want)
			}
		})
	}
}

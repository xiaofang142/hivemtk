package service

import (
	"testing"

	agentcontext "hivemtk-user/internal/aiagent/context"
)

func TestHistoryRowDirectionVerified(t *testing.T) {
	cases := []struct {
		name     string
		metadata map[string]string
		want     bool
	}{
		{name: "空元数据默认可信", metadata: nil, want: true},
		{name: "customer 方向可信", metadata: map[string]string{"sender_type": "customer"}, want: true},
		{name: "unknown 发送者不可信", metadata: map[string]string{"sender_type": "UNKNOWN"}, want: false},
		{name: "unknown 观察方向不可信", metadata: map[string]string{"direction_observed": "unknown"}, want: false},
		{name: "明确方向可信", metadata: map[string]string{"sender_type": "self", "direction_observed": "outbound"}, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := historyRowDirectionVerified(tc.metadata); got != tc.want {
				t.Fatalf("historyRowDirectionVerified(%v)=%v, want %v", tc.metadata, got, tc.want)
			}
		})
	}
}

func TestBuilderVisibleHistorySkipsUnverifiedDirection(t *testing.T) {
	rows := []HistoryMessage{
		{ContextMessage: agentcontext.ContextMessage{
			MessageID: "verified", Role: "user", Content: "客户消息",
			Visibility:     agentcontext.VisibilityPublic,
			SourceMetadata: map[string]string{"sender_type": "customer"},
		}},
		{ContextMessage: agentcontext.ContextMessage{
			MessageID: "unverified", Role: "user", Content: "平台自己的气泡",
			Visibility:     agentcontext.VisibilityPublic,
			SourceMetadata: map[string]string{"sender_type": "unknown"},
		}},
	}
	got := builderVisibleHistory(rows, "peer", agentcontext.ConversationScope{}, nil)
	if len(got) != 1 || got[0].MessageID != "verified" {
		t.Fatalf("方向不可信的历史行应被过滤，得到 %+v", got)
	}
}

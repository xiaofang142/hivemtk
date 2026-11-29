package service

import (
	"testing"
	"time"
)

func TestWebChatReplyTimeout_DefaultAndBounds(t *testing.T) {
	t.Setenv("WEB_CHAT_AI_TIMEOUT_SECONDS", "")
	if got := webChatReplyTimeout(); got != 90*time.Second {
		t.Fatalf("默认应 90s（覆盖冷启动 76–93s 实测），实际 %v", got)
	}
	t.Setenv("WEB_CHAT_AI_TIMEOUT_SECONDS", "45")
	if got := webChatReplyTimeout(); got != 45*time.Second {
		t.Fatalf("显式 45s 应生效，实际 %v", got)
	}
	for _, bad := range []string{"0", "-1", "29", "301", "abc"} {
		t.Setenv("WEB_CHAT_AI_TIMEOUT_SECONDS", bad)
		if got := webChatReplyTimeout(); got != 90*time.Second {
			t.Fatalf("非法值 %q 应回落默认 90s，实际 %v", bad, got)
		}
	}
}

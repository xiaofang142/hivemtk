package service

import (
	"strings"
	"testing"
)

func TestEmptyReplyFallback(t *testing.T) {
	se := &SalesEngine{}
	fallback := se.emptyReplyFallback()

	if strings.TrimSpace(fallback) == "" {
		t.Fatalf("emptyReplyFallback 返回了空白，违反「LLM 返回空必须兜底」铁律")
	}
	if !strings.Contains(fallback, "无法处理") {
		t.Fatalf("emptyReplyFallback 文案异常: %q", fallback)
	}
	if !strings.Contains(fallback, "请稍后再试") {
		t.Fatalf("emptyReplyFallback 丢了压测降级识别锚: %q", fallback)
	}
	if !strings.Contains(fallback, "人工") {
		t.Fatalf("emptyReplyFallback 未给出人工出路，客户被关在死循环里: %q", fallback)
	}
	if se.emptyReplyFallback() != fallback {
		t.Fatal("emptyReplyFallback 非确定性")
	}
}

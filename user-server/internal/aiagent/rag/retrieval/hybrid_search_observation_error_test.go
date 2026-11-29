package ragretrieval

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCapRetrievalTraceError(t *testing.T) {
	if got := capRetrievalTraceError("a\nb\r\nc"); got != "a b  c" {
		t.Fatalf("换行应收敛为空格: %q", got)
	}
	long := strings.Repeat("错", 400) // 1200 bytes
	got := capRetrievalTraceError(long)
	if len(got) > 500+len("…") {
		t.Fatalf("超长错误未截断: %d bytes", len(got))
	}
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
		t.Fatalf("截断必须落在 UTF-8 边界并带省略号: %q", got[len(got)-8:])
	}
}

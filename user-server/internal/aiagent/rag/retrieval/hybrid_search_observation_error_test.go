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

func TestCapRetrievalTraceError_RedactsSecrets(t *testing.T) {
	in := `POST https://api.example.com/v1?api_key=abc123 failed; monkey=keep; Authorization: Bearer sk-live-abcdef123456 token=xyz`
	got := capRetrievalTraceError(in)
	for _, leak := range []string{"abc123", "sk-live-abcdef123456", "token=xyz"} {
		if strings.Contains(got, leak) {
			t.Fatalf("敏感串未脱敏: %q", got)
		}
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("未看到脱敏占位: %q", got)
	}
	if !strings.Contains(got, "monkey=keep") {
		t.Fatalf("普通 key 被误伤: %q", got)
	}
}

func TestCapRetrievalTraceError_RedactsJSONSecrets(t *testing.T) {
	got := capRetrievalTraceError(`{"token":"abc123","other":"keep"}`)
	if strings.Contains(got, "abc123") || !strings.Contains(got, `"token":"[REDACTED]"`) {
		t.Fatalf("JSON 密钥未脱敏: %q", got)
	}
	if !strings.Contains(got, "keep") {
		t.Fatalf("普通字段被误伤: %q", got)
	}
}

func TestCapRetrievalTraceError_RedactsBasicURLQuoted(t *testing.T) {
	cases := []struct {
		name string
		in   string
		leak string
	}{
		{"basic auth", "Authorization: Basic dXNlcjpwYXNz", "dXNlcjpwYXNz"},
		{"url userinfo", "https://user:pass@api.example.com/v1", "user:pass"},
		{"quoted query", `POST /v1?token="abc123" failed`, "abc123"},
		{"spaced json", `{"password": "hunter2"}`, "hunter2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := capRetrievalTraceError(c.in)
			if strings.Contains(got, c.leak) {
				t.Fatalf("敏感串未脱敏: %q -> %q", c.in, got)
			}
			if !strings.Contains(got, "[REDACTED]") {
				t.Fatalf("未看到脱敏占位: %q", got)
			}
		})
	}
}

func TestCapRetrievalTraceError_RedactsHeaders(t *testing.T) {
	in := "Authorization: Custom abc123\nCookie: sid=xyz\n{\"client_secret\":\"s3cr3t\"}"
	got := capRetrievalTraceError(in)
	for _, leak := range []string{"abc123", "xyz", "s3cr3t"} {
		if strings.Contains(got, leak) {
			t.Fatalf("敏感串未脱敏: %q", got)
		}
	}
}

package mail

import (
	"strings"
	"testing"
)

// TestSanitizeHeaderValue CR/LF 是头注入载体，必须拒绝而不是静默折叠。
func TestSanitizeHeaderValue(t *testing.T) {
	if got, err := sanitizeHeaderValue("  主题  "); err != nil || got != "主题" {
		t.Fatalf("sanitizeHeaderValue 去空白失败: got=%q err=%v", got, err)
	}
	for _, raw := range []string{"a\r\nBcc: evil@example.com", "a\nBcc: evil@example.com", "a\rBcc: evil@example.com"} {
		if _, err := sanitizeHeaderValue(raw); err == nil {
			t.Errorf("含控制换行的头值未被拒绝: %q", raw)
		}
	}
}

// TestSendMailRejectsHeaderInjection 群发入口的三个头值都在拨号前 fail-closed。
func TestSendMailRejectsHeaderInjection(t *testing.T) {
	cases := []struct {
		name    string
		cfg     Config
		to      []string
		subject string
	}{
		{
			name:    "subject",
			cfg:     Config{Host: "127.0.0.1", Port: 25, From: "noreply@example.com"},
			to:      []string{"lead@example.com"},
			subject: "x\r\nBcc: evil@example.com",
		},
		{
			name:    "from",
			cfg:     Config{Host: "127.0.0.1", Port: 25, From: "noreply@example.com\r\nBcc: evil@example.com"},
			to:      []string{"lead@example.com"},
			subject: "主题",
		},
		{
			name:    "to",
			cfg:     Config{Host: "127.0.0.1", Port: 25, From: "noreply@example.com"},
			to:      []string{"lead@example.com\nBcc: evil@example.com"},
			subject: "主题",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := SendMail(tc.cfg, tc.to, tc.subject, "body", false)
			if err == nil {
				t.Fatal("含换行的头值必须被拒绝")
			}
			if !strings.Contains(err.Error(), "换行") {
				t.Errorf("错误信息应指向换行头值，实际: %v", err)
			}
		})
	}
}

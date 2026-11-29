// email_header_injection_test.go FX-16 收口：投递/群发边界也要拒绝 CR/LF 头注入，
// 不能只靠 SendEmail 入口与 gomail 的 MIME 编码（库升级/换实现就会失守）。
package email

import (
	"context"
	"testing"
)

// TestBuildEmailMessageRejectsCRLFHeaders 三个头值都必须 fail-closed。
func TestBuildEmailMessageRejectsCRLFHeaders(t *testing.T) {
	svc := NewEmailSendService()
	svc.SetUnsubscribeLinker(nil)

	t.Run("subject", func(t *testing.T) {
		email := newHeaderTestSend("a@b.example")
		email.Subject = "本月新品\r\nBcc: evil@example.com"
		if _, err := svc.buildEmailMessage(context.Background(), stubSmtp(), email); err == nil {
			t.Fatal("Subject 含 CR/LF 时必须拒发（SMTP 头注入）")
		}
	})

	t.Run("to", func(t *testing.T) {
		email := newHeaderTestSend("a@b.example\r\nBcc: evil@example.com")
		if _, err := svc.buildEmailMessage(context.Background(), stubSmtp(), email); err == nil {
			t.Fatal("To 含 CR/LF 时必须拒发（SMTP 头注入）")
		}
	})

	t.Run("from", func(t *testing.T) {
		smtpCfg := stubSmtp()
		smtpCfg.Username = "noreply@example.com\nBcc: evil@example.com"
		if _, err := svc.buildEmailMessage(context.Background(), smtpCfg, newHeaderTestSend("a@b.example")); err == nil {
			t.Fatal("From 含 CR/LF 时必须拒发（SMTP 头注入）")
		}
	})
}

// TestBuildEmailMessageTrimsHeaderWhitespace 合法头值仍需按单封入口同一口径去空白。
func TestBuildEmailMessageTrimsHeaderWhitespace(t *testing.T) {
	m := mustBuildEmailMessage(t, NewEmailSendService(), stubSmtp(), newHeaderTestSend("  a@b.example  "))
	if got := headerOrEmpty(m, "To"); got != "a@b.example" {
		t.Errorf("To = %q，期望去掉首尾空白后的 a@b.example", got)
	}
}

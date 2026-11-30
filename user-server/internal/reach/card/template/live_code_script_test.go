package template

import (
	"strings"
	"testing"
)

// F-S008-02 回归：全局 CSP 是 script-src 'self'，落地页不能内联脚本。
// 页面改为同源静态 JS + data-* 传值后，模板里不再有被 CSP 拒绝的脚本，
// 也不再有插进 JS 字符串的 URL（F-S008-03）。
func TestLiveCodePageUsesSameOriginScriptAndDataAttributes(t *testing.T) {
	// 该路径下磁盘模板不存在，因此渲染走 //go:embed 内嵌副本。
	svc := NewTemplateService("internal/template")
	html, err := svc.GenerateLiveCodePage(&LiveCodeTemplateData{
		ID:         "123",
		Title:      "活码落地页",
		EntryURL:   "https://a.example/entry",
		LandingURL: "https://b.example/landing",
	})
	if err != nil {
		t.Fatalf("render live code page: %v", err)
	}

	for _, want := range []string{
		`<script src="/api/livecode/asset/live_code.js"></script>`,
		`data-click-url="/api/livecode/123/click"`,
		`data-entry-url="https://a.example/entry"`,
		`data-landing-url="https://b.example/landing"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered HTML missing %q", want)
		}
	}
	for _, unwanted := range []string{
		`window.location.href = '{{`,
		`function isMobileDevice()`,
		`<script>`,
	} {
		if strings.Contains(html, unwanted) {
			t.Errorf("rendered HTML still contains inline script/interpolation %q", unwanted)
		}
	}

	if script := string(LiveCodeScript()); !strings.Contains(script, "addEventListener") {
		t.Error("embedded script does not bind DOMContentLoaded/click")
	} else if strings.Contains(script, "{{") {
		t.Error("embedded script must be static, but contains template syntax")
	}
}

func TestSafeBrowserURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"https absolute", "https://a.example/x", "https://a.example/x"},
		{"http absolute", "http://b.example", "http://b.example"},
		{"trimmed spaces", "  https://a.example/x  ", "https://a.example/x"},
		{"javascript scheme", "javascript:alert(1)", ""},
		{"data scheme", "data:text/html,<script>alert(1)</script>", ""},
		{"scheme relative", "//evil.example", ""},
		{"relative path", "not a url", ""},
		{"empty", "", ""},
		{"missing host", "https:///path", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SafeBrowserURL(tt.raw); got != tt.want {
				t.Errorf("SafeBrowserURL(%q) = %q, want %q", tt.raw, got, tt.want)
			}
		})
	}
}

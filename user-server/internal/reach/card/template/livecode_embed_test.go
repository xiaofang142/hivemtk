package template

import (
	"strings"
	"testing"
)

// F-S008-01 回归：模板目录里没有 live_code.html 时，落地页必须用内嵌副本
// 渲染成功，而不是随 CWD/部署目录布局返回 500。
func TestGenerateLiveCodePageFallsBackToEmbeddedTemplate(t *testing.T) {
	svc := NewTemplateService(t.TempDir()) // 空目录：磁盘模板必然缺失
	html, err := svc.GenerateLiveCodePage(&LiveCodeTemplateData{
		ID:          "lc-1",
		Title:       "内嵌模板回归",
		Description: "desc",
		EntryURL:    "https://example.com/entry",
	})
	if err != nil {
		t.Fatalf("embedded fallback failed: %v", err)
	}
	if strings.TrimSpace(html) == "" {
		t.Fatal("rendered empty HTML")
	}
	if !strings.Contains(html, "内嵌模板回归") {
		t.Fatalf("rendered HTML does not contain the title: %.200s", html)
	}
}

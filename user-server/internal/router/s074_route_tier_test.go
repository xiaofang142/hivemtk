package router

// F-S074-01 静态守卫：AI 洞察草稿的确认/应用路由必须挂租户 admin 档，
// 不能退化回普通登录档（任意坐席借此写客户标签/跟进）。

import (
	"os"
	"strings"
	"testing"
)

func TestS074InsightDraftRouteTier(t *testing.T) {
	src, err := os.ReadFile("system_routes.go")
	if err != nil {
		t.Fatalf("读取 system_routes.go 失败: %v", err)
	}
	text := string(src)

	// admin 档必须由 AdminAuthMiddleware 建立，不能是同名空组。
	if !strings.Contains(text, `businessAuthAdmin := auth.Group("", middleware.AdminAuthMiddleware())`) {
		t.Fatal("businessAuthAdmin 必须由 AdminAuthMiddleware 建立")
	}

	found := false
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, "NewAIInsightDraftController().RegisterRoutes") {
			continue
		}
		found = true
		if !strings.Contains(line, "RegisterRoutes(businessAuthAdmin)") {
			t.Fatalf("AI 洞察草稿必须注册在 businessAuthAdmin（admin 档），实际: %s", strings.TrimSpace(line))
		}
	}
	if !found {
		t.Fatal("未找到 AIInsightDraftController 的注册语句")
	}
}

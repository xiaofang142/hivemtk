package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestAgentQualityPolicyRoutes_AdminProtected(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	auth := engine.Group("/api")
	auth.Use(func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
	setupAgentQualityPolicyRoutes(auth, nil)
	want := map[string]bool{
		"GET /api/agent-quality/accounts/:account_id/policy": false,
		"PUT /api/agent-quality/accounts/:account_id/policy": false,
	}
	for _, route := range engine.Routes() {
		key := route.Method + " " + route.Path
		if _, ok := want[key]; !ok {
			t.Errorf("出现意外路由：%s", key)
			continue
		}
		want[key] = true
		if !strings.Contains(route.Handler, "internal/controller.") {
			t.Errorf("路由未交由控制器处理：%s %s", key, route.Handler)
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(route.Method, strings.ReplaceAll(route.Path, ":account_id", "4"), nil))
		if w.Code != http.StatusUnauthorized {
			t.Errorf("认证中间件未覆盖 %s：HTTP %d", key, w.Code)
		}
	}
	for route, found := range want {
		if !found {
			t.Errorf("路由丢失：%s", route)
		}
	}
}

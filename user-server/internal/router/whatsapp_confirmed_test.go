package router

import (
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/gin-gonic/gin"
)

func TestWhatsAppConfirmedModule(t *testing.T) {
	for _, path := range []string{"group-messaging/senders", "group-messaging/send-confirmed", "group-messaging/send", "bulk-send"} {
		if owner := middleware.ModuleOwnerOf("/api/whatsapp/" + path); owner != "im-intl" {
			t.Errorf("群发接口 %s 未归属国际消息模块 %q", path, owner)
		}
	}
}

func TestWhatsAppConfirmedRoutes(t *testing.T) {
	originalMode := middleware.IsTestMode
	middleware.IsTestMode = false
	t.Cleanup(func() { middleware.IsTestMode = originalMode })
	for _, test := range []struct {
		name, role, method, path string
		status                   int
	}{
		{"匿名用户不可查发送账号", "", "GET", "senders", 401},
		{"普通用户不可查发送账号", "agent", "GET", "senders", 403},
		{"匿名用户不可提交", "", "POST", "send-confirmed", 401},
		{"普通用户不可提交", "agent", "POST", "send-confirmed", 403},
		{"旧路径保留通用响应 send-confirmed", "admin", "POST", "send-confirmed", 200},
		{"旧路径保留通用响应 send", "admin", "POST", "send", 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			engine := gin.New()
			auth := engine.Group("/api", func(c *gin.Context) {
				if test.role != "" {
					c.Set("role", test.role)
					c.Set("user_id", uint(41))
				}
				c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), 32))
			})
			setupWhatsappRoutes(auth, nil)
			req := httptest.NewRequest(test.method, "/api/whatsapp/group-messaging/"+test.path, strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, req)
			if response.Code != test.status {
				t.Fatalf("预期 %d，实际 %d，响应 %s", test.status, response.Code, response.Body)
			}
		})
	}
}

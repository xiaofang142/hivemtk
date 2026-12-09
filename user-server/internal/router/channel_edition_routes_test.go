package router

import (
	"testing"

	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestSetupChannelRoutesRegistersEditionEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	setupChannelRoutes(engine.Group("/api"), service.NewTenantEditionService(nil))

	registered := map[string]bool{}
	for _, route := range engine.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, want := range []string{
		"GET /api/channels/edition",
		"PUT /api/channels/edition",
		"DELETE /api/channels/edition",
	} {
		if !registered[want] {
			t.Errorf("缺少路由 %s", want)
		}
	}
	if !registered["GET /api/channels/:id"] {
		t.Error("版本类型静态路由不得挤掉渠道详情参数路由")
	}
}

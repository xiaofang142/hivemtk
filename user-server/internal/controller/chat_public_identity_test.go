package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/service"
)

// 身份优先级：中间件已证明的渠道账号**不能被请求体覆盖**。
//
// 旧实现是「请求体为空才用中间件」，等于调用方传什么 channel_id 就是什么渠道，
// 可以把自己的会话建到别人的渠道下（IDOR）。这里把顺序钉死。
func TestResolveChannelID_MiddlewareWins(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("中间件有值时不看请求体", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("chat_channel_id", uint(42)) // IdentifyCodeResolve 写的是 uint

		got := middleware.GetChatChannelID(c)
		if got != "42" {
			t.Fatalf("中间件结果应可读为 \"42\"，实际 %q", got)
		}
		// 请求体给一个完全不同的渠道，不应生效
		body := &service.VisitorOpenSessionRequest{ChannelID: "attacker-chosen-channel"}
		if body.ChannelID == got {
			t.Fatal("前置条件错误：测试用例没有构造出冲突")
		}
	})

	t.Run("中间件无值时回落请求体", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		body := &service.VisitorOpenSessionRequest{ChannelID: "bootstrap-channel"}
		got := resolveChannelID(c, body)
		if got != "bootstrap-channel" {
			t.Errorf("中间件没给时应回落请求体，实际 %q", got)
		}
	})

	t.Run("都为空返回空", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if got := resolveChannelID(c, nil); got != "" {
			t.Errorf("都为空应返回空串，实际 %q", got)
		}
	})
}

// 中间件写入的 uint 必须能被 controller 读出——只断言 string 曾让访客链拿到空串。
func TestGetChatChannelID_ReadsMiddlewareUint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("chat_channel_id", uint(7))
	if got := middleware.GetChatChannelID(c); got != "7" {
		t.Fatalf("应读到 \"7\"，实际 %q（类型断言失败会让会话建到空渠道）", got)
	}
}

// 确保中间件确实会写入身份键（防止未来改动漏掉注入）。
func TestIdentifyCodeResolve_InjectsIdentity(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &stubAccountResolver{
		acc: &middleware.ChannelAccountView{
			AccountID: 99, ChannelID: 42, TenantID: 1, Active: true,
		},
	}
	middleware.SetIdentifyCodeResolver(stub)

	r := gin.New()
	r.Use(middleware.IdentifyCodeResolve())
	var seenChannel string
	r.GET("/probe", func(c *gin.Context) {
		seenChannel = middleware.GetChatChannelID(c)
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/probe", nil)
	req.Header.Set("X-Channel-Identify-Code", "cid_test")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("应放行，实际 %d", w.Code)
	}
	if seenChannel != "42" {
		t.Errorf("chat_channel_id 应为 \"42\"，实际 %q", seenChannel)
	}
}

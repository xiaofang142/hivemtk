package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestIPRateLimitMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(IPRateLimitMiddleware(IPRateLimitConfig{RPS: 1, BucketSize: 2, Enabled: true}))
	engine.GET("/limited", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	call := func(ip string) int {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = ip + ":12345"
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w.Code
	}

	for i := 0; i < 2; i++ {
		if code := call("10.0.0.1"); code != http.StatusOK {
			t.Fatalf("第 %d 次应放行，实际 %d", i+1, code)
		}
	}
	if code := call("10.0.0.1"); code != http.StatusTooManyRequests {
		t.Fatalf("桶耗尽后应 429，实际 %d", code)
	}
	if code := call("10.0.0.2"); code != http.StatusOK {
		t.Fatalf("其他 IP 应有独立桶，实际 %d", code)
	}
}

func TestIPRateLimitMiddleware_Disabled(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(IPRateLimitMiddleware(IPRateLimitConfig{RPS: 1, BucketSize: 1, Enabled: false}))
	engine.GET("/limited", func(c *gin.Context) { c.String(http.StatusOK, "ok") })

	for i := 0; i < 5; i++ {
		req := httptest.NewRequest(http.MethodGet, "/limited", nil)
		req.RemoteAddr = "10.0.0.3:12345"
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("禁用时第 %d 次应放行，实际 %d", i+1, w.Code)
		}
	}
}

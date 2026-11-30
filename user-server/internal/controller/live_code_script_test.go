package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// F-S008-02 回归：严格 CSP 下页面只能引用同源脚本，控制器必须把它吐出来。
func TestLiveCodeControllerServeScript(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)

	ctrl := NewLiveCodeController(nil) // 静态资源口不碰 service/DB
	ctrl.ServeScript(ctx)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "application/javascript") {
		t.Errorf("Content-Type = %q, want javascript", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "public, max-age=3600" {
		t.Errorf("Cache-Control = %q, want public, max-age=3600", cc)
	}
	if body := w.Body.String(); !strings.Contains(body, "addEventListener") {
		t.Errorf("script body does not contain page logic: %.200s", body)
	}
}

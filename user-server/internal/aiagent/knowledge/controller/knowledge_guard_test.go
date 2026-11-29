package controller

// F-S066-02 / F-S066-04 / F-S066-05 的控制器层回归：
//   - multipart 超限必须映射为 413（读盘前拦截由 limitMultipartBody 负责）；
//   - token 签发/吊销与外部凭证写入必须只有超管可用；
//   - stats 的 days 必须收敛到 [1, 365]。

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestClampStatsDays(t *testing.T) {
	cases := []struct {
		raw      string
		fallback int
		want     int
	}{
		{"", 7, 7},
		{"abc", 7, 7},
		{"0", 7, 7},
		{"-5", 7, 7},
		{"1", 7, 1},
		{"30", 7, 30},
		{"365", 7, 365},
		{"2000000000", 7, 365},
	}
	for _, c := range cases {
		if got := clampStatsDays(c.raw, c.fallback); got != c.want {
			t.Errorf("clampStatsDays(%q,%d)=%d，期望 %d", c.raw, c.fallback, got, c.want)
		}
	}
}

func TestRespondUploadParseError_MapsMaxBytesTo413(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	respondUploadParseError(c, &http.MaxBytesError{Limit: 1024}, "上传失败: ")
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("MaxBytesError 应映射为 413，实际 %d / %s", w.Code, w.Body.String())
	}
}

func TestRequireAdminAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("role", "staff")
	if requireAdminAccess(c) {
		t.Error("staff 不应通过超管档")
	}
	if w.Code != http.StatusForbidden {
		t.Errorf("staff 应得 403，实际 %d", w.Code)
	}

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Set("role", "admin")
	if !requireAdminAccess(c2) {
		t.Error("admin 应通过超管档")
	}
}

// TestMerchantPrivilegedRoutesRejectNonAdmin playground-only 角色不得签发 Token
// 或改写外部导入凭证（F-S066-04）。
func TestMerchantPrivilegedRoutesRejectNonAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctrl := NewKnowledgeMerchantController()
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set("role", "staff")
		c.Next()
	})
	engine.POST("/api/knowledge-merchant/tokens", ctrl.CreateToken)
	engine.POST("/api/knowledge-merchant/tokens/1/revoke", ctrl.RevokeToken)
	engine.PUT("/api/knowledge-merchant/external/credentials", ctrl.SaveExternalCredentials)

	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/knowledge-merchant/tokens", `{"name":"x","product_id":"*","scopes":["read","write"]}`},
		{http.MethodPost, "/api/knowledge-merchant/tokens/1/revoke", `{}`},
		{http.MethodPut, "/api/knowledge-merchant/external/credentials", `{"notion_api_key":"attacker"}`},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s %s 非超管应 403，实际 %d / %s", c.method, c.path, w.Code, w.Body.String())
		}
	}
}

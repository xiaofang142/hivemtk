package router

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/middleware"

	"github.com/gin-gonic/gin"
)

func callAccountRoute(t *testing.T, engine *gin.Engine, method, path, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestSystemUserAccountRoutes_AuthoritativePathAndLegacyDeprecation(t *testing.T) {
	engine, _ := gateEngineAndDB(t)
	_, admin := gateTokens(t)
	staff := gateRoleToken(t, "staff")

	cases := []struct {
		name              string
		legacyPath        string
		authoritativePath string
	}{
		{"enabled", "/api/system/permissions/abc/enabled", "/api/system/users/abc/enabled"},
		{"password", "/api/system/permissions/abc/password", "/api/system/users/abc/password"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			authoritative := callAccountRoute(t, engine, http.MethodPut, tc.authoritativePath, admin)
			if authoritative.Code != http.StatusBadRequest || !strings.Contains(authoritative.Body.String(), "无效的 ID") {
				t.Fatalf("权威入口 %s 应到达 handler 并回 400 无效 ID，实际 %d / %s",
					tc.authoritativePath, authoritative.Code, strings.TrimSpace(authoritative.Body.String()))
			}
			if got := authoritative.Header().Get(middleware.DeprecationHeader); got != "" {
				t.Errorf("权威入口不应带弃用标记，实际 %q", got)
			}

			legacy := callAccountRoute(t, engine, http.MethodPut, tc.legacyPath, admin)
			if legacy.Code != http.StatusBadRequest || !strings.Contains(legacy.Body.String(), "无效的 ID") {
				t.Fatalf("兼容别名 %s 应继续服务并回 400 无效 ID，实际 %d / %s",
					tc.legacyPath, legacy.Code, strings.TrimSpace(legacy.Body.String()))
			}
			if got := legacy.Header().Get(middleware.DeprecationHeader); got != "true" {
				t.Errorf("兼容别名缺 %s 头：实际 %q", middleware.DeprecationHeader, got)
			}
			wantLink := "<" + tc.authoritativePath + `>; rel="successor-version"`
			if got := legacy.Header().Get("Link"); got != wantLink {
				t.Errorf("Link 头 = %q，期望 %q", got, wantLink)
			}

			denied := callAccountRoute(t, engine, http.MethodPut, tc.authoritativePath, staff)
			if denied.Code != http.StatusForbidden {
				t.Errorf("非超管打权威入口 %s 应 403，实际 %d", tc.authoritativePath, denied.Code)
			}
		})
	}
}

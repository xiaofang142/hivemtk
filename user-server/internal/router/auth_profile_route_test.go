package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestAuthProfileRouteRegisteredOnAuthGroup 静态判据（T-P1-0258 / F-S122-01）：
// PUT /auth/profile 必须注册在裸 auth 组，且绝不能出现在 admin 组里。
func TestAuthProfileRouteRegisteredOnAuthGroup(t *testing.T) {
	b, err := os.ReadFile("auth_routes.go")
	if err != nil {
		t.Fatalf("读取 auth_routes.go 失败: %v", err)
	}
	src := string(b)

	if !strings.Contains(src, `auth.PUT("/auth/profile", authCtrl.UpdateProfile)`) {
		t.Fatal("PUT /auth/profile 未注册在裸 auth 组")
	}

	// setupUserRoutes 里的 admin 组不得再出现该路径（否则非管理员仍拿到 403）。
	adminStart := strings.Index(src, "func setupUserRoutes(")
	if adminStart < 0 {
		t.Fatal("找不到 setupUserRoutes")
	}
	adminBody := src[adminStart:]
	if end := strings.Index(adminBody, "\nfunc "); end > 0 {
		adminBody = adminBody[:end]
	}
	if strings.Contains(adminBody, "/auth/profile") {
		t.Error("/auth/profile 不能挂在 setupUserRoutes 的 admin 组")
	}
}

// TestAuthProfileRouteReachableByNonAdmin 动态判据：构造一个最小 gin engine，
// 只跑 auth 路由注册 + JWT/Admin 中间件，验证 staff 令牌能穿过路由门禁到达
// handler（不再被 AdminAuthMiddleware 挡成 403），而对照的管理员写口对 staff 仍是 403。
//
// 这里不调用 handler 的业务逻辑（那需要 DB），只断言「门禁层」的可达性：
// staff 请求 /api/auth/profile 的返回值不是 403；staff 请求 /api/users/:id 是 403。
func TestAuthProfileRouteReachableByNonAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// 手工挂一道 JWT 中间件替身，从查询参数读 role/user_id，模拟真实登录态。
	// setupAuthRoutes/setupUserRoutes 内部只用 c.Get("user_id")/"role" 做门禁判定；
	// handler 真正执行时缺 DB 会走业务失败分支，但绝不会再是「权限不足」的 403。
	// gin 的引擎级 Use 只对之后注册的路由生效，所以必须在注册前挂。
	r2 := gin.New()
	r2.Use(func(c *gin.Context) {
		c.Set("user_id", uint(42))
		c.Set("role", c.Query("role"))
		c.Next()
	})
	auth2 := r2.Group("/api")
	setupAuthRoutes(auth2, nil)
	setupUserRoutes(auth2)

	for _, tc := range []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"staff 自助资料写口可达", http.MethodPut, "/api/auth/profile", http.StatusBadRequest},
		{"staff 管理员写口仍被拦", http.MethodPut, "/api/users/42", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path+"?role=staff", strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r2.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("%s %s 期望 %d，实际 %d（body=%s）", tc.method, tc.path, tc.want, w.Code, w.Body.String())
			}
			if tc.path == "/api/auth/profile" && strings.Contains(w.Body.String(), "权限不足") {
				t.Fatalf("自助资料写口不应返回权限不足: %s", w.Body.String())
			}
		})
	}
}

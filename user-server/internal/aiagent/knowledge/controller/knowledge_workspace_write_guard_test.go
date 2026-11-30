package controller

// T-P1-0132 / F-S066-06 回归：知识库的写口必须与读口分离，收口到管理员档。
// 能力表只按路径（不含方法）授权，knowledgeStatistics 只读角色此前也能
// PUT/DELETE/reindex 任意文档与分片。本文件同时做源码判据与路由级判据。

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/middleware"

	"github.com/gin-gonic/gin"
)

// sourceLineStartsWith 按行判据，避免 adminKb.XXX 被误判为 kb.XXX。
func sourceLineStartsWith(src, prefix string) bool {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return true
		}
	}
	return false
}

func TestKnowledgeWorkspaceWriteGuard_Source(t *testing.T) {
	src, err := os.ReadFile("knowledge_workspace.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)

	for _, want := range []string{
		`adminKb := kb.Group("", middleware.AdminAuthMiddleware())`,
		`adminKb.PUT("/documents/:id", ctrl.UpdateDocument)`,
		`adminKb.DELETE("/documents/:id", ctrl.DeleteDocument)`,
		`adminKb.POST("/documents/:id/reindex", ctrl.ReindexDocument)`,
		`adminKb.POST("/products/:product_id/rebuild-index", ctrl.RebuildProductIndex)`,
		`adminKb.POST("/import/upload", ctrl.UploadImport)`,
		`adminKb.POST("/import/text", ctrl.TextImport)`,
		`adminKb.POST("/import/url", ctrl.URLImport)`,
		`adminKb.POST("/import/document", ctrl.DocumentImport)`,
		`adminKb.POST("/openapi/sources", ctrl.CreateOpenAPISource)`,
		`adminKb.PUT("/openapi/sources/:id", ctrl.UpdateOpenAPISource)`,
		`adminKb.DELETE("/openapi/sources/:id", ctrl.DeleteOpenAPISource)`,
		`adminKb.POST("/openapi/sources/:id/sync", ctrl.SyncOpenAPISource)`,
		`adminKb.POST("/openapi/sources/:id/test", ctrl.TestOpenAPISource)`,
		`adminKb.POST("/openapi/sources/:id/toggle", ctrl.ToggleOpenAPISource)`,
		// 读口不能被误收：检索为读语义，文档详情仍留在登录档。
		`kb.GET("/documents/:id", ctrl.GetDocument)`,
		`kb.POST("/search", ctrl.Search)`,
		`kb.GET("/stats/overview", ctrl.GetOverviewStats)`,
	} {
		if !sourceLineStartsWith(text, want) {
			t.Errorf("knowledge_workspace.go 缺少写口收口判据: %s", want)
		}
	}

	for _, forbidden := range []string{
		`kb.PUT("/documents/:id", ctrl.UpdateDocument)`,
		`kb.DELETE("/documents/:id", ctrl.DeleteDocument)`,
		`kb.POST("/documents/:id/reindex", ctrl.ReindexDocument)`,
		`kb.POST("/products/:product_id/rebuild-index", ctrl.RebuildProductIndex)`,
	} {
		if sourceLineStartsWith(text, forbidden) {
			t.Errorf("写口仍挂在登录档: %s", forbidden)
		}
	}
}

// serveGuardRequest 兜住守卫缺失时 handler 触达 DB 的 panic，让回归给出清晰断言而非崩溃。
func serveGuardRequest(engine *gin.Engine, method, path string) (code int) {
	w := httptest.NewRecorder()
	defer func() {
		if recover() != nil {
			code = -1
		}
	}()
	engine.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w.Code
}

func TestKnowledgeWorkspaceWriteGuard_Routes(t *testing.T) {
	// AdminAuthMiddleware 的测试模式短路会放行任意角色，判据必须关掉它。
	prevTestMode := middleware.IsTestMode
	middleware.IsTestMode = false
	defer func() { middleware.IsTestMode = prevTestMode }()
	gin.SetMode(gin.TestMode)

	// 判据只走到 handler 入口（非法 id 直接 400），零值 controller 不碰 DB。
	newEngine := func(role string) *gin.Engine {
		ctrl := &KnowledgeWorkspaceController{}
		engine := gin.New()
		engine.Use(func(c *gin.Context) {
			c.Set("role", role)
			c.Next()
		})
		ctrl.RegisterRoutes(engine.Group("/api"))
		return engine
	}

	staff := newEngine("staff")
	registered := make(map[string]bool)
	for _, route := range staff.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"DELETE /api/knowledge/documents/:id",
		"PUT /api/knowledge/documents/:id",
		"POST /api/knowledge/documents/:id/reindex",
		"GET /api/knowledge/documents/:id",
	} {
		if !registered[route] {
			t.Errorf("路由未按预期注册（空前缀组路径漂移）: %s", route)
		}
	}

	for _, tc := range []struct{ method, path string }{
		{http.MethodPut, "/api/knowledge/documents/1"},
		{http.MethodDelete, "/api/knowledge/documents/1"},
		{http.MethodPost, "/api/knowledge/documents/1/reindex"},
		{http.MethodPost, "/api/knowledge/products/p/rebuild-index"},
		{http.MethodPost, "/api/knowledge/import/text"},
		{http.MethodPost, "/api/knowledge/openapi/sources/1/toggle"},
		{http.MethodPost, "/api/knowledge/1/import/url"},
	} {
		if code := serveGuardRequest(staff, tc.method, tc.path); code != http.StatusForbidden {
			t.Errorf("%s %s 普通角色应 403，实际 %d", tc.method, tc.path, code)
		}
	}

	// 管理员必须穿过管理员中间件（随后由非法 id 在 handler 入口返回 400）。
	admin := newEngine("admin")
	code := serveGuardRequest(admin, http.MethodDelete, "/api/knowledge/documents/not-a-number")
	if code == http.StatusForbidden {
		t.Error("管理员不应被写口守卫拒绝")
	}
	if code != http.StatusBadRequest {
		t.Errorf("管理员请求应到达 handler 并因非法 id 得 400，实际 %d", code)
	}
}

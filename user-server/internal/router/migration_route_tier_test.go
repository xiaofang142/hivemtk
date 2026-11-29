package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/gin-gonic/gin"
)

// 迁移端点档位回归（S025 / F-S025-01）。
//
// 缺陷原形：POST /api/migration/task 与 /rollback 只挂 AdminAuthMiddleware（只判
// role=="admin"），读端点挂在普通登录档。SaaS 模式下租户管理员同样是 admin：
//   - 写侧：任一租户 admin 能执行平台级 schema 链（后台 goroutine 走 SystemScope，
//     刻意绕开租户隔离）并对任意版本执行 Down（全局 DELETE / 掉索引）；
//   - 读侧：任一登录用户能枚举全实例 schema 版本与升级任务 ID。
//
// 修复后的档位：读 = 租户 admin 档；写 = 平台运营方档（首租户的 admin）。
// 本文件用真实 HTTP 请求钉住这两条边界（不需要测试库：被拒的请求在守卫处中断，
// 放行的请求在 handler 参数校验处得到 400，均不触达 DB）。

// newMigrationTierEngine 复刻 router.go 的组层级：/api 下注入角色与租户绑定，
// 两个 admin 档分别挂上，再注册迁移路由。
func newMigrationTierEngine(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(gin.Recovery())
	api := r.Group("/api")
	api.Use(func(c *gin.Context) {
		c.Set("role", c.GetHeader("X-Test-Role"))
		if raw := c.GetHeader("X-Test-Tenant"); raw != "" {
			if id, err := strconv.Atoi(raw); err == nil && id > 0 {
				c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), uint(id)))
			}
		}
		c.Next()
	})

	tenantAdmin := api.Group("")
	tenantAdmin.Use(middleware.AdminAuthMiddleware())
	systemAdmin := api.Group("")
	systemAdmin.Use(middleware.PlatformOperatorMiddleware())
	setupMigrationRoutes(tenantAdmin, systemAdmin, nil)
	return r
}

// stubFirstTenantMigrationTier 首租户 = 1（平台运营方）；调用者租户 2 即普通租户 admin。
func stubFirstTenantMigrationTier(t *testing.T) {
	t.Helper()
	origMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(origMode) })

	middleware.SetPlatformOperatorResolverForTest(func(context.Context) (uint, error) { return 1, nil })
	t.Cleanup(middleware.ResetPlatformOperatorResolver)
}

func doMigrationReq(r *gin.Engine, method, path, role, tenantID, body string) int {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Role", role)
	req.Header.Set("X-Test-Tenant", tenantID)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestMigrationWriteRoutesRequirePlatformOperator(t *testing.T) {
	stubFirstTenantMigrationTier(t)
	r := newMigrationTierEngine(t)

	for _, path := range []string{"/api/migration/task", "/api/migration/rollback"} {
		// 租户 2 的 admin：不是平台运营方 ⇒ 必须在守卫处 403。
		if code := doMigrationReq(r, http.MethodPost, path, "admin", "2", `{}`); code != http.StatusForbidden {
			t.Errorf("POST %s：租户 2 admin 必须 403（平台 schema 链/回滚仅平台运营方），实际=%d", path, code)
		}
		// 首租户（平台运营方）admin：放行到 handler；请求体缺必填字段 ⇒ 400（不触达 DB）。
		if code := doMigrationReq(r, http.MethodPost, path, "admin", "1", `{}`); code != http.StatusBadRequest {
			t.Errorf("POST %s：首租户 admin 应放行（handler 因缺参数回 400），实际=%d", path, code)
		}
		// 非 admin 角色：平台运营方守卫的前置角色判定同样拒绝。
		if code := doMigrationReq(r, http.MethodPost, path, "staff", "1", `{}`); code != http.StatusForbidden {
			t.Errorf("POST %s：staff 必须 403，实际=%d", path, code)
		}
	}
}

func TestMigrationReadRoutesRequireAdminTier(t *testing.T) {
	stubFirstTenantMigrationTier(t)
	r := newMigrationTierEngine(t)

	// 任意登录用户不得枚举全局迁移记录/任务。
	if code := doMigrationReq(r, http.MethodGet, "/api/migration/records", "staff", "1", ""); code != http.StatusForbidden {
		t.Errorf("GET /api/migration/records：普通用户必须 403，实际=%d", code)
	}
	if code := doMigrationReq(r, http.MethodGet, "/api/migration/task/abc", "staff", "1", ""); code != http.StatusForbidden {
		t.Errorf("GET /api/migration/task/:id：普通用户必须 403，实际=%d", code)
	}
	// 读侧是租户 admin 档，不是平台运营方档：租户 2 的 admin 应放行，
	// 并在 handler 的 ID 解析处得到 400（不触达 DB）。
	if code := doMigrationReq(r, http.MethodGet, "/api/migration/task/abc", "admin", "2", ""); code != http.StatusBadRequest {
		t.Errorf("GET /api/migration/task/:id：租户 2 admin 应放行（handler 因非法 ID 回 400），实际=%d", code)
	}
}

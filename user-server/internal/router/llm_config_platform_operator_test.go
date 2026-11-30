package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	llmpkg "hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/gin-gonic/gin"
)

// LLM / Embedding / Rerank 全局配置写口的 BFLA 回归（S079 / F-S079-01 / T-P0-0014）。
//
// 缺陷原形：这三条 PUT 只校验「键是平台级」，且路由曾挂在普通租户 admin 档。
// SaaS 模式下租户 admin 的 role 同样是 "admin"，于是任一租户都能把全体租户
// 共用的 LLM/向量/重排端点改到自己控制的地址（跨租户数据外流）。
//
// 修复后的档位：AdminAuthMiddleware + PlatformOperatorMiddleware。
// 本文件用真实 HTTP 请求钉住这条边界，不依赖测试库：
//   - 被拒的请求在守卫处中断（403），不触达 handler；
//   - 放行的请求由注入的写口桩接住（200），证明它确实过了守卫。
//
// 注意：这里刻意不 mock 掉 PlatformOperatorMiddleware。若哪天有人把路由挪回
// 租户档，本用例会以「租户 2 admin 得到 200」变红。

// llmConfigPaths 三条平台级写口（读侧同档，写侧是越权面）。
var llmConfigPaths = []string{
	"/api/llm/llm-config",
	"/api/llm/embedding-config",
	"/api/llm/rerank-config",
}

// newLLMConfigTierEngine 复刻 router.go 的组层级：/api 下注入角色与租户绑定，
// 再注册 LLM 路由（setupLLMProviderRoutes 内部把三条配置写口挂到
// AdminAuth + PlatformOperator 子组）。
func newLLMConfigTierEngine(t *testing.T) *gin.Engine {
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
	setupLLMProviderRoutes(api)
	return r
}

// stubLLMOverrideWriters 给三条写口注入桩。平台运营方那一趟必须走到 handler
// 并成功返回，才证明守卫是「放行」而不是「404/未接线」。
func stubLLMOverrideWriters(t *testing.T) {
	t.Helper()
	ok := func(context.Context, string, uint) error { return nil }
	llmpkg.SetLLMOverrideWriter(ok)
	llmpkg.SetEmbeddingOverrideWriter(ok)
	llmpkg.SetRerankOverrideWriter(ok)
	t.Cleanup(func() {
		llmpkg.SetLLMOverrideWriter(nil)
		llmpkg.SetEmbeddingOverrideWriter(nil)
		llmpkg.SetRerankOverrideWriter(nil)
	})
}

// stubFirstTenantLLMConfig 首租户 = 1（平台运营方）；租户 2 是普通租户。
func stubFirstTenantLLMConfig(t *testing.T) {
	t.Helper()
	origMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(origMode) })

	middleware.SetPlatformOperatorResolverForTest(func(context.Context) (uint, error) { return 1, nil })
	t.Cleanup(middleware.ResetPlatformOperatorResolver)
}

func doLLMConfigReq(r *gin.Engine, path, role, tenantID string) int {
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Role", role)
	req.Header.Set("X-Test-Tenant", tenantID)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestLLMConfigWriteRoutesRequirePlatformOperator(t *testing.T) {
	stubFirstTenantLLMConfig(t)
	stubLLMOverrideWriters(t)
	r := newLLMConfigTierEngine(t)

	for _, path := range llmConfigPaths {
		// 租户 2 的 admin：role 是 admin 但不是平台运营方 ⇒ 必须在守卫处 403。
		if code := doLLMConfigReq(r, path, "admin", "2"); code != http.StatusForbidden {
			t.Errorf("PUT %s：租户 2 admin 必须 403（平台级 LLM 配置仅平台运营方可写），实际=%d", path, code)
		}
		// 首租户（平台运营方）admin：放行到 handler，写口桩返回 nil ⇒ 200。
		if code := doLLMConfigReq(r, path, "admin", "1"); code != http.StatusOK {
			t.Errorf("PUT %s：首租户 admin（平台运营方）应 200，实际=%d", path, code)
		}
		// 非 admin 角色：AdminAuthMiddleware 前置拒绝。
		if code := doLLMConfigReq(r, path, "staff", "1"); code != http.StatusForbidden {
			t.Errorf("PUT %s：staff 必须 403，实际=%d", path, code)
		}
	}
}

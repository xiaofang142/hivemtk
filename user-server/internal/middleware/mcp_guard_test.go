package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/tenant"
)

// MCPGuard 的用例全部走 seam（mcpTokenLookup / bridgeCredentialCandidates）：
// 真来源是 system_config_kv，需要库句柄，而这里要判的是「配了哪一种凭证」这个组合，
// 六个分支在 CI 里必须都真跑过，不能靠"有库就测、没库就跳"。

func withSeams(t *testing.T, kv map[string]string, bridgeCreds []string) {
	t.Helper()
	oldKV := mcpTokenLookup
	oldBridge := bridgeCredentialCandidates
	mcpTokenLookup = func(_ context.Context, key string) (string, error) {
		if v, ok := kv[key]; ok {
			return v, nil
		}
		return "", nil
	}
	bridgeCredentialCandidates = func() []string { return bridgeCreds }
	t.Cleanup(func() {
		mcpTokenLookup = oldKV
		bridgeCredentialCandidates = oldBridge
	})
}

func newMCPProbe() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// 解析器传 nil：这些用例只测「配了哪一种凭证」，且全程 off 模式——
	// on 模式下的租户绑定另有专组用例（mcp_guard_tenant_test.go）。
	r.POST("/api/mcp", MCPGuard(nil), func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func postMCP(t *testing.T, r *gin.Engine, headers map[string]string) (int, bool) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mcp", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	r.ServeHTTP(rec, req)
	body := rec.Body.String()
	reached := rec.Code == http.StatusOK
	if reached && body != "" {
		t.Errorf("放行分支不该带响应体，got=%q", body)
	}
	return rec.Code, reached
}

func TestMCPGuard_DedicatedTokenLocksOutBridgeToken(t *testing.T) {
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_TOKEN_PREV", "")
	withSeams(t, map[string]string{"mcp_token": "dedicated-1"}, []string{"bridge-1"})
	r := newMCPProbe()

	if code, ok := postMCP(t, r, nil); ok || code != http.StatusUnauthorized {
		t.Errorf("不带凭证应 401，got code=%d reached=%v", code, ok)
	}
	if code, ok := postMCP(t, r, map[string]string{"X-MCP-Token": "dedicated-1"}); !ok || code != http.StatusOK {
		t.Errorf("X-MCP-Token 命中专用凭证应放行，got code=%d reached=%v", code, ok)
	}
	if code, ok := postMCP(t, r, map[string]string{"Authorization": "Bearer dedicated-1"}); !ok || code != http.StatusOK {
		t.Errorf("Authorization Bearer 形状应等价放行，got code=%d reached=%v", code, ok)
	}
	// 本用例的主角：配了专用凭证后，扩展那份凭证换不到工具调用权限。
	if code, ok := postMCP(t, r, map[string]string{"X-Channel-Identify-Code": "bridge-1"}); ok || code != http.StatusUnauthorized {
		t.Errorf("已配专用凭证时 X-Bridge-Token 仍被放行——拆分只是形式，got code=%d reached=%v", code, ok)
	}
	if code, ok := postMCP(t, r, map[string]string{"X-MCP-Token": "wrong"}); ok || code != http.StatusUnauthorized {
		t.Errorf("错值应 401，got code=%d reached=%v", code, ok)
	}
}

func TestMCPGuard_FallsBackToBridgeCredential(t *testing.T) {
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_TOKEN_PREV", "")
	withSeams(t, map[string]string{}, []string{"bridge-1"})
	r := newMCPProbe()

	if code, ok := postMCP(t, r, map[string]string{"X-Channel-Identify-Code": "bridge-1"}); !ok || code != http.StatusOK {
		t.Errorf("未配专用凭证时应回落桥接凭证（存量部署不能当场 401），got code=%d reached=%v", code, ok)
	}
	if code, ok := postMCP(t, r, map[string]string{"X-MCP-Token": "bridge-1"}); !ok || code != http.StatusOK {
		t.Errorf("回落分支下 X-MCP-Token 也应能带凭证，got code=%d reached=%v", code, ok)
	}
	if code, ok := postMCP(t, r, map[string]string{"X-Channel-Identify-Code": "nope"}); ok || code != http.StatusUnauthorized {
		t.Errorf("回落分支下错值仍须 401，got code=%d reached=%v", code, ok)
	}
}

func TestMCPGuard_NoCredentialFailsClosedEvenWithOffSwitch(t *testing.T) {
	// 这一格钉的是把 /api/mcp 从桥接组里摘出来的**理由**：
	// BRIDGE_INGEST_AUTH=off 只关桥接上报那条门，绝不能顺带放开工具调用。
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_TOKEN_PREV", "")
	t.Setenv("BRIDGE_INGEST_AUTH", "off")
	withSeams(t, map[string]string{}, nil)
	r := newMCPProbe()

	if code, ok := postMCP(t, r, nil); ok || code != http.StatusServiceUnavailable {
		t.Errorf("两种凭证都没有时必须 503 fail-closed（off 开关不许接管本入口），got code=%d reached=%v", code, ok)
	}
}

func TestMCPGuard_EnvRotationAcceptsPrevToken(t *testing.T) {
	t.Setenv("MCP_TOKEN", "new-1")
	t.Setenv("MCP_TOKEN_PREV", "old-1")
	withSeams(t, map[string]string{}, nil)
	r := newMCPProbe()

	if code, ok := postMCP(t, r, map[string]string{"X-MCP-Token": "new-1"}); !ok || code != http.StatusOK {
		t.Errorf("新值应放行，got code=%d reached=%v", code, ok)
	}
	if code, ok := postMCP(t, r, map[string]string{"X-MCP-Token": "old-1"}); !ok || code != http.StatusOK {
		t.Errorf("轮换期旧值应继续可用（否则一次改配置就把全部调用方踢下线），got code=%d reached=%v", code, ok)
	}
}

// ===== F-S037-01：回落识别码的租户必须由码自身证明 =====

func withIdentifyCodeTenants(t *testing.T, mapping map[string]uint) {
	t.Helper()
	old := mcpIdentifyCodeTenant
	mcpIdentifyCodeTenant = func(_ context.Context, code string) (uint, error) {
		return mapping[code], nil
	}
	t.Cleanup(func() { mcpIdentifyCodeTenant = old })
}

func withMCPTenantMode(t *testing.T, mode tenant.Mode) {
	t.Helper()
	old := tenant.CurrentMode()
	tenant.SetMode(mode)
	t.Cleanup(func() { tenant.SetMode(old) })
}

// newMCPTenantProbe 记录 handler 是否执行以及请求 ctx 最终绑定的租户。
func newMCPTenantProbe(resolve TenantCodeResolver) (*gin.Engine, *uint, *bool) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	var bound uint
	var reached bool
	r.POST("/api/mcp", MCPGuard(resolve), func(c *gin.Context) {
		reached = true
		if tid, ok := tenant.FromContext(c.Request.Context()); ok {
			bound = tid
		}
		c.Status(http.StatusOK)
	})
	return r, &bound, &reached
}

// codeTenantResolver 测试用租户短码解析器：tenant-a ⇒ 11，tenant-b ⇒ 22。
func codeTenantResolver(_ context.Context, code string) (uint, error) {
	switch code {
	case "tenant-a":
		return 11, nil
	case "tenant-b":
		return 22, nil
	default:
		return 0, errors.New("unknown tenant_code")
	}
}

func postMCPTenant(t *testing.T, r *gin.Engine, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	r.ServeHTTP(rec, req)
	return rec
}

// TestMCPGuard_FallbackBindsIdentifyCodeTenant 是 F-S037-01 的红转绿锚点：
// 回落链路命中的是租户 A 的识别码时，tenant_code=租户 B 必须 403 且 handler 不执行；
// 不带 tenant_code 或带对租户时，绑定的是**码自己的**租户 A（不是调用方声明）。
func TestMCPGuard_FallbackBindsIdentifyCodeTenant(t *testing.T) {
	withMCPTenantMode(t, tenant.ModeOn)
	t.Setenv("MCP_ALLOW_BRIDGE_FALLBACK", "1")
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_TOKEN_PREV", "")
	withSeams(t, map[string]string{}, []string{"code-tenant-a"})
	withIdentifyCodeTenants(t, map[string]uint{"code-tenant-a": 11})

	t.Run("mismatched tenant_code rejected", func(t *testing.T) {
		r, bound, reached := newMCPTenantProbe(codeTenantResolver)
		rec := postMCPTenant(t, r, "/api/mcp?tenant_code=tenant-b",
			map[string]string{"X-Channel-Identify-Code": "code-tenant-a"})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("租户 A 的码 + tenant_code=租户 B 必须 403，got %d body=%s", rec.Code, rec.Body.String())
		}
		if *reached {
			t.Errorf("403 后不得执行工具 handler")
		}
		if *bound != 0 {
			t.Errorf("拒绝分支不得绑定任何租户，got %d", *bound)
		}
	})

	t.Run("mismatched X-Tenant-Code header rejected", func(t *testing.T) {
		r, _, reached := newMCPTenantProbe(codeTenantResolver)
		rec := postMCPTenant(t, r, "/api/mcp", map[string]string{
			"X-Channel-Identify-Code": "code-tenant-a",
			"X-Tenant-Code":           "tenant-b",
		})
		if rec.Code != http.StatusForbidden || *reached {
			t.Fatalf("X-Tenant-Code 不一致必须 403 且不执行，got code=%d reached=%v", rec.Code, *reached)
		}
	})

	t.Run("matching tenant_code binds code tenant", func(t *testing.T) {
		r, bound, reached := newMCPTenantProbe(codeTenantResolver)
		rec := postMCPTenant(t, r, "/api/mcp?tenant_code=tenant-a",
			map[string]string{"X-Channel-Identify-Code": "code-tenant-a"})
		if rec.Code != http.StatusOK || !*reached {
			t.Fatalf("一致时应放行，got code=%d reached=%v", rec.Code, *reached)
		}
		if *bound != 11 {
			t.Errorf("必须绑定识别码归属租户 11，got %d", *bound)
		}
	})

	t.Run("missing tenant_code binds code tenant", func(t *testing.T) {
		r, bound, reached := newMCPTenantProbe(codeTenantResolver)
		rec := postMCPTenant(t, r, "/api/mcp",
			map[string]string{"X-Channel-Identify-Code": "code-tenant-a"})
		if rec.Code != http.StatusOK || !*reached {
			t.Fatalf("不带 tenant_code 时租户由码自证，应放行，got code=%d reached=%v", rec.Code, *reached)
		}
		if *bound != 11 {
			t.Errorf("必须绑定识别码归属租户 11，got %d", *bound)
		}
	})

	t.Run("unresolvable tenant_code rejected", func(t *testing.T) {
		r, _, reached := newMCPTenantProbe(codeTenantResolver)
		rec := postMCPTenant(t, r, "/api/mcp?tenant_code=tenant-zzz",
			map[string]string{"X-Channel-Identify-Code": "code-tenant-a"})
		if rec.Code != http.StatusForbidden || *reached {
			t.Fatalf("tenant_code 解析失败必须 403 且不执行，got code=%d reached=%v", rec.Code, *reached)
		}
	})
}

// TestMCPGuard_MultiTenantFallbackRequiresOptIn 钉住 F-S037-07：多租户下没有显式
// MCP_ALLOW_BRIDGE_FALLBACK=1 时，识别码不能自动换成工具调用能力（fail-closed 503）。
func TestMCPGuard_MultiTenantFallbackRequiresOptIn(t *testing.T) {
	withMCPTenantMode(t, tenant.ModeOn)
	t.Setenv("MCP_ALLOW_BRIDGE_FALLBACK", "")
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_TOKEN_PREV", "")
	withSeams(t, map[string]string{}, []string{"code-tenant-a"})
	withIdentifyCodeTenants(t, map[string]uint{"code-tenant-a": 11})

	r, _, reached := newMCPTenantProbe(codeTenantResolver)
	rec := postMCPTenant(t, r, "/api/mcp",
		map[string]string{"X-Channel-Identify-Code": "code-tenant-a"})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("多租户未开启回落时应 503，got %d body=%s", rec.Code, rec.Body.String())
	}
	if *reached {
		t.Errorf("503 后不得执行工具 handler")
	}
}

// TestMCPGuard_MultiTenantDedicatedTokenUnchanged 反向锚点：专用凭证链路行为不变——
// 凭证值本身不含租户，仍需调用方显式 tenant_code；开启回落也不影响专用凭证优先。
func TestMCPGuard_MultiTenantDedicatedTokenUnchanged(t *testing.T) {
	withMCPTenantMode(t, tenant.ModeOn)
	t.Setenv("MCP_ALLOW_BRIDGE_FALLBACK", "1")
	t.Setenv("MCP_TOKEN", "")
	t.Setenv("MCP_TOKEN_PREV", "")
	withSeams(t, map[string]string{"mcp_token": "dedicated-1"}, []string{"code-tenant-a"})
	withIdentifyCodeTenants(t, map[string]uint{"code-tenant-a": 11})

	r, bound, reached := newMCPTenantProbe(codeTenantResolver)
	rec := postMCPTenant(t, r, "/api/mcp?tenant_code=tenant-a",
		map[string]string{"X-MCP-Token": "dedicated-1"})
	if rec.Code != http.StatusOK || !*reached || *bound != 11 {
		t.Fatalf("专用凭证 + tenant_code 应绑定 11，got code=%d reached=%v bound=%d", rec.Code, *reached, *bound)
	}

	r2, _, reached2 := newMCPTenantProbe(codeTenantResolver)
	rec2 := postMCPTenant(t, r2, "/api/mcp", map[string]string{"X-MCP-Token": "dedicated-1"})
	if rec2.Code != http.StatusForbidden || *reached2 {
		t.Fatalf("专用凭证缺 tenant_code 仍应 403（行为不变），got code=%d reached=%v", rec2.Code, *reached2)
	}

	r3, _, reached3 := newMCPTenantProbe(codeTenantResolver)
	rec3 := postMCPTenant(t, r3, "/api/mcp?tenant_code=tenant-a",
		map[string]string{"X-Channel-Identify-Code": "code-tenant-a"})
	if rec3.Code != http.StatusUnauthorized || *reached3 {
		t.Fatalf("已配专用凭证时识别码不在候选集，应 401，got code=%d reached=%v", rec3.Code, *reached3)
	}
}

package router

// F-S034-04 的路由档位锁：平台资产审核后台（/api/v1/asset-admin，跨租户过审/
// 驳回/下架/举报/月账）必须挂在平台运营方档（PlatformOperatorMiddleware）。
// 旧实现把它挂在租户 AdminAuthMiddleware 上——SaaS 模式下 role=="admin" 同时
// 表示租户管理员，任意租户 admin 都能打开审核队列，形成跨租户 BFLA。
// off 模式 PlatformOperatorMiddleware 恒放行，单机行为不变。
//
// 沿用仓内「读源码 + 字符串判据」的守卫风格（见 browser_host_token_route_test.go）：
// 装配需要真 DB，起引擎的代价远大于本用例要锁的事实。判据分两层：
//   1. RegisterAdminRoutes 必须挂在 "/v1/asset-admin" 这个 group 上（注册归属）；
//   2. 该 group 的表达式必须含 PlatformOperatorMiddleware、不得含 AdminAuthMiddleware（守卫档位）。
// 任一层回退都会让本用例变红。

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestAssetBundleOperatorGuardIsPlatformTier(t *testing.T) {
	b, err := os.ReadFile("asset_bundle_routes.go")
	if err != nil {
		t.Fatalf("读 asset_bundle_routes.go 失败，档位锁失效即视同红: %v", err)
	}
	src := string(b)

	if !strings.Contains(src, "RegisterAdminRoutes(") {
		t.Fatal("asset_bundle_routes.go 找不到 RegisterAdminRoutes 调用：审核后台装配点消失")
	}
	if !strings.Contains(src, `auth.Group("/v1/asset-admin"`) {
		t.Fatal(`找不到 auth.Group("/v1/asset-admin", ...)：审核后台 group 被改名或删除`)
	}

	// 整条调用一起截：注册归属（RegisterAdminRoutes 的实参就是这个 group）与
	// 守卫档位（group 的中间件参数）同时钉住。同文件其它 group（asset-store /
	// asset-market）的守卫与本用例无关。
	callRe := regexp.MustCompile(`(?s)RegisterAdminRoutes\(\s*auth\.Group\("/v1/asset-admin"\s*,\s*([\w.]+\([^)]*\))\s*\)\s*\)`)
	m := callRe.FindStringSubmatch(src)
	if m == nil {
		t.Fatal(`RegisterAdminRoutes 没有直接挂在 auth.Group("/v1/asset-admin", ...) 上`)
	}
	guardExpr := m[1]
	if !strings.Contains(guardExpr, "middleware.PlatformOperatorMiddleware()") {
		t.Errorf("asset-admin group 缺少 middleware.PlatformOperatorMiddleware()，实际守卫表达式 %q：租户 admin 可打开平台资产审核后台（F-S034-04）", guardExpr)
	}
	if strings.Contains(guardExpr, "AdminAuthMiddleware()") {
		t.Errorf("asset-admin group 混入了 AdminAuthMiddleware()（实际 %q）：回退成租户 admin 档，跨租户越权重新敞开（F-S034-04）", guardExpr)
	}
}

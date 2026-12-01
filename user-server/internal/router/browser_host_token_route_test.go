package router

// F-S058-01 的路由档位锁：`POST /api/browser-automation/host/token/reset` 必须挂在
// 平台运营方档（PlatformOperatorMiddleware），不得留在只有 AdminAuthMiddleware 的租户档。
//
// 为什么是源码锁而不是引擎断言：这条路由的装配需要真 DB（repository/service 构造），
// 在 router 包里起整套引擎的代价远大于本用例要锁的事实。档位判据只有一处可读——
// 该行注册在哪个 group 上。下面的断言把「group 的守卫」与「注册行归属」同时钉住，
// 任何一处改动（把行挪回 baAdmin、把 group 换回 AdminAuthMiddleware）都会红。
//
// 真实的 403 腿（TENANT_MODE=on + 租户 admin 令牌打活体端点）见 controller 层
// host_loopback_b19f_test.go 的 TenantAdmin 用例——那层锁控制器，本层锁路由。

import (
	"os"
	"strings"
	"testing"
)

const browserTokenResetRoutePath = `"/host/token/reset"`

func TestBrowserHostTokenResetIsPlatformOperatorTier(t *testing.T) {
	b, err := os.ReadFile("browser_automation_routes.go")
	if err != nil {
		t.Fatalf("路由源码不可读，档位锁失效即视同红: %v", err)
	}
	src := string(b)

	if strings.Contains(src, "baAdmin.POST("+browserTokenResetRoutePath) {
		t.Error("host/token/reset 仍注册在 baAdmin（仅 AdminAuthMiddleware）：租户 admin 可重置实例级 Host token（F-S058-01）")
	}

	guard := strings.Index(src, "baPlatform.Use(middleware.PlatformOperatorMiddleware())")
	reg := strings.Index(src, "baPlatform.POST("+browserTokenResetRoutePath)
	if guard < 0 {
		t.Fatal("未找到 baPlatform 的 PlatformOperatorMiddleware 守卫：平台运营方档不存在")
	}
	if reg < 0 {
		t.Fatal(`host/token/reset 未注册在 baPlatform 上`)
	}
	if reg < guard {
		t.Fatal("host/token/reset 在守卫安装之前就注册了：gin 按注册顺序执行中间件，注册前行等于无守卫")
	}

	// 标记由授权中间件统一写入；放行/拒绝时的实际标记由 middleware 的正反例钉住。
	// Router 只安装守卫，不再用内联闭包承担身份传播。
	mw, err := os.ReadFile("../middleware/platform_operator.go")
	if err != nil {
		t.Fatalf("平台运营方中间件源码不可读: %v", err)
	}
	if !strings.Contains(string(mw), `c.Set("platform_operator", true)`) {
		t.Error("平台运营方中间件必须向控制器传递已授权标记")
	}
	if strings.Contains(src[guard:reg], "baPlatform.Use(func(") {
		t.Error("平台运营方标记应由专用中间件传递，router 不应新增内联闭包")
	}
}

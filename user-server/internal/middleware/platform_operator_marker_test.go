package middleware

import (
	"testing"

	"hivemtk-user/internal/pkg/authctx"
	"hivemtk-user/internal/pkg/tenant"
)

// PlatformOperatorMiddleware 的**上下文标记**回归（S079 / F-S079-01）。
//
// service.UpdatePlatformDefault 的 fail-closed 判定只认
// authctx.IsPlatformOperator(ctx)；而 gin.Context 上的键不会自动出现在
// c.Request.Context() 里。若中间件漏了这一步，HTTP 侧的平台级写入会全部
// 被 service 拒绝（500），而路由层用例因为只看到 status 仍会绿。
//
// 本文件钉住：放行 ⇒ 标记存在；拒绝 ⇒ 标记不存在（不能给被拒请求留下可用凭据）。

func TestPlatformOperatorMiddlewareMarksAllowedContext(t *testing.T) {
	inMultiTenantMode(t)
	stubFirstTenant(t, 7, nil)

	c := withPlatformOperatorTenant("admin", 7)
	PlatformOperatorMiddleware()(c)
	if c.IsAborted() {
		t.Fatalf("首租户 admin 应放行，实际被拒 status=%d", c.Writer.Status())
	}
	if !authctx.IsPlatformOperator(c.Request.Context()) {
		t.Fatal("放行后 request ctx 必须带平台运营方标记（service 层 fail-closed 判据）")
	}
}

func TestPlatformOperatorMiddlewareMarksOfflineModeContext(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })
	stubFirstTenant(t, 1, nil)

	c := withPlatformOperatorTenant("admin", 999)
	PlatformOperatorMiddleware()(c)
	if c.IsAborted() {
		t.Fatalf("off 模式应放行，实际被拒 status=%d", c.Writer.Status())
	}
	if !authctx.IsPlatformOperator(c.Request.Context()) {
		t.Fatal("off 模式放行后同样必须带标记（单机形态也要能写平台默认值）")
	}
}

func TestPlatformOperatorMiddlewareDoesNotMarkRejectedContext(t *testing.T) {
	inMultiTenantMode(t)
	stubFirstTenant(t, 1, nil)

	c := withPlatformOperatorTenant("admin", 2) // 非首租户
	PlatformOperatorMiddleware()(c)
	if !c.IsAborted() {
		t.Fatal("非首租户 admin 应被拒绝")
	}
	if authctx.IsPlatformOperator(c.Request.Context()) {
		t.Fatal("被拒绝的请求不得留下平台运营方标记")
	}
}

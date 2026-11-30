package service

// subscription_renew_tenant_test.go F-S101-05 回归：
// Renew 代理平台下单时必须携带当前租户 code；多租户 on 模式解析不到 code
// 时 fail-closed（与 Refresh 同口径），否则平台按商户级默认租户行顺延订阅，
// 把续费单打到错误租户。静态判据钉住守卫与 TenantCode 的取值来源。

import (
	"os"
	"strings"
	"testing"
)

func TestSubscriptionRenewTenant_GuardStatic(t *testing.T) {
	const path = "subscription.go"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读 %s 失败: %v", path, err)
	}
	code := goCodeOnly(t, path, raw)
	const signature = "func (s *SubscriptionMirrorService) Renew("
	start := strings.Index(code, signature)
	if start < 0 {
		t.Fatalf("%s 中找不到 Renew（签名变更需同步本判据）", path)
	}
	rest := code[start:]
	end := strings.Index(rest, "\n}")
	if end < 0 {
		t.Fatal("找不到 Renew 函数结尾")
	}
	body := rest[:end]

	if !strings.Contains(body, "tenantCode := currentTenantCode(ctx)") {
		t.Error("Renew 必须先解析出本请求的 tenant_code 再下单")
	}
	if !strings.Contains(body, "tenant.IsMultiTenant() && tenantCode == \"\"") {
		t.Error("多租户下空 code 必须 fail-closed（与 Refresh 同口径）")
	}
	if !strings.Contains(body, "续费下单跳过：多租户下未解析出 tenant_code") {
		t.Error("空租户 code 必须返回明确错误，不得静默下单")
	}
	tenantField := strings.Index(body, "TenantCode:")
	if tenantField < 0 {
		t.Fatal("CreateOrder 必须显式传 TenantCode")
	}
	value := strings.TrimLeft(body[tenantField+len("TenantCode:"):], " \t")
	if !strings.HasPrefix(value, "tenantCode,") {
		t.Error("CreateOrder 的 TenantCode 必须取守卫后的 tenantCode 变量")
	}
	if strings.HasPrefix(value, "currentTenantCode(ctx)") {
		t.Error("禁止把未校验的 currentTenantCode(ctx) 直接传给平台（会把续费单打到错误租户）")
	}
	guard := strings.Index(body, "tenant.IsMultiTenant() && tenantCode == \"\"")
	create := strings.Index(body, "pc.CreateOrder(")
	if guard < 0 || create < 0 || guard > create {
		t.Error("租户守卫必须在调用平台 CreateOrder 之前")
	}
}

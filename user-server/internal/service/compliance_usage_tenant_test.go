package service

import (
	"context"
	"os"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

// TestComplianceUsageTenant 钉住合规日上限计数键按租户隔离。
func TestComplianceUsageTenant(t *testing.T) {
	ctx21 := tenant.WithTenantID(context.Background(), 21)
	ctx22 := tenant.WithTenantID(context.Background(), 22)
	in := ComplianceInput{Channel: "sms", CustomerID: "cust-1", Region: "cn", Industry: "edu"}

	k21 := complianceUsageKey(ctx21, "cn", "edu", in)
	k22 := complianceUsageKey(ctx22, "cn", "edu", in)
	if k21 == k22 {
		t.Fatalf("usage key must differ by tenant: %q", k21)
	}
	if !strings.HasPrefix(k21, "21|") || !strings.HasPrefix(k22, "22|") {
		t.Fatalf("usage key must carry tenant prefix: %q / %q", k21, k22)
	}
	if got := complianceUsageKey(ctx21, "cn", "edu", in); got != k21 {
		t.Fatalf("usage key must be stable: got %q, want %q", got, k21)
	}
	// 原有维度仍参与键，避免不同渠道/客户被折叠。
	other := in
	other.Channel = "email"
	if complianceUsageKey(ctx21, "cn", "edu", other) == k21 {
		t.Error("usage key must still separate channels")
	}
}

// TestComplianceUsageTenant_Static 静态钉住：键函数吃 ctx，三个调用点都传 ctx。
func TestComplianceUsageTenant_Static(t *testing.T) {
	src, err := os.ReadFile("reach_compliance_policy.go")
	if err != nil {
		t.Fatalf("read reach_compliance_policy.go: %v", err)
	}
	text := string(src)
	if !strings.Contains(text, "func complianceUsageKey(ctx context.Context, region, industry string, in ComplianceInput) string") {
		t.Error("complianceUsageKey must accept ctx")
	}
	if !strings.Contains(text, "strconv.FormatUint(uint64(tenantScopeID(ctx)), 10)") {
		t.Error("complianceUsageKey must prefix the tenant scope")
	}
	const call = "complianceUsageKey(ctx, region, industry, in)"
	if got := strings.Count(text, call); got != 3 {
		t.Errorf("all 3 call sites must pass ctx, found %d", got)
	}
	if strings.Contains(text, "complianceUsageKey(region, industry, in)") {
		t.Error("old non-tenant call form must not remain")
	}
}

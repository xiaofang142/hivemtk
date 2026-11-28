package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

// TestBindOutboundTenantContext_CapabilityAuthorizerSeesTenant 回归 AI 回复外发腿：
// 出站已解析出 tenant=1，但 ctx 没有绑定租户，能力证据仓储按 ctx 租户隔离时
// 报 capability_submit_denied: tenant_scope_invalid，消息永远发不出去。
// 绑定后授权器必须能读到同一个租户。
func TestBindOutboundTenantContext_CapabilityAuthorizerSeesTenant(t *testing.T) {
	var seen uint
	svc := &InboxIngressService{outboundAuthorizer: func(ctx context.Context, channel, accountID, msgType string, at time.Time) error {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return errors.New("missing tenant")
		}
		seen = tid
		return nil
	}}

	ctx := bindOutboundTenantContext(context.Background(), 42)
	if err := authorizeBridgeForIngress(ctx, svc, "tiktok", "1", "text"); err != nil {
		t.Fatalf("tenant-bound ctx 应通过能力授权, err=%v", err)
	}
	if seen != 42 {
		t.Fatalf("能力授权器应看到 tenant=42，实际 %d", seen)
	}

	// 未绑定租户时仍必须拒绝，不能把 off 模式的默认租户回落带进能力授权。
	if err := authorizeBridgeForIngress(context.Background(), svc, "tiktok", "1", "text"); err == nil {
		t.Fatal("无租户 ctx 必须被能力授权拒绝")
	}
}

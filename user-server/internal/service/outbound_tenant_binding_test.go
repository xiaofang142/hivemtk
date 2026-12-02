package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
)

func TestBridgeCapabilityAuthorizerSeesTenant(t *testing.T) {
	var seen uint
	svc := &InboxIngressService{outboundAuthorizer: func(ctx context.Context, channel, accountID, msgType string, at time.Time) error {
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return errors.New("缺少租户")
		}
		seen = tid
		return nil
	}}

	ctx := tenant.WithTenantID(context.Background(), 42)
	if err := authorizeBridgeForIngress(ctx, svc, "tiktok", "1", "text"); err != nil {
		t.Fatalf("tenant-bound ctx 应通过能力授权, err=%v", err)
	}
	if seen != 42 {
		t.Fatalf("能力授权器应看到 tenant=42，实际 %d", seen)
	}

	if err := authorizeBridgeForIngress(context.Background(), svc, "tiktok", "1", "text"); err == nil {
		t.Fatal("无租户 ctx 必须被能力授权拒绝")
	}
}

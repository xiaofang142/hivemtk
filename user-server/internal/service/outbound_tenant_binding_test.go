package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestAuthorizeNewOutboundRow_PreservesExplicitTenantForCapabilityCheck(t *testing.T) {
	var authorizedTenant uint
	authorizerCalls := 0
	svc := &InboxIngressService{outboundAuthorizer: func(ctx context.Context, channel, accountID, msgType string, at time.Time) error {
		authorizerCalls++
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return errors.New("missing tenant")
		}
		if channel != "tiktok" || accountID != "1" || msgType != "text" || at.IsZero() {
			t.Fatalf("能力授权参数不匹配: %s/%s/%s/%v", channel, accountID, msgType, at)
		}
		authorizedTenant = tid
		return nil
	}}

	ctx := tenant.WithTenantID(context.Background(), 42)
	row := &model.MessageHub{TenantID: 42, Platform: "tiktok", AccountID: "1", MsgType: "text"}
	if err := svc.authorizeNewOutboundRow(ctx, row); err != nil {
		t.Fatalf("tenant-bound ctx 应通过能力授权, err=%v", err)
	}
	if authorizedTenant != 42 || authorizerCalls != 1 {
		t.Fatalf("能力授权器应看到 tenant=42 且仅调用一次，实际 tenant=%d calls=%d", authorizedTenant, authorizerCalls)
	}

	for _, testCase := range []struct {
		name       string
		context    context.Context
		reasonCode string
	}{
		{"missing_tenant", context.Background(), "tenant_scope_invalid"},
		{"zero_tenant", tenant.WithTenantID(context.Background(), 0), "tenant_scope_invalid"},
		{"system_scope", tenant.WithSystemScope(ctx), "tenant_scope_invalid"},
		{"tenant_mismatch", tenant.WithTenantID(context.Background(), 43), "tenant_binding_mismatch"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := svc.authorizeNewOutboundRow(testCase.context, row)
			var denied *capregistry.SubmissionDeniedError
			if !errors.As(err, &denied) || denied.ReasonCode != testCase.reasonCode {
				t.Fatalf("应拒绝为 %s，实际 %v", testCase.reasonCode, err)
			}
			if authorizerCalls != 1 {
				t.Fatalf("租户边界拒绝不得调用能力授权器，实际 calls=%d", authorizerCalls)
			}
		})
	}
}

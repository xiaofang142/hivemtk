package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/capregistry"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestAuthorizeNewOutboundRow_PreservesExplicitTenantForCapabilityCheck(t *testing.T) {
	var authorizedTenant uint
	authorizerCalls := 0
	svc := &InboxIngressService{outboundAuthorizer: func(ctx context.Context, channel, accountID, msgType string, at time.Time) error {
		authorizerCalls++
		tid, ok := tenant.FromContext(ctx)
		if !ok || tid == 0 {
			return errors.New("缺少租户")
		}
		if channel != "tiktok" || accountID != "1" || msgType != "text" || at.IsZero() {
			t.Fatalf("能力授权参数不匹配: %s/%s/%s/%v", channel, accountID, msgType, at)
		}
		authorizedTenant = tid
		return nil
	}}

	ctx := tenant.WithTenantID(context.Background(), 42)
	row := &model.MessageHub{TenantID: 42, GroupCode: "tiktok", AccountID: "1", MsgType: "text"}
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

func TestSendOutbound_BindsSourceTenantBeforeAccountAndCapabilityChecks(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	accountID := seedCanonicalOutboundAccount(t, database, 42, "douyin", "source-tenant-boundary")
	previousIngress := GlobalInboxIngressService()
	t.Cleanup(func() { SetGlobalInboxIngressService(previousIngress) })
	previousMode := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(previousMode) })

	for _, mode := range []tenant.Mode{tenant.ModeOff, tenant.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			tenant.SetMode(mode)
			for _, testCase := range []struct {
				name          string
				contextTenant uint
				sourceTenant  uint
				reachBoundary bool
			}{
				{"source_only", 0, 42, true},
				{"context_only", 42, 0, true},
				{"matching", 42, 42, true},
				{"conflict", 43, 42, false},
				{"missing", 0, 0, false},
			} {
				t.Run(testCase.name, func(t *testing.T) {
					type correlationMarker struct{}
					ctx := context.WithValue(context.Background(), correlationMarker{}, t.Name())
					ctx = edition.WithContext(ctx, edition.TypeCustom)
					ctx = tenant.WithTenantID(ctx, testCase.contextTenant)
					ctx, cancel := context.WithTimeout(ctx, time.Minute)
					defer cancel()
					deadline, _ := ctx.Deadline()
					authorizerCalls := 0
					SetGlobalInboxIngressService(&InboxIngressService{outboundAuthorizer: func(authorizedContext context.Context, channel, authorizedAccount, messageType string, at time.Time) error {
						authorizerCalls++
						tenantID, bound := tenant.FromContext(authorizedContext)
						if !bound || tenantID != 42 {
							t.Errorf("能力授权应收到源租户 42，实际 %d，绑定 %v", tenantID, bound)
						}
						actualDeadline, _ := authorizedContext.Deadline()
						if authorizedContext.Value(correlationMarker{}) != t.Name() || actualDeadline != deadline {
							t.Error("租户绑定必须保留原 context 值和截止时间")
						}
						if channel != "douyin" || authorizedAccount != accountID || messageType != "text" || at.IsZero() {
							t.Errorf("能力授权目标不符：%s/%s/%s/%v", channel, authorizedAccount, messageType, at)
						}
						return &capregistry.SubmissionDeniedError{ReasonCode: "test_authorization_boundary"}
					}})
					sender := &lifecycleSenderStub{}
					service := &WebhookService{senders: map[WebhookChannel]channelSender{ChannelDouyin: sender}}
					source := &model.MessageHub{TenantID: testCase.sourceTenant, GroupCode: "douyin", AccountID: accountID, MsgType: "text"}
					sent, err := service.sendOutbound(ctx, ChannelDouyin, accountID, &ParsedPayload{EventID: t.Name()}, "reply", source, nil)
					if sent || err == nil {
						t.Fatalf("必须在授权或租户边界拒绝，实际 sent=%v，错误 %v", sent, err)
					}
					if testCase.reachBoundary {
						var denied interface{ CapabilityReasonCode() string }
						if authorizerCalls != 1 || !errors.As(err, &denied) || denied.CapabilityReasonCode() != "test_authorization_boundary" {
							t.Fatalf("应到达能力授权边界且只调用一次，实际调用 %d，错误 %v", authorizerCalls, err)
						}
					} else if authorizerCalls != 0 {
						t.Fatalf("租户缺失或冲突必须在能力授权前拒绝，实际调用 %d", authorizerCalls)
					}
					sender.mu.Lock()
					defer sender.mu.Unlock()
					if sender.calls != 0 {
						t.Fatalf("边界回归不得外发，实际调用 sender %d 次", sender.calls)
					}
				})
			}
		})
	}
}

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

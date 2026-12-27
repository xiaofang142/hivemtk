package bridge

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/service"
)

func TestGatewaySageXSource_AuthenticatedAccountBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, accountChannel, platform, declaration string
		wantSageX                                   bool
	}{
		{"service_binding", "sagex", "qq", ``, true},
		{"qq_notification", "qq", "qq", `,"client_source":"sagex","source_package":"com.tencent.mobileqq"`, true},
		{"wechat_notification", "personal_wx", "personal_wx", `,"client_source":"sagex","source_package":"com.tencent.mm"`, true},
		{"ordinary_qq", "qq", "qq", ``, true},
		{"other_platform_declaration", "douyin", "douyin", `,"client_source":"sagex","source_package":"com.tencent.mobileqq"`, false},
		{"installation_is_not_source", "douyin", "douyin", `,"extra":{"sagex":true,"installation_id":"device"}`, false},
		{"sagex_xiaohongshu", "sagex", "xiaohongshu", ``, false},
		{"sagex_douyin", "sagex", "douyin", ``, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
			modeOn(t)
			fixture := seedCanonicalBridgeFixture(t, db, 18, tc.accountChannel, "source-"+tc.name)
			var got *model.MessageEvent
			h := &BridgeIngestHandler{mockHandle: func(ctx context.Context, ev *model.MessageEvent) (*service.InboxIngressResult, error) {
				if tid, ok := tenant.FromContext(ctx); !ok || tid != 18 {
					t.Fatalf("missing authoritative tenant: %d/%v", tid, ok)
				}
				got = ev
				return &service.InboxIngressResult{Accepted: true}, nil
			}}
			body := fmt.Sprintf(`{"schema_version":"hivemtk.channel.v1","action":"report","channel":%q,"installation_id":"untrusted-device","messages":[{"event_id":"source-test","conversation_id":"chat","sender_id":"peer","msg_type":"text","content":"hello"%s}]}`, tc.platform, tc.declaration)
			req := httptest.NewRequest(http.MethodPost, "/api/channelbus/gateway", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Channel-Identify-Code", fixture.Code)
			req.Header.Set("X-Installation-Id", "untrusted-device")
			rr := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rr)
			c.Request = req
			h.HandleGateway(c)
			if rr.Code != http.StatusOK || got == nil {
				t.Fatalf("gateway did not accept authorized event: %d %s", rr.Code, rr.Body.String())
			}
			_, marked := got.Extra["sagex"]
			if marked != tc.wantSageX {
				t.Errorf("SageX notification marker=%v, want %v; extra=%v", marked, tc.wantSageX, got.Extra)
			}
			wantGroupCode := bridgeGroupCode(tc.platform)
			if got.GroupCode != wantGroupCode || got.Extra["account_id"] != fixture.AccountID || got.Extra["tenant_id"] != "18" {
				t.Fatalf("source changed authenticated identity: group_code=%q want=%q extra=%v", got.GroupCode, wantGroupCode, got.Extra)
			}
			if got.Extra["source_channel"] != NormalizeBridgeChannel(tc.platform) {
				t.Fatalf("source channel lost: %q want=%q extra=%v", got.Extra["source_channel"], NormalizeBridgeChannel(tc.platform), got.Extra)
			}
			if tc.name == "qq_notification" && got.Extra["ctx.source_package"] != "com.tencent.mobileqq" {
				t.Errorf("source package lost: %v", got.Extra)
			}
			if !tc.wantSageX {
				if got.InstallationID != "" {
					t.Errorf("unauthenticated source installation_id must not be propagated: %q", got.InstallationID)
				}
				if _, present := got.Extra["installation_id"]; present {
					t.Errorf("unauthenticated source installation_id must not be propagated: %v", got.Extra["installation_id"])
				}
			}
		})
	}
}

func TestBridgeOutboxPlatformUsesRawSourceChannel(t *testing.T) {
	for _, tc := range []struct {
		name string
		hub  *model.MessageHub
		want string
	}{
		{"source-channel", &model.MessageHub{GroupCode: "sagex", Extra: model.JSONMap{"source_channel": "xiaohongshu"}}, "xiaohongshu"},
		{"source-channel-alias", &model.MessageHub{GroupCode: "sagex", Extra: model.JSONMap{"source_channel": "xhs"}}, "xiaohongshu"},
		{"fallback-group", &model.MessageHub{GroupCode: "sagex", Extra: model.JSONMap{}}, ""},
		{"msg-id-raw", &model.MessageHub{GroupCode: "sagex", MsgID: "qq-out-abc", Extra: model.JSONMap{}}, "qq"},
		{"msg-id-short-channel", &model.MessageHub{GroupCode: "sagex", MsgID: "xhs-out-abc", Extra: model.JSONMap{}}, "xiaohongshu"},
		{"msg-id-group-prefix", &model.MessageHub{GroupCode: "sagex", MsgID: "sagex-out-abc", Extra: model.JSONMap{}}, ""},
		{"source-channel-group-mismatch", &model.MessageHub{GroupCode: "sagex", MsgID: "qq-out-abc", Extra: model.JSONMap{"source_channel": "telegram"}}, ""},
		{"nil", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := bridgeOutboxPlatform(tc.hub); got != tc.want {
				t.Fatalf("bridgeOutboxPlatform() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGatewaySageXInstallation_RejectsOverlongID(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	modeOn(t)
	fixture := seedCanonicalBridgeFixture(t, db, 18, "sagex", "installation-too-long")
	called := false
	h := &BridgeIngestHandler{mockHandle: func(context.Context, *model.MessageEvent) (*service.InboxIngressResult, error) {
		called = true
		return &service.InboxIngressResult{Accepted: true}, nil
	}}
	body := fmt.Sprintf(`{"schema_version":"hivemtk.channel.v1","action":"report","channel":"qq","installation_id":%q,"messages":[{"event_id":"too-long","conversation_id":"chat","sender_id":"peer","msg_type":"text","content":"hello"}]}`,
		strings.Repeat("x", service.SageXMaxInstallationIDLength+1))
	req := httptest.NewRequest(http.MethodPost, "/api/channelbus/gateway", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", fixture.Code)
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.HandleGateway(c)
	if rr.Code != http.StatusBadRequest || called {
		t.Fatalf("overlong trusted installation_id was accepted: status=%d called=%v body=%s", rr.Code, called, rr.Body.String())
	}
}

func TestGatewaySageXSource_InvalidCredentialNeverReachesIngress(t *testing.T) {
	testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	modeOn(t)
	called := false
	h := &BridgeIngestHandler{mockHandle: func(context.Context, *model.MessageEvent) (*service.InboxIngressResult, error) {
		called = true
		return &service.InboxIngressResult{Accepted: true}, nil
	}}
	req := httptest.NewRequest(http.MethodPost, "/api/channelbus/gateway", strings.NewReader(`{"schema_version":"hivemtk.channel.v1","channel":"qq","installation_id":"known-looking-device","messages":[{"client_source":"sagex","source_package":"com.tencent.mobileqq"}]}`))
	req.Header.Set("X-Channel-Identify-Code", "invalid-source-test-code")
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.HandleGateway(c)
	if rr.Code < 400 || called {
		t.Fatalf("source declaration bypassed identity: status=%d called=%v", rr.Code, called)
	}
}

func TestGatewaySageXInstallation_PropagatesOnlyAfterServiceBinding(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	modeOn(t)
	fixture := seedCanonicalBridgeFixture(t, db, 18, "sagex", "installation-bound")
	var got *model.MessageEvent
	h := &BridgeIngestHandler{mockHandle: func(ctx context.Context, ev *model.MessageEvent) (*service.InboxIngressResult, error) {
		got = ev
		return &service.InboxIngressResult{Accepted: true}, nil
	}}
	body := `{"schema_version":"hivemtk.channel.v1","action":"report","channel":"qq","installation_id":"body-install-1","messages":[{"event_id":"installation-test","conversation_id":"chat","sender_id":"peer","msg_type":"text","content":"hello"}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/channelbus/gateway", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Channel-Identify-Code", fixture.Code)
	req.Header.Set("X-Installation-Id", "header-install-ignored")
	rr := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rr)
	c.Request = req
	h.HandleGateway(c)
	if rr.Code != http.StatusOK || got == nil {
		t.Fatalf("gateway did not accept authorized event: %d %s", rr.Code, rr.Body.String())
	}
	if got.InstallationID != "body-install-1" {
		t.Fatalf("trusted SageX installation_id = %q, want body-install-1; extra=%v", got.InstallationID, got.Extra)
	}
	if _, present := got.Extra["installation_id"]; present {
		t.Fatalf("installation_id must remain a dedicated field, not extra: %v", got.Extra["installation_id"])
	}
}

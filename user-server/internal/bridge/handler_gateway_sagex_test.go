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
		{"service_binding", "sagex-t18", "qq", ``, true},
		{"qq_notification", "qq", "qq", `,"client_source":"sagex","source_package":"com.tencent.mobileqq"`, true},
		{"wechat_notification", "personal_wx", "personal_wx", `,"client_source":"sagex","source_package":"com.tencent.mm"`, true},
		{"ordinary_qq", "qq", "qq", ``, false},
		{"other_platform_declaration", "douyin", "douyin", `,"client_source":"sagex","source_package":"com.tencent.mobileqq"`, false},
		{"installation_is_not_source", "qq", "qq", `,"extra":{"sagex":true,"installation_id":"device"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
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
			body := fmt.Sprintf(`{"schema_version":"hivemtk.channel.v1","action":"report","channel":%q,"messages":[{"event_id":"source-test","conversation_id":"chat","sender_id":"peer","msg_type":"text","content":"hello"%s}]}`, tc.platform, tc.declaration)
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
			if got.Channel != tc.platform || got.Extra["account_id"] != fixture.AccountID || got.Extra["tenant_id"] != "18" {
				t.Fatalf("source changed authenticated identity: channel=%q extra=%v", got.Channel, got.Extra)
			}
			if tc.name == "qq_notification" && got.Extra["ctx.source_package"] != "com.tencent.mobileqq" {
				t.Errorf("source package lost: %v", got.Extra)
			}
		})
	}
}

func TestGatewaySageXSource_InvalidCredentialNeverReachesIngress(t *testing.T) {
	testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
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

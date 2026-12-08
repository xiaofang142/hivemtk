package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestWebhookIdentifyCodeBinding(t *testing.T) {
	previousMode := tenant.CurrentMode()
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })
	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	channel := model.Channel{TenantID: 41, Code: "telegram", Name: "识别码测试", Enabled: true}
	if err := system.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Minute)
	account := model.ChannelAccount{TenantID: 41, ChannelID: channel.ID, Name: "识别码账号", DataScope: "{}", IdentifyCode: "cid_webhook_synthetic_current", PrevCode: "cid_webhook_synthetic_previous", PrevValidUntil: &deadline, Status: 1}
	if err := system.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	expiredAt := time.Now().Add(-time.Minute)
	expired := model.ChannelAccount{TenantID: 41, ChannelID: channel.ID, Name: "旧码过期账号", DataScope: "{}", IdentifyCode: "cid_webhook_expired_current", PrevCode: "cid_webhook_expired_previous", PrevValidUntil: &expiredAt, Status: 1}
	if err := system.Create(&expired).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	mappings := repository.NewPlatformChannelAccountRepository()
	boundCtx := tenant.WithTenantID(context.Background(), 41)
	if err := mappings.EnsureMapping(boundCtx, 41, "telegram", account.ID, account.ID); err != nil {
		t.Fatal(err)
	}
	svc := &service.WebhookService{}
	svc.SetPlatformMappingsForTest(mappings)
	controller := NewWebhookController(svc)
	for _, mode := range []tenant.Mode{tenant.ModeOff, tenant.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			tenant.SetMode(mode)
			cases := []struct {
				name, code, header, account, channel string
				boundTenant                          uint
				status                               int
			}{
				{name: "missing", account: accountID, channel: "telegram", status: http.StatusUnauthorized},
				{name: "invalid", code: "cid_unknown", account: accountID, channel: "telegram", status: http.StatusNotFound},
				{name: "expired_previous", code: expired.PrevCode, account: strconv.FormatUint(uint64(expired.ID), 10), channel: "telegram", status: http.StatusNotFound},
				{name: "wrong_channel", code: account.IdentifyCode, account: accountID, channel: "slack", status: http.StatusNotFound},
				{name: "wrong_account", code: account.IdentifyCode, account: strconv.FormatUint(uint64(account.ID+1), 10), channel: "telegram", status: http.StatusNotFound},
				{name: "nonnumeric_account", code: account.IdentifyCode, account: "unproven-alias", channel: "telegram", status: http.StatusNotFound},
				{name: "zero_account", code: account.IdentifyCode, account: "0", channel: "telegram", status: http.StatusNotFound},
				{name: "tenant_conflict", code: account.IdentifyCode, account: accountID, channel: "telegram", boundTenant: 42, status: http.StatusNotFound},
				{name: "valid_query", code: account.IdentifyCode, account: accountID, channel: "telegram", status: http.StatusOK},
				{name: "valid_header", header: account.IdentifyCode, account: accountID, channel: "telegram", status: http.StatusOK},
				{name: "valid_previous", code: account.PrevCode, account: accountID, channel: "telegram", status: http.StatusOK},
				{name: "account_from_code", code: account.IdentifyCode, channel: "telegram", status: http.StatusOK},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					writer := httptest.NewRecorder()
					ctx, _ := gin.CreateTestContext(writer)
					ctx.Request = httptest.NewRequest(http.MethodPost, "/api/webhook/"+tc.channel+"?identify_code="+url.QueryEscape(tc.code), nil)
					ctx.Request.Header.Set("X-Channel-Identify-Code", tc.header)
					reqCtx := ctx.Request.Context()
					if tc.boundTenant != 0 {
						reqCtx = tenant.WithTenantID(reqCtx, tc.boundTenant)
						ctx.Request = ctx.Request.WithContext(reqCtx)
					}
					boundCtx, canonicalAccount, ok := controller.bindCallbackTenant(ctx, reqCtx, service.WebhookChannel(tc.channel), tc.account)
					if tc.status != http.StatusOK {
						if ok || writer.Code != tc.status {
							t.Fatalf("expected rejection %d, accepted=%v status=%d", tc.status, ok, writer.Code)
						}
						return
					}
					if tid, bound := tenant.FromContext(boundCtx); !ok || !bound || tid != account.TenantID {
						t.Fatalf("expected proven tenant %d, accepted=%v tenant=%d bound=%v", account.TenantID, ok, tid, bound)
					}
					if canonicalAccount != accountID {
						t.Fatalf("expected proven account %s, got %s", accountID, canonicalAccount)
					}
				})
			}
		})
	}
}

func TestWebhookIdentifyCodeRequiresService(t *testing.T) {
	writer := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(writer)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/webhook/telegram?identify_code=cid_synthetic", nil)
	_, _, ok := NewWebhookController(nil).bindCallbackTenant(ctx, ctx.Request.Context(), service.ChannelTelegram, "1")
	if ok || writer.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing service must reject 503: accepted=%v status=%d", ok, writer.Code)
	}
}

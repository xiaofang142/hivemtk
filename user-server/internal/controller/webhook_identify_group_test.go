package controller

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestWebhookIdentifyCodeBindingGroupOnlyAccount(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{})
	db.SetTestDB(database)
	t.Cleanup(func() { db.SetTestDB(nil) })

	system := database.WithContext(tenant.WithSystemScope(context.Background()))
	group := model.ChannelGroup{TenantID: 0, Code: "telegram", Name: "Telegram", Enabled: true}
	if err := system.Create(&group).Error; err != nil {
		t.Fatalf("seed group: %v", err)
	}
	account := model.ChannelAccount{
		TenantID: 41, Name: "group only callback", GroupCode: "telegram", IdentifyCode: "cid_group_boundary",
		Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	if err := system.Create(&account).Error; err != nil {
		t.Fatalf("seed account: %v", err)
	}
	mappings := repository.NewPlatformChannelAccountRepository()
	boundCtx := tenant.WithTenantID(context.Background(), 41)
	if err := mappings.EnsureMapping(boundCtx, 41, "telegram", 9001, account.ID); err != nil {
		t.Fatalf("seed mapping: %v", err)
	}
	svc := &service.WebhookService{}
	svc.SetPlatformMappingsForTest(mappings)
	controller := NewWebhookController(svc)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(http.MethodPost, "/api/webhook/telegram?identify_code="+url.QueryEscape(account.IdentifyCode), nil)
	ctx.Request = request
	bound, canonical, ok := controller.bindCallbackTenant(ctx, context.Background(), service.WebhookChannel("telegram"), "")
	if !ok || canonical != "9001" {
		t.Fatalf("group-only bind ok=%v canonical=%q status=%d body=%s", ok, canonical, recorder.Code, recorder.Body.String())
	}
	if tid, found := tenant.FromContext(bound); !found || tid != 41 {
		t.Fatalf("bound tenant=%d found=%v", tid, found)
	}

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/webhook/slack?identify_code="+url.QueryEscape(account.IdentifyCode), nil)
	if _, _, ok := controller.bindCallbackTenant(ctx, context.Background(), service.WebhookChannel("slack"), ""); ok || recorder.Code != http.StatusNotFound {
		t.Fatalf("mismatched group bind ok=%v status=%d body=%s", ok, recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/webhook/telegram?identify_code="+url.QueryEscape(account.IdentifyCode), nil)
	if _, _, ok := controller.bindCallbackTenant(ctx, context.Background(), service.WebhookChannel("telegram"), "777"); ok || recorder.Code != http.StatusNotFound {
		t.Fatalf("mismatched account bind ok=%v status=%d body=%s", ok, recorder.Code, recorder.Body.String())
	}
}

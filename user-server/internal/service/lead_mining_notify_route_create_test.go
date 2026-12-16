package service

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func newNotifyRouteCreateFixture(t *testing.T) (context.Context, model.ChannelAccount, model.ChannelAccount, model.WeComAccount) {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t,
		&model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
		&model.LeadMiningNotifyRoute{}, &model.WeComAccount{}, &model.FeishuAccount{}, &model.TelegramAccount{},
	)
	ctx := tenant.WithTenantID(edition.WithContext(context.Background(), edition.TypeCustom), 1)
	sourceChannel := model.Channel{TenantID: 0, Code: "douyin", Name: "抖音", Enabled: true}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&sourceChannel).Error; err != nil {
		t.Fatalf("创建预设来源渠道失败：%v", err)
	}
	sourceAccount := model.ChannelAccount{TenantID: 1, ChannelID: sourceChannel.ID, Name: "来源账号", IdentifyCode: "cid_source", Status: 1, DataScope: "{}"}
	otherTenantAccount := model.ChannelAccount{TenantID: 2, ChannelID: sourceChannel.ID, Name: "其他租户账号", IdentifyCode: "cid_other", Status: 1, DataScope: "{}"}
	if err := database.Create(&sourceAccount).Error; err != nil {
		t.Fatalf("创建来源账号失败：%v", err)
	}
	if err := database.Create(&otherTenantAccount).Error; err != nil {
		t.Fatalf("创建跨租户账号失败：%v", err)
	}
	application := model.WeComAccount{TenantID: 1, ID: 7, CorpID: "corp", AgentID: 9, AgentSecret: "secret", Status: 1}
	if err := database.Create(&application).Error; err != nil {
		t.Fatalf("创建企微发送应用失败：%v", err)
	}
	return ctx, sourceAccount, otherTenantAccount, application
}

func wecomNotifyRoute(account model.ChannelAccount, application model.WeComAccount) model.LeadMiningNotifyRoute {
	return model.LeadMiningNotifyRoute{
		Scope: "account", Channel: "douyin", ChannelAccountID: account.ID, AccountID: fmt.Sprint(account.ID),
		NotifyUserIDs: model.JSONStrings{"1"}, NotifyChannel: model.LeadNotifyChannelWeCom,
		NotifyTypes: model.JSONStrings{model.LeadNotifyChannelWeCom}, Target: fmt.Sprint(application.ID), Enabled: true,
	}
}

func TestLeadMiningNotifyRouteCreateValidatesSourceAccountAndSender(t *testing.T) {
	ctx, sourceAccount, otherTenantAccount, application := newNotifyRouteCreateFixture(t)
	service := NewLeadMiningNotifyRouteService()

	valid := wecomNotifyRoute(sourceAccount, application)
	if err := service.Create(ctx, &valid); err != nil {
		t.Fatalf("合法通知路由应创建成功：%v", err)
	}

	tenantRoute := model.LeadMiningNotifyRoute{
		NotifyChannel: model.LeadNotifyChannelInApp,
		NotifyTypes:   model.JSONStrings{model.LeadNotifyChannelInApp},
		NotifyUserIDs: model.JSONStrings{"1"},
		Enabled:       true,
	}
	if err := service.Create(ctx, &tenantRoute); err != nil {
		t.Fatalf("省略 scope 的历史租户级路由应创建成功：%v", err)
	}
	if tenantRoute.Scope != "tenant" {
		t.Fatalf("省略 scope 应保持历史 tenant 默认语义，实际 %q", tenantRoute.Scope)
	}

	mismatchChannel := wecomNotifyRoute(sourceAccount, application)
	mismatchChannel.Channel = "feishu"
	if err := service.Create(ctx, &mismatchChannel); err == nil {
		t.Fatal("来源渠道与渠道账号不一致时必须拒绝")
	}

	crossTenant := wecomNotifyRoute(otherTenantAccount, application)
	if err := service.Create(ctx, &crossTenant); err == nil {
		t.Fatal("跨租户渠道账号必须拒绝")
	}

	notWeComChannel := wecomNotifyRoute(sourceAccount, application)
	notWeComChannel.NotifyChannel = "wecomcs"
	notWeComChannel.NotifyTypes = model.JSONStrings{"wecomcs"}
	if err := service.Create(ctx, &notWeComChannel); err == nil {
		t.Fatal("微信客服不是外部通知发送通道，必须拒绝")
	}

	missingSender := wecomNotifyRoute(sourceAccount, application)
	missingSender.Target = "999"
	if err := service.Create(ctx, &missingSender); err == nil {
		t.Fatal("不存在的发送账号必须拒绝")
	}
}

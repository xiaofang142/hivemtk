package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestRemainingStatDrift_ChannelOverviewUsesAccountModels(t *testing.T) {
	database := newRemainingStatDriftDB(t, &model.AdapterAccount{}, &model.SmsConfig{}, &model.EmailAccount{})
	ctx := tenant.WithTenantID(context.Background(), 841)
	foreignCtx := tenant.WithTenantID(context.Background(), 842)
	for _, fixture := range []struct {
		ctx context.Context
		row any
	}{
		{ctx, &model.AdapterAccount{GroupCode: "telegram", AccountName: "active", BotToken: "active", Status: 1}},
		{ctx, &model.AdapterAccount{GroupCode: "telegram", AccountName: "disabled", BotToken: "disabled", Status: 2}},
		{foreignCtx, &model.AdapterAccount{GroupCode: "telegram", AccountName: "foreign", BotToken: "foreign", Status: 1}},
		{ctx, &model.AdapterAccount{GroupCode: "dingtalk", AccountName: "active", AppKey: "active", AppSecret: "secret", Status: 1}},
		{ctx, &model.AdapterAccount{GroupCode: "dingtalk", AccountName: "disabled", AppKey: "disabled", AppSecret: "secret", Status: 2}},
		{foreignCtx, &model.AdapterAccount{GroupCode: "dingtalk", AccountName: "foreign", AppKey: "foreign", AppSecret: "secret", Status: 1}},
		{ctx, &model.AdapterAccount{GroupCode: "whatsapp", AccountName: "active", PhoneNumberID: "active", WhatsAppBusinessID: "waba", AccessToken: "token", Status: 1}},
		{ctx, &model.AdapterAccount{GroupCode: "whatsapp", AccountName: "disabled", PhoneNumberID: "disabled", WhatsAppBusinessID: "waba", AccessToken: "token", Status: 2}},
		{foreignCtx, &model.AdapterAccount{GroupCode: "whatsapp", AccountName: "foreign", PhoneNumberID: "foreign", WhatsAppBusinessID: "waba", AccessToken: "token", Status: 1}},
		{ctx, &model.SmsConfig{DefaultProvider: "tencent"}},
		{foreignCtx, &model.SmsConfig{DefaultProvider: "aliyun"}},
		{ctx, &model.EmailAccount{Host: "smtp.example.test", FromAddr: "a@example.test", Status: "active"}},
		{ctx, &model.EmailAccount{Host: "disabled.example.test", FromAddr: "b@example.test", Status: "inactive"}},
		{foreignCtx, &model.EmailAccount{Host: "foreign.example.test", FromAddr: "c@example.test", Status: "active"}},
		{ctx, &model.AdapterAccount{GroupCode: "wechat_official", AppID: "active", Status: 1, LifecycleStatus: "active"}},
		{ctx, &model.AdapterAccount{GroupCode: "wechat_official", AppID: "disabled", Status: 2}},
		{foreignCtx, &model.AdapterAccount{GroupCode: "wechat_official", AppID: "foreign", Status: 1, LifecycleStatus: "active"}},
	} {
		if err := database.WithContext(fixture.ctx).Create(fixture.row).Error; err != nil {
			t.Fatalf("写入渠道账号 %T 失败: %v", fixture.row, err)
		}
	}
	if err := database.WithContext(ctx).Model(&model.SmsConfig{}).Create(map[string]any{"default_provider": ""}).Error; err != nil {
		t.Fatalf("写入未配置短信供应商失败: %v", err)
	}
	repo := NewChannelOverviewRepository(database)
	for _, scenario := range []struct {
		name  string
		count func(context.Context) (int64, error)
		want  int64
	}{
		{"Telegram总数", repo.CountTelegram, 2},
		{"Telegram启用", repo.CountTelegramActive, 1},
		{"钉钉启用", repo.CountDingTalkActive, 1},
		{"WhatsAppCloud总数", repo.CountWhatsApp, 2},
		{"WhatsAppCloud启用", repo.CountWhatsAppActive, 1},
		{"短信总数", repo.CountSMS, 2},
		{"短信供应商已配置", repo.CountSMSActive, 1},
		{"邮件启用字符串状态", repo.CountEmailActive, 1},
		{"公众号启用字符串状态", repo.CountWechatActive, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			got, err := scenario.count(ctx)
			if err != nil || got != scenario.want {
				t.Fatalf("计数期望 %d，实际 %d，错误 %v", scenario.want, got, err)
			}
			if _, err := scenario.count(context.Background()); err == nil {
				t.Fatal("缺少租户上下文时必须拒绝计数")
			}
		})
	}
}

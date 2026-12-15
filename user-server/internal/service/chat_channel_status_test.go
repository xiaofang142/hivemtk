package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func newChatChannelDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	database := testutil.NewTestDB(t, &model.ChatChannel{}, &model.Channel{}, &model.ChannelAccount{})
	preset := model.Channel{ID: 101, Name: "网页", Code: "web_embed", Enabled: true}
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(&preset).Error; err != nil {
		t.Fatal(err)
	}
	return database
}

func TestChatChannelCreate_LinksAccountAndPreservesZeroSettings(t *testing.T) {
	setChannelTenantMode(t, tenant.ModeOn)
	database := newChatChannelDatabase(t)
	svc := MustNewChatChannelService(repository.NewChatChannelRepositoryWithDB(database))
	ctx := tenant.WithTenantID(context.Background(), 19)
	autoAssign, threshold := false, 0.0
	created, err := svc.Create(ctx, &CreateChannelRequest{
		ChannelName: "新建网页客服", AllowedOrigins: MustAllowedOriginsInput("https://example.test"),
		AutoAssign: &autoAssign, ConfidenceThreshold: &threshold,
	}, 7)
	if err != nil {
		t.Fatal(err)
	}
	channel := created.Channel
	if channel.LinkedAccountID == nil || *channel.LinkedAccountID == 0 {
		t.Fatal("新建渠道缺少关联账号")
	}
	var account model.ChannelAccount
	if err := database.WithContext(ctx).First(&account, *channel.LinkedAccountID).Error; err != nil {
		t.Fatal(err)
	}
	if account.TenantID != 19 || account.ChannelID != 101 || account.Name != channel.ChannelName || account.Type != "dm" || account.Status != 1 || account.IdentifyCode == "" {
		t.Fatal("关联账号的租户、渠道、名称、类型、状态或识别码不正确")
	}
	stored, err := svc.GetByLinkedAccountID(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.ID != channel.ID || stored.TenantID != 19 || stored.AutoAssign || stored.ConfidenceThreshold != 0 || channel.AutoAssign || channel.ConfidenceThreshold != 0 {
		t.Fatal("展示配置归属或显式零值与请求不一致")
	}
}

func TestChatChannelCreate_NoPartialWrites(t *testing.T) {
	setChannelTenantMode(t, tenant.ModeOn)
	for _, scenario := range []string{"missing-preset", "disabled-preset", "missing-tenant", "system-scope", "invalid-display", "settings-write-failure"} {
		t.Run(scenario, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.ChatChannel{}, &model.Channel{}, &model.ChannelAccount{})
			system := database.WithContext(tenant.WithSystemScope(context.Background()))
			if scenario != "missing-preset" {
				preset := &model.Channel{Code: "web_embed", Name: "网页", Enabled: true}
				if err := system.Create(preset).Error; err != nil {
					t.Fatal(err)
				}
				if scenario == "disabled-preset" {
					if err := system.Model(preset).Update("enabled", false).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			ctx := tenant.WithTenantID(context.Background(), 19)
			if scenario == "missing-tenant" {
				ctx = context.Background()
			}
			if scenario == "system-scope" {
				ctx = tenant.WithSystemScope(ctx)
			}
			req := &CreateChannelRequest{ChannelName: "网页客服", AllowedOrigins: MustAllowedOriginsInput("https://example.test")}
			if scenario == "invalid-display" {
				req.TargetLanguage = "exceeds-eight-characters"
			}
			settingsFailure := errors.New("展示配置写入失败")
			if scenario == "settings-write-failure" {
				autoAssign := false
				req.AutoAssign = &autoAssign
				const callback = "chat_channel_test:reject_settings"
				if err := database.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
					if tx.Statement.Table == "chat_channels" {
						tx.AddError(settingsFailure)
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { database.Callback().Update().Remove(callback) })
			}
			svc := MustNewChatChannelService(repository.NewChatChannelRepositoryWithDB(database))
			result, err := svc.Create(ctx, req, 7)
			if err == nil || result != nil {
				t.Error("创建失败时应返回错误")
			}
			if scenario == "settings-write-failure" && !errors.Is(err, settingsFailure) {
				t.Fatal("没有触发展示配置写入故障")
			}
			for _, row := range []any{&model.ChannelAccount{}, &model.ChatChannel{}} {
				var count int64
				if err := system.Model(row).Count(&count).Error; err != nil || count != 0 {
					t.Errorf("%T 残留 %d 条记录，查询错误 %v", row, count, err)
				}
			}
		})
	}
}

func TestChatChannelUpdate_StatusDomainEnforced(t *testing.T) {
	database := newChatChannelDatabase(t)
	svc := MustNewChatChannelService(repository.NewChatChannelRepositoryWithDB(database))
	ctx := context.Background()

	created, err := svc.Create(ctx, &CreateChannelRequest{
		ChannelName:    "状态值域用例",
		AllowedOrigins: MustAllowedOriginsInput("https://example.com"),
	}, 1)
	if err != nil {
		t.Fatalf("建渠道失败: %v", err)
	}
	channelID := created.Channel.ChannelID
	if !created.Channel.AutoAssign || created.Channel.ConfidenceThreshold != 0.70 {
		t.Fatal("省略自动分配和阈值时应使用默认设置")
	}

	bad := "ARCHIVED"
	if _, err := svc.Update(ctx, channelID, &UpdateChannelRequest{Status: &bad}); err == nil {
		t.Fatal("非法状态应被拒绝，实际更新成功")
	}
	got, err := svc.GetByChannelID(ctx, channelID)
	if err != nil {
		t.Fatalf("回读渠道失败: %v", err)
	}
	if got.Status != model.ChatChannelStatusActive {
		t.Errorf("非法状态被写库：status=%q want %q", got.Status, model.ChatChannelStatusActive)
	}

	disabled := string(model.ChatChannelStatusDisabled)
	got, err = svc.Update(ctx, channelID, &UpdateChannelRequest{Status: &disabled})
	if err != nil {
		t.Fatalf("合法状态更新失败: %v", err)
	}
	if got.Status != model.ChatChannelStatusDisabled {
		t.Errorf("status=%q want %q", got.Status, model.ChatChannelStatusDisabled)
	}

	padded := "  active  "
	got, err = svc.Update(ctx, channelID, &UpdateChannelRequest{Status: &padded})
	if err != nil {
		t.Fatalf("带空白的合法状态应被清洗后放行: %v", err)
	}
	if got.Status != model.ChatChannelStatusActive {
		t.Errorf("清洗后 status=%q want %q", got.Status, model.ChatChannelStatusActive)
	}
}

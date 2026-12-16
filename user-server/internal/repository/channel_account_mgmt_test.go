package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelAccountManageRepositoryExcludesPlatformChannels(t *testing.T) {
	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	ctx := edition.WithContext(context.Background(), edition.TypeCustom)

	channels := []model.Channel{
		{TenantID: 1, Name: "Telegram", Code: model.LeadNotifyChannelTelegram, Type: "group", Enabled: true},
		{TenantID: 1, Name: "飞书", Code: model.LeadNotifyChannelFeishu, Type: "dm", Enabled: true},
		{TenantID: 1, Name: "企业微信", Code: model.LeadNotifyChannelWeCom, Type: "dm", Enabled: true},
		{TenantID: 1, Name: "微信客服", Code: model.ChannelWeComCS, Type: "dm", Enabled: true},
		{TenantID: 1, Name: "个人微信", Code: model.ChannelPersonalWX, Type: "dm", Enabled: true},
		{TenantID: 1, Name: "抖音", Code: model.ChannelDouyin, Type: "dm", Enabled: true},
	}
	for i := range channels {
		if err := database.WithContext(ctx).Create(&channels[i]).Error; err != nil {
			t.Fatalf("seed channel %d: %v", i, err)
		}
	}

	accounts := []model.ChannelAccount{
		{TenantID: 1, ChannelID: channels[0].ID, Name: "平台-TG", IdentifyCode: "acct-tg", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, ChannelID: channels[1].ID, Name: "平台-飞书", IdentifyCode: "acct-feishu", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, ChannelID: channels[2].ID, Name: "平台-企微", IdentifyCode: "acct-wecom", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, ChannelID: channels[3].ID, Name: "平台-微信客服", IdentifyCode: "acct-wecomcs", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, ChannelID: channels[4].ID, Name: "渠道-个人微信", IdentifyCode: "acct-personal", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, ChannelID: channels[5].ID, Name: "渠道-抖音", IdentifyCode: "acct-douyin", Status: 0, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 2, ChannelID: channels[5].ID, Name: "其他租户-抖音", IdentifyCode: "acct-other", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
	}
	for i := range accounts {
		if err := database.WithContext(ctx).Create(&accounts[i]).Error; err != nil {
			t.Fatalf("seed account %d: %v", i, err)
		}
	}

	repo := NewChannelAccountManageRepositoryWithDB(database)
	rows, err := repo.ListManaged(ctx, ChannelAccountListOptions{TenantID: 1})
	if err != nil {
		t.Fatalf("ListManaged: %v", err)
	}
	if len(rows) != 2 || rows[0].Name != "渠道-个人微信" || rows[1].Name != "渠道-抖音" {
		t.Fatalf("管理列表只应包含渠道账号，rows=%+v", rows)
	}
	total, err := repo.CountManaged(ctx, ChannelAccountListOptions{TenantID: 1})
	if err != nil || total != 2 {
		t.Fatalf("CountManaged 应只计算渠道账号，total=%d err=%v", total, err)
	}

	off := 0
	rows, err = repo.ListManaged(ctx, ChannelAccountListOptions{TenantID: 1, Status: &off})
	if err != nil || len(rows) != 1 || rows[0].Name != "渠道-抖音" {
		t.Fatalf("状态过滤应保留渠道账号且不混入平台账号，rows=%+v err=%v", rows, err)
	}
	total, err = repo.CountManaged(ctx, ChannelAccountListOptions{TenantID: 1, Status: &off})
	if err != nil || total != 1 {
		t.Fatalf("状态过滤计数不正确，total=%d err=%v", total, err)
	}

	rows, err = repo.ListManaged(ctx, ChannelAccountListOptions{TenantID: 1, Keyword: "平台"})
	if err != nil || len(rows) != 0 {
		t.Fatalf("平台账号不应出现在管理列表，rows=%+v err=%v", rows, err)
	}
	total, err = repo.CountManaged(ctx, ChannelAccountListOptions{TenantID: 1, Keyword: "平台"})
	if err != nil || total != 0 {
		t.Fatalf("平台账号不应计入总数，total=%d err=%v", total, err)
	}

	rows, err = repo.ListManaged(ctx, ChannelAccountListOptions{TenantID: 1, Limit: 1, Offset: 1})
	if err != nil || len(rows) != 1 || rows[0].Name != "渠道-抖音" {
		t.Fatalf("分页应基于过滤后的渠道账号，rows=%+v err=%v", rows, err)
	}
	total, err = repo.CountManaged(ctx, ChannelAccountListOptions{TenantID: 1, Limit: 1, Offset: 1})
	if err != nil || total != 2 {
		t.Fatalf("分页不影响总数，total=%d err=%v", total, err)
	}
}

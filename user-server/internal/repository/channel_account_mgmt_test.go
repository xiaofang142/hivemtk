package repository

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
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
		{TenantID: 1, GroupCode: "telegram", Name: "平台-TG", IdentifyCode: "acct-tg", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, GroupCode: "feishu", Name: "平台-飞书", IdentifyCode: "acct-feishu", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, GroupCode: "wecom", Name: "平台-企微", IdentifyCode: "acct-wecom", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, GroupCode: "wecomcs", Name: "平台-微信客服", IdentifyCode: "acct-wecomcs", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, GroupCode: "sagex", Name: "渠道-个人微信", IdentifyCode: "acct-personal", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 1, GroupCode: "sagex", Name: "渠道-抖音", IdentifyCode: "acct-douyin", Status: 0, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 2, GroupCode: "sagex", Name: "其他租户-抖音", IdentifyCode: "acct-other", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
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

func TestChannelAccountQueriesIncludeGlobalChannelsInMultiTenantMode(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previousMode)
	})

	database := testutil.NewTestDB(t, &model.Channel{}, &model.ChannelAccount{})
	systemCtx := tenant.WithSystemScope(context.Background())
	tenantID := uint(18)
	ctx := edition.WithContext(tenant.WithTenantID(context.Background(), tenantID), edition.TypeCustom)

	channels := []model.Channel{
		{TenantID: tenantID, Name: "企业微信", Code: model.LeadNotifyChannelWeCom, Type: "dm", Enabled: true},
		{TenantID: tenantID, Name: "微信客服", Code: model.ChannelWeComCS, Type: "dm", Enabled: true},
		{TenantID: tenantID, Name: "Telegram", Code: model.LeadNotifyChannelTelegram, Type: "group", Enabled: true},
		{TenantID: tenantID, Name: "个人微信", Code: model.ChannelPersonalWX, Type: "dm", Enabled: true},
		{TenantID: tenantID, Name: "抖音", Code: model.ChannelDouyin, Type: "dm", Enabled: true},
	}
	for i := range channels {
		if err := database.WithContext(systemCtx).Create(&channels[i]).Error; err != nil {
			t.Fatalf("seed channel %d: %v", i, err)
		}
		if i < 3 {
			if err := database.WithContext(systemCtx).Model(&model.Channel{}).Where("id = ?", channels[i].ID).Update("tenant_id", ChannelGlobalTenantID).Error; err != nil {
				t.Fatalf("set global channel %d: %v", i, err)
			}
		}
	}

	accounts := make([]model.ChannelAccount, 0, len(channels))
	for i := range channels {
		accounts = append(accounts, model.ChannelAccount{
			TenantID:     tenantID,
			GroupCode:    channelGroupCodeTest(channels[i].Code),
			Name:         "account-" + channels[i].Code,
			IdentifyCode: "code-" + channels[i].Code,
			Status:       1,
			DataScope:    "{}",
			OwnerUserIDs: model.JSONStrings{},
		})
	}
	for i := range accounts {
		if err := database.WithContext(ctx).Create(&accounts[i]).Error; err != nil {
			t.Fatalf("seed account %d: %v", i, err)
		}
	}

	manageRepo := NewChannelAccountManageRepositoryWithDB(database)
	rows, err := manageRepo.ListManaged(ctx, ChannelAccountListOptions{TenantID: tenantID})
	if err != nil {
		t.Fatalf("ListManaged: %v", err)
	}
	if len(rows) != 2 || rows[0].ID != accounts[3].ID || rows[1].ID != accounts[4].ID {
		t.Fatalf("管理列表只应包含渠道账号，rows=%+v", rows)
	}
	total, err := manageRepo.CountManaged(ctx, ChannelAccountListOptions{TenantID: tenantID})
	if err != nil || total != 2 {
		t.Fatalf("CountManaged 应只计算渠道账号，total=%d err=%v", total, err)
	}

	opensourceCtx := edition.WithContext(tenant.WithTenantID(context.Background(), tenantID), edition.TypeOpensource)
	accountRepo := NewChannelAccountRepositoryWithDB(database)
	visible, err := accountRepo.List(opensourceCtx, ChannelAccountListOptions{TenantID: tenantID})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(visible) != 3 || visible[0].ID != accounts[0].ID || visible[1].ID != accounts[1].ID || visible[2].ID != accounts[2].ID {
		t.Fatalf("开源版应隐藏国内渠道并保留全局国外渠道，rows=%+v", visible)
	}
}

func channelGroupCodeTest(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "douyin", "xiaohongshu", "kuaishou", "xianyu", "tiktok", "personal_wx", "qq", "wechat", "weixin":
		return "sagex"
	default:
		return strings.ToLower(strings.TrimSpace(code))
	}
}

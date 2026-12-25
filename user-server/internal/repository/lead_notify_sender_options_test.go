package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLeadNotifySenderOptionsRepository_ListFiltersTenantStatusAndCredentials(t *testing.T) {
	previousTenantMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousTenantMode) })
	database := testutil.NewTestDB(t, &model.AdapterAccount{}, &model.AdapterAccount{}, &model.AdapterAccount{}, &model.PlatformChannelAccount{})
	ctx := tenant.WithTenantID(context.Background(), 11)
	seedContext := tenant.WithSystemScope(context.Background())
	for _, account := range []model.AdapterAccount{
		{TenantID: 11, GroupCode: "wecom", ID: 52, CorpID: "corp", AgentSecret: "agent-secret", AgentID: 9, Status: 1},
		{TenantID: 11, GroupCode: "wecom", ID: 53, CorpID: "corp", CorpSecret: "secret", AgentID: 10, Status: 0},
		{TenantID: 11, GroupCode: "wecom", ID: 54, CorpID: "corp", AgentID: 11, Status: 1},
		{TenantID: 12, GroupCode: "wecom", ID: 55, CorpID: "corp", CorpSecret: "secret", AgentID: 12, Status: 1},
	} {
		if err := database.WithContext(seedContext).Create(&account).Error; err != nil {
			t.Fatalf("创建企微应用失败：%v", err)
		}
	}
	for _, account := range []model.AdapterAccount{
		{TenantID: 11, GroupCode: "feishu", ID: 65, AccountName: "飞书应用", AppID: "app-id", AppSecret: "secret", Status: 1},
		{TenantID: 11, GroupCode: "feishu", ID: 66, AccountName: "已停用应用", AppID: "app-id", AppSecret: "secret", Status: 0},
		{TenantID: 11, GroupCode: "feishu", ID: 67, AccountName: "缺少密钥", AppID: "app-id", Status: 1},
		{TenantID: 12, GroupCode: "feishu", ID: 68, AccountName: "其他租户应用", AppID: "app-id", AppSecret: "secret", Status: 1},
	} {
		if err := database.WithContext(seedContext).Create(&account).Error; err != nil {
			t.Fatalf("创建飞书应用失败：%v", err)
		}
	}
	for _, account := range []model.AdapterAccount{
		{TenantID: 11, GroupCode: "telegram", ID: 72, AccountName: "Telegram 应用", BotToken: "token", Status: 1},
		{TenantID: 11, GroupCode: "telegram", ID: 73, AccountName: "已停用应用", BotToken: "token", Status: 0},
		{TenantID: 11, GroupCode: "telegram", ID: 74, AccountName: "缺少令牌", Status: 1},
		{TenantID: 12, GroupCode: "telegram", ID: 75, AccountName: "其他租户应用", BotToken: "token", Status: 1},
	} {
		if err := database.WithContext(seedContext).Create(&account).Error; err != nil {
			t.Fatalf("创建 Telegram 应用失败：%v", err)
		}
	}

	for _, disabled := range []struct {
		account any
		id      uint
	}{
		{&model.AdapterAccount{}, 53},
		{&model.AdapterAccount{}, 66},
		{&model.AdapterAccount{}, 73},
	} {
		result := database.WithContext(ctx).Model(disabled.account).Where("tenant_id = ? AND id = ?", 11, disabled.id).Update("status", 0)
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatalf("停用账号 %d 失败，影响行数 %d，错误 %v", disabled.id, result.RowsAffected, result.Error)
		}
	}

	repository := NewLeadNotifySenderOptionsRepository(database)
	wecom, err := repository.ListWeCom(ctx)
	if err != nil || len(wecom) != 1 || wecom[0].ID != 52 {
		t.Fatalf("企微选项必须只包含本租户启用且凭据齐全的应用，实际 %+v，错误 %v", wecom, err)
	}
	if wecom[0].CorpSecret != "" || wecom[0].AccessToken != "" || wecom[0].CallbackToken != "" {
		t.Fatalf("企微查询不得读取凭据字段：%+v", wecom[0])
	}

	feishu, err := repository.ListFeishu(ctx)
	if err != nil || len(feishu) != 1 || feishu[0].ID != 65 {
		t.Fatalf("飞书选项必须只包含本租户启用且凭据齐全的应用，实际 %+v，错误 %v", feishu, err)
	}
	if feishu[0].AppID != "" || feishu[0].AppSecret != "" || feishu[0].AccessToken != "" {
		t.Fatalf("飞书查询不得读取凭据字段：%+v", feishu[0])
	}

	telegram, err := repository.ListTelegram(ctx)
	if err != nil || len(telegram) != 1 || telegram[0].ID != 72 {
		t.Fatalf("Telegram 选项必须只包含本租户启用且凭据齐全的应用，实际 %+v，错误 %v", telegram, err)
	}
	if telegram[0].BotToken != "" || telegram[0].WebhookSecret != "" {
		t.Fatalf("Telegram 查询不得读取凭据字段：%+v", telegram[0])
	}
}

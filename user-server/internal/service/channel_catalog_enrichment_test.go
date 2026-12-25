package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestChannelCatalogEnrichesPlatformMappingAndCredentialReadiness(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.ChannelGroup{}, &model.SystemConfigKV{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
		&model.WeComAccount{}, &model.FeishuAccount{}, &model.TelegramAccount{},
	)
	wecomGroup := model.ChannelGroup{TenantID: 0, Code: "wecom", Name: "企业微信", Enabled: true}
	sagexGroup := model.ChannelGroup{TenantID: 0, Code: "sagex", Name: "SageX", Enabled: true}
	for _, group := range []*model.ChannelGroup{&wecomGroup, &sagexGroup} {
		if err := database.WithContext(tenant.WithSystemScope(context.Background())).Create(group).Error; err != nil {
			t.Fatalf("创建渠道分组失败：%v", err)
		}
	}
	readyAccount := model.ChannelAccount{TenantID: 1, GroupCode: "wecom", Name: "已关联应用", IdentifyCode: "cid_ready", Status: 1, DataScope: "{}"}
	unmappedAccount := model.ChannelAccount{TenantID: 1, GroupCode: "wecom", Name: "未关联账号", IdentifyCode: "cid_unmapped", Status: 1, DataScope: "{}"}
	if err := database.Create(&readyAccount).Error; err != nil {
		t.Fatalf("创建已关联账号失败：%v", err)
	}
	if err := database.Create(&unmappedAccount).Error; err != nil {
		t.Fatalf("创建未关联账号失败：%v", err)
	}
	application := model.WeComAccount{TenantID: 1, ID: 7, CorpID: "corp", AgentID: 9, AgentSecret: "agent-secret", Status: 1}
	if err := database.Create(&application).Error; err != nil {
		t.Fatalf("创建企微应用失败：%v", err)
	}
	if err := database.Create(&model.PlatformChannelAccount{
		TenantID: 1, GroupCode: "wecom", PlatformAccountID: application.ID, ChannelAccountID: readyAccount.ID,
	}).Error; err != nil {
		t.Fatalf("创建平台账号映射失败：%v", err)
	}
	ctx := edition.WithContext(tenant.OnlyTenant(context.Background(), 1), edition.TypeCustom)
	result, err := NewChannelDirectoryService().Catalog(ctx, 1)
	if err != nil {
		t.Fatalf("读取渠道目录失败：%v", err)
	}
	byID := make(map[uint]int, len(result.Accounts))
	for i := range result.Accounts {
		byID[result.Accounts[i].ID] = i
	}
	ready := result.Accounts[byID[readyAccount.ID]]
	if ready.Platform != "wecom" || ready.PlatformAccountID != application.ID || !ready.CredentialReady {
		t.Fatalf("已关联应用应带平台映射且凭据就绪：%+v", ready)
	}
	unmapped := result.Accounts[byID[unmappedAccount.ID]]
	if unmapped.Platform != "wecom" || unmapped.PlatformAccountID != 0 || unmapped.CredentialReady {
		t.Fatalf("未关联应用的平台渠道账号不得标记就绪：%+v", unmapped)
	}
	sagexAccount := model.ChannelAccount{TenantID: 1, GroupCode: "sagex", Name: "蜜语-SageX", IdentifyCode: "cid_sagex", Status: 1, DataScope: "{}"}
	if err := database.Create(&sagexAccount).Error; err != nil {
		t.Fatalf("创建 SageX 账号失败：%v", err)
	}
	result, err = NewChannelDirectoryService().Catalog(ctx, 1)
	if err != nil {
		t.Fatalf("重新读取渠道目录失败：%v", err)
	}
	byID = make(map[uint]int, len(result.Accounts))
	for i := range result.Accounts {
		byID[result.Accounts[i].ID] = i
	}
	sagex := result.Accounts[byID[sagexAccount.ID]]
	if sagex.Platform != "" || sagex.PlatformAccountID != 0 || !sagex.CredentialReady {
		t.Fatalf("非统一平台映射分组不得带平台字段或被标记待配置：%+v", sagex)
	}
}

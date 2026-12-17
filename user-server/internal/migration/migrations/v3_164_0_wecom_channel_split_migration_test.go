package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestWeComChannelSplitMigration(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Channel{},
		&model.ChannelAccount{},
		&model.PlatformChannelAccount{},
	)
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)

	oldWeCom := model.Channel{TenantID: 0, Name: "企业微信", Code: model.ChannelWeCom, Type: "group", Enabled: true}
	wecomCS := model.Channel{TenantID: 0, Name: "微信客服", Code: model.ChannelWeComCS, Type: "dm", Enabled: true}
	require.NoError(t, db.Create(&oldWeCom).Error)
	require.NoError(t, db.Create(&wecomCS).Error)

	listener := model.ChannelAccount{
		TenantID: 18, ChannelID: oldWeCom.ID, Name: "HiveMtk-企业微信", IdentifyCode: "cid_t18_wecom_hivemtk",
		Remark: "SageX 企业微信监听上报；wecom_accounts.id=5; agent_id=1000004", Status: 1,
		SelfIdentifyName: "hivemtk", OwnerUserIDs: model.JSONStrings{"18"}, DataScope: "{}",
	}
	platformAccount := model.ChannelAccount{
		TenantID: 18, ChannelID: oldWeCom.ID, Name: "hivemtk-workspace", IdentifyCode: "cid_RRgTvIgLptOhOM1F9xghMrSD",
		Remark: "wecom_accounts.id=5; agent_id=1000004；通知专用号", Status: 0,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	require.NoError(t, db.Create(&listener).Error)
	require.NoError(t, db.Create(&platformAccount).Error)
	require.NoError(t, db.Create(&model.PlatformChannelAccount{
		TenantID: 18, Platform: model.ChannelWeCom, PlatformAccountID: 5, ChannelAccountID: listener.ID,
	}).Error)

	m := NewWeComChannelSplitMigration(database)
	require.NoError(t, m.Up(ctx))
	require.NoError(t, m.Up(ctx))

	var channels []model.Channel
	require.NoError(t, db.Where("code IN ?", []string{model.ChannelWeCom, model.ChannelWeComCS, model.ChannelWeComListener}).Order("code").Find(&channels).Error)
	require.Len(t, channels, 3)
	byCode := map[string]model.Channel{}
	for _, ch := range channels {
		byCode[ch.Code] = ch
	}
	require.Equal(t, "企业微信自建应用", byCode[model.ChannelWeCom].Name)
	require.Equal(t, "企业微信客服", byCode[model.ChannelWeComCS].Name)
	require.Equal(t, "企业微信", byCode[model.ChannelWeComListener].Name)
	require.True(t, byCode[model.ChannelWeComListener].Enabled)
	require.Equal(t, uint(0), byCode[model.ChannelWeComListener].TenantID)

	var moved model.ChannelAccount
	require.NoError(t, db.First(&moved, listener.ID).Error)
	require.Equal(t, byCode[model.ChannelWeComListener].ID, moved.ChannelID)
	require.Equal(t, "cid_t18_wecom_hivemtk", moved.IdentifyCode)
	require.Equal(t, "hivemtk", moved.SelfIdentifyName)
	require.Equal(t, model.JSONStrings{"18"}, moved.OwnerUserIDs)

	var mapped model.PlatformChannelAccount
	require.NoError(t, db.Where("platform = ? AND platform_account_id = ?", model.ChannelWeCom, 5).First(&mapped).Error)
	require.Equal(t, platformAccount.ID, mapped.ChannelAccountID)
}

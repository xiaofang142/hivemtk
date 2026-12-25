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
		&model.ChannelAccount{},
		&model.PlatformChannelAccount{},
	)
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
	})
	if err := database.Exec(`DROP TABLE IF EXISTS channels`).Error; err != nil {
		t.Fatalf("reset channels: %v", err)
	}
	if err := database.Exec(`CREATE TABLE channels (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 0,
		name VARCHAR(100) NOT NULL DEFAULT '',
		code VARCHAR(64) NOT NULL,
		type VARCHAR(32) NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT TRUE,
		created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
		updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
	)`).Error; err != nil {
		t.Fatalf("create legacy channels table: %v", err)
	}
	for _, channel := range []struct {
		tenantID uint
		name     string
		code     string
		channel  string
	}{
		{tenantID: 0, name: "企业微信", code: model.ChannelWeCom, channel: "group"},
		{tenantID: 0, name: "微信客服", code: model.ChannelWeComCS, channel: "dm"},
	} {
		if err := database.Exec(
			`INSERT INTO channels (tenant_id, name, code, type, enabled) VALUES (?, ?, ?, ?, true)`,
			channel.tenantID, channel.name, channel.code, channel.channel,
		).Error; err != nil {
			t.Fatalf("seed channel %s: %v", channel.code, err)
		}
	}

	listener := model.ChannelAccount{
		TenantID: 18, Name: "HiveMtk-企业微信", IdentifyCode: "cid_t18_wecom_hivemtk",
		Remark: "SageX 企业微信监听上报；wecom_accounts.id=5; agent_id=1000004", Status: 1,
		SelfIdentifyName: "hivemtk", OwnerUserIDs: model.JSONStrings{"18"}, DataScope: "{}",
	}
	platformAccount := model.ChannelAccount{
		TenantID: 18, GroupCode: model.ChannelWeCom, Name: "hivemtk-workspace", IdentifyCode: "cid_RRgTvIgLptOhOM1F9xghMrSD",
		Remark: "wecom_accounts.id=5; agent_id=1000004；通知专用号", Status: 0,
		DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	require.NoError(t, db.Create(&listener).Error)
	require.NoError(t, db.Create(&platformAccount).Error)
	require.NoError(t, db.Create(&model.PlatformChannelAccount{
		TenantID: 18, GroupCode: model.ChannelWeCom, PlatformAccountID: 5, ChannelAccountID: listener.ID,
	}).Error)

	m := NewWeComChannelSplitMigration(database)
	require.NoError(t, m.Up(ctx))
	require.NoError(t, m.Up(ctx))

	var channels []struct {
		TenantID uint
		Code     string
		Name     string
		Enabled  bool
	}
	require.NoError(t, db.Table("channels").Where("code IN ?", []string{model.ChannelWeCom, model.ChannelWeComCS, model.ChannelWeComListener}).Order("code").Scan(&channels).Error)
	require.Len(t, channels, 3)
	byCode := map[string]struct {
		TenantID uint
		Name     string
		Enabled  bool
	}{}
	for _, ch := range channels {
		byCode[ch.Code] = struct {
			TenantID uint
			Name     string
			Enabled  bool
		}{TenantID: ch.TenantID, Name: ch.Name, Enabled: ch.Enabled}
	}
	require.Equal(t, "企业微信自建应用", byCode[model.ChannelWeCom].Name)
	require.Equal(t, "企业微信客服", byCode[model.ChannelWeComCS].Name)
	require.Equal(t, "企业微信", byCode[model.ChannelWeComListener].Name)
	require.True(t, byCode[model.ChannelWeComListener].Enabled)
	require.Equal(t, uint(0), byCode[model.ChannelWeComListener].TenantID)

	var moved model.ChannelAccount
	require.NoError(t, db.First(&moved, listener.ID).Error)
	require.Equal(t, "sagex", moved.GroupCode)
	require.Equal(t, "cid_t18_wecom_hivemtk", moved.IdentifyCode)
	require.Equal(t, "hivemtk", moved.SelfIdentifyName)
	require.Equal(t, model.JSONStrings{"18"}, moved.OwnerUserIDs)

	var mapped model.PlatformChannelAccount
	require.NoError(t, db.Where("group_code = ? AND platform_account_id = ?", model.ChannelWeCom, 5).First(&mapped).Error)
	require.Equal(t, platformAccount.ID, mapped.ChannelAccountID)
}

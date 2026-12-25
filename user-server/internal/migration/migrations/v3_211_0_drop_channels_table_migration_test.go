package migrations

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestDropChannelsTableMigrationRegistrationAndFailClosed(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	registered, ok := registry.Get(dropChannelsTableVersion)
	require.True(t, ok)
	_, matches := registered.(*DropChannelsTableMigration)
	require.True(t, matches)
	require.Equal(t, "v3.211.0", registered.Version())
	require.NotEmpty(t, registered.Name())
	require.NotEmpty(t, registered.Description())

	database := testutil.NewTestDB(t, &model.ChannelAccount{})
	ctx := context.Background()
	var nilMigration *DropChannelsTableMigration
	require.Error(t, nilMigration.Up(ctx))
	require.NoError(t, nilMigration.Down(ctx))
	require.Error(t, NewDropChannelsTableMigration(nil).Up(ctx))
	require.Error(t, NewDropChannelsTableMigration(database).Up(nil))
	require.NoError(t, NewDropChannelsTableMigration(database).Down(nil))
}

func TestDropChannelsTableMigrationMigratesAndDropsLegacySchema(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.ChannelGroup{},
		&model.ChannelAccount{},
		&model.SystemConfigKV{},
	)
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
		_ = database.Exec(`DROP SEQUENCE IF EXISTS channels_id_seq`).Error
		_ = database.Exec(`ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id`).Error
		_ = database.Exec(`DROP TABLE IF EXISTS channel_migration_audits`).Error
		_ = database.Exec(`DROP TABLE IF EXISTS system_config_kv`).Error
	})

	require.NoError(t, database.Exec(`DROP TABLE IF EXISTS channels`).Error)
	require.NoError(t, database.Exec(`DROP SEQUENCE IF EXISTS channels_id_seq`).Error)
	require.NoError(t, database.Exec(`CREATE TABLE channels (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 0,
		name VARCHAR(100) NOT NULL DEFAULT '',
		code VARCHAR(64) NOT NULL,
		type VARCHAR(32) NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT TRUE,
		remark VARCHAR(500) NOT NULL DEFAULT ''
	)`).Error)
	require.NoError(t, database.Exec(`INSERT INTO channels (id, tenant_id, name, code, type, enabled, remark) VALUES
		(1, 0, '抖音', 'douyin', 'dm', true, '品牌别名'),
		(2, 0, 'Telegram', 'telegram', 'dm', true, ''),
		(3, 77, '未知旧渠道', 'Mystery_Legacy', 'group', false, '租户自定义渠道')`).Error)
	require.NoError(t, database.Exec(`ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS channel_id bigint`).Error)

	existingGroup := model.ChannelGroup{
		TenantID:     0,
		Code:         "existing_custom_group",
		Name:         "既有分组",
		Direction:    channelgroup.DirectionBoth,
		OutboundPath: channelgroup.OutboundPathDirectAPI,
		MineMode:     channelgroup.MineModeDirect,
		Transports:   model.JSONStrings{"http"},
		Capabilities: model.JSONMap{"webhook": true},
		Enabled:      true,
		SortOrder:    999,
		Remark:       "既有备注",
	}
	require.NoError(t, db.Create(&existingGroup).Error)
	require.NoError(t, database.Exec(`UPDATE channel_groups SET tenant_id = 77 WHERE id = ?`, existingGroup.ID).Error)

	accountFixtures := []struct {
		account   model.ChannelAccount
		channelID *uint64
		want      string
	}{
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "", Name: "douyin-account", IdentifyCode: "cid-v3211-douyin", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{"7"}}, channelID: ptrUint64(1), want: channelgroup.CodeSageX},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "", Name: "telegram-account", IdentifyCode: "cid-v3211-telegram", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, channelID: ptrUint64(2), want: channelgroup.CodeTelegram},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "", Name: "mystery-empty-account", IdentifyCode: "cid-v3211-mystery-empty", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, channelID: ptrUint64(3), want: "mystery_legacy"},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "custom", Name: "mystery-degraded-account", IdentifyCode: "cid-v3211-mystery-degraded", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, channelID: ptrUint64(3), want: "mystery_legacy"},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "", Name: "missing-channel-account", IdentifyCode: "cid-v3211-missing", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, channelID: ptrUint64(999), want: channelgroup.CodeCustom},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "wecom_listener", Name: "listener-account", IdentifyCode: "cid-v3211-listener", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, want: channelgroup.CodeSageX},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "weixin", Name: "weixin-account", IdentifyCode: "cid-v3211-weixin", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, want: channelgroup.CodeWechatOfficial},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "wecom", Name: "wecom-account", IdentifyCode: "cid-v3211-wecom", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, want: channelgroup.CodeWeCom},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "custom", Name: "custom-account", IdentifyCode: "cid-v3211-custom", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, want: channelgroup.CodeCustom},
		{account: model.ChannelAccount{TenantID: 77, GroupCode: "existing_custom_group", Name: "existing-group-account", IdentifyCode: "cid-v3211-existing-group", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}, want: "existing_custom_group"},
	}
	for i := range accountFixtures {
		require.NoError(t, db.Create(&accountFixtures[i].account).Error)
		if accountFixtures[i].channelID != nil {
			require.NoError(t, database.Exec(`UPDATE channel_accounts SET channel_id = ? WHERE id = ?`, *accountFixtures[i].channelID, accountFixtures[i].account.ID).Error)
		}
	}

	presetRows := []model.SystemConfigKV{
		{TenantID: 77, Key: "channel_preset:douyin", Value: "false"},
		{TenantID: 77, Key: "channel_preset:telegram", Value: "1"},
		{TenantID: 77, Key: "channel_preset:wechat", Value: "0"},
		{TenantID: 77, Key: "channel_preset:wecom", Value: "0"},
		{TenantID: 77, Key: "channel_group_enabled:wecom", Value: "1"},
		{TenantID: 77, Key: "channel_preset:feishu", Value: "true"},
		{TenantID: 77, Key: "channel_preset:lark", Value: "0"},
		{TenantID: 77, Key: "channel_preset:Mystery_Legacy", Value: "false"},
		{TenantID: 77, Key: "unrelated_key", Value: "keep"},
		{TenantID: 88, Key: "channel_preset:douyin", Value: "0"},
		{TenantID: 88, Key: "channel_preset:xiaohongshu", Value: "true"},
		{TenantID: 88, Key: "channel_preset:wecom_listener", Value: ""},
	}
	for i := range presetRows {
		require.NoError(t, db.Create(&presetRows[i]).Error)
	}

	require.NoError(t, database.Exec(`DROP TABLE IF EXISTS channel_migration_audits`).Error)
	require.NoError(t, database.Exec(`CREATE TABLE channel_migration_audits (
		id BIGSERIAL PRIMARY KEY,
		migration_version VARCHAR(32) NOT NULL,
		artifact_kind VARCHAR(64) NOT NULL,
		artifact_name VARCHAR(255) NOT NULL,
		details JSONB NOT NULL DEFAULT '{}'::jsonb,
		recorded_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`).Error)
	for _, artifact := range []string{"channels", "channels.code", "channel_accounts.channel_id", "channel_accounts.channel_id.drop", "message_hub.platform"} {
		require.NoError(t, database.Exec(`INSERT INTO channel_migration_audits
			(migration_version, artifact_kind, artifact_name, details)
			VALUES ('v3.204.0', 'legacy_artifact', ?, '{}'::jsonb)`, artifact).Error)
	}

	m := NewDropChannelsTableMigration(database)
	require.NoError(t, m.Up(context.Background()))

	require.False(t, database.Migrator().HasTable("channels"))
	require.False(t, database.Migrator().HasColumn("channel_accounts", "channel_id"))
	var sequenceExists bool
	require.NoError(t, database.Raw(`SELECT EXISTS (
		SELECT 1 FROM pg_class WHERE relname = 'channels_id_seq' AND relkind = 'S'
	)`).Scan(&sequenceExists).Error)
	require.False(t, sequenceExists)

	for _, fixture := range accountFixtures {
		var account model.ChannelAccount
		require.NoError(t, db.First(&account, fixture.account.ID).Error)
		require.Equal(t, fixture.want, account.GroupCode)
		require.Equal(t, fixture.account.Name, account.Name)
		require.Equal(t, fixture.account.IdentifyCode, account.IdentifyCode)
		require.Equal(t, fixture.account.Status, account.Status)
		require.Equal(t, fixture.account.DataScope, account.DataScope)
		if len(fixture.account.OwnerUserIDs) > 0 {
			require.Equal(t, fixture.account.OwnerUserIDs, account.OwnerUserIDs)
		}
	}
	var accountCount int64
	require.NoError(t, db.Model(&model.ChannelAccount{}).Where("tenant_id = ?", 77).Count(&accountCount).Error)
	require.EqualValues(t, len(accountFixtures), accountCount)

	var groupCount int64
	require.NoError(t, db.Model(&model.ChannelGroup{}).Count(&groupCount).Error)
	require.EqualValues(t, len(channelgroup.InitialSeeds())+2, groupCount)
	var nonGlobalGroups int64
	require.NoError(t, db.Model(&model.ChannelGroup{}).Where("tenant_id <> 0").Count(&nonGlobalGroups).Error)
	require.Zero(t, nonGlobalGroups)
	var existing model.ChannelGroup
	require.NoError(t, db.Where("code = ?", "existing_custom_group").Take(&existing).Error)
	require.Equal(t, "既有分组", existing.Name)
	require.Equal(t, "既有备注", existing.Remark)
	require.Equal(t, uint(0), existing.TenantID)
	require.Equal(t, 999, existing.SortOrder)
	var sagex model.ChannelGroup
	require.NoError(t, db.Where("code = ?", channelgroup.CodeSageX).Take(&sagex).Error)
	require.True(t, sagex.Enabled)
	require.Equal(t, channelgroup.OutboundPathBridgeOutbox, sagex.OutboundPath)
	require.Equal(t, channelgroup.MineModeBridge, sagex.MineMode)

	var migratedCustom model.ChannelGroup
	require.NoError(t, db.Where("code = ?", "mystery_legacy").Take(&migratedCustom).Error)
	require.Equal(t, uint(0), migratedCustom.TenantID)
	require.Equal(t, "未知旧渠道", migratedCustom.Name)
	require.Equal(t, "租户自定义渠道", migratedCustom.Remark)
	require.Equal(t, channelgroup.DirectionBoth, migratedCustom.Direction)
	require.Equal(t, channelgroup.OutboundPathDirectAPI, migratedCustom.OutboundPath)
	require.Equal(t, channelgroup.MineModeDirect, migratedCustom.MineMode)
	require.Equal(t, model.JSONStrings{"http"}, migratedCustom.Transports)
	require.Equal(t, true, migratedCustom.Capabilities["webhook"])
	require.Equal(t, "group", migratedCustom.Capabilities["legacy_channel_type"])
	require.False(t, migratedCustom.Enabled)

	var oldPresetCount int64
	require.NoError(t, database.Raw(`SELECT COUNT(*) FROM system_config_kv WHERE key LIKE 'channel_preset:%'`).Scan(&oldPresetCount).Error)
	require.Zero(t, oldPresetCount)

	expectedStates := []struct {
		tenantID uint
		key      string
		value    string
	}{
		{tenantID: 77, key: "channel_group_enabled:sagex", value: "0"},
		{tenantID: 77, key: "channel_group_enabled:telegram", value: "1"},
		{tenantID: 77, key: "channel_group_enabled:wechat_official", value: "0"},
		{tenantID: 77, key: "channel_group_enabled:wecom", value: "1"},
		{tenantID: 77, key: "channel_group_enabled:feishu", value: "1"},
		{tenantID: 77, key: "channel_group_enabled:mystery_legacy", value: "0"},
		{tenantID: 77, key: "unrelated_key", value: "keep"},
		{tenantID: 88, key: "channel_group_enabled:sagex", value: "1"},
	}
	for _, expectation := range expectedStates {
		var row model.SystemConfigKV
		require.NoError(t, db.Where("tenant_id = ? AND key = ?", expectation.tenantID, expectation.key).Take(&row).Error)
		require.Equal(t, expectation.value, row.Value, "tenant=%d key=%s", expectation.tenantID, expectation.key)
	}
	var configCount int64
	require.NoError(t, db.Model(&model.SystemConfigKV{}).
		Where("tenant_id IN ?", []uint{77, 88}).Count(&configCount).Error)
	require.EqualValues(t, len(expectedStates), configCount)

	var remainingAudit int64
	require.NoError(t, database.Raw(`SELECT COUNT(*) FROM channel_migration_audits`).Scan(&remainingAudit).Error)
	require.EqualValues(t, 1, remainingAudit)
	var remainingAuditName string
	require.NoError(t, database.Raw(`SELECT artifact_name FROM channel_migration_audits`).Scan(&remainingAuditName).Error)
	require.Equal(t, "message_hub.platform", remainingAuditName)

	require.NoError(t, m.Up(context.Background()))
	require.False(t, database.Migrator().HasTable("channels"))
	for _, fixture := range accountFixtures {
		var account model.ChannelAccount
		require.NoError(t, db.First(&account, fixture.account.ID).Error)
		require.Equal(t, fixture.want, account.GroupCode)
	}
	require.NoError(t, db.Model(&model.ChannelGroup{}).Count(&groupCount).Error)
	require.EqualValues(t, len(channelgroup.InitialSeeds())+2, groupCount)
	require.NoError(t, db.Model(&model.SystemConfigKV{}).
		Where("tenant_id IN ?", []uint{77, 88}).Count(&configCount).Error)
	require.EqualValues(t, len(expectedStates), configCount)
	for _, expectation := range expectedStates {
		var row model.SystemConfigKV
		require.NoError(t, db.Where("tenant_id = ? AND key = ?", expectation.tenantID, expectation.key).Take(&row).Error)
		require.Equal(t, expectation.value, row.Value)
	}
	require.NoError(t, database.Raw(`SELECT COUNT(*) FROM system_config_kv WHERE key LIKE 'channel_preset:%'`).Scan(&oldPresetCount).Error)
	require.Zero(t, oldPresetCount)
}

func TestDropChannelsTableMigrationMergesDuplicateCustomChannelsWithAudit(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
		_ = database.Exec(`DROP SEQUENCE IF EXISTS channels_id_seq`).Error
		_ = database.Exec(`ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id`).Error
		_ = database.Exec(`DROP TABLE IF EXISTS channel_migration_audits`).Error
	})
	require.NoError(t, database.Exec(`DROP TABLE IF EXISTS channels`).Error)
	require.NoError(t, database.Exec(`DROP SEQUENCE IF EXISTS channels_id_seq`).Error)
	require.NoError(t, database.Exec(`DROP TABLE IF EXISTS channel_migration_audits`).Error)
	require.NoError(t, database.Exec(`CREATE TABLE channels (
		id BIGSERIAL PRIMARY KEY,
		tenant_id BIGINT NOT NULL DEFAULT 0,
		name VARCHAR(100) NOT NULL DEFAULT '',
		code VARCHAR(64) NOT NULL,
		type VARCHAR(32) NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT TRUE,
		remark VARCHAR(500) NOT NULL DEFAULT ''
	)`).Error)
	require.NoError(t, database.Exec(`INSERT INTO channels (id, tenant_id, name, code, type, enabled, remark) VALUES
		(1, 7, '租户七自定义', 'Shared_Custom', 'dm', true, 'first'),
		(2, 8, '租户八自定义', 'shared_custom', 'group', false, 'second')`).Error)
	require.NoError(t, database.Exec(`ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS channel_id bigint`).Error)
	accounts := []model.ChannelAccount{
		{TenantID: 7, Name: "tenant-7-account", IdentifyCode: "cid-v3211-dup-7", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
		{TenantID: 8, Name: "tenant-8-account", IdentifyCode: "cid-v3211-dup-8", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}},
	}
	for i := range accounts {
		require.NoError(t, db.Create(&accounts[i]).Error)
		require.NoError(t, database.Exec(`UPDATE channel_accounts SET channel_id = ? WHERE id = ?`, i+1, accounts[i].ID).Error)
	}

	m := NewDropChannelsTableMigration(database)
	require.NoError(t, m.Up(context.Background()))

	var groups int64
	require.NoError(t, db.Model(&model.ChannelGroup{}).Where("code = ?", "shared_custom").Count(&groups).Error)
	require.EqualValues(t, 1, groups)
	var merged model.ChannelGroup
	require.NoError(t, db.Where("code = ?", "shared_custom").Take(&merged).Error)
	require.Equal(t, uint(0), merged.TenantID)
	require.Equal(t, "租户七自定义", merged.Name)
	require.Equal(t, "first", merged.Remark)
	require.True(t, merged.Enabled)
	for i, want := range []string{"shared_custom", "shared_custom"} {
		var account model.ChannelAccount
		require.NoError(t, db.First(&account, accounts[i].ID).Error)
		require.Equal(t, want, account.GroupCode)
	}

	var auditCount int64
	require.NoError(t, database.Raw(`SELECT COUNT(*) FROM channel_migration_audits
		WHERE migration_version = ? AND artifact_kind = ? AND artifact_name = ?`,
		dropChannelsTableVersion, legacyChannelDuplicateAuditKind, "shared_custom").Scan(&auditCount).Error)
	require.EqualValues(t, 1, auditCount)
	var detailsRaw string
	require.NoError(t, database.Raw(`SELECT details::text FROM channel_migration_audits
		WHERE migration_version = ? AND artifact_kind = ? AND artifact_name = ?`,
		dropChannelsTableVersion, legacyChannelDuplicateAuditKind, "shared_custom").Scan(&detailsRaw).Error)
	var details struct {
		GroupCode   string `json:"group_code"`
		SourceCount int    `json:"source_count"`
		Sources     []struct {
			ChannelID uint   `json:"channel_id"`
			TenantID  uint   `json:"tenant_id"`
			Code      string `json:"code"`
		} `json:"sources"`
	}
	require.NoError(t, json.Unmarshal([]byte(detailsRaw), &details))
	require.Equal(t, "shared_custom", details.GroupCode)
	require.Equal(t, 2, details.SourceCount)
	require.Len(t, details.Sources, 2)

	require.NoError(t, m.Up(context.Background()))
	require.NoError(t, db.Model(&model.ChannelGroup{}).Where("code = ?", "shared_custom").Count(&groups).Error)
	require.EqualValues(t, 1, groups)
	require.NoError(t, database.Raw(`SELECT COUNT(*) FROM channel_migration_audits
		WHERE migration_version = ? AND artifact_kind = ? AND artifact_name = ?`,
		dropChannelsTableVersion, legacyChannelDuplicateAuditKind, "shared_custom").Scan(&auditCount).Error)
	require.EqualValues(t, 1, auditCount)
}

func TestDropChannelsTableMigrationWithoutChannelsTableFallsBackToCustom(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ChannelGroup{}, &model.ChannelAccount{})
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)
	t.Cleanup(func() {
		_ = database.Exec(`DROP TABLE IF EXISTS channels`).Error
		_ = database.Exec(`ALTER TABLE channel_accounts DROP COLUMN IF EXISTS channel_id`).Error
	})
	require.NoError(t, database.Exec(`DROP TABLE IF EXISTS channels`).Error)
	require.NoError(t, database.Exec(`ALTER TABLE channel_accounts ADD COLUMN IF NOT EXISTS channel_id bigint`).Error)
	empty := model.ChannelAccount{TenantID: 7, GroupCode: "", Name: "no-channels-empty", IdentifyCode: "cid-v3211-nochan-empty", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	unknown := model.ChannelAccount{TenantID: 7, GroupCode: "unknown_legacy", Name: "no-channels-unknown", IdentifyCode: "cid-v3211-nochan-unknown", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}
	for _, account := range []*model.ChannelAccount{&empty, &unknown} {
		require.NoError(t, db.Create(account).Error)
	}
	m := NewDropChannelsTableMigration(database)
	require.NoError(t, m.Up(context.Background()))
	for _, id := range []uint{empty.ID, unknown.ID} {
		var account model.ChannelAccount
		require.NoError(t, db.First(&account, id).Error)
		require.Equal(t, channelgroup.CodeCustom, account.GroupCode)
	}
	require.False(t, database.Migrator().HasColumn("channel_accounts", "channel_id"))
	require.NoError(t, m.Up(context.Background()))
}

func ptrUint64(value uint64) *uint64 {
	return &value
}

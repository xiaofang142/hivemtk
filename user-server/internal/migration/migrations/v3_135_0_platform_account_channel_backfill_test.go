package migrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// TestPlatformAccountChannelBackfillMigration 覆盖回填的三条硬要求：
//
//  1. 只回填开启了回调的账号（没开回调的建渠道账号只是噪音）；
//  2. 识别码非空且互不相同（识别码是回执唯一凭证，重复会让解析歧义）；
//  3. 重跑幂等（迁移可能被重复执行，不能每次多建一批行）。
func TestPlatformAccountChannelBackfillMigration(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
	)
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)
	require.NoError(t, db.Exec(`CREATE TABLE feishu_accounts (id bigserial primary key, tenant_id bigint default 1, account_name varchar(100), webhook_enabled boolean default false)`).Error)
	require.NoError(t, db.Exec(`CREATE TABLE wecom_accounts (id bigserial primary key, tenant_id bigint default 1, corp_id varchar(100), webhook_enabled boolean default false)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO feishu_accounts (account_name, webhook_enabled) VALUES ('飞书A', true), ('飞书B', true), ('飞书C', false)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO wecom_accounts (corp_id, webhook_enabled) VALUES ('ww_corp_1', true)`).Error)
	const tenantID uint = 1

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	m, ok := registry.Get("v3.135.0")
	require.True(t, ok)
	require.NoError(t, m.Up(ctx))

	var accounts []model.ChannelAccount
	require.NoError(t, db.Where("tenant_id = ?", tenantID).Find(&accounts).Error)
	require.Len(t, accounts, 3, "两个飞书 + 一个企微，未开回调的不该有渠道账号")

	codes := map[string]bool{}
	for _, acc := range accounts {
		require.NotEmpty(t, acc.IdentifyCode, "渠道账号必须有识别码，否则回调无法自证")
		require.False(t, codes[acc.IdentifyCode], "识别码不能重复：%s", acc.IdentifyCode)
		codes[acc.IdentifyCode] = true
	}

	// 映射必须能反向换算：飞书两个号都应在表里
	var feishuMappings int64
	require.NoError(t, db.Model(&model.PlatformChannelAccount{}).
		Where("group_code = ?", "feishu").Count(&feishuMappings).Error)
	require.EqualValues(t, 2, feishuMappings, "只有开启回调的两个飞书账号有映射")

	// 企微渠道账号名取 corp_id（wecom_accounts 没有 account_name 列）
	var wecomAccount model.ChannelAccount
	require.NoError(t, db.Where("name = ?", "ww_corp_1").Take(&wecomAccount).Error)

	// 幂等：重跑不新增
	require.NoError(t, m.Up(ctx))
	var after int64
	require.NoError(t, db.Model(&model.ChannelAccount{}).Count(&after).Error)
	require.EqualValues(t, int64(len(accounts)), after, "重跑必须幂等，不重复建行")
}

// TestPlatformAccountChannelBackfillSkipsMappedAccounts 已关联的账号重跑时不再补一行。
func TestPlatformAccountChannelBackfillSkipsMappedAccounts(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.Channel{}, &model.ChannelAccount{}, &model.PlatformChannelAccount{},
	)
	ctx := tenant.WithSystemScope(context.Background())
	db := database.WithContext(ctx)
	require.NoError(t, db.Exec(`CREATE TABLE telegram_accounts (id bigserial primary key, tenant_id bigint default 1, account_name varchar(100), webhook_enabled boolean default false)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO telegram_accounts (account_name, webhook_enabled) VALUES ('已有号', true)`).Error)
	const tenantID uint = 1
	acc := struct {
		TenantID uint
		ID       uint
	}{TenantID: tenantID, ID: 1}

	// 手工建好渠道行与映射，模拟「新代码建的号」
	ch := model.Channel{Code: "telegram", Name: "Telegram", Type: "group", Enabled: true}
	require.NoError(t, db.Create(&ch).Error)
	existing := model.ChannelAccount{TenantID: acc.TenantID, GroupCode: "telegram", Name: "已有号", IdentifyCode: "cid_already", Status: 1, DataScope: "{}"}
	require.NoError(t, db.Create(&existing).Error)
	require.NoError(t, db.Create(&model.PlatformChannelAccount{
		TenantID: acc.TenantID, GroupCode: "telegram", PlatformAccountID: acc.ID, ChannelAccountID: existing.ID,
	}).Error)

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	m, _ := registry.Get("v3.135.0")
	require.NoError(t, m.Up(ctx))

	// 只断言 telegram 渠道：回填会遍历全部平台，测试库里其他平台表可能是空的、
	// 也可能被前序用例建过行，用全局计数会把无关数据算进来。
	var count int64
	require.NoError(t, db.Model(&model.ChannelAccount{}).
		Where("group_code = ?", "telegram").Count(&count).Error)
	require.EqualValues(t, 1, count, "已关联的账号不应再补建")

	var kept model.ChannelAccount
	require.NoError(t, db.Where("identify_code = ?", "cid_already").Take(&kept).Error)
	require.Equal(t, existing.ID, kept.ID)
}

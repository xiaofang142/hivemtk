package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/stretchr/testify/require"
)

func TestChannelAccountReplyThresholdDefaultsMigration(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelAccount{})
	ctx := tenant.WithSystemScope(context.Background())
	require.NoError(t, db.Exec(`ALTER TABLE channel_accounts
		ALTER COLUMN group_reply_message_threshold SET DEFAULT 1,
		ALTER COLUMN private_reply_message_threshold SET DEFAULT 1`).Error)
	require.NoError(t, db.WithContext(ctx).Table("channel_accounts").Create(map[string]any{
		"id": 43, "tenant_id": 7, "group_code": "sagex", "name": "legacy-default", "identify_code": "legacy-reply-defaults-43",
	}).Error)
	require.NoError(t, db.WithContext(ctx).Table("channel_accounts").Create(map[string]any{
		"id": 44, "tenant_id": 7, "group_code": "sagex", "name": "custom", "identify_code": "custom-reply-defaults-44",
		"group_reply_message_threshold": 5, "private_reply_message_threshold": 7,
	}).Error)

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, db)
	policy, found := registry.Get("v3.129.0")
	require.True(t, found)
	require.NoError(t, policy.Up(ctx))
	require.NoError(t, policy.Up(ctx))

	readGroup := func(id int) int {
		var value int
		require.NoError(t, db.WithContext(ctx).Raw(
			`SELECT group_reply_message_threshold FROM channel_accounts WHERE id = ?`, id,
		).Row().Scan(&value))
		return value
	}
	readPrivate := func(id int) int {
		var value int
		require.NoError(t, db.WithContext(ctx).Raw(
			`SELECT private_reply_message_threshold FROM channel_accounts WHERE id = ?`, id,
		).Row().Scan(&value))
		return value
	}

	require.Equal(t, 20, readGroup(43))
	require.Equal(t, 2, readPrivate(43))
	require.Equal(t, 5, readGroup(44))
	require.Equal(t, 7, readPrivate(44))

	require.NoError(t, db.WithContext(ctx).Table("channel_accounts").Create(map[string]any{
		"id": 45, "tenant_id": 7, "group_code": "sagex", "name": "new", "identify_code": "new-reply-defaults-45",
	}).Error)
	require.Equal(t, 20, readGroup(45))
	require.Equal(t, 2, readPrivate(45))
}

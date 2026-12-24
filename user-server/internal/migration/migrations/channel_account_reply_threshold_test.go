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

func TestChannelAccountReplyThresholdMigration(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChannelAccount{})
	ctx := tenant.WithSystemScope(context.Background())
	require.NoError(t, db.Exec(`ALTER TABLE channel_accounts DROP COLUMN IF EXISTS group_reply_message_threshold, DROP COLUMN IF EXISTS private_reply_message_threshold`).Error)
	require.NoError(t, db.WithContext(ctx).Table("channel_accounts").Create(map[string]any{
		"id": 42, "tenant_id": 7, "group_code": "sagex", "name": "legacy", "identify_code": "legacy-reply-threshold-42",
	}).Error)

	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, db)
	policy, found := registry.Get("v3.127.0")
	require.True(t, found)
	require.NoError(t, policy.Up(ctx))
	require.NoError(t, policy.Up(ctx))

	var groupThreshold, privateThreshold int
	require.NoError(t, db.WithContext(ctx).Raw(`SELECT group_reply_message_threshold, private_reply_message_threshold FROM channel_accounts WHERE id = ?`, 42).Row().Scan(&groupThreshold, &privateThreshold))
	require.Equal(t, 1, groupThreshold)
	require.Equal(t, 1, privateThreshold)
	require.Error(t, db.WithContext(ctx).Table("channel_accounts").Where("id = ?", 42).Update("group_reply_message_threshold", 0).Error)
	require.Error(t, db.WithContext(ctx).Table("channel_accounts").Where("id = ?", 42).Update("private_reply_message_threshold", 10001).Error)
}

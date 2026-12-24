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

func TestChannelAccountPolicyMigration(t *testing.T) {
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, nil)
	policy, found := registry.Get("v3.124.0")
	require.True(t, found, "account message policy migration must be registered")
	db := testutil.NewTestDB(t, &model.ChannelAccount{})
	ctx := tenant.WithSystemScope(context.Background())
	for _, column := range []string{"group_reply_enabled", "group_lead_enabled", "group_lead_message_threshold", "private_reply_enabled", "private_lead_enabled", "private_lead_message_threshold"} {
		require.NoError(t, db.Migrator().DropColumn(&model.ChannelAccount{}, column))
	}
	require.NoError(t, db.WithContext(ctx).Table("channel_accounts").Create(map[string]any{
		"id": 41, "tenant_id": 7, "group_code": "sagex", "name": "legacy", "identify_code": "legacy-policy-41",
	}).Error)
	registry = migration.NewMigrationRegistry()
	RegisterMigrations(registry, db)
	policy, found = registry.Get("v3.124.0")
	require.True(t, found)
	require.NoError(t, policy.Up(ctx))
	require.NoError(t, policy.Up(ctx))
	var account model.ChannelAccount
	require.NoError(t, db.WithContext(ctx).First(&account, 41).Error)
	require.False(t, account.GroupReplyEnabled)
	require.False(t, account.GroupLeadEnabled)
	require.False(t, account.PrivateReplyEnabled)
	require.False(t, account.PrivateLeadEnabled)
	require.Equal(t, 20, account.GroupLeadMessageThreshold)
	require.Equal(t, 2, account.PrivateLeadMessageThreshold)
	require.Error(t, db.WithContext(ctx).Model(&account).Update("group_lead_message_threshold", 0).Error)
	require.NoError(t, policy.Down(ctx))
	require.True(t, db.Migrator().HasColumn(&model.ChannelAccount{}, "group_reply_enabled"))
}

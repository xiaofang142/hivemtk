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

func TestPlatformChannelAccountsMigration(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithSystemScope(context.Background())
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	m, ok := registry.Get("v3.125.0")
	require.True(t, ok)
	require.NoError(t, m.Up(ctx))
	require.NoError(t, m.Up(ctx))
	row := model.PlatformChannelAccount{TenantID: 7, GroupCode: "qq", PlatformAccountID: 41, ChannelAccountID: 91}
	require.NoError(t, database.WithContext(ctx).Create(&row).Error)
	require.Error(t, database.WithContext(ctx).Create(&model.PlatformChannelAccount{TenantID: 7, GroupCode: "qq", PlatformAccountID: 41, ChannelAccountID: 92}).Error)
	require.Error(t, database.WithContext(ctx).Create(&model.PlatformChannelAccount{TenantID: 8, GroupCode: "qq", PlatformAccountID: 41, ChannelAccountID: 91}).Error)
	require.NoError(t, m.Down(ctx))
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.PlatformChannelAccount{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

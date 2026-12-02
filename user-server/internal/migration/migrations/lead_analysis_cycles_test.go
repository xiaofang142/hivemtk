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

func TestLeadAnalysisCyclesMigration(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithSystemScope(context.Background())
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	m, ok := registry.Get("v3.126.0")
	require.True(t, ok)
	require.NoError(t, m.Up(ctx))
	require.NoError(t, m.Up(ctx))
	for _, row := range []any{&model.LeadAnalysisScope{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{}, &model.LeadAnalysisEffect{}} {
		require.True(t, database.Migrator().HasTable(row))
	}
	require.NoError(t, database.WithContext(ctx).Create(&model.LeadAnalysisReceipt{TenantID: 7, HubID: 1, Module: "lead", ScopeID: "scope", State: "pending"}).Error)
	require.NoError(t, m.Down(ctx))
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.LeadAnalysisReceipt{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}

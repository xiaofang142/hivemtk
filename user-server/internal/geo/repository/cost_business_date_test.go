package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestGeoCostsIncludeOnlyShanghaiBusinessDay(t *testing.T) {
	calls := NewGeoAPICallRepositoryWithDB(gvrSetupDB(t))
	ctx := tenant.WithTenantID(context.Background(), gvrTenantA)
	start := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	for _, instant := range []time.Time{start.Add(-time.Microsecond), start, end.Add(-time.Microsecond), end} {
		call := model.GeoAPICall{Provider: "test", Model: "daily", CreatedAt: instant}
		if err := calls.Create(ctx, &call); err != nil {
			t.Fatal(err)
		}
	}
	statistics, err := calls.GetCostStatistics(ctx, "2026-12-01", "2026-12-01")
	if err != nil || len(statistics) != 1 || toInt64(statistics[0]["call_count"]) != 2 {
		t.Fatalf("statistics=%v err=%v", statistics, err)
	}
}

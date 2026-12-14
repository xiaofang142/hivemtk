package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLLMUsageReportsSelectShanghaiBusinessDay(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LLMUsageDaily{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	usage := []model.LLMUsageDaily{
		{StatDate: "2026-11-30", Model: "previous", CallCount: 2},
		{StatDate: "2026-12-01", Model: "selected", CallCount: 7},
		{StatDate: "2026-12-02", Model: "next", CallCount: 13},
	}
	if err := database.WithContext(ctx).Create(&usage).Error; err != nil {
		t.Fatal(err)
	}
	reports := NewLLMUsageReportRepository(database)
	start := time.Date(2026, 11, 30, 16, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	filter := LLMUsageReportFilter{}
	totals, err := reports.Totals(ctx, start, end, filter)
	if err != nil || totals.CallCount != 7 {
		t.Errorf("totals=%+v err=%v", totals, err)
	}
	series, err := reports.Timeseries(ctx, start, end, filter)
	if err != nil || len(series) != 1 || series[0].StatDate != "2026-12-01" || series[0].CallCount != 7 {
		t.Errorf("series=%+v err=%v", series, err)
	}
	models, err := reports.Breakdown(ctx, "model", start, end, filter)
	if err != nil || len(models) != 1 || models[0].Dim != "selected" || models[0].CallCount != 7 {
		t.Errorf("models=%+v err=%v", models, err)
	}
}

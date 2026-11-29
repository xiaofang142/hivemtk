// ab_experiment_truncation_test.go —— F-S052-08 回归：截断必须显式、variant_event 按变体。
package service

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/ops/model"
)

func TestGetDiagnostics_FlagsTruncatedSample(t *testing.T) {
	db := setupABExperimentServiceTestDB(t)
	ctx := context.Background()
	svc := NewABExperimentService()

	exp := &model.ABExperiment{Name: "big", SourceType: "page", SourceID: "src-t1", Status: "running"}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}

	events := make([]model.ABConversionEvent, 0, abAnalyticsEventLimit+1)
	for i := 0; i <= abAnalyticsEventLimit; i++ {
		events = append(events, model.ABConversionEvent{
			ExperimentID: exp.ID,
			EventName:    "click",
			EventType:    "click",
			UserID:       fmt.Sprintf("trunc-u-%d", i),
			VariantID:    1,
		})
	}
	if err := db.CreateInBatches(events, 500).Error; err != nil {
		t.Fatalf("seed events: %v", err)
	}

	out, err := svc.GetDiagnostics(ctx, exp.ID)
	if err != nil {
		t.Fatalf("GetDiagnostics: %v", err)
	}
	if truncated, _ := out["truncated"].(bool); !truncated {
		t.Fatalf("事件数达到 %d 上限时必须标记 truncated，got %+v", abAnalyticsEventLimit, out)
	}
}

func TestGetResultsWithReach_KeysVariantEventByVariant(t *testing.T) {
	db := setupABExperimentServiceTestDB(t)
	ctx := context.Background()
	svc := NewABExperimentService()

	exp := &model.ABExperiment{Name: "variants", SourceType: "page", SourceID: "src-t2", Status: "running"}
	if err := db.Create(exp).Error; err != nil {
		t.Fatalf("seed experiment: %v", err)
	}
	seeds := []model.ABConversionEvent{
		{ExperimentID: exp.ID, EventName: "click", EventType: "click", VariantID: 1},
		{ExperimentID: exp.ID, EventName: "view", EventType: "view", VariantID: 1},
		{ExperimentID: exp.ID, EventName: "click", EventType: "click", VariantID: 2},
	}
	if err := db.Create(&seeds).Error; err != nil {
		t.Fatalf("seed events: %v", err)
	}

	out, err := svc.GetResultsWithReach(ctx, exp.ID)
	if err != nil {
		t.Fatalf("GetResultsWithReach: %v", err)
	}
	byVariant, ok := out["variant_event"].(map[string]int64)
	if !ok {
		t.Fatalf("variant_event 类型错误: %T", out["variant_event"])
	}
	if byVariant["1"] != 2 || byVariant["2"] != 1 {
		t.Fatalf("variant_event 必须按变体 ID 聚合（1→2, 2→1），got %+v", byVariant)
	}
	if byVariant["click"] != 0 {
		t.Fatalf("variant_event 不得再以事件类型为键，got %+v", byVariant)
	}
}

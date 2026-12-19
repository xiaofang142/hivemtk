package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestLLMRoutingUsageKeepsHistoricalDisabledProvider(t *testing.T) {
	db := testutil.NewTestDB(t, &model.LLMRoutingLog{})
	llm.AttachAuditDB(db)
	t.Cleanup(func() { llm.AttachAuditDB(nil) })

	row := model.LLMRoutingLog{
		Scenario: "sales", Provider: "retired-provider", Model: "m", TotalTokens: 120,
		Cost: 1.25, LatencyMs: 80, Success: true, CreatedAt: time.Now(),
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed routing log: %v", err)
	}
	if err := db.Model(&model.LLMRoutingLog{}).Where("id = ?", row.ID).Update("success", true).Error; err != nil {
		t.Fatalf("set success: %v", err)
	}

	svc := NewLLMRoutingService(&llm.Dispatcher{}, nil)
	summary, err := svc.Usage(context.Background(), "all")
	if err != nil {
		t.Fatalf("Usage: %v", err)
	}
	if summary.TotalCalls != 1 || summary.TotalTokens != 120 || summary.TotalCost != 1.25 {
		t.Fatalf("historical usage missing: calls=%d tokens=%d cost=%v", summary.TotalCalls, summary.TotalTokens, summary.TotalCost)
	}
	if len(summary.ByProvider) != 1 || summary.ByProvider[0].Provider != "retired-provider" {
		t.Fatalf("unexpected provider summary: %+v", summary.ByProvider)
	}
	if len(summary.ByScenario) != 1 || summary.ByScenario[0].Scenario != "sales" {
		t.Fatalf("unexpected scenario summary: %+v", summary.ByScenario)
	}
}

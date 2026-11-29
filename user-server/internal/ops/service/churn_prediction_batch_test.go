// churn_prediction_batch_test.go —— F-S052-12/13 回归：批量失败可见、去重不受 200 行限制。
package service

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/ops/model"
)

func TestRunChurnCalculation_ReportsFailureInsteadOfSuccess(t *testing.T) {
	setupChurnPredictionServiceTestDB(t)
	svc := NewChurnPredictionService()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 所有 CalculateChurnPrediction 的 DB 写入都会失败

	users := []map[string]any{
		{"user_id": "batch-fail-1", "days_since_active": 50},
		{"user_id": "batch-fail-2", "days_since_active": 90},
	}
	if err := svc.RunChurnCalculation(ctx, users); err == nil {
		t.Fatal("全部用户失败时必须返回聚合错误（旧实现返回 nil，cron 误判成功）")
	}
}

func TestCreateChurnWarning_DedupeBeyondFirstPage(t *testing.T) {
	db := setupChurnPredictionServiceTestDB(t)
	ctx := context.Background()
	svc := NewChurnPredictionService()

	// 250 条未处理预警把目标用户挤出旧实现的「前 200 行」扫描窗口。
	warnings := make([]model.ChurnWarning, 0, 250)
	for i := 0; i < 250; i++ {
		warnings = append(warnings, model.ChurnWarning{
			UserID:       fmt.Sprintf("dedupe-other-%03d", i),
			WarningLevel: "high",
			WarningType:  "churn_high",
			IsHandled:    false,
		})
	}
	if err := db.CreateInBatches(warnings, 100).Error; err != nil {
		t.Fatalf("seed warnings: %v", err)
	}
	// 目标用户已有一条同类型未处理预警（位于第 200 行之后）。
	if err := db.Create(&model.ChurnWarning{
		UserID: "dedupe-target", WarningLevel: "high", WarningType: "churn_high", IsHandled: false,
	}).Error; err != nil {
		t.Fatalf("seed target warning: %v", err)
	}

	var before int64
	if err := db.Model(&model.ChurnWarning{}).Count(&before).Error; err != nil {
		t.Fatalf("count before: %v", err)
	}

	prediction := &model.ChurnPrediction{UserID: "dedupe-target", ChurnRisk: "high"}
	if err := svc.CreateChurnWarning(ctx, "dedupe-target", prediction); err != nil {
		t.Fatalf("CreateChurnWarning: %v", err)
	}

	var after int64
	if err := db.Model(&model.ChurnWarning{}).Count(&after).Error; err != nil {
		t.Fatalf("count after: %v", err)
	}
	if after != before {
		t.Fatalf("目标用户已有同类型未处理预警，不得重复创建：before=%d after=%d", before, after)
	}
}

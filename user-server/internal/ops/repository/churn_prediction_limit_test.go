// churn_prediction_limit_test.go —— F-S051-02 回归：高风险列表的 limit 必须夹到 1..200。
//
// GORM v1.31 的 clause.Limit 只在 *Limit >= 0 时输出 LIMIT：
//   - Limit(-1) → 完全不生成 LIMIT（无界查询，OWASP API4）
//   - Limit(0)  → LIMIT 0（静默空页）
//
// 控制器与仓储共用 utils.ClampLimit；本文件在仓储层证明第二条防线生效。
package repository

import (
	"context"
	"fmt"
	"testing"

	"hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/utils"
)

func TestClampLimit_Range(t *testing.T) {
	cases := []struct {
		in, def, max, want int
	}{
		{-1_000_000, 50, 200, 50},
		{-1, 50, 200, 50},
		{0, 50, 200, 50},
		{1, 50, 200, 1},
		{50, 50, 200, 50},
		{200, 50, 200, 200},
		{201, 50, 200, 200},
		{10_000_000, 50, 200, 200},
	}
	for _, tc := range cases {
		if got := utils.ClampLimit(tc.in, tc.def, tc.max); got != tc.want {
			t.Errorf("ClampLimit(%d, %d, %d) = %d, want %d", tc.in, tc.def, tc.max, got, tc.want)
		}
	}
}

func TestGetHighRiskUsers_LimitClamped(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ChurnPrediction{})
	ctx := context.Background()
	repo := NewChurnPredictionRepositoryWithDB(db)

	const seeded = 250
	for i := 0; i < seeded; i++ {
		risk := "high"
		if i%3 == 0 {
			risk = "critical"
		}
		if err := db.WithContext(ctx).Create(&model.ChurnPrediction{
			UserID:     fmt.Sprintf("limit-u-%03d", i),
			ChurnScore: float64(i % 10),
			ChurnRisk:  risk,
		}).Error; err != nil {
			t.Fatalf("seed %d: %v", i, err)
		}
	}

	cases := []struct {
		limit int
		want  int
	}{
		{-1, 50},
		{0, 50},
		{1, 1},
		{200, 200},
		{201, 200},
		{1_000_000, 200},
	}
	for _, tc := range cases {
		rows, err := repo.GetHighRiskUsers(ctx, tc.limit)
		if err != nil {
			t.Fatalf("GetHighRiskUsers(%d): %v", tc.limit, err)
		}
		if len(rows) != tc.want {
			t.Fatalf("GetHighRiskUsers(%d) 返回 %d 行，期望 %d（limit 未夹取）", tc.limit, len(rows), tc.want)
		}
	}
}

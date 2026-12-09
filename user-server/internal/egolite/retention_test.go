package egolite

import (
	"context"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

func seedExpiredRounds(t *testing.T, db *gorm.DB, count int) {
	t.Helper()
	expiredAt := time.Now().UTC().Add(-8 * 24 * time.Hour)
	rows := make([]*model.EgoliteRound, 0, count)
	for i := 0; i < count; i++ {
		rows = append(rows, &model.EgoliteRound{
			SessionID: 1, ExecutionID: uint(i + 1), UserID: 1, RoundNo: i + 1,
			ObservationJSON: datatypes.JSON(`{"text":"旧观测"}`),
			CreatedAt:       expiredAt,
		})
	}
	if err := db.CreateInBatches(rows, 500).Error; err != nil {
		t.Fatalf("播种过期轮次失败: %v", err)
	}
}

func countRoundsWithObservation(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var remaining int64
	if err := db.Model(&model.EgoliteRound{}).Where("observation IS NOT NULL").Count(&remaining).Error; err != nil {
		t.Fatalf("统计剩余观测失败: %v", err)
	}
	return remaining
}

func TestRetentionSweepBatches(t *testing.T) {
	cases := []struct {
		name string
		rows int
	}{
		{name: "empty-table", rows: 0},
		{name: "below-one-batch", rows: 3},
		{name: "exactly-one-batch", rows: 2000},
		{name: "above-one-batch", rows: 2001},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := testutil.NewTestDB(t, &model.EgoliteRound{})
			seedExpiredRounds(t, db, tc.rows)

			n, err := RetentionSweep(context.Background(), db, 7)
			if err != nil {
				t.Fatalf("清理失败: %v", err)
			}
			if n != int64(tc.rows) {
				t.Fatalf("应清理 %d 行，实得 %d", tc.rows, n)
			}
			if remaining := countRoundsWithObservation(t, db); remaining != 0 {
				t.Fatalf("清理后不应残留观测内容，实得 %d 行", remaining)
			}
			n2, err := RetentionSweep(context.Background(), db, 7)
			if err != nil || n2 != 0 {
				t.Fatalf("重复扫描应 no-op，实得 n=%d err=%v", n2, err)
			}
		})
	}
}

func TestRetentionSweepMultiTenantSystemScope(t *testing.T) {
	db := testutil.NewTestDB(t, &model.EgoliteRound{})
	ctx := tenant.WithSystemScope(context.Background())
	seedExpiredRounds(t, db.WithContext(ctx), 5)

	prev := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(prev) })

	n, err := RetentionSweep(ctx, db, 7)
	if err != nil {
		t.Fatalf("多租户系统作用域下清理失败: %v", err)
	}
	if n != 5 {
		t.Fatalf("应清理 5 行，实得 %d", n)
	}
	if remaining := countRoundsWithObservation(t, db.WithContext(ctx)); remaining != 0 {
		t.Fatalf("清理后不应残留观测内容，实得 %d 行", remaining)
	}
}

func TestRetentionSweepConcurrentBatches(t *testing.T) {
	db := testutil.NewTestDB(t, &model.EgoliteRound{})
	const rows = 2500
	seedExpiredRounds(t, db, rows)

	const sweepers = 2
	var wg sync.WaitGroup
	cleared := make([]int64, sweepers)
	errs := make([]error, sweepers)
	for i := 0; i < sweepers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cleared[i], errs[i] = RetentionSweep(context.Background(), db, 7)
		}(i)
	}
	wg.Wait()

	var total int64
	for i := 0; i < sweepers; i++ {
		if errs[i] != nil {
			t.Fatalf("并发清理 %d 失败: %v", i, errs[i])
		}
		total += cleared[i]
	}
	final, err := RetentionSweep(context.Background(), db, 7)
	if err != nil {
		t.Fatalf("收尾清理失败: %v", err)
	}
	total += final
	if total != rows {
		t.Fatalf("并发+收尾应恰好清理 %d 行（不重不漏），实得 %d", rows, total)
	}
	if remaining := countRoundsWithObservation(t, db); remaining != 0 {
		t.Fatalf("清理后不应残留观测内容，实得 %d 行", remaining)
	}
}

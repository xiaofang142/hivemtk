package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestOperationLogRepository_GetAll_FiltersByUsernameAndShortDateKeys(t *testing.T) {
	db := testutil.NewTestDB(t, &model.OperationLog{})
	if err := db.Exec("TRUNCATE TABLE operation_logs RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate operation_logs: %v", err)
	}
	repo := NewOperationLogRepositoryWithDB(db)
	ctx := context.Background()

	// 固定绝对时间，避免用例在跨日/跨月边界上随「现在」漂移。
	day := func(y int, m time.Month, d, hour int) time.Time {
		return time.Date(y, m, d, hour, 0, 0, 0, time.Local)
	}
	seed := []model.OperationLog{
		{UserID: 1, Username: "uit_admin", Action: "create", Module: "crm", CreatedAt: day(2026, 6, 15, 12)},
		{UserID: 2, Username: "zhangsan", Action: "update", Module: "crm", CreatedAt: day(2026, 4, 15, 12)},
		{UserID: 3, Username: "uit_operator", Action: "delete", Module: "sms", CreatedAt: day(2026, 6, 20, 12)},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("create seed %d: %v", i, err)
		}
	}

	t.Run("用户名模糊匹配", func(t *testing.T) {
		logs, total, err := repo.GetAll(ctx, 1, 20, map[string]any{"username": "uit_"})
		if err != nil {
			t.Fatalf("get all: %v", err)
		}
		if total != 2 || len(logs) != 2 {
			t.Fatalf("username=uit_ total=%d rows=%d, want 2", total, len(logs))
		}
	})

	t.Run("用户名不存在返回零", func(t *testing.T) {
		_, total, err := repo.GetAll(ctx, 1, 20, map[string]any{"username": "zzz_no_match"})
		if err != nil {
			t.Fatalf("get all: %v", err)
		}
		if total != 0 {
			t.Fatalf("username=zzz total=%d, want 0", total)
		}
	})

	t.Run("短参数 start 生效", func(t *testing.T) {
		_, total, err := repo.GetAll(ctx, 1, 20, map[string]any{"start": "2026-06-01"})
		if err != nil {
			t.Fatalf("get all: %v", err)
		}
		if total != 2 {
			t.Fatalf("start=2026-06-01 total=%d, want 2（两条 6 月记录）", total)
		}
	})

	t.Run("短参数 end 含当天全天", func(t *testing.T) {
		_, total, err := repo.GetAll(ctx, 1, 20, map[string]any{"end": "2026-06-15"})
		if err != nil {
			t.Fatalf("get all: %v", err)
		}
		if total != 2 {
			t.Fatalf("end=2026-06-15 total=%d, want 2（4 月一条 + 6/15 12:00 一条）", total)
		}
	})

	t.Run("start 与 end 组合成区间", func(t *testing.T) {
		_, total, err := repo.GetAll(ctx, 1, 20, map[string]any{"start": "2026-06-01", "end": "2026-06-15"})
		if err != nil {
			t.Fatalf("get all: %v", err)
		}
		if total != 1 {
			t.Fatalf("start+end total=%d, want 1（仅 6/15 那条）", total)
		}
	})
}

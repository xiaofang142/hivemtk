package cron

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
)

func TestKBStaleProcessingSweeper_FanoutsToActiveTenants(t *testing.T) {
	withActiveTenants(t, 7, 8)
	seen := map[uint]int{}
	task := KBStaleProcessingSweeper(func(ctx context.Context) (int64, error) {
		id, ok := tenant.FromContext(ctx)
		if !ok {
			t.Error("任务体 ctx 未绑定租户，kb_documents 读写会被隔离守卫拒绝")
		}
		seen[id]++
		return 1, nil
	})

	if err := fanoutTask(context.Background(), task); err != nil {
		t.Fatalf("扇出执行: %v", err)
	}
	if seen[7] != 1 || seen[8] != 1 || len(seen) != 2 {
		t.Fatalf("每个活跃租户应各扫一次，实际 %v", seen)
	}
}

func TestKBStaleProcessingSweeper_PropagatesSweepError(t *testing.T) {
	withActiveTenants(t, 7)
	want := errors.New("扫描失败")
	task := KBStaleProcessingSweeper(func(context.Context) (int64, error) { return 0, want })

	if err := fanoutTask(context.Background(), task); !errors.Is(err, want) {
		t.Fatalf("应传播扫描错误，实际 %v", err)
	}
}

func TestKBStaleProcessingSweeper_NilSweep(t *testing.T) {
	if err := KBStaleProcessingSweeper(nil)(context.Background()); err != nil {
		t.Fatalf("空扫描应为无操作，实际 %v", err)
	}
}

package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func newRemainingStatDriftDB(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	return testutil.NewTestDB(t, models...)
}

func TestRemainingStatDrift_AIPerformanceCountsNumericAndNullAgentIDs(t *testing.T) {
	database := newRemainingStatDriftDB(t, &model.CustomerSession{})
	ctx := tenant.WithTenantID(context.Background(), 831)
	foreignCtx := tenant.WithTenantID(context.Background(), 832)
	now := time.Now().UTC()
	since := now.Add(-time.Hour)
	for _, fixture := range []struct {
		name      string
		ctx       context.Context
		agentID   any
		createdAt time.Time
		deletedAt any
	}{
		{"zero", ctx, uint(0), now, nil},
		{"null", ctx, nil, now, nil},
		{"human", ctx, uint(99), now, nil},
		{"old", ctx, uint(0), since.Add(-time.Hour), nil},
		{"deleted", ctx, uint(0), now, now},
		{"foreign", foreignCtx, uint(0), now, nil},
	} {
		if err := database.WithContext(fixture.ctx).Model(&model.CustomerSession{}).Create(map[string]any{
			"session_id": fixture.name, "agent_id": fixture.agentID, "created_at": fixture.createdAt,
			"status": "closed", "deleted_at": fixture.deletedAt,
		}).Error; err != nil {
			t.Fatalf("写入会话 %s 失败: %v", fixture.name, err)
		}
	}
	repo := NewAIPerformanceRepository(database)
	for _, scenario := range []struct {
		name      string
		condition string
		want      int64
	}{
		{"全部有效会话", "", 3},
		{"旧调用方的未分配客服条件", "(agent_id IS NULL OR agent_id = '')", 2},
		{"数值未分配客服条件", "(agent_id IS NULL OR agent_id = 0)", 2},
		{"关闭会话", "status = 'closed'", 3},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			got, err := repo.CountSessionsSince(ctx, since, scenario.condition)
			if err != nil || got != scenario.want {
				t.Fatalf("会话计数期望 %d，实际 %d，错误 %v", scenario.want, got, err)
			}
		})
	}
	if _, err := repo.CountSessionsSince(context.Background(), since, ""); err == nil {
		t.Fatal("缺少租户上下文时必须返回错误")
	}
	if _, err := repo.CountSessionsSince(ctx, since, "missing_column = 1"); err == nil {
		t.Fatal("字段错误必须向调用方返回，不能伪装为零")
	}
}

func TestRemainingStatDrift_AIPerformanceUnavailableReturnsError(t *testing.T) {
	repo := NewAIPerformanceRepository(nil)
	if _, err := repo.CountSessionsSince(context.Background(), time.Now(), ""); err == nil {
		t.Fatal("数据库未装配时必须返回错误")
	}
	if _, err := repo.SumLLMRoutingByScenario(context.Background(), time.Now()); err == nil {
		t.Fatal("数据库未装配时不能返回成功的空统计")
	}
}

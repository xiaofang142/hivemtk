package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestRemainingStatDrift_DashboardHumanizeUsesTotalScoreAndBucketBoundaries(t *testing.T) {
	database := newRemainingStatDriftDB(t, &model.HumanizeScore{})
	ctx := tenant.WithTenantID(context.Background(), 881)
	foreignCtx := tenant.WithTenantID(context.Background(), 882)
	now := time.Now().UTC().Truncate(time.Microsecond)
	since := now.Add(-time.Hour)
	for index, fixture := range []struct {
		ctx       context.Context
		score     float64
		createdAt time.Time
	}{
		{ctx, 0, now}, {ctx, 0.699, now}, {ctx, 0.7, now},
		{ctx, 0.849, now}, {ctx, 0.85, now}, {ctx, 1, now},
		{ctx, 0.5, since}, {ctx, 0.5, since.Add(-time.Second)},
		{foreignCtx, 0.2, now},
	} {
		if err := database.WithContext(fixture.ctx).Create(&model.HumanizeScore{
			ScoreID: fmt.Sprintf("remaining-score-%d", index), SessionID: "session", CustomerID: "customer",
			AIReply: "reply", TotalScore: fixture.score, CreatedAt: fixture.createdAt,
		}).Error; err != nil {
			t.Fatalf("写入拟人度评分失败: %v", err)
		}
	}
	repo := NewDashboardStatsRepository(database)
	row, err := repo.QueryHumanizeDistribution(ctx, since)
	if err != nil {
		t.Fatalf("total_score 聚合必须成功: %v", err)
	}
	if row.Total != 6 || row.Low != 2 || row.Mid != 2 || row.High != 2 || math.Abs(row.Avg-0.683) > 0.000001 {
		t.Fatalf("期望 total=6、low/mid/high=2、avg=0.683，实际 %+v", row)
	}
	empty, err := repo.QueryHumanizeDistribution(ctx, now.Add(time.Hour))
	if err != nil || empty == nil || *empty != (HumanizeScoreRow{}) {
		t.Fatalf("无评分窗口应返回真实零聚合，实际 %+v，错误 %v", empty, err)
	}
	if _, err := repo.QueryHumanizeDistribution(context.Background(), since); err == nil {
		t.Fatal("缺少租户上下文时必须拒绝拟人度统计")
	}
}

func TestRemainingStatDrift_DashboardJourneyReadsAuthoritativeTenantCache(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	backend := cache.NewMemoryCache()
	t.Cleanup(backend.Close)
	ctx := tenant.WithTenantID(context.Background(), 891)
	foreignCtx := tenant.WithTenantID(context.Background(), 892)
	now := time.Now().UTC()
	since := now.Add(-time.Hour)
	writeState := func(rowCtx context.Context, id, stage string, stageSince time.Time) {
		t.Helper()
		if err := backend.SetJSON(rowCtx, "journey:state:"+id, map[string]any{
			"customer_id": id, "current_stage": stage, "stage_since": stageSince,
		}, time.Hour); err != nil {
			t.Fatalf("写入权威旅程状态失败: %v", err)
		}
		if err := backend.RPush(rowCtx, "journey:stage_index:"+stage, id, time.Hour); err != nil {
			t.Fatalf("写入旅程阶段索引失败: %v", err)
		}
	}
	for _, fixture := range []struct{ id, stage string }{
		{"shared", "stranger"}, {"lead", "lead"}, {"contact", "contact"},
		{"interested", "interested"}, {"quoted", "quoted"}, {"won", "won"},
		{"after-sale", "after_sale"}, {"repurchase", "repurchase"},
		{"sleeping", "sleeping"}, {"lost", "lost"},
	} {
		writeState(ctx, fixture.id, fixture.stage, now)
	}
	writeState(ctx, "old", "lead", since.Add(-time.Second))
	writeState(ctx, "boundary", "lead", since)
	writeState(ctx, "unknown-time", "lead", time.Time{})
	writeState(ctx, "expired", "lead", now)
	if err := backend.Delete(ctx, "journey:state:expired"); err != nil {
		t.Fatalf("删除已过期权威状态失败: %v", err)
	}
	writeState(foreignCtx, "shared", "won", now)
	writeState(foreignCtx, "foreign-only", "stranger", now)
	for _, duplicateID := range []string{"shared", "won", "won", ""} {
		if err := backend.RPush(ctx, "journey:stage_index:lead", duplicateID, time.Hour); err != nil {
			t.Fatalf("写入历史阶段索引失败: %v", err)
		}
	}
	repo := &dashboardStatsRepo{journeyCache: backend}
	countStages := func(rowCtx context.Context) map[string]int64 {
		t.Helper()
		rows, err := repo.QueryJourneyFunnel(rowCtx, since)
		if err != nil {
			t.Fatalf("读取租户旅程漏斗失败: %v", err)
		}
		counts := make(map[string]int64, len(rows))
		for _, row := range rows {
			if _, duplicate := counts[row.Stage]; duplicate {
				t.Fatalf("同一阶段不能出现多行: %+v", rows)
			}
			counts[row.Stage] = row.Count
		}
		return counts
	}
	want := map[string]int64{
		"stranger": 1, "lead": 1, "contact": 1, "interested": 1, "quote": 1,
		"won": 1, "after_sale": 1, "repurchase": 1, "sleeping": 1, "lost": 1,
	}
	if got := countStages(ctx); !reflect.DeepEqual(got, want) {
		t.Fatalf("应按权威当前阶段去重并过滤时间与租户，期望 %+v，实际 %+v", want, got)
	}
	if got := countStages(foreignCtx); !reflect.DeepEqual(got, map[string]int64{"stranger": 1, "won": 1}) {
		t.Fatalf("另一租户的同号客户应独立计数，实际 %+v", got)
	}
	writeState(ctx, "shared", "won", now)
	delete(want, "stranger")
	want["won"] = 2
	if got := countStages(ctx); !reflect.DeepEqual(got, want) {
		t.Fatalf("阶段推进后应立即读取新权威态，期望 %+v，实际 %+v", want, got)
	}
	if _, err := repo.QueryJourneyFunnel(context.Background(), since); err == nil {
		t.Fatal("缺少租户上下文时不能读取系统缓存命名空间")
	}
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.QueryJourneyFunnel(canceledCtx, since); !errors.Is(err, context.Canceled) {
		t.Fatalf("应传播上下文取消，实际 %v", err)
	}
}

type remainingJourneyFaultCache struct {
	cache.Cache
	indexError error
	stateError error
	oversized  bool
}

func (c *remainingJourneyFaultCache) LRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	if c.indexError != nil {
		return nil, c.indexError
	}
	if c.oversized {
		return make([]string, 20001), nil
	}
	return c.Cache.LRange(ctx, key, start, stop)
}

func (c *remainingJourneyFaultCache) GetJSON(ctx context.Context, key string, destination any) error {
	if c.stateError != nil {
		return c.stateError
	}
	return c.Cache.GetJSON(ctx, key, destination)
}

func TestRemainingStatDrift_DashboardJourneyPropagatesCacheFaults(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	backend := cache.NewMemoryCache()
	t.Cleanup(backend.Close)
	ctx := tenant.WithTenantID(context.Background(), 893)
	if err := backend.RPush(ctx, "journey:stage_index:stranger", "customer", time.Hour); err != nil {
		t.Fatalf("写入旅程阶段索引失败: %v", err)
	}
	wantErr := errors.New("journey cache unavailable")
	for _, scenario := range []struct {
		name    string
		backend cache.Cache
		wantErr error
	}{
		{"索引读取失败", &remainingJourneyFaultCache{Cache: backend, indexError: wantErr}, wantErr},
		{"权威状态读取失败", &remainingJourneyFaultCache{Cache: backend, stateError: wantErr}, wantErr},
		{"索引超出扫描预算", &remainingJourneyFaultCache{Cache: backend, oversized: true}, nil},
		{"缓存未装配", nil, nil},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repo := &dashboardStatsRepo{journeyCache: scenario.backend}
			rows, err := repo.QueryJourneyFunnel(ctx, time.Time{})
			if err == nil || rows != nil {
				t.Fatalf("缓存故障必须返回错误且不返回部分统计，实际 %+v，错误 %v", rows, err)
			}
			if scenario.wantErr != nil && !errors.Is(err, scenario.wantErr) {
				t.Fatalf("应保留原始错误，实际 %v", err)
			}
		})
	}
	if err := backend.Set(ctx, "journey:state:customer", "invalid-json", time.Hour); err != nil {
		t.Fatalf("写入损坏状态失败: %v", err)
	}
	if rows, err := (&dashboardStatsRepo{journeyCache: backend}).QueryJourneyFunnel(ctx, time.Time{}); err == nil || rows != nil {
		t.Fatalf("损坏权威状态不能伪装为空统计，实际 %+v，错误 %v", rows, err)
	}
}

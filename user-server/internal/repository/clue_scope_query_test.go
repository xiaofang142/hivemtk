package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// TestClueQuery_ScopesBySourceAccountIDs 守护线索列表/统计的账号数据权限：
// 受限员工只能看到授权来源账号的线索；空授权必须返回空，不能回退全量。
// 回归背景（2026-11-29）：/api/clues/list 与 /api/clues/statistics 此前完全不按账号过滤，
// data_scope=self 的客服能看到全租户 45 条线索。
func TestClueQuery_ScopesBySourceAccountIDs(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Clue{})
	repo := NewClueRepositoryWithDB(db)
	ctx := context.Background()
	rows := []*model.Clue{
		{SourceID: "scope-a", Account: "tiktok:c1", Type: 8, Name: "A", SourceAccountID: "1", SourceChannel: "tiktok", LeadRole: "demand", Status: "new"},
		{SourceID: "scope-b", Account: "tiktok:c2", Type: 8, Name: "B", SourceAccountID: "2", SourceChannel: "tiktok", LeadRole: "demand", Status: "new"},
		{SourceID: "scope-empty", Account: "tiktok:c3", Type: 8, Name: "C", SourceAccountID: "", SourceChannel: "tiktok", LeadRole: "unknown", Status: "new"},
	}
	for _, row := range rows {
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("写入夹具失败: %v", err)
		}
	}

	list, total, err := repo.ListWithQuery(ctx, ClueQuery{SourceAccountIDs: []string{"1"}}, 1, 50)
	if err != nil || total != 1 || len(list) != 1 || list[0].SourceID != "scope-a" {
		t.Fatalf("按账号 1 过滤应只返回 scope-a，实际 total=%d list=%+v err=%v", total, list, err)
	}
	empty, emptyTotal, err := repo.ListWithQuery(ctx, ClueQuery{SourceAccountIDs: []string{}}, 1, 50)
	if err != nil || emptyTotal != 0 || len(empty) != 0 {
		t.Fatalf("空授权必须返回空，实际 total=%d list=%d err=%v", emptyTotal, len(empty), err)
	}

	stats, err := repo.GetClueStatisticsFiltered(ctx, 0, 0, []string{"1"})
	if err != nil || len(stats) != 1 || stats[0]["total"] != int64(1) {
		t.Fatalf("按账号 1 的类型统计应为 1 条，实际 %+v err=%v", stats, err)
	}
	if stats, err := repo.GetClueStatisticsFiltered(ctx, 0, 0, []string{}); err != nil || len(stats) != 0 {
		t.Fatalf("空授权统计必须为空，实际 %+v err=%v", stats, err)
	}

	leadStats, err := repo.GetLeadMiningStatsScopedWithRange(ctx, 0, 0, []string{"1"})
	if err != nil || leadStats["total"] != int64(1) {
		t.Fatalf("按账号 1 的线索挖掘统计应为 1 条，实际 %+v err=%v", leadStats, err)
	}
	if leadStats, err := repo.GetLeadMiningStatsScopedWithRange(ctx, 0, 0, []string{}); err != nil || leadStats["total"] != int64(0) {
		t.Fatalf("空授权线索挖掘统计必须为 0，实际 %+v err=%v", leadStats, err)
	}
}

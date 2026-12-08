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

// 通知里的「查看详情」短链落到 /clue/list?clue_id=<uuid>，列表页拿该 ID 回查。
// keyword 过滤此前只匹配 name/account/city/address/owner_account，不含 id，
// 于是点了通知链接只会看到「未找到该线索」。
func TestClueQuery_KeywordMatchesIDForNotifyDeepLink(t *testing.T) {
	db := testutil.NewTestDB(t, &model.Clue{})
	repo := NewClueRepositoryWithDB(db)
	ctx := context.Background()
	target := &model.Clue{ID: "b597eb7b-67dc-434c-9a23-63eae0dd5f5d", SourceID: "notify-deeplink",
		Account: "xhs:acc", Type: 8, Name: "通知二验客户", SourceAccountID: "13",
		SourceChannel: "xiaohongshu", LeadRole: "demand", Status: "new"}
	other := &model.Clue{ID: "4c489c4e-f35b-4648-a3fd-3d6027e604cb", SourceID: "other",
		Account: "xhs:acc", Type: 8, Name: "另一条线索", SourceAccountID: "13",
		SourceChannel: "xiaohongshu", LeadRole: "demand", Status: "new"}
	for _, row := range []*model.Clue{target, other} {
		if err := repo.Create(ctx, row); err != nil {
			t.Fatalf("写入夹具失败: %v", err)
		}
	}

	list, total, err := repo.ListWithQuery(ctx, ClueQuery{Keyword: target.ID}, 1, 50)
	if err != nil {
		t.Fatalf("按 ID 查询失败: %v", err)
	}
	if total != 1 || len(list) != 1 || list[0].ID != target.ID {
		t.Fatalf("按 clue_id 应精确命中 1 条，实际 total=%d list=%+v", total, list)
	}
	// 名称搜索仍然可用（不能只顾 ID 把原有能力丢掉）。
	byName, nameTotal, err := repo.ListWithQuery(ctx, ClueQuery{Keyword: "另一条"}, 1, 50)
	if err != nil || nameTotal != 1 || len(byName) != 1 || byName[0].ID != other.ID {
		t.Fatalf("按名称搜索应仍有效，实际 total=%d list=%+v err=%v", nameTotal, byName, err)
	}
}

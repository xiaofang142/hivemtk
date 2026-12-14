package repository

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSearchQualityUsesTheSameTenantAndProductForDetailsAndTotals(t *testing.T) {
	db := testutil.NewTestDB(t, &model.KnowledgeSearchLog{})
	repo := NewKnowledgeSearchLogRepository(db)
	ctx := tenant.OnlyTenant(t.Context(), 18)
	now := time.Now().Truncate(time.Second)
	start, end := now.Add(-time.Minute), now.Add(time.Minute)
	logs := []model.KnowledgeSearchLog{
		{TenantID: 18, ProductID: "profile", Query: "售后", QueryHash: "support", Hit: 1, AvgScore: 0.75, MinScore: 0.5, MaxScore: 0.9, LatencyMs: 30, CreatedAt: now},
		{TenantID: 18, ProductID: "profile", Query: "售后", QueryHash: "support", LatencyMs: 10, CreatedAt: now},
		{TenantID: 18, ProductID: "lead", Query: "售后", QueryHash: "support", Hit: 1, MaxScore: 0.7, CreatedAt: now},
		{TenantID: 19, ProductID: "profile", Query: "售后", QueryHash: "support", Hit: 1, MaxScore: 0.6, CreatedAt: now},
	}
	for i := range logs {
		if err := repo.Create(tenant.OnlyTenant(ctx, logs[i].TenantID), &logs[i]); err != nil {
			t.Fatal(err)
		}
	}
	miss := 0
	items, total, err := repo.List(ctx, SearchLogListFilter{ProductID: "profile", StartTime: &start, EndTime: &end, Hit: &miss})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != logs[1].ID {
		t.Fatalf("未命中记录 %v，总数 %d，错误 %v", items, total, err)
	}
	stats, err := repo.GetQualityStats(ctx, "profile", start, end)
	if err != nil || stats == nil || stats.TotalSearches != 2 || stats.HitCount != 1 || stats.NoResultCount != 1 || stats.HitRate != 0.5 || stats.AvgLatencyMs != 20 || stats.AvgScore != 0.375 {
		t.Fatalf("质量统计 %+v，错误 %v", stats, err)
	}
	hot, err := repo.GetHotQueries(ctx, "profile", 0, 0)
	if err != nil || len(hot) != 1 || hot[0].Query != "售后" || hot[0].Count != 2 || hot[0].HitRate != 0.5 {
		t.Fatalf("热门问题 %+v，错误 %v", hot, err)
	}
	buckets, err := repo.GetScoreHistogram(ctx, "profile", 0)
	if err != nil || len(buckets) != 5 {
		t.Fatalf("分布 %+v，错误 %v", buckets, err)
	}
	for i, count := range []int{1, 0, 0, 0, 1} {
		if buckets[i].Count != count {
			t.Fatalf("得分区间 %s 命中 %d，期望 %d", buckets[i].Range, buckets[i].Count, count)
		}
	}
	if count, err := repo.TotalCount(ctx, "profile"); err != nil || count != 2 {
		t.Fatalf("检索总数 %d，错误 %v", count, err)
	}
}

func TestQACandidateReviewPreservesReviewAttributionAfterIndexing(t *testing.T) {
	db := testutil.NewTestDB(t, &model.QACandidate{})
	repo := NewQACandidateRepository(db)
	ctx := tenant.OnlyTenant(t.Context(), 1)
	rows := []*model.QACandidate{
		{SourceType: "manual", Question: "如何联系人工", Answer: "选择转人工", Status: "pending_review"},
		{SourceType: "crawl", Question: "如何查询订单", Answer: "打开订单列表", Status: "pending_review"},
	}
	if err := repo.CreateBatch(ctx, &rows); err != nil {
		t.Fatal(err)
	}
	pending, count, err := repo.List(ctx, "manual", "pending_review", 1, 10)
	if err != nil || count != 1 || len(pending) != 1 || pending[0].Question != rows[0].Question {
		t.Fatalf("待审问题 %+v，总数 %d，错误 %v", pending, count, err)
	}
	id := pending[0].ID
	if err := repo.UpdateReview(ctx, id, map[string]any{"status": "approved", "reviewer": "reviewer-1"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateStatus(ctx, id, "indexed"); err != nil {
		t.Fatal(err)
	}
	indexed, err := repo.GetByID(ctx, id)
	if err != nil || indexed == nil || indexed.Status != "indexed" || indexed.Reviewer != "reviewer-1" || indexed.Answer != rows[0].Answer {
		t.Fatalf("入库结果 %+v，错误 %v", indexed, err)
	}
}

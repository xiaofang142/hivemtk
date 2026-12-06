package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestFAQRepository_ListWithFilter_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.FAQEntry{})
	if err := db.Exec("TRUNCATE TABLE faq_entries RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate faq_entries: %v", err)
	}
	repo := NewFAQRepository(db)
	ctx := context.Background()

	seed := []model.FAQEntry{
		{TenantID: 1, Question: "本租户问题A", Answer: "答A"},
		{TenantID: 1, Question: "本租户问题B", Answer: "答B"},
		{TenantID: 9, Question: "他租户问题", Answer: "答C"},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("create seed %d: %v", i, err)
		}
	}

	entries, total, err := repo.ListWithFilter(ctx, FAQListParams{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 2 {
		t.Fatalf("total=%d, want 2（只应看到本租户）", total)
	}
	for _, e := range entries {
		if e.TenantID != 1 {
			t.Fatalf("串租户：返回了 tenant_id=%d 的问题 %q", e.TenantID, e.Question)
		}
	}
}

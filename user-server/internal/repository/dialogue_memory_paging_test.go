package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// 管理端把分页器画在对话记忆列表上，后端却只有 Limit 没有 Offset，
// 翻到第 2 页返回的仍是第 1 页 —— 分页器成了摆设。这条用例锁住真实分页。
func TestDialogueMemoryRepository_PagedReturnsDistinctPages(t *testing.T) {
	db := testutil.NewTestDB(t, &model.DialogueMemory{})
	if err := db.Exec("TRUNCATE TABLE dialogue_memories RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDialogueMemoryRepositoryWithDB(db)
	ctx := context.Background()

	const customer = "cust-page-test"
	for i := 0; i < 25; i++ {
		m := &model.DialogueMemory{
			SessionID:  "sess-" + string(rune('a'+i%26)),
			CustomerID: customer,
			Summary:    "记忆" + string(rune('a'+i%26)),
		}
		if err := db.Create(m).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	p1, total, err := repo.ListDialogueMemoriesByCustomerPaged(ctx, customer, 1, 10)
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	if total != 25 || len(p1) != 10 {
		t.Fatalf("page1 total=%d rows=%d, want 25/10", total, len(p1))
	}
	p2, _, err := repo.ListDialogueMemoriesByCustomerPaged(ctx, customer, 2, 10)
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	p3, _, err := repo.ListDialogueMemoriesByCustomerPaged(ctx, customer, 3, 10)
	if err != nil {
		t.Fatalf("page3: %v", err)
	}
	if len(p2) != 10 || len(p3) != 5 {
		t.Fatalf("page2=%d page3=%d, want 10/5", len(p2), len(p3))
	}

	seen := map[uint]bool{}
	for _, m := range append(append(append([]*model.DialogueMemory{}, p1...), p2...), p3...) {
		if seen[m.ID] {
			t.Fatalf("跨页重复行 id=%d", m.ID)
		}
		seen[m.ID] = true
	}
	if len(seen) != 25 {
		t.Fatalf("三页共 %d 条不重复，want 25", len(seen))
	}
}

package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// 分页器的总条数必须与页码无关：第 2 页的 total 也应是全表条数。
// 旧实现把 Offset/Limit 贴在同一条 query 上再 Count，COUNT 被带上分页子句，
// 第 2 页算出 total=0，前端分页器直接塌成 1 页（用户点不到第 2 页）。
func TestDouyinCardRepository_GetList_TotalIsPageIndependent(t *testing.T) {
	db := testutil.NewTestDB(t, &model.DouyinCard{})
	if err := db.Exec("TRUNCATE TABLE cards RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate: %v", err)
	}
	repo := NewDouyinCardRepository(db)
	ctx := context.Background()

	const n = 25
	for i := 0; i < n; i++ {
		c := &model.DouyinCard{Platform: model.CardPlatformDouyin, Title: "卡片" + string(rune('a'+i%26)), IsActive: true}
		if err := db.Create(c).Error; err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	p1, total1, err := repo.GetList(ctx, CardListFilter{Page: 1, PageSize: 10})
	if err != nil {
		t.Fatalf("page1: %v", err)
	}
	p2, total2, err := repo.GetList(ctx, CardListFilter{Page: 2, PageSize: 10})
	if err != nil {
		t.Fatalf("page2: %v", err)
	}
	p3, total3, err := repo.GetList(ctx, CardListFilter{Page: 3, PageSize: 10})
	if err != nil {
		t.Fatalf("page3: %v", err)
	}

	if total1 != n || total2 != n || total3 != n {
		t.Fatalf("total 应恒为 %d，实际 p1=%d p2=%d p3=%d", n, total1, total2, total3)
	}
	if len(p1) != 10 || len(p2) != 10 || len(p3) != 5 {
		t.Fatalf("行数 p1=%d p2=%d p3=%d, want 10/10/5", len(p1), len(p2), len(p3))
	}
	if p1[0].ID == p2[0].ID {
		t.Fatalf("第1页与第2页首行相同 id=%d，分页未生效", p1[0].ID)
	}
}

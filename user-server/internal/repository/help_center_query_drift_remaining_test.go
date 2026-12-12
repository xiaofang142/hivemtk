package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestRemainingStatDrift_HelpCenterTopArticlesRequiresPublicAndPublished(t *testing.T) {
	database := newRemainingStatDriftDB(t, &model.KnowledgeDocument{})
	ctx := tenant.WithTenantID(context.Background(), 861)
	foreignCtx := tenant.WithTenantID(context.Background(), 862)
	for _, fixture := range []struct {
		ctx     context.Context
		title   string
		visible bool
		status  string
		views   int64
	}{
		{ctx, "第一篇公开文章", true, "published", 30},
		{ctx, "第二篇公开文章", true, "published", 10},
		{ctx, "未公开的发布文章", false, "published", 900},
		{ctx, "可见草稿", true, "draft", 800},
		{ctx, "可见归档", true, "archived", 700},
		{foreignCtx, "其他租户文章", true, "published", 1000},
	} {
		if err := database.WithContext(fixture.ctx).Create(&model.KnowledgeDocument{
			Title: fixture.title, PublicVisible: fixture.visible, HCStatus: fixture.status, HCViews: fixture.views,
		}).Error; err != nil {
			t.Fatalf("写入帮助中心文章失败: %v", err)
		}
	}
	repo := NewHelpCenterRepositoryWithDB(database)
	rows, err := repo.TopArticlesByViews(ctx, 10)
	if err != nil {
		t.Fatalf("真实文档模型不含 deleted_at，热门文章查询必须成功: %v", err)
	}
	if len(rows) != 2 || rows[0].Title != "第一篇公开文章" || rows[0].Views != 30 || rows[1].Title != "第二篇公开文章" || rows[1].Views != 10 {
		t.Fatalf("热门文章应只按阅读量返回两篇公开已发布文章，实际 %+v", rows)
	}
	limited, err := repo.TopArticlesByViews(ctx, 1)
	if err != nil || len(limited) != 1 || limited[0].ID != rows[0].ID {
		t.Fatalf("limit=1 应返回阅读量最高的公开文章，实际 %+v，错误 %v", limited, err)
	}
	if err := repo.SetArticleVisibility(ctx, rows[0].ID, false); err != nil {
		t.Fatalf("下线热门文章失败: %v", err)
	}
	remaining, err := repo.TopArticlesByViews(ctx, 10)
	if err != nil || len(remaining) != 1 || remaining[0].ID != rows[1].ID {
		t.Fatalf("下线后热门列表应立即移除该文章，实际 %+v，错误 %v", remaining, err)
	}
	if _, err := repo.TopArticlesByViews(context.Background(), 10); err == nil {
		t.Fatal("缺少租户上下文时必须拒绝热门文章查询")
	}
}

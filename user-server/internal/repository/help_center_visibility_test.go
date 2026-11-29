// help_center_visibility_test.go 公开可见性与发布状态双列一致性回归（F-S017-02）。
//
// 公开列表/详情/分类聚合统一采用 AND 口径（public_visible=true 且 hc_status='published'）。
// 旧实现的 OR 谓词让 SetArticleVisibility(false) 返回 200 却仍可被公开读到；
// 同时 visible=true 又会把 draft/archived 文档直接暴露出去。
package repository

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func containsArticle(rows []HCArticleRowRepo, id uint64) bool {
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

func TestSetArticleVisibility_UnpublishRemovesFromAllPublicReads(t *testing.T) {
	db := testutil.NewTestDB(t, &model.KnowledgeDocument{}, &model.KnowledgeChunk{})
	ctx := context.Background()

	doc := model.KnowledgeDocument{
		Title:         "可见性回归文章",
		Category:      "使用指南",
		PublicVisible: true,
		HCStatus:      "published",
	}
	if err := db.WithContext(ctx).Create(&doc).Error; err != nil {
		t.Fatalf("种文档失败: %v", err)
	}
	if err := db.WithContext(ctx).Create(&model.KnowledgeChunk{
		DocumentID: doc.ID,
		ChunkIndex: 0,
		Content:    "正文",
		CharCount:  2,
	}).Error; err != nil {
		t.Fatalf("种切片失败: %v", err)
	}

	repo := NewHelpCenterRepositoryWithDB(db)
	if err := repo.SetArticleVisibility(ctx, doc.ID, false); err != nil {
		t.Fatalf("下线文章失败: %v", err)
	}

	var stored model.KnowledgeDocument
	if err := db.WithContext(ctx).First(&stored, doc.ID).Error; err != nil {
		t.Fatalf("读回文档失败: %v", err)
	}
	if stored.PublicVisible {
		t.Error("下线后 public_visible 仍为 true")
	}
	if stored.HCStatus == "published" {
		t.Error("下线后 hc_status 仍为 published ⇒ 两列没有同步写")
	}

	rows, _, err := repo.ListPublicArticles(ctx, "", "", 10)
	if err != nil {
		t.Fatalf("ListPublicArticles: %v", err)
	}
	if containsArticle(rows, doc.ID) {
		t.Error("下线后文章仍出现在公开列表里")
	}

	if _, err := repo.GetPublicArticle(ctx, doc.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("下线后公开详情返回 err=%v，期望 ErrRecordNotFound", err)
	}

	cats, err := repo.CategoryStats(ctx)
	if err != nil {
		t.Fatalf("CategoryStats: %v", err)
	}
	if len(cats) != 0 {
		t.Errorf("下线后分类聚合仍有 %d 行（%+v），期望 0", len(cats), cats)
	}
}

func TestSetArticleVisibility_RequiresBothFlagsForPublicReads(t *testing.T) {
	db := testutil.NewTestDB(t, &model.KnowledgeDocument{}, &model.KnowledgeChunk{})
	ctx := context.Background()

	// 两个历史不一致行：只有单侧标记为真。AND 口径下都不该公开。
	draftButVisible := model.KnowledgeDocument{
		Title:         "草稿但 public_visible",
		Category:      "使用指南",
		PublicVisible: true,
		HCStatus:      "draft",
	}
	publishedButInvisible := model.KnowledgeDocument{
		Title:         "已发布但 public_visible=false",
		Category:      "使用指南",
		PublicVisible: false,
		HCStatus:      "published",
	}
	if err := db.WithContext(ctx).Create(&draftButVisible).Error; err != nil {
		t.Fatalf("种 draft+visible 文档失败: %v", err)
	}
	if err := db.WithContext(ctx).Create(&publishedButInvisible).Error; err != nil {
		t.Fatalf("种 published+invisible 文档失败: %v", err)
	}

	repo := NewHelpCenterRepositoryWithDB(db)
	rows, _, err := repo.ListPublicArticles(ctx, "", "", 10)
	if err != nil {
		t.Fatalf("ListPublicArticles: %v", err)
	}
	if containsArticle(rows, draftButVisible.ID) || containsArticle(rows, publishedButInvisible.ID) {
		t.Errorf("单侧标记的文档被公开列表返回：rows=%+v（AND 口径失效）", rows)
	}
	if _, err := repo.GetPublicArticle(ctx, draftButVisible.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("draft+visible 详情返回 err=%v，期望 ErrRecordNotFound", err)
	}

	// visible=true 必须把两列一起置真，否则端点承诺的"发布"在 AND 口径下不生效。
	if err := repo.SetArticleVisibility(ctx, draftButVisible.ID, true); err != nil {
		t.Fatalf("发布草稿失败: %v", err)
	}
	rows, _, err = repo.ListPublicArticles(ctx, "", "", 10)
	if err != nil {
		t.Fatalf("发布后 ListPublicArticles: %v", err)
	}
	if !containsArticle(rows, draftButVisible.ID) {
		t.Error("visible=true 后文章仍不在公开列表里 ⇒ hc_status 没有同步成 published")
	}
	if _, err := repo.GetPublicArticle(ctx, draftButVisible.ID); err != nil {
		t.Errorf("visible=true 后公开详情返回 err=%v，期望可读", err)
	}
}

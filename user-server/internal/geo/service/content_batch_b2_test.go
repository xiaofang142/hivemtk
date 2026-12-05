package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/geo/dto"
	"hivemtk-user/internal/geo/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newBatchContentSvc(t *testing.T) *ContentService {
	t.Helper()
	db := geoTestDB(t)
	return NewContentService(
		repository.NewGeoArticleRepositoryWithDB(db),
		repository.NewGeoOptimizationRepositoryWithDB(db),
		repository.NewGeoAPICallRepositoryWithDB(db),
		newGeoKBRepo(db),
		repository.NewGeoConfigRepositoryWithDB(db),
		&LLMAdapter{},
	)
}

func TestGenerateContentBatch_BoundedAndPerItem(t *testing.T) {
	svc := newBatchContentSvc(t)
	res := svc.GenerateContentBatch(context.Background(), dto.BatchGenerateRequest{
		Keywords:  []string{"crm 对比", "crm 教程", "crm 推荐"},
		BrandName: "Acme",
		Lang:      "zh",
	})
	require.Len(t, res.Items, 3)
	assert.Equal(t, 3, res.Total)
	assert.Zero(t, res.TruncatedTo)
	for _, it := range res.Items {
		require.True(t, it.OK, "keyword=%s error=%s", it.Keyword, it.Error)
		require.NotNil(t, it.Article)
		assert.NotEmpty(t, it.Article.Title)
		assert.NotEmpty(t, it.Article.Content)
		assert.Equal(t, "heuristic_fallback", it.Article.Model)
	}
	assert.Equal(t, 3, res.Succeeded)
	assert.Equal(t, 0, res.Failed)
}

func TestGenerateContentBatch_Truncation(t *testing.T) {
	svc := newBatchContentSvc(t)
	kws := make([]string, 25)
	for i := range kws {
		kws[i] = "关键词占位"
	}
	res := svc.GenerateContentBatch(context.Background(), dto.BatchGenerateRequest{Keywords: kws})
	assert.Equal(t, 25, res.Total)
	assert.Equal(t, BatchGenerateMaxKeywords, res.TruncatedTo, "超上限必须显式回传截断值")
	assert.Len(t, res.Items, BatchGenerateMaxKeywords)
	assert.Equal(t, BatchGenerateMaxKeywords, res.Succeeded)
	assert.Zero(t, res.Failed)
	for _, item := range res.Items {
		require.True(t, item.OK, "keyword=%s error=%s", item.Keyword, item.Error)
		require.NotNil(t, item.Article)
		assert.Equal(t, "heuristic_fallback", item.Article.Model)
	}
}

func TestGenerateContentBatch_EmptyKeywords(t *testing.T) {
	svc := newBatchContentSvc(t)
	res := svc.GenerateContentBatch(context.Background(), dto.BatchGenerateRequest{})
	assert.Equal(t, 0, res.Total)
	assert.Empty(t, res.Items)
}

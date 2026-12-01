package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/geo/model"
)

type stubPipelinePublisher struct {
	platform string
	url      string
}

func (s stubPipelinePublisher) PlatformName() string { return s.platform }

func (s stubPipelinePublisher) Publish(context.Context, *model.GeoPlatformAccount, AdaptedContent) (string, error) {
	return s.url, nil
}

func TestPublishPipeline_LedgerWriteFailureSurfaced(t *testing.T) {
	svc, articleRepo, recordRepo := platformTestService(t)
	ctx := context.Background()

	if err := svc.accountRepo.Create(ctx, &model.GeoPlatformAccount{Platform: PlatformDevTo, AccountName: "dev"}); err != nil {
		t.Fatalf("建账号失败: %v", err)
	}
	article := &model.GeoArticle{Title: "管线记账", Content: "正文"}
	if err := articleRepo.Create(ctx, article); err != nil {
		t.Fatalf("建文章失败: %v", err)
	}

	pipeline := NewPublishPipeline(
		[]PlatformPublisher{stubPipelinePublisher{platform: PlatformDevTo, url: "https://dev.to/post/1"}},
		articleRepo, svc.accountRepo,
		&flakyPublishRecordRepo{GeoPublishRecordRepository: recordRepo, createErr: errors.New("db down")},
	)
	results, err := pipeline.Publish(ctx, PublishRequest{ArticleID: article.ID, Platforms: []string{PlatformDevTo}})
	if err != nil {
		t.Fatalf("管线发布失败: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("应有 1 条结果，实际 %d", len(results))
	}
	if !strings.Contains(results[0].Message, "发布记录写入失败") {
		t.Fatalf("记账失败应体现在结果里，实际 %+v", results[0])
	}
}

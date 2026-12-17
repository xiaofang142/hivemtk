package service

import (
	"context"
	"errors"
	"sync"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestFAWF07_CASPreventsStaleDraftOverwrite(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	ctx := context.Background()
	repo := repository.NewWorkflowVersionRepository(database)

	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf07-flow", Name: "草稿", Definition: workflowTestDefinition(),
	})
	if err != nil || created == nil {
		t.Fatalf("CreateVersion: %v %+v", err, created)
	}
	id := created.ID
	staleRevision := created.Revision

	stale := *created
	stale.Name = "旧草稿覆盖"
	rows, err := repo.UpdateDraft(ctx, &stale, staleRevision)
	if err != nil || rows != 1 {
		t.Fatalf("首次 UpdateDraft 应成功 1 行: rows=%d err=%v", rows, err)
	}
	rows, err = repo.UpdateDraft(ctx, &stale, staleRevision)
	if err != nil || rows != 0 {
		t.Fatalf("陈旧 Revision UpdateDraft 应 0 行: rows=%d err=%v", rows, err)
	}
	rows, err = repo.PublishDraft(ctx, id, staleRevision+1)
	if err != nil || rows != 1 {
		t.Fatalf("PublishDraft 应 1 行: rows=%d err=%v", rows, err)
	}
	rows, err = repo.UpdateDraft(ctx, &stale, staleRevision)
	if err != nil || rows != 0 {
		t.Fatalf("发布后陈旧草稿覆盖应 0 行: rows=%d err=%v", rows, err)
	}
	rows, err = repo.PublishDraft(ctx, id, staleRevision+2)
	if err != nil || rows != 0 {
		t.Fatalf("重复发布应 0 行: rows=%d err=%v", rows, err)
	}
}

func TestFAWF07_ServiceRejectsStaleUpdateAfterPublish(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	ctx := context.Background()
	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf07-flow2", Name: "草稿", Definition: workflowTestDefinition(),
	})
	if err != nil || created == nil {
		t.Fatalf("CreateVersion: %v %+v", err, created)
	}
	if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{ExpectedRevision: &created.Revision}); err != nil {
		t.Fatalf("PublishVersion: %v", err)
	}
	publishedRevision := created.Revision + 1
	if err := svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
		Name: "x", Definition: model.JSONMap{"nodes": []any{}, "edges": []any{}}, ExpectedRevision: &publishedRevision,
	}); !errors.Is(err, ErrPublishedVersionImmutable) {
		t.Fatalf("发布后改 definition 应 ErrPublishedVersionImmutable，实际 %v", err)
	}
	if err := svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
		Name: "v1-meta", Description: "meta only", Definition: workflowTestDefinition(), ExpectedRevision: &publishedRevision,
	}); err != nil {
		t.Fatalf("发布后同定义元数据更新应成功，实际 %v", err)
	}
	stored, err := svc.versionRepo.GetByID(ctx, created.ID)
	if err != nil || stored.Name != "v1-meta" {
		t.Fatalf("元数据应已更新: name=%v err=%v", stored.Name, err)
	}
}

func TestFAWF07_TwoConcurrentUpdatesOneConflict(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	ctx := context.Background()
	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf07-flow3", Name: "草稿", Definition: workflowTestDefinition(),
	})
	if err != nil || created == nil {
		t.Fatalf("CreateVersion: %v %+v", err, created)
	}
	repo := repository.NewWorkflowVersionRepository(database)
	staleRevision := created.Revision

	start := make(chan struct{})
	rowsOut := make([]int64, 2)
	errsOut := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			stale := *created
			stale.Name = string(rune('A' + i))
			rowsOut[i], errsOut[i] = repo.UpdateDraft(ctx, &stale, staleRevision)
		}(i)
	}
	close(start)
	wg.Wait()

	okCount, conflictCount := 0, 0
	for i := 0; i < 2; i++ {
		if errsOut[i] != nil {
			t.Fatalf("非预期错误: %v", errsOut[i])
		}
		switch {
		case rowsOut[i] == 1:
			okCount++
		case rowsOut[i] == 0:
			conflictCount++
		default:
			t.Fatalf("异常 rows=%d", rowsOut[i])
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("两相同 revision CAS 应恰 1 成功 1 落空, ok=%d conflict=%d", okCount, conflictCount)
	}
}

func TestFAWF07_ArchiveTransitionCAS(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	ctx := context.Background()
	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf07-flow4", Name: "草稿", Definition: workflowTestDefinition(),
	})
	if err != nil || created == nil {
		t.Fatalf("CreateVersion: %v %+v", err, created)
	}
	if err := svc.ArchiveVersion(ctx, created.ID); err != nil {
		t.Fatalf("首次归档: %v", err)
	}
	if err := svc.ArchiveVersion(ctx, created.ID); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("重复归档应 ErrVersionConflict，实际 %v", err)
	}
}

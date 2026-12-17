package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"

	"gorm.io/gorm"
)

func workflowRevisionDefinition(name string) map[string]any {
	return map[string]any{
		"nodes": []any{map[string]any{"id": "start", "type": "trigger", "name": name}},
		"edges": []any{},
	}
}

func TestWorkflowRevision_RequiresExplicitNonnegativeRevision(t *testing.T) {
	negative := -1
	for _, scenario := range []struct {
		name     string
		revision *int
	}{
		{name: "missing"},
		{name: "negative", revision: &negative},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			svc := &WorkflowOrchestratorService{}
			ctx := context.Background()
			if err := svc.UpdateVersion(ctx, 1, &dto.WorkflowVersionUpdateRequest{
				Name: "draft", Definition: workflowRevisionDefinition("draft"), ExpectedRevision: scenario.revision,
			}); !errors.Is(err, utils.ErrInvalidInput) {
				t.Fatalf("更新应先拒绝无效修订号，实际 %v", err)
			}
			if err := svc.PublishVersion(ctx, 1, &dto.WorkflowVersionPublishRequest{
				ExpectedRevision: scenario.revision,
			}); !errors.Is(err, utils.ErrInvalidInput) {
				t.Fatalf("发布应先拒绝无效修订号，实际 %v", err)
			}
		})
	}
	svc := &WorkflowOrchestratorService{}
	if err := svc.PublishVersion(context.Background(), 1, nil); !errors.Is(err, utils.ErrInvalidInput) {
		t.Fatalf("发布应拒绝 nil 请求，实际 %v", err)
	}
}

func TestWorkflowRevision_TwoEditorsRejectStaleUpdateAndPublish(t *testing.T) {
	svc, _ := setupWorkflowValidateSvc(t)
	ctx := context.Background()
	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "revision-two-editors", Name: "original", CreatedBy: "original-author",
		Definition: workflowRevisionDefinition("original"),
	})
	if err != nil {
		t.Fatalf("创建草稿失败: %v", err)
	}
	if created.Revision != 0 {
		t.Fatalf("新草稿应从 revision 0 开始，实际 %d", created.Revision)
	}
	checked, err := svc.GetVersion(ctx, created.ID)
	if err != nil {
		t.Fatalf("编辑者 A 预检查失败: %v", err)
	}
	secondDefinition := workflowRevisionDefinition("second-author")
	if err := svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
		Name: "second-author", Definition: secondDefinition, ExpectedRevision: &created.Revision,
	}); err != nil {
		t.Fatalf("编辑者 B 使用 revision 0 更新失败: %v", err)
	}
	if err := svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
		Name: "stale-first-author", Definition: checked.Definition, ExpectedRevision: &checked.Revision,
	}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("编辑者 A 陈旧更新应冲突，实际 %v", err)
	}
	if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{
		ExpectedRevision: &checked.Revision,
	}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("编辑者 A 陈旧确认不得发布 B 的定义，实际 %v", err)
	}
	stored, err := svc.GetVersion(ctx, created.ID)
	if err != nil {
		t.Fatalf("回读草稿失败: %v", err)
	}
	if stored.Revision != 1 || stored.Name != "second-author" || stored.Status != model.WorkflowStatusDraft ||
		stored.CreatedBy != "original-author" || !definitionEqual(stored.Definition, secondDefinition) {
		t.Fatalf("冲突后应保留 B 的 revision 1 草稿及创建者，实际 %+v", stored)
	}
	if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{
		ExpectedRevision: &stored.Revision,
	}); err != nil {
		t.Fatalf("明确确认最新 revision 后发布失败: %v", err)
	}
	published, err := svc.GetVersion(ctx, created.ID)
	if err != nil {
		t.Fatalf("回读发布版本失败: %v", err)
	}
	if published.Revision != 2 || published.Status != model.WorkflowStatusPublished {
		t.Fatalf("发布应递增 revision，实际 %+v", published)
	}
	if err := svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
		Name: "stale-metadata", Definition: stored.Definition, ExpectedRevision: &stored.Revision,
	}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("发布前修订号不得用于发布后同定义元数据更新，实际 %v", err)
	}
	if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{
		ExpectedRevision: &published.Revision,
	}); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("重复发布应冲突，实际 %v", err)
	}
}

func TestWorkflowRevision_AtomicWriteRejectsChangeAfterServiceRead(t *testing.T) {
	for _, operation := range []string{"update", "publish", "published-metadata", "archived-metadata"} {
		t.Run(operation, func(t *testing.T) {
			svc, database := setupWorkflowValidateSvc(t)
			ctx := context.Background()
			created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
				WorkflowID: "revision-interleave-" + operation, Name: "original", CreatedBy: "original-author",
				Definition: workflowRevisionDefinition("reviewed"),
			})
			if err != nil {
				t.Fatalf("创建草稿失败: %v", err)
			}
			if operation == "published-metadata" || operation == "archived-metadata" {
				if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{
					ExpectedRevision: &created.Revision,
				}); err != nil {
					t.Fatalf("准备发布版本失败: %v", err)
				}
				if operation == "archived-metadata" {
					if err := svc.ArchiveVersion(ctx, created.ID); err != nil {
						t.Fatalf("准备归档版本失败: %v", err)
					}
				}
			}
			checked, err := svc.GetVersion(ctx, created.ID)
			if err != nil {
				t.Fatalf("编辑者 A 预检查失败: %v", err)
			}
			secondDefinition := workflowRevisionDefinition("second-author")
			if operation == "published-metadata" || operation == "archived-metadata" {
				secondDefinition = checked.Definition
			}
			injected := false
			var competingError error
			callbackName := "test:workflow-revision-" + operation
			if err := database.Callback().Update().Before("gorm:update").Register(callbackName, func(tx *gorm.DB) {
				if injected || tx.Statement.Table != "workflow_versions" {
					return
				}
				injected = true
				competingError = svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
					Name: "second-author", Definition: secondDefinition, ExpectedRevision: &checked.Revision,
				})
			}); err != nil {
				t.Fatalf("注册确定性交错失败: %v", err)
			}
			t.Cleanup(func() {
				if err := database.Callback().Update().Remove(callbackName); err != nil {
					t.Errorf("移除交错回调失败: %v", err)
				}
			})
			if operation == "publish" {
				err = svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{ExpectedRevision: &checked.Revision})
			} else {
				err = svc.UpdateVersion(ctx, created.ID, &dto.WorkflowVersionUpdateRequest{
					Name: "stale-first-author", Definition: checked.Definition, ExpectedRevision: &checked.Revision,
				})
			}
			if !injected || competingError != nil {
				t.Fatalf("B 必须在 A 读取后、原子写前成功更新，injected=%v err=%v", injected, competingError)
			}
			if !errors.Is(err, ErrVersionConflict) {
				t.Fatalf("原子写必须拒绝读取后漂移的 revision，实际 %v", err)
			}
			stored, err := svc.GetVersion(ctx, created.ID)
			if err != nil {
				t.Fatalf("回读冲突结果失败: %v", err)
			}
			if stored.Revision != checked.Revision+1 || stored.Name != "second-author" || stored.Status != checked.Status ||
				stored.CreatedBy != "original-author" || !definitionEqual(stored.Definition, secondDefinition) {
				t.Fatalf("A 的冲突不得覆盖 B 内容或发布漂移定义，实际 %+v", stored)
			}
		})
	}
}

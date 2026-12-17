package repository

import (
	"context"
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestWorkflowRevisionRepository_TenantAndRevisionFence(t *testing.T) {
	database := testutil.NewTestDBOrSkip(t, &model.WorkflowVersion{})
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	ownerContext := tenant.WithTenantID(context.Background(), 71)
	otherContext := tenant.WithTenantID(context.Background(), 72)
	repo := NewWorkflowVersionRepository(database)
	for _, operation := range []string{"draft", "metadata", "publish"} {
		t.Run(operation, func(t *testing.T) {
			version := &model.WorkflowVersion{
				WorkflowID: "repo-revision-" + operation, Version: 1, Name: "original", CreatedBy: "original-author",
				Status:     model.WorkflowStatusDraft,
				Definition: model.JSONMap{"nodes": []any{map[string]any{"id": "start", "type": "trigger"}}},
			}
			if operation == "metadata" {
				version.Status = model.WorkflowStatusPublished
			}
			if err := repo.Save(ownerContext, version); err != nil {
				t.Fatalf("准备租户版本失败: %v", err)
			}
			mutate := func(ctx context.Context, expected int) (int64, error) {
				submitted := *version
				submitted.Name = "updated"
				submitted.TenantID = 72
				submitted.CreatedBy = "other-author"
				switch operation {
				case "draft":
					return repo.UpdateDraft(ctx, &submitted, expected)
				case "metadata":
					submitted.Definition = model.JSONMap{"nodes": []any{map[string]any{"id": "unreviewed", "type": "trigger"}}}
					return repo.UpdateMetadataCAS(ctx, &submitted, expected)
				default:
					return repo.PublishDraft(ctx, version.ID, expected)
				}
			}
			if rows, err := mutate(otherContext, 0); err != nil || rows != 0 {
				t.Fatalf("其他租户必须不能更新相同 ID/revision，rows=%d err=%v", rows, err)
			}
			tenant.SetMode(tenant.ModeOff)
			foreignRows, foreignError := mutate(otherContext, 0)
			tenant.SetMode(tenant.ModeOn)
			if foreignError != nil || foreignRows != 0 {
				t.Fatalf("停用租户回调后显式 tenant 条件仍须拒绝跨租户，rows=%d err=%v", foreignRows, foreignError)
			}
			if rows, err := mutate(context.Background(), 0); err == nil || rows != 0 {
				t.Fatalf("缺租户上下文不得写入，rows=%d err=%v", rows, err)
			}
			if rows, err := mutate(ownerContext, 0); err != nil || rows != 1 {
				t.Fatalf("所属租户 revision 0 应成功一次，rows=%d err=%v", rows, err)
			}
			if rows, err := mutate(ownerContext, 0); err != nil || rows != 0 {
				t.Fatalf("旧修订再次提交必须失败，rows=%d err=%v", rows, err)
			}
			stored, err := repo.GetByID(ownerContext, version.ID)
			if err != nil {
				t.Fatalf("回读版本失败: %v", err)
			}
			if stored.Revision != 1 || stored.TenantID != 71 || stored.CreatedBy != "original-author" {
				t.Fatalf("成功写应仅递增一次修订且保留归属，实际 %+v", stored)
			}
			if !reflect.DeepEqual(stored.Definition, version.Definition) {
				t.Fatalf("元数据或发布操作不得改写定义，实际 %+v", stored.Definition)
			}
			if operation != "publish" {
				rows, err := repo.TransitionStatus(ownerContext, version.ID, version.Status, model.WorkflowStatusArchived)
				if err != nil || rows != 1 {
					t.Fatalf("准备同修订不同状态失败，rows=%d err=%v", rows, err)
				}
			}
			if rows, err := mutate(ownerContext, stored.Revision); err != nil || rows != 0 {
				t.Fatalf("当前修订正确但状态已变更时仍须拒绝，rows=%d err=%v", rows, err)
			}
		})
	}
}

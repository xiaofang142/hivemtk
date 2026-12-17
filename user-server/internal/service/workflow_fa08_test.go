package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils"
)

func TestFAWF08_EmptyDraftAllowedStrictPublishRejects(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	ctx := context.Background()

	empty := map[string]any{"nodes": []any{}, "edges": []any{}}
	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf08-empty", Name: "空草稿", Definition: empty,
	})
	if err != nil || created == nil {
		t.Fatalf("空 definition 应能存为 draft: err=%v created=%+v", err, created)
	}
	if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{ExpectedRevision: &created.Revision}); !errors.Is(err, utils.ErrInvalidInput) {
		t.Fatalf("空定义发布应被严格校验拒绝 ErrInvalidInput, 实际 %v", err)
	}
}

func TestFAWF08_MalformedDraftStillRejected(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	svc.nodeRegistry = newValidationRegistry()
	ctx := context.Background()

	badType := workflowTestDefinition()
	nodes := badType["nodes"].([]any)
	n0 := nodes[0].(map[string]any)
	n0["type"] = "bogus"
	if _, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf08-badtype", Name: "未知类型", Definition: badType,
	}); !errors.Is(err, utils.ErrInvalidInput) {
		t.Fatalf("未知节点类型应在草稿创建时被拒 ErrInvalidInput, 实际 %v", err)
	}

	badAction := workflowTestDefinition()
	nodes = badAction["nodes"].([]any)
	n1 := nodes[1].(map[string]any)
	n1["config"] = map[string]any{"action_type": "bogus_action"}
	if _, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf08-badaction", Name: "未知动作", Definition: badAction,
	}); !errors.Is(err, utils.ErrInvalidInput) {
		t.Fatalf("未知 action_type 应在草稿创建时被拒 ErrInvalidInput, 实际 %v", err)
	}
}

func TestFAWF08_NormalDefinitionStillWorks(t *testing.T) {
	svc, database := setupWorkflowDeepService(t)
	if svc == nil || database == nil {
		t.Skip("测试库不可用")
	}
	ctx := context.Background()
	created, err := svc.CreateVersion(ctx, &dto.WorkflowVersionCreateRequest{
		WorkflowID: "wf08-normal", Name: "正常", Definition: workflowTestDefinition(),
	})
	if err != nil || created == nil {
		t.Fatalf("正常定义应能创建: err=%v created=%+v", err, created)
	}
	if err := svc.PublishVersion(ctx, created.ID, &dto.WorkflowVersionPublishRequest{ExpectedRevision: &created.Revision}); err != nil {
		t.Fatalf("正常定义应能发布: %v", err)
	}
}

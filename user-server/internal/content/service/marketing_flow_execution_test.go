package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/content/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"github.com/stretchr/testify/require"
)

// 恢复保留原图和绝对dueAt，重复触发不创建第二份运行。
func TestDurableMarketingFlow_RestartDeadlineAndDuplicate(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MarketingFlow{}, &model.FlowExecution{}, &model.FlowNodeAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 771)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	encoded, _ := json.Marshal(model.FlowDefinition{Nodes: []model.FlowNode{{ID: "start", Type: "trigger", NextNodes: []string{"wait"}}, {ID: "wait", Type: "delay", Config: map[string]any{"duration": 60}}}})
	graph := string(encoded)
	flow := &model.MarketingFlow{TenantID: 771, Name: "durable", Status: model.FlowStatusActive, Version: 1, FlowData: graph, CreatedBy: 17}
	require.NoError(t, database.WithContext(ctx).Create(flow).Error)
	key, err := flowTriggerKey(ctx, flow, "event-a", "buyer-a")
	require.NoError(t, err)
	input, _ := json.Marshal(map[string]any{"order": "fixture"})
	row := &model.FlowExecution{FlowID: flow.ID, FlowVersion: flow.Version, GraphSnapshot: flow.FlowData, InputSnapshot: string(input), TriggerKey: &key, TriggerID: "event-a", UserID: "buyer-a", Status: "running"}
	created, err := svc.executionRepo.CreateDurable(ctx, row)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, svc.executeDurableFlow(ctx, row))
	var stored model.FlowExecution
	require.NoError(t, database.WithContext(ctx).First(&stored, row.ID).Error)
	require.Equal(t, "waiting", stored.Status)
	require.NotNil(t, stored.DueAt)
	originalDue := *stored.DueAt
	duplicate := &model.FlowExecution{FlowID: flow.ID, FlowVersion: 1, GraphSnapshot: flow.FlowData, InputSnapshot: string(input), TriggerKey: &key, TriggerID: "event-a", UserID: "buyer-a", Status: "running"}
	created, err = svc.executionRepo.CreateDurable(ctx, duplicate)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, row.ID, duplicate.ID)
	restarted := NewMarketingFlowService(newMarketingFlowDeps(database))
	count, err := restarted.ResumeDue(ctx, flow.ID, 17, false)
	require.NoError(t, err)
	require.Zero(t, count)
	require.NoError(t, database.WithContext(ctx).First(&stored, row.ID).Error)
	require.True(t, stored.DueAt.Equal(originalDue))
	before := time.Now().Add(-time.Second)
	require.NoError(t, database.WithContext(ctx).Model(&model.FlowExecution{}).Where("id = ?", row.ID).Update("due_at", before).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.FlowNodeAttempt{}).Where("execution_id = ? AND node_id = ?", row.ID, "wait").Update("due_at", before).Error)
	count, err = restarted.ResumeDue(ctx, flow.ID, 17, false)
	require.NoError(t, err)
	require.Equal(t, 1, count)
	require.NoError(t, database.WithContext(ctx).First(&stored, row.ID).Error)
	require.Equal(t, "completed", stored.Status)
	var nodes int64
	require.NoError(t, database.WithContext(ctx).Model(&model.FlowNodeAttempt{}).Where("execution_id = ?", row.ID).Count(&nodes).Error)
	require.EqualValues(t, 2, nodes)
	count, err = restarted.ResumeDue(ctx, flow.ID, 17, false)
	require.NoError(t, err)
	require.Zero(t, count)
}

// 已提交派发而结果未保存的节点恢复后不再执行。
func TestDurableMarketingFlow_UnknownDispatchCannotReplay(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MarketingFlow{}, &model.FlowExecution{}, &model.FlowNodeAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 772)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	encoded, _ := json.Marshal(model.FlowDefinition{Nodes: []model.FlowNode{{ID: "start", Type: "trigger"}}})
	graph := string(encoded)
	flow := &model.MarketingFlow{TenantID: 772, Name: "unknown", Status: model.FlowStatusActive, Version: 1, FlowData: graph, CreatedBy: 17}
	require.NoError(t, database.WithContext(ctx).Create(flow).Error)
	key, err := flowTriggerKey(ctx, flow, "event-b", "buyer-b")
	require.NoError(t, err)
	row := &model.FlowExecution{FlowID: flow.ID, FlowVersion: 1, GraphSnapshot: graph, InputSnapshot: "{}", TriggerKey: &key, TriggerID: "event-b", UserID: "buyer-b", Status: "running"}
	_, err = svc.executionRepo.CreateDurable(ctx, row)
	require.NoError(t, err)
	require.NoError(t, database.WithContext(ctx).Create(&model.FlowNodeAttempt{TenantID: 772, ExecutionID: row.ID, NodeID: "start", State: "dispatch_committed"}).Error)
	require.NoError(t, svc.executeDurableFlow(ctx, row))
	var stored model.FlowExecution
	require.NoError(t, database.WithContext(ctx).First(&stored, row.ID).Error)
	require.Equal(t, "outcome_unknown", stored.Status)
	_, err = svc.ResumeDue(tenant.WithTenantID(t.Context(), 773), flow.ID, 17, true)
	require.Error(t, err)
}

// 流程编辑令版本自增后，同一稳定事件仍被唯一栅栏拦住，不会创建第二条运行。
// 若把 flow.Version 塞回 flowTriggerKey，key2 != key1，本用例即红（F-S049-03）。
func TestDurableMarketingFlow_DuplicateTriggerSurvivesFlowVersionBump(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MarketingFlow{}, &model.FlowExecution{}, &model.FlowNodeAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 781)
	svc := NewMarketingFlowService(newMarketingFlowDeps(database))
	encoded, _ := json.Marshal(model.FlowDefinition{Nodes: []model.FlowNode{{ID: "start", Type: "trigger", NextNodes: []string{"wait"}}, {ID: "wait", Type: "delay", Config: map[string]any{"duration": 60}}}})
	graph := string(encoded)
	flow := &model.MarketingFlow{TenantID: 781, Name: "durable-version", Status: model.FlowStatusActive, Version: 1, FlowData: graph, CreatedBy: 17}
	require.NoError(t, database.WithContext(ctx).Create(flow).Error)
	key1, err := flowTriggerKey(ctx, flow, "event-version", "buyer-version")
	require.NoError(t, err)
	input, _ := json.Marshal(map[string]any{"order": "fixture"})
	first := &model.FlowExecution{FlowID: flow.ID, FlowVersion: flow.Version, GraphSnapshot: flow.FlowData, InputSnapshot: string(input), TriggerKey: &key1, TriggerID: "event-version", UserID: "buyer-version", Status: "running"}
	created, err := svc.executionRepo.CreateDurable(ctx, first)
	require.NoError(t, err)
	require.True(t, created)

	updated, err := svc.UpdateFlow(ctx, flow.ID, 17, true, &UpdateFlowRequest{Name: "renamed"})
	require.NoError(t, err)
	require.Equal(t, flow.Version+1, updated.Version, "UpdateFlow 必须自增版本，后续判据才有意义")
	var storedFlow model.MarketingFlow
	require.NoError(t, database.WithContext(ctx).First(&storedFlow, flow.ID).Error)
	require.Equal(t, flow.Version+1, storedFlow.Version, "版本自增必须落库")

	key2, err := flowTriggerKey(ctx, updated, "event-version", "buyer-version")
	require.NoError(t, err)
	require.Equal(t, key1, key2, "版本变化不得改变幂等键（F-S049-03）")

	duplicate := &model.FlowExecution{FlowID: flow.ID, FlowVersion: updated.Version, GraphSnapshot: updated.FlowData, InputSnapshot: string(input), TriggerKey: &key2, TriggerID: "event-version", UserID: "buyer-version", Status: "running"}
	created, err = svc.executionRepo.CreateDurable(ctx, duplicate)
	require.NoError(t, err)
	require.False(t, created, "改名后同一事件不得创建第二条运行")
	require.Equal(t, first.ID, duplicate.ID, "应返回既有的那条运行")
}

// 纯函数判据：钉住幂等键的输入集合，显式排除 flow.Version。
func TestFlowTriggerKeyInputs(t *testing.T) {
	ctx := func(id uint) context.Context { return tenant.WithTenantID(context.Background(), id) }
	base := &model.MarketingFlow{ID: 42, TenantID: 781, Version: 1}
	baseKey, err := flowTriggerKey(ctx(781), base, "event", "buyer")
	require.NoError(t, err)

	t.Run("version does not affect key", func(t *testing.T) {
		bumped := *base
		bumped.Version = 99
		key, err := flowTriggerKey(ctx(781), &bumped, "event", "buyer")
		require.NoError(t, err)
		require.Equal(t, baseKey, key)
	})

	t.Run("identity inputs change key", func(t *testing.T) {
		otherFlow := *base
		otherFlow.ID = 43
		cases := []struct {
			name      string
			ctx       context.Context
			flow      *model.MarketingFlow
			triggerID string
			userID    string
		}{
			{"tenant", ctx(782), base, "event", "buyer"},
			{"flow id", ctx(781), &otherFlow, "event", "buyer"},
			{"trigger id", ctx(781), base, "event-2", "buyer"},
			{"user id", ctx(781), base, "event", "buyer-2"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				key, err := flowTriggerKey(tc.ctx, tc.flow, tc.triggerID, tc.userID)
				require.NoError(t, err)
				require.NotEqual(t, baseKey, key)
			})
		}
	})

	t.Run("missing identifiers rejected", func(t *testing.T) {
		cases := []struct {
			name      string
			ctx       context.Context
			triggerID string
			userID    string
		}{
			{"empty trigger id", ctx(781), "", "buyer"},
			{"empty user id", ctx(781), "event", ""},
			{"no tenant", context.Background(), "event", "buyer"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				key, err := flowTriggerKey(tc.ctx, base, tc.triggerID, tc.userID)
				require.Error(t, err)
				require.Empty(t, key)
			})
		}
	})
}

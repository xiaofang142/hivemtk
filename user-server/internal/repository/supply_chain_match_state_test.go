package repository_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainMatchStateRepository_DurableDueSelectionAndRetry(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 73)
	database := testutil.NewTestDB(t, &model.SupplyChainTask{}, &model.SupplyChainMatchTaskState{}).WithContext(ctx)
	base := time.Now().Add(-time.Minute)
	for index, task := range []model.SupplyChainTask{
		{ID: "match-task-1", TenantID: 73, EventID: "event-1", SystemMessageID: 901, ChannelAccountID: "11", AgentID: 1, Status: model.SupplyChainStatusComplete},
		{ID: "match-task-2", TenantID: 73, EventID: "event-2", SystemMessageID: 902, ChannelAccountID: "11", AgentID: 1, Status: model.SupplyChainStatusComplete},
		{ID: "match-task-3", TenantID: 73, EventID: "event-3", SystemMessageID: 903, ChannelAccountID: "11", AgentID: 1, Status: model.SupplyChainStatusPending},
	} {
		task.CreatedAt = base.Add(time.Duration(index) * time.Second)
		task.UpdatedAt = task.CreatedAt
		if err := database.Create(&task).Error; err != nil {
			t.Fatalf("create task %d: %v", index, err)
		}
	}
	stateRepository := repository.NewSupplyChainMatchTaskStateRepositoryWithDB(database)
	due, err := stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 73, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 2 || due[0] != "match-task-1" || due[1] != "match-task-2" {
		t.Fatalf("expected both completed tasks oldest first, got %v", due)
	}
	if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 73, "match-task-1", model.SupplyChainMatchTaskStateCompleted, "ignored"); err != nil {
		t.Fatal(err)
	}
	due, err = stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 73, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0] != "match-task-2" {
		t.Fatalf("completed task must be durably skipped, got %v", due)
	}
	if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 73, "match-task-2", model.SupplyChainMatchTaskStateRetryable, "model_timeout"); err != nil {
		t.Fatal(err)
	}
	var state model.SupplyChainMatchTaskState
	if err := database.Where("tenant_id = ? AND task_id = ?", 73, "match-task-2").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.Status != model.SupplyChainMatchTaskStateRetryable || state.FailureCode != "model_timeout" || state.Attempts != 1 {
		t.Fatalf("unexpected retryable state %+v", state)
	}
	if state.NextRetryAt == nil || !state.NextRetryAt.After(time.Now().Add(30*time.Second)) {
		t.Fatalf("first retry must be deferred by backoff, got %+v", state.NextRetryAt)
	}
	due, err = stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 73, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("retryable task inside backoff window must not be due, got %v", due)
	}
	if err := database.Model(&model.SupplyChainMatchTaskState{}).Where("tenant_id = ? AND task_id = ?", 73, "match-task-2").Update("next_retry_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	due, err = stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 73, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 || due[0] != "match-task-2" {
		t.Fatalf("retryable task past backoff deadline must be due, got %v", due)
	}
	if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 73, "match-task-2", model.SupplyChainMatchTaskStateCompleted, "cleared"); err != nil {
		t.Fatal(err)
	}
	if err := database.Where("tenant_id = ? AND task_id = ?", 73, "match-task-2").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.Status != model.SupplyChainMatchTaskStateCompleted || state.FailureCode != "" || state.Attempts != 2 {
		t.Fatalf("unexpected completed state %+v", state)
	}
	due, err = stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 73, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("all completed tasks must be skipped, got %v", due)
	}
	for attempt := 2; attempt < int(model.SupplyChainMatchTaskStateMaxAttempts); attempt++ {
		if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 73, "match-task-2", model.SupplyChainMatchTaskStateRetryable, "model_timeout"); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Model(&model.SupplyChainMatchTaskState{}).Where("tenant_id = ? AND task_id = ?", 73, "match-task-2").Update("next_retry_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	due, err = stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 73, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("exhausted task must not be rescheduled, got %v", due)
	}
	if err := database.Where("tenant_id = ? AND task_id = ?", 73, "match-task-2").First(&state).Error; err != nil {
		t.Fatal(err)
	}
	if state.Status != model.SupplyChainMatchTaskStateExhausted || state.Attempts != model.SupplyChainMatchTaskStateMaxAttempts {
		t.Fatalf("expected exhausted terminal state, got %+v", state)
	}
	if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 74, "match-task-2", model.SupplyChainMatchTaskStateCompleted, ""); !errors.Is(err, repository.ErrSupplyChainMatchStateInvalid) {
		t.Fatalf("cross-tenant write must fail, got %v", err)
	}
	if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 73, "match-task-3", model.SupplyChainMatchTaskStateCompleted, ""); !errors.Is(err, repository.ErrSupplyChainMatchStateInvalid) {
		t.Fatalf("incomplete task must not be marked matched, got %v", err)
	}
}

func TestSupplyChainMatchStateRepository_QueueRecomputeResetsAffectedTasks(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 75)
	database := testutil.NewTestDB(t, &model.SupplyChainTask{}, &model.SupplyChainTaskItem{}, &model.SupplyChainMatchTaskState{}).WithContext(ctx)
	base := time.Now().Add(-time.Minute)
	tasks := []model.SupplyChainTask{
		{ID: "recompute-task-1", TenantID: 75, EventID: "event-1", SystemMessageID: 911, ChannelAccountID: "11", AgentID: 1, Status: model.SupplyChainStatusComplete},
		{ID: "recompute-task-2", TenantID: 75, EventID: "event-2", SystemMessageID: 912, ChannelAccountID: "11", AgentID: 1, Status: model.SupplyChainStatusComplete},
		{ID: "recompute-task-3", TenantID: 75, EventID: "event-3", SystemMessageID: 913, ChannelAccountID: "11", AgentID: 1, Status: model.SupplyChainStatusPending},
	}
	for index, task := range tasks {
		task.CreatedAt = base.Add(time.Duration(index) * time.Second)
		task.UpdatedAt = task.CreatedAt
		if err := database.Create(&task).Error; err != nil {
			t.Fatalf("create task %d: %v", index, err)
		}
	}
	taskItems := []model.SupplyChainTaskItem{
		{TenantID: 75, TaskID: "recompute-task-1", Ordinal: 1, ItemID: "item-1"},
		{TenantID: 75, TaskID: "recompute-task-2", Ordinal: 1, ItemID: "item-2"},
		{TenantID: 75, TaskID: "recompute-task-3", Ordinal: 1, ItemID: "item-3"},
	}
	for index := range taskItems {
		if err := database.Create(&taskItems[index]).Error; err != nil {
			t.Fatalf("create task item %d: %v", index, err)
		}
	}
	stateRepository := repository.NewSupplyChainMatchTaskStateRepositoryWithDB(database)
	for _, taskID := range []string{"recompute-task-1", "recompute-task-2"} {
		if err := stateRepository.RecordSupplyChainMatchTaskState(ctx, 75, taskID, model.SupplyChainMatchTaskStateCompleted, ""); err != nil {
			t.Fatal(err)
		}
	}
	due, err := stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 75, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 0 {
		t.Fatalf("completed tasks must not be due before recompute, got %v", due)
	}
	if err := stateRepository.QueueSupplyChainMatchRecompute(ctx, 75, []string{"item-1", "item-2", "", "item-1", strings.Repeat("x", 65)}); err != nil {
		t.Fatal(err)
	}
	due, err = stateRepository.ListDueSupplyChainMatchTaskIDs(ctx, 75, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 2 || due[0] != "recompute-task-1" || due[1] != "recompute-task-2" {
		t.Fatalf("queued recompute must make completed tasks due again, got %v", due)
	}
	var remaining int64
	if err := database.Model(&model.SupplyChainMatchTaskState{}).Where("tenant_id = ?", 75).Count(&remaining).Error; err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("recompute must clear queued state rows, got %d remaining", remaining)
	}
	if err := stateRepository.QueueSupplyChainMatchRecompute(ctx, 75, nil); err != nil {
		t.Fatal(err)
	}
	if err := stateRepository.QueueSupplyChainMatchRecompute(ctx, 76, []string{"item-1"}); !errors.Is(err, repository.ErrSupplyChainMatchStateInvalid) {
		t.Fatalf("cross-tenant recompute must fail, got %v", err)
	}
}

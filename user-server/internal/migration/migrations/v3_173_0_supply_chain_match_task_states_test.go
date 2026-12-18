package migrations

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainMatchTaskStatesMigrationEnforcesTaskTenantAndStatus(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912016)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainMatchTaskStatesMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("撮合任务状态迁移应可重复执行: %v", err)
	}
	agent := model.SupplyChainAgent{TenantID: 912016, Name: "match-state-agent", Status: model.SupplyChainStatusActive}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	binding := model.SupplyChainAccountBinding{TenantID: 912016, ChannelAccountID: "match-state-account", AgentID: agent.ID, Enabled: true, Version: 1}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	task := model.SupplyChainTask{ID: "match-state-task", TenantID: 912016, EventID: "match-state-event", SystemMessageID: 912016, ChannelAccountID: binding.ChannelAccountID, Status: model.SupplyChainStatusComplete}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	valid := model.SupplyChainMatchTaskState{TenantID: 912016, TaskID: task.ID, Status: model.SupplyChainMatchTaskStateCompleted, Attempts: 1}
	if err := database.WithContext(ctx).Create(&valid).Error; err != nil {
		t.Fatalf("有效撮合任务状态应可持久化: %v", err)
	}
	orphan := model.SupplyChainMatchTaskState{TenantID: 912016, TaskID: "missing-task", Status: model.SupplyChainMatchTaskStateCompleted, Attempts: 1}
	supplyChainAssertReferenceRejected(t, database, &orphan, "撮合任务状态不得引用不存在的任务")
	crossTenant := model.SupplyChainMatchTaskState{TenantID: 912017, TaskID: task.ID, Status: model.SupplyChainMatchTaskStateCompleted, Attempts: 1}
	supplyChainAssertReferenceRejected(t, database, &crossTenant, "撮合任务状态不得引用其他租户的任务")
	invalidStatus := model.SupplyChainMatchTaskState{TenantID: 912016, TaskID: "invalid-status-task", Status: "unknown", Attempts: 1}
	supplyChainAssertReferenceRejected(t, database, &invalidStatus, "撮合任务状态必须为完整或可重试")
}

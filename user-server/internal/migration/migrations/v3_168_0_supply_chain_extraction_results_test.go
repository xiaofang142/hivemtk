package migrations

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainExtractionResultsMigrationEnforcesTaskTenantAndPayload(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912014)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainExtractionResultsMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("提取结果迁移应可重复执行: %v", err)
	}
	agent := model.SupplyChainAgent{TenantID: 912014, Name: "extraction-result-agent", Status: model.SupplyChainStatusActive}
	if err := database.WithContext(ctx).Create(&agent).Error; err != nil {
		t.Fatal(err)
	}
	binding := model.SupplyChainAccountBinding{TenantID: 912014, ChannelAccountID: "extraction-result-account", AgentID: agent.ID, Enabled: true, Version: 1}
	if err := database.WithContext(ctx).Create(&binding).Error; err != nil {
		t.Fatal(err)
	}
	task := model.SupplyChainTask{ID: "extraction-result-task", TenantID: 912014, EventID: "extraction-result-event", SystemMessageID: 912014, ChannelAccountID: binding.ChannelAccountID, Status: model.SupplyChainStatusRunning}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	valid := model.SupplyChainExtractionResult{TenantID: 912014, TaskID: task.ID, ModelVersion: "synthetic-model-v1", ResultJSON: "{}"}
	if err := database.WithContext(ctx).Create(&valid).Error; err != nil {
		t.Fatalf("有效提取结果快照应可持久化: %v", err)
	}
	orphan := model.SupplyChainExtractionResult{TenantID: 912014, TaskID: "missing-task", ModelVersion: "synthetic-model-v1", ResultJSON: "{}"}
	supplyChainAssertReferenceRejected(t, database, &orphan, "提取结果不得引用不存在的任务")
	crossTenant := model.SupplyChainExtractionResult{TenantID: 912015, TaskID: task.ID, ModelVersion: "synthetic-model-v1", ResultJSON: "{}"}
	supplyChainAssertReferenceRejected(t, database, &crossTenant, "提取结果不得引用其他租户的任务")
	blankModel := model.SupplyChainExtractionResult{TenantID: 912014, TaskID: "unused-task", ModelVersion: "  ", ResultJSON: "{}"}
	supplyChainAssertReferenceRejected(t, database, &blankModel, "提取结果必须记录模型版本")
}

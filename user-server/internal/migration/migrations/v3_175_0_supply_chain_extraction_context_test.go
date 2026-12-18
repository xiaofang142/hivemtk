package migrations

import (
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainExtractionContextMigrationAddsColumnsIdempotently(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(t.Context(), 912018)
	if err := NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	legacyTask := model.SupplyChainTask{
		ID:               "context-migration-legacy-task",
		TenantID:         912018,
		EventID:          "context-migration-legacy-event",
		SystemMessageID:  912018,
		ChannelAccountID: "context-migration-account",
		Status:           model.SupplyChainStatusPending,
	}
	if err := database.WithContext(ctx).Create(&legacyTask).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Exec(`ALTER TABLE supply_chain_tasks
		DROP COLUMN IF EXISTS context_snapshot_json,
		DROP COLUMN IF EXISTS context_snapshot_hash,
		DROP COLUMN IF EXISTS context_message_count,
		DROP COLUMN IF EXISTS context_coverage,
		DROP COLUMN IF EXISTS context_truncated,
		DROP COLUMN IF EXISTS context_unprocessed,
		DROP COLUMN IF EXISTS context_start_at,
		DROP COLUMN IF EXISTS context_end_at`).Error; err != nil {
		t.Fatal(err)
	}

	migration := NewSupplyChainExtractionContextMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("首次执行应补齐任务上下文列: %v", err)
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("重复执行应保持幂等: %v", err)
	}

	type columnDefinition struct {
		ColumnName    string
		DataType      string
		UDTName       string
		ColumnDefault *string
		IsNullable    string
	}
	var columns []columnDefinition
	if err := database.Raw(`SELECT column_name, data_type, udt_name, column_default, is_nullable
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'supply_chain_tasks'
		AND column_name IN ('context_snapshot_json', 'context_snapshot_hash', 'context_message_count', 'context_coverage', 'context_truncated', 'context_unprocessed', 'context_start_at', 'context_end_at')
		ORDER BY column_name`).Scan(&columns).Error; err != nil {
		t.Fatal(err)
	}
	if len(columns) != 8 {
		t.Fatalf("任务上下文迁移必须创建全部八列，实际=%d: %+v", len(columns), columns)
	}
	expectedTypes := map[string]string{
		"context_snapshot_json": "jsonb",
		"context_snapshot_hash": "bpchar",
		"context_message_count": "int8",
		"context_coverage":      "varchar",
		"context_truncated":     "bool",
		"context_unprocessed":   "text",
		"context_start_at":      "timestamptz",
		"context_end_at":        "timestamptz",
	}
	for _, column := range columns {
		expectedNullable := "NO"
		if column.ColumnName == "context_start_at" || column.ColumnName == "context_end_at" {
			expectedNullable = "YES"
		}
		if column.UDTName != expectedTypes[column.ColumnName] || column.IsNullable != expectedNullable {
			t.Fatalf("上下文列类型或非空约束错误: %+v", column)
		}
	}

	var restoredTask model.SupplyChainTask
	if err := database.WithContext(ctx).First(&restoredTask, "id = ? AND tenant_id = ?", legacyTask.ID, legacyTask.TenantID).Error; err != nil {
		t.Fatalf("迁移后旧任务必须可读取: %v", err)
	}
	if restoredTask.ID != legacyTask.ID || restoredTask.ContextSnapshotJSON != "{}" || restoredTask.ContextMessageCount != 0 || restoredTask.ContextTruncated {
		t.Fatalf("旧任务上下文默认值不正确: %+v", restoredTask)
	}

	var snapshotDefault string
	if err := database.Raw(`SELECT column_default FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_tasks' AND column_name = 'context_snapshot_json'`).Scan(&snapshotDefault).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snapshotDefault, "{}") {
		t.Fatalf("上下文 JSON 列必须有空对象默认值: %q", snapshotDefault)
	}
}

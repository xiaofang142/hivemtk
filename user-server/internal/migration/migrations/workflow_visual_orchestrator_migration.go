package migrations

import (
	"context"
	"fmt"
	"hivemtk-user/internal/migration"

	"gorm.io/gorm"
)

// WorkflowVisualOrchestratorMigration 可视化工作流编排器迁移
type WorkflowVisualOrchestratorMigration struct {
	db *gorm.DB
}

func NewWorkflowVisualOrchestratorMigration(db *gorm.DB) *WorkflowVisualOrchestratorMigration {
	return &WorkflowVisualOrchestratorMigration{db: db}
}

func (m *WorkflowVisualOrchestratorMigration) Version() string {
	return "v1.8.0"
}

func (m *WorkflowVisualOrchestratorMigration) Name() string {
	return "可视化工作流编排器"
}

func (m *WorkflowVisualOrchestratorMigration) Description() string {
	return "新增工作流版本表、执行实例表，支持可视化编排器的版本管理与执行监控"
}

// Up 逐条执行建表/加列/建索引 DDL。任一条失败立即返回首个错误：
// 原先的裸 m.db.Exec 丢弃了全部 15 条语句的 Error，版本照样被记为 completed，
// 后续 Dependent 的业务表可能在"成功"的迁移记录下根本不存在（F-S025-08）。
func (m *WorkflowVisualOrchestratorMigration) Up(ctx context.Context) error {
	if m.db == nil {
		return fmt.Errorf("workflow 编排器迁移：db 未初始化")
	}
	db := m.db.WithContext(ctx)

	steps := []struct {
		name string
		sql  string
	}{
		{"create workflow_versions", `
			CREATE TABLE IF NOT EXISTS workflow_versions (
				id BIGSERIAL PRIMARY KEY,
				workflow_id VARCHAR(64) NOT NULL,
				version INT NOT NULL,
				name VARCHAR(200) NOT NULL,
				description TEXT,
				definition JSONB NOT NULL,
				status VARCHAR(16) NOT NULL DEFAULT 'draft', -- draft/published/archived
				changelog TEXT,
				created_by VARCHAR(64),
				created_at TIMESTAMPTZ DEFAULT now(),
				updated_at TIMESTAMPTZ DEFAULT now(),
				UNIQUE (workflow_id, version)
			)`},
		{"add workflow_versions.updated_at", "ALTER TABLE workflow_versions ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT now()"},
		{"add workflow_versions.created_at", "ALTER TABLE workflow_versions ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ DEFAULT now()"},
		{"create idx_workflow_versions_wf_id", "CREATE INDEX IF NOT EXISTS idx_workflow_versions_wf_id ON workflow_versions(workflow_id)"},
		{"create idx_workflow_versions_status", "CREATE INDEX IF NOT EXISTS idx_workflow_versions_status ON workflow_versions(status)"},
		{"create workflow_executions", `
			CREATE TABLE IF NOT EXISTS workflow_executions (
				id BIGSERIAL PRIMARY KEY,
				workflow_id VARCHAR(64) NOT NULL,
				version INT NOT NULL,
				trigger_payload JSONB,
				status VARCHAR(16) NOT NULL, -- running/completed/failed/terminated
				current_node_id VARCHAR(64),
				context JSONB, -- 运行时上下文 (变量、循环计数等)
				started_at TIMESTAMPTZ DEFAULT now(),
				finished_at TIMESTAMPTZ,
				error TEXT,
				created_at TIMESTAMPTZ DEFAULT now(),
				updated_at TIMESTAMPTZ DEFAULT now()
			)`},
		{"add workflow_executions.created_at", "ALTER TABLE workflow_executions ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ DEFAULT now()"},
		{"add workflow_executions.updated_at", "ALTER TABLE workflow_executions ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ DEFAULT now()"},
		{"create idx_workflow_executions_wf_id", "CREATE INDEX IF NOT EXISTS idx_workflow_executions_wf_id ON workflow_executions(workflow_id)"},
		{"create idx_workflow_executions_status", "CREATE INDEX IF NOT EXISTS idx_workflow_executions_status ON workflow_executions(status)"},
		{"create idx_workflow_executions_started", "CREATE INDEX IF NOT EXISTS idx_workflow_executions_started ON workflow_executions(started_at DESC)"},
		{"create workflow_node_executions", `
			CREATE TABLE IF NOT EXISTS workflow_node_executions (
				id BIGSERIAL PRIMARY KEY,
				execution_id BIGINT NOT NULL REFERENCES workflow_executions(id) ON DELETE CASCADE,
				node_id VARCHAR(64) NOT NULL,
				node_type VARCHAR(32) NOT NULL, -- trigger/action/condition/subflow
				node_name VARCHAR(200),
				input_data JSONB,
				output_data JSONB,
				status VARCHAR(16) NOT NULL, -- pending/running/completed/failed/skipped
				started_at TIMESTAMPTZ,
				finished_at TIMESTAMPTZ,
				duration_ms INT,
				error TEXT,
				created_at TIMESTAMPTZ DEFAULT now()
			)`},
		{"add workflow_node_executions.created_at", "ALTER TABLE workflow_node_executions ADD COLUMN IF NOT EXISTS created_at TIMESTAMPTZ DEFAULT now()"},
		{"create idx_wf_node_exec_exec_id", "CREATE INDEX IF NOT EXISTS idx_wf_node_exec_exec_id ON workflow_node_executions(execution_id)"},
		{"create idx_wf_node_exec_node_id", "CREATE INDEX IF NOT EXISTS idx_wf_node_exec_node_id ON workflow_node_executions(node_id)"},
	}

	for _, step := range steps {
		if err := db.Exec(step.sql).Error; err != nil {
			return fmt.Errorf("workflow 编排器迁移 %s 失败: %w", step.name, err)
		}
	}
	return nil
}

func (m *WorkflowVisualOrchestratorMigration) Down(ctx context.Context) error {
	declineTableDrop(m.Version(), "workflow_node_executions", "workflow_executions", "workflow_versions")
	return nil
}

var _ migration.Migration = (*WorkflowVisualOrchestratorMigration)(nil)

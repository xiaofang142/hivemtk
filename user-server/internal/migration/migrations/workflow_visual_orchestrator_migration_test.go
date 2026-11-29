package migrations

// F-S025-08：workflow 编排器迁移的 15 条 DDL 原先全部是裸 m.db.Exec，Error 被丢弃，
// 版本照样记 completed。这里用一条连不通的 DSN 构造「第一条 DDL 必失败」，
// 钉住 Up 必须把首个错误返回（修复前 Up 返回 nil）。

import (
	"context"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestWorkflowVisualOrchestratorUpPropagatesDDLError(t *testing.T) {
	// port=1 无监听：连接立即被拒，不依赖测试库。
	// DisableAutomaticPing 让 gorm.Open 本身不报错，把失败留给 Up 里的 Exec。
	gdb, err := gorm.Open(
		postgres.Open("host=127.0.0.1 port=1 user=u password=p dbname=d sslmode=disable connect_timeout=1"),
		&gorm.Config{DisableAutomaticPing: true},
	)
	if err != nil {
		t.Fatalf("构造失败连接 gorm.DB 失败（不应在此失败）: %v", err)
	}

	m := NewWorkflowVisualOrchestratorMigration(gdb)
	err = m.Up(context.Background())
	if err == nil {
		t.Fatal("Up 在首条 DDL 失败时返回 nil：迁移会被记为 completed，workflow 表可能根本不存在")
	}
	if !strings.Contains(err.Error(), "create workflow_versions") {
		t.Fatalf("错误应标明失败步骤 create workflow_versions，实际: %v", err)
	}
}

func TestWorkflowVisualOrchestratorNilDBFails(t *testing.T) {
	m := NewWorkflowVisualOrchestratorMigration(nil)
	if err := m.Up(context.Background()); err == nil {
		t.Fatal("db 为 nil 时 Up 必须返回错误，而不是静默成功")
	}
}

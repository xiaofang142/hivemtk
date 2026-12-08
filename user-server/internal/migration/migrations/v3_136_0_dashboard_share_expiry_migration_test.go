package migrations

import (
	"context"
	"testing"

	opsmodel "hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestDashboardShareExpiryMigration(t *testing.T) {
	if testing.Short() {
		t.Skip("需要测试库")
	}
	database := testutil.NewTestDBOrSkip(t, &opsmodel.DashboardScreen{})
	ctx := context.Background()

	if err := database.Migrator().DropColumn(&opsmodel.DashboardScreen{}, "share_expires_at"); err != nil {
		t.Fatalf("预置删除 dashboard_screens.share_expires_at 列失败: %v", err)
	}

	m := NewDashboardShareExpiryMigration(database)
	if err := m.Up(ctx); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatalf("幂等重入失败: %v", err)
	}
	if !database.Migrator().HasColumn(&opsmodel.DashboardScreen{}, "share_expires_at") {
		t.Fatal("share_expires_at 列缺失")
	}

	var isNullable string
	if err := database.Raw(`
		SELECT is_nullable FROM information_schema.columns
		WHERE table_name = 'dashboard_screens' AND column_name = 'share_expires_at'`).
		Row().Scan(&isNullable); err != nil {
		t.Fatalf("读列元数据失败: %v", err)
	}
	if isNullable != "YES" {
		t.Fatalf("share_expires_at 应可空，got is_nullable=%s", isNullable)
	}

	screen := &opsmodel.DashboardScreen{Name: "迁移兼容", Code: "share-mig-compat"}
	if err := database.Create(screen).Error; err != nil {
		t.Fatalf("插入存量形态行失败: %v", err)
	}
	var stored opsmodel.DashboardScreen
	if err := database.First(&stored, screen.ID).Error; err != nil {
		t.Fatalf("读取大屏失败: %v", err)
	}
	if stored.ShareExpiresAt != nil {
		t.Fatalf("既有行应保持 NULL（默认不过期），got %v", stored.ShareExpiresAt)
	}

	if err := m.Down(ctx); err != nil {
		t.Fatalf("Down 不应报错: %v", err)
	}
	if !database.Migrator().HasColumn(&opsmodel.DashboardScreen{}, "share_expires_at") {
		t.Fatal("Down 不应删列")
	}
}

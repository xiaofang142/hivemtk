package migrations

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestCustomerProfileTasksMigration(t *testing.T) {
	database := testutil.NewTestDB(t)
	ctx := tenant.WithSystemScope(context.Background())
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	entry, ok := registry.Get("v3.139.0")
	if !ok {
		t.Fatal("画像持久任务迁移应注册")
	}
	if err := entry.Up(ctx); err != nil {
		t.Fatalf("创建画像持久任务表失败 %v", err)
	}
	if err := entry.Up(ctx); err != nil {
		t.Fatalf("重复执行画像持久任务迁移应成功 %v", err)
	}
	if !database.Migrator().HasTable(&model.CustomerProfileTask{}) {
		t.Fatal("应创建画像持久任务表")
	}
	for _, column := range []string{"requested_model", "model", "model_fallback_reason"} {
		if !database.Migrator().HasColumn(&model.CustomerProfileTask{}, column) {
			t.Fatalf("画像任务表应保存模型选择字段 %s", column)
		}
	}
	if err := database.WithContext(tenant.OnlyTenant(context.Background(), 7)).Create(&model.CustomerProfileTask{
		TenantID: 7, HubID: 101, SessionKey: "profile-session", Status: model.CustomerProfileTaskPending, NextAttemptAt: time.Now(),
	}).Error; err != nil {
		t.Fatalf("画像持久任务应能按租户写入 %v", err)
	}
}

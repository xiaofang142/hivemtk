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

func TestCustomerProfileTasksMigrationUpgradesOnlyBoundAgentEnum(t *testing.T) {
	database := prepareAgentEnumMigrationDB(t)
	ctx := tenant.WithSystemScope(context.Background())
	database = database.WithContext(ctx)
	for _, statement := range []string{
		`CREATE TYPE agent_type_enum AS ENUM ('sales', 'customer_service', 'hybrid', 'lead_mining')`,
		`CREATE TABLE ai_agents (agent_type varchar(32))`,
		`INSERT INTO ai_agents VALUES ('lead_mining')`,
	} {
		if err := database.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	entry := NewCustomerProfileTasksMigration(database)
	if err := entry.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if count := enumLabelCount(t, database, "agent_type_enum"); count != 4 {
		t.Fatalf("未使用的枚举不应被修改，实际 %d 个值", count)
	}
	if err := database.Exec(`ALTER TABLE ai_agents ALTER COLUMN agent_type TYPE agent_type_enum USING agent_type::agent_type_enum`).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := entry.Up(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Exec(`INSERT INTO ai_agents VALUES (?)`, string(model.AgentTypeCustomerProfile)).Error; err != nil {
		t.Fatal(err)
	}
	var agentTypes []string
	if err := database.Raw(`SELECT agent_type::text FROM ai_agents ORDER BY agent_type::text`).Scan(&agentTypes).Error; err != nil {
		t.Fatal(err)
	}
	if len(agentTypes) != 2 || agentTypes[0] != "customer_profile" || agentTypes[1] != "lead_mining" {
		t.Fatalf("升级后智能体类型有误 %v", agentTypes)
	}
}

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

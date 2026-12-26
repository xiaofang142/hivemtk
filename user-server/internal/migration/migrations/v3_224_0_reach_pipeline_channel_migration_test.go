package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestReachPipelineChannelMigration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ReachPipeline{}, &model.ReachJob{})
	migrationInstance := NewReachPipelineChannelMigration(database)
	if migrationInstance.Version() != "v3.224.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.224.0"); !ok || registered == nil {
		t.Fatalf("v3.224.0 not registered: %v", ok)
	}
	ctx := tenant.WithSystemScope(context.Background())
	for _, table := range []string{"reach_pipelines", "reach_jobs"} {
		if err := database.Exec("ALTER TABLE " + table + " DROP COLUMN IF EXISTS channel").Error; err != nil {
			t.Fatalf("prepare pre-migration schema: %v", err)
		}
	}
	rawPipe := model.ReachPipeline{TenantID: 1, Name: "raw", GroupCode: "sms"}
	canonicalPipe := model.ReachPipeline{TenantID: 1, Name: "canonical", GroupCode: "sagex"}
	if err := database.WithContext(ctx).Omit("channel").Create(&rawPipe).Error; err != nil {
		t.Fatalf("create raw pipeline: %v", err)
	}
	if err := database.WithContext(ctx).Omit("channel").Create(&canonicalPipe).Error; err != nil {
		t.Fatalf("create canonical pipeline: %v", err)
	}
	if err := database.WithContext(ctx).Model(&rawPipe).UpdateColumn("group_code", "douyin").Error; err != nil {
		t.Fatalf("prepare raw pipeline: %v", err)
	}
	job := model.ReachJob{TenantID: 1, PipelineID: rawPipe.ID, GroupCode: "sms", CustomerID: "c-1", State: "pending"}
	if err := database.WithContext(ctx).Omit("channel").Create(&job).Error; err != nil {
		t.Fatalf("create raw job: %v", err)
	}
	if err := database.WithContext(ctx).Model(&job).UpdateColumn("group_code", "xiaohongshu").Error; err != nil {
		t.Fatalf("prepare raw job: %v", err)
	}
	if err := migrationInstance.Up(context.Background()); err != nil {
		t.Fatalf("migration up: %v", err)
	}
	var storedRawPipe model.ReachPipeline
	if err := database.WithContext(ctx).First(&storedRawPipe, rawPipe.ID).Error; err != nil {
		t.Fatalf("load raw pipeline: %v", err)
	}
	if storedRawPipe.Channel != "douyin" {
		t.Fatalf("raw pipeline channel = %q", storedRawPipe.Channel)
	}
	var storedCanonicalPipe model.ReachPipeline
	if err := database.WithContext(ctx).First(&storedCanonicalPipe, canonicalPipe.ID).Error; err != nil {
		t.Fatalf("load canonical pipeline: %v", err)
	}
	if storedCanonicalPipe.Channel != "" {
		t.Fatalf("canonical pipeline channel = %q", storedCanonicalPipe.Channel)
	}
	var storedJob model.ReachJob
	if err := database.WithContext(ctx).First(&storedJob, job.ID).Error; err != nil {
		t.Fatalf("load raw job: %v", err)
	}
	if storedJob.Channel != "xiaohongshu" {
		t.Fatalf("raw job channel = %q", storedJob.Channel)
	}
	if err := migrationInstance.Down(context.Background()); err != nil {
		t.Fatalf("migration down: %v", err)
	}
	if !database.Migrator().HasColumn(&model.ReachPipeline{}, "channel") || !database.Migrator().HasColumn(&model.ReachJob{}, "channel") {
		t.Fatal("model-owned channel columns must remain after rollback")
	}
	if err := migrationInstance.Down(nil); err == nil {
		t.Fatal("nil context down must fail")
	}
}

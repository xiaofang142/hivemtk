package migrations

import (
	"context"
	"testing"

	"hivemtk-user/internal/migration"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestReachPipelineMissingChannelMigration(t *testing.T) {
	database := testutil.NewTestDB(t, &model.ReachPipeline{}, &model.ReachJob{})
	migrationInstance := NewReachPipelineMissingChannelMigration(database)
	if migrationInstance.Version() != "v3.225.0" {
		t.Fatalf("version = %s", migrationInstance.Version())
	}
	if err := migrationInstance.Up(nil); err == nil {
		t.Fatal("nil context must fail")
	}
	registry := migration.NewMigrationRegistry()
	RegisterMigrations(registry, database)
	if registered, ok := registry.Get("v3.225.0"); !ok || registered == nil {
		t.Fatalf("v3.225.0 not registered: %v", ok)
	}
	ctx := tenant.WithSystemScope(context.Background())
	missing := model.ReachPipeline{TenantID: 1, Name: "missing", GroupCode: "sagex", Channel: "", Status: "active"}
	valid := model.ReachPipeline{TenantID: 1, Name: "valid", GroupCode: "wecom", Channel: "wecom", Status: "active"}
	for _, pipe := range []*model.ReachPipeline{&missing, &valid} {
		if err := database.WithContext(ctx).Create(pipe).Error; err != nil {
			t.Fatalf("create pipeline: %v", err)
		}
	}
	if err := database.WithContext(ctx).Model(&missing).UpdateColumn("channel", "").Error; err != nil {
		t.Fatalf("clear channel: %v", err)
	}
	job := model.ReachJob{TenantID: 1, PipelineID: missing.ID, GroupCode: "sagex", Channel: "", CustomerID: "c-1", State: "pending"}
	if err := database.WithContext(ctx).Create(&job).Error; err != nil {
		t.Fatalf("create job: %v", err)
	}
	if err := migrationInstance.Up(context.Background()); err != nil {
		t.Fatalf("migration up: %v", err)
	}
	var storedMissing model.ReachPipeline
	if err := database.WithContext(ctx).First(&storedMissing, missing.ID).Error; err != nil {
		t.Fatalf("load missing pipeline: %v", err)
	}
	if storedMissing.Status != "archived" {
		t.Fatalf("missing pipeline status = %q", storedMissing.Status)
	}
	var storedValid model.ReachPipeline
	if err := database.WithContext(ctx).First(&storedValid, valid.ID).Error; err != nil {
		t.Fatalf("load valid pipeline: %v", err)
	}
	if storedValid.Status != "active" {
		t.Fatalf("valid pipeline status = %q", storedValid.Status)
	}
	var storedJob model.ReachJob
	if err := database.WithContext(ctx).First(&storedJob, job.ID).Error; err != nil {
		t.Fatalf("load job: %v", err)
	}
	if storedJob.State != "cancelled" {
		t.Fatalf("missing channel job state = %q", storedJob.State)
	}
	if err := migrationInstance.Down(context.Background()); err != nil {
		t.Fatalf("migration down: %v", err)
	}
	if err := migrationInstance.Down(nil); err == nil {
		t.Fatal("nil context down must fail")
	}
}

package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestExternalImportJobRepositoryScopesRequestReceiptByTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.ExternalImportJob{})
	repo := NewExternalImportJobRepository(db)
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	ctx41 := tenant.OnlyTenant(context.Background(), 41)
	ctx42 := tenant.OnlyTenant(context.Background(), 42)

	job41 := &model.ExternalImportJob{JobNo: "EXT-41", ProductID: "kb-1", Source: "custom", RequestID: "request-same", RequestHash: "hash-41", Payload: "{}", ResultPayload: "{}"}
	job42 := &model.ExternalImportJob{JobNo: "EXT-42", ProductID: "kb-1", Source: "custom", RequestID: "request-same", RequestHash: "hash-42", Payload: "{}", ResultPayload: "{}"}
	if err := repo.Create(ctx41, job41); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx42, job42); err != nil {
		t.Fatal(err)
	}

	got41, err := repo.FindByRequestID(ctx41, "request-same")
	if err != nil || got41.JobNo != "EXT-41" || got41.TenantID != 41 {
		t.Fatalf("tenant 41 must read its own receipt: %+v, %v", got41, err)
	}
	got42, err := repo.FindByRequestID(ctx42, "request-same")
	if err != nil || got42.JobNo != "EXT-42" || got42.TenantID != 42 {
		t.Fatalf("tenant 42 must read its own receipt: %+v, %v", got42, err)
	}

	if err := repo.UpdateStatusByJobNo(ctx41, "EXT-41", map[string]any{"status": "completed"}); err != nil {
		t.Fatal(err)
	}
	got42, err = repo.FindByRequestID(ctx42, "request-same")
	if err != nil {
		t.Fatal(err)
	}
	if got42.Status == "completed" {
		t.Fatal("tenant-scoped update must not modify another tenant receipt")
	}
}

package service

import (
	"context"
	"testing"

	knowledgerepo "hivemtk-user/internal/aiagent/knowledge/repository"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func setupRagConfigServiceTestDB(t *testing.T) *gorm.DB {
	return testutil.NewTestDB(t, &model.RagProduct{})
}

func TestRagConfigService_UpdateIsActive(t *testing.T) {
	ctx := context.Background()
	db := setupRagConfigServiceTestDB(t)
	repo := knowledgerepo.NewRagConfigRepository(db)
	svc := NewRagConfigService(repo, nil, nil, nil)

	product := &model.RagProduct{
		Name:        "Toggle Product",
		VectorTable: "vec_service_toggle",
		IsActive:    true,
	}
	if err := repo.CreateRagProduct(ctx, product); err != nil {
		t.Fatalf("CreateRagProduct() error = %v", err)
	}

	disable := &model.RagProduct{ID: product.ID, Name: product.Name, IsActive: false, IsActiveSet: true}
	if err := svc.UpdateRagProduct(ctx, disable); err != nil {
		t.Fatalf("disable UpdateRagProduct() error = %v", err)
	}
	inactive, err := repo.FindRagProductByIDOnly(ctx, product.ID)
	if err != nil || inactive == nil {
		t.Fatalf("FindRagProductByIDOnly() = %v, %v", inactive, err)
	}
	if inactive.IsActive {
		t.Fatal("service disable did not persist is_active=false")
	}

	rename := &model.RagProduct{ID: product.ID, Name: "Renamed Toggle Product"}
	if err := svc.UpdateRagProduct(ctx, rename); err != nil {
		t.Fatalf("omitted-state UpdateRagProduct() error = %v", err)
	}
	stillInactive, err := repo.FindRagProductByIDOnly(ctx, product.ID)
	if err != nil || stillInactive == nil {
		t.Fatalf("FindRagProductByIDOnly() = %v, %v", stillInactive, err)
	}
	if stillInactive.IsActive {
		t.Fatal("omitted is_active changed disabled product back to active")
	}
	if stillInactive.Name != "Renamed Toggle Product" {
		t.Fatalf("Name = %q", stillInactive.Name)
	}

	enable := &model.RagProduct{ID: product.ID, Name: rename.Name, IsActive: true, IsActiveSet: true}
	if err := svc.UpdateRagProduct(ctx, enable); err != nil {
		t.Fatalf("enable UpdateRagProduct() error = %v", err)
	}
	active, err := repo.GetRagProductByID(ctx, product.ID)
	if err != nil || active == nil {
		t.Fatalf("GetRagProductByID() = %v, %v", active, err)
	}
	if !active.IsActive {
		t.Fatal("service enable did not persist is_active=true")
	}
}

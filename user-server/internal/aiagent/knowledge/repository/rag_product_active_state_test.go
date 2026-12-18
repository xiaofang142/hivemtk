package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

func TestRagConfigRepository_UpdateIsActive(t *testing.T) {
	repo, _ := setupRagConfigRepository(t)
	ctx := context.Background()

	product := &model.RagProduct{
		Name:        "Toggle Product",
		VectorTable: "vec_toggle_product",
		IsActive:    true,
	}
	if err := repo.CreateRagProduct(ctx, product); err != nil {
		t.Fatalf("CreateRagProduct() error = %v", err)
	}

	product.IsActive = false
	product.IsActiveSet = true
	if err := repo.UpdateRagProduct(ctx, product); err != nil {
		t.Fatalf("disable UpdateRagProduct() error = %v", err)
	}
	inactive, err := repo.FindRagProductByIDOnly(ctx, product.ID)
	if err != nil || inactive == nil {
		t.Fatalf("FindRagProductByIDOnly() = %v, %v", inactive, err)
	}
	if inactive.IsActive {
		t.Fatal("explicit is_active=false was not persisted")
	}
	if _, err := repo.GetRagProductByID(ctx, product.ID); err == nil {
		t.Fatal("inactive product should not be returned by GetRagProductByID")
	}

	omitted := &model.RagProduct{ID: product.ID, Name: "Toggle Product Renamed"}
	if err := repo.UpdateRagProduct(ctx, omitted); err != nil {
		t.Fatalf("omitted-state UpdateRagProduct() error = %v", err)
	}
	stillInactive, err := repo.FindRagProductByIDOnly(ctx, product.ID)
	if err != nil || stillInactive == nil {
		t.Fatalf("FindRagProductByIDOnly() = %v, %v", stillInactive, err)
	}
	if stillInactive.IsActive {
		t.Fatal("omitted is_active must preserve false")
	}

	product.IsActive = true
	product.IsActiveSet = true
	if err := repo.UpdateRagProduct(ctx, product); err != nil {
		t.Fatalf("enable UpdateRagProduct() error = %v", err)
	}
	active, err := repo.GetRagProductByID(ctx, product.ID)
	if err != nil || active == nil {
		t.Fatalf("GetRagProductByID() = %v, %v", active, err)
	}
	if !active.IsActive {
		t.Fatal("explicit is_active=true was not persisted")
	}
}

package repository_test

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainAccountGroupRepository_ReplaceMembersRejectsNonAdminInsideTransaction(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.SupplyChainAccountNotificationGroup{}).WithContext(ctx)
	staff := model.SystemUser{TenantID: 7, Username: "supply-chain-group-staff", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true}
	if err := database.Create(&staff).Error; err != nil {
		t.Fatal(err)
	}
	groupRepository := repository.NewSupplyChainAccountGroupRepositoryWithDB(database)
	_, err := groupRepository.ReplaceMembers(ctx, staff.ID, model.SupplyChainAccountNotificationGroup{TenantID: 7, Version: 1}, []string{"31"}, []uint{staff.ID}, "staff attempt")
	if !errors.Is(err, repository.ErrSupplyChainAccountGroupAdminForbidden) {
		t.Fatalf("transaction must reject a non-admin before any write, got %v", err)
	}
	var groups int64
	if err := database.Model(&model.SupplyChainAccountNotificationGroup{}).Count(&groups).Error; err != nil {
		t.Fatal(err)
	}
	if groups != 0 {
		t.Fatalf("non-admin transaction must create no group, got %d", groups)
	}
}

func TestSupplyChainAccountGroupTenantAdminCheckRejectsCrossTenantActor(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.SupplyChainAccountNotificationGroup{}).WithContext(ctx)
	admin := model.SystemUser{TenantID: 8, Username: "supply-chain-group-other-tenant-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	if err := database.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	groupRepository := repository.NewSupplyChainAccountGroupRepositoryWithDB(database)
	_, err := groupRepository.ReplaceMembers(ctx, admin.ID, model.SupplyChainAccountNotificationGroup{TenantID: 7, Version: 1}, []string{"31"}, []uint{admin.ID}, "cross-tenant attempt")
	if !errors.Is(err, repository.ErrSupplyChainAccountGroupAdminForbidden) {
		t.Fatalf("same-tenant admin row is required before writes, got %v", err)
	}
}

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

func TestSupplyChainAccountGroupRepository_ReplaceMembersRejectsDisabledChannelAccount(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.ChannelAccount{}, &model.SupplyChainAccountNotificationGroup{}).WithContext(ctx)
	admin := model.SystemUser{TenantID: 7, Username: "supply-chain-group-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "synthetic-admin-wecom"}}
	if err := database.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 31, TenantID: 7, Name: "disabled-account", Type: "dm", Status: 0, IdentifyCode: "synthetic-disabled-group-account", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	groupRepository := repository.NewSupplyChainAccountGroupRepositoryWithDB(database)
	_, err := groupRepository.ReplaceMembers(ctx, admin.ID, model.SupplyChainAccountNotificationGroup{TenantID: 7, Version: 1}, []string{"31"}, []uint{admin.ID}, "disabled account")
	if !errors.Is(err, repository.ErrSupplyChainAccountGroupConflict) {
		t.Fatalf("disabled channel account must be rejected for account group replace, got %v", err)
	}
	var groups int64
	if err := database.Model(&model.SupplyChainAccountNotificationGroup{}).Count(&groups).Error; err != nil {
		t.Fatal(err)
	}
	if groups != 0 {
		t.Fatalf("disabled account must not create group, got %d", groups)
	}
}

func TestSupplyChainAccountGroupRepository_ListGroupsReturnsTenantScopedAscending(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t, &model.SystemUser{}, &model.SupplyChainAccountNotificationGroup{}).WithContext(ctx)
	admin := model.SystemUser{TenantID: 7, Username: "supply-chain-group-list-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	if err := database.Create(&admin).Error; err != nil {
		t.Fatal(err)
	}
	for _, group := range []model.SupplyChainAccountNotificationGroup{
		{TenantID: 7, GroupID: "group-b", Version: 1, CreatedBy: admin.ID},
		{TenantID: 7, GroupID: "group-a", Version: 2, CreatedBy: admin.ID},
		{TenantID: 8, GroupID: "group-foreign", Version: 1, CreatedBy: admin.ID},
	} {
		if err := database.Create(&group).Error; err != nil {
			t.Fatal(err)
		}
	}
	groupRepository := repository.NewSupplyChainAccountGroupRepositoryWithDB(database)
	groups, err := groupRepository.ListGroups(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 || groups[0].GroupID != "group-a" || groups[1].GroupID != "group-b" {
		t.Fatalf("list must return only current tenant groups ordered by group id, got %+v", groups)
	}
}

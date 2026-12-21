package repository_test

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainTaskRepository_AcceptsPersistedLegacyScopeAfterBindingMovesToAgentGroup(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainTask{},
	)
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "legacy-account", Type: "dm", Status: 1, IdentifyCode: "legacy-account-41", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "legacy-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	agentGroup := repository.SupplyChainAgentAutoGroupID(41, 7)
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "auto-tenant-41", Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: agentGroup, Version: 1, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: agentGroup, GroupVersion: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: agentGroup, AccountGroupVersion: 1, Enabled: true, Version: 8}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{
		ID: "legacy-scope-41", TenantID: 41, AgentID: 0, GrantedByUserID: 23,
		GrantedToGroupID: "auto-tenant-41", GroupVersion: 1, ExplicitAccountIDsJSON: "[]",
		AccountIDsJSON: `["41"]`, Version: 1, Status: model.SupplyChainStatusActive,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainTask{
		ID: "legacy-task-41", TenantID: 41, EventID: "legacy-event-41", SystemMessageID: 41,
		ChannelAccountID: "41", AgentID: 7, AgentVersion: 1, ConfigurationVersion: 8,
		AuthorizationID: "legacy-scope-41", AuthorizationVersion: 1,
		AccountGroupID: "auto-tenant-41", AccountGroupVersion: 1, Status: model.SupplyChainStatusPending,
	}).Error; err != nil {
		t.Fatal(err)
	}
	taskRepository := repository.NewSupplyChainTaskRepositoryWithDB(database)
	task, err := taskRepository.ClaimSupplyChainTask(ctx, 41, "legacy-task-41", now, time.Minute)
	if err != nil {
		t.Fatalf("claim legacy task failed: %v", err)
	}
	if task == nil || task.Status != model.SupplyChainStatusRunning || task.LeaseToken == "" || task.FailureCode != "" {
		t.Fatalf("legacy task with moved binding must remain claimable: %+v", task)
	}
	if err := taskRepository.RevalidateSupplyChainTaskLease(ctx, 41, task.ID, task.LeaseToken, now.Add(time.Second)); err != nil {
		t.Fatalf("legacy task lease with moved binding must revalidate: %v", err)
	}
}

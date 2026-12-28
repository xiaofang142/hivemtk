package repository_test

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainConfigRepository_RepeatedSaveIsIdempotentAndLegacyUpsertReenablesAutoBinding(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t,
		&model.SystemUser{}, &model.EmployeeNotifyPreference{}, &model.ChannelAccount{},
		&model.SupplyChainAgent{}, &model.SupplyChainAgentRevision{}, &model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{}, &model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{}, &model.SupplyChainConfigAudit{},
		&model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRevision{},
	).WithContext(ctx)
	admin := model.SystemUser{TenantID: 7, Username: "compat-admin", Password: "x", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	owner := model.SystemUser{TenantID: 7, Username: "compat-owner", Password: "x", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, NotifyIdentities: model.JSONMap{"wecom": "compat-wecom"}}
	for _, user := range []*model.SystemUser{&admin, &owner} {
		if err := database.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&model.EmployeeNotifyPreference{TenantID: 7, UserID: owner.ID, Channels: model.JSONStrings{model.LeadNotifyChannelWeCom}}).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{TenantID: 7, Name: "compat-account", Type: "dm", Status: 1, DataScope: "{}",
		OwnerUserIDs: model.JSONStrings{strconv.FormatUint(uint64(owner.ID), 10)}, IdentifyCode: "compat-account-7"}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	agent, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "compat-agent"}, "create")
	if err != nil {
		t.Fatal(err)
	}
	agent, err = configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: agent.ID, TenantID: 7, Name: "compat-agent", Status: model.SupplyChainStatusActive}, agent.Version, "activate")
	if err != nil {
		t.Fatal(err)
	}
	binding, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, true, "enable")
	if err != nil {
		t.Fatal(err)
	}
	enabledVersion := binding.Version
	if _, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, false, "stale insert", 0); !errors.Is(err, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale insert changed a binding: %v", err)
	}
	savedAgain, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, true, "enable again")
	if err != nil {
		t.Fatal(err)
	}
	if savedAgain.Version != enabledVersion {
		t.Fatalf("same-state save must not bump version or cancel in-flight tasks: before=%d after=%d", enabledVersion, savedAgain.Version)
	}
	disabled, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, false, "disable", enabledVersion)
	if _, staleErr := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, true, "stale update", enabledVersion); !errors.Is(staleErr, repository.ErrSupplyChainConfigVersionConflict) {
		t.Fatalf("stale update: %v", staleErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	var assignmentCount int64
	if err := database.Model(&model.SupplyChainAccountGroupAssignment{}).Where("tenant_id = ? AND channel_account_id = ?", 7, accountID).Count(&assignmentCount).Error; err != nil {
		t.Fatal(err)
	}
	if assignmentCount != 0 {
		t.Fatalf("disabled auto binding must remove assignment, got %d", assignmentCount)
	}
	legacy, err := configRepository.UpsertBinding(ctx, admin.ID, model.SupplyChainAccountBinding{
		TenantID: 7, ChannelAccountID: accountID, AgentID: agent.ID, AccountGroupID: repository.SupplyChainAutoGroupID(7), AccountGroupVersion: 1,
	}, true, disabled.Version, "reenable via legacy")
	if err != nil {
		t.Fatalf("legacy UpsertBinding must re-enable agent-managed binding: %v", err)
	}
	agentGroupID := repository.SupplyChainAgentAutoGroupID(7, agent.ID)
	if !legacy.Enabled || legacy.Version != disabled.Version+1 || legacy.AccountGroupID != agentGroupID {
		t.Fatalf("unexpected legacy reenable result: %+v", legacy)
	}
	if err := database.Model(&model.SupplyChainAccountGroupAssignment{}).Where("tenant_id = ? AND channel_account_id = ?", 7, accountID).Count(&assignmentCount).Error; err != nil {
		t.Fatal(err)
	}
	if assignmentCount != 1 {
		t.Fatalf("legacy reenable must restore agent assignment, got %d", assignmentCount)
	}
	var activeScopeCount int64
	if err := database.Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND agent_id = ? AND status = ?", 7, agent.ID, model.SupplyChainStatusActive).
		Count(&activeScopeCount).Error; err != nil {
		t.Fatal(err)
	}
	if activeScopeCount != 0 {
		t.Fatalf("reenable must not create authorization implicitly, got %d", activeScopeCount)
	}
}

package repository_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainConfigRepository_SaveAccountBindingUsesOwnerGroupAndNoManualVersions(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 7)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.EmployeeNotifyPreference{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAgentRevision{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainNotificationTemplateState{},
		&model.SupplyChainNotificationTemplateRevision{},
	).WithContext(ctx)

	admin := model.SystemUser{TenantID: 7, Username: "owner-save-admin", Password: "test-password", Role: model.SystemUserRoleAdmin, Status: 1, Enabled: true}
	owner := model.SystemUser{TenantID: 7, Username: "owner-save-owner", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "owner-wecom-7"}
	otherOwner := model.SystemUser{TenantID: 7, Username: "owner-save-other", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, FeishuOpenID: "ou_owner_other_7"}
	for _, user := range []*model.SystemUser{&admin, &owner, &otherOwner} {
		if err := database.Create(user).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&model.EmployeeNotifyPreference{
		TenantID: 7, UserID: owner.ID,
		Channels:   model.JSONStrings{model.LeadNotifyChannelWeCom, model.LeadNotifyChannelInApp},
		EventTypes: model.JSONStrings{model.EmployeeNotifyEventLeadDiscovery},
	}).Error; err != nil {
		t.Fatal(err)
	}
	channel := model.Channel{TenantID: 7, Name: "wecom", Code: "wecom", Enabled: true}
	if err := database.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	account := model.ChannelAccount{
		TenantID: 7, ChannelID: channel.ID, Name: "auto-owner-account", Type: "dm", Status: 1, DataScope: "{}",
		OwnerUserIDs: model.JSONStrings{strconv.FormatUint(uint64(owner.ID), 10)}, IdentifyCode: "auto-owner-account-7",
	}
	if err := database.Create(&account).Error; err != nil {
		t.Fatal(err)
	}
	accountID := strconv.FormatUint(uint64(account.ID), 10)
	configRepository := repository.NewSupplyChainConfigRepositoryWithDB(database)
	agent, err := configRepository.CreateAgent(ctx, admin.ID, model.SupplyChainAgent{TenantID: 7, Name: "owner-agent"}, "create agent")
	if err != nil {
		t.Fatal(err)
	}
	agent, err = configRepository.UpdateAgent(ctx, admin.ID, model.SupplyChainAgent{ID: agent.ID, TenantID: 7, Name: "owner-agent", Status: model.SupplyChainStatusActive}, agent.Version, "activate agent")
	if err != nil {
		t.Fatal(err)
	}
	binding, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, true, "enable account")
	if err != nil {
		t.Fatal(err)
	}
	autoGroupID := repository.SupplyChainAutoGroupID(7)
	if !binding.Enabled || binding.AccountGroupID != autoGroupID || binding.AccountGroupVersion != 1 {
		t.Fatalf("binding must use implicit owner group without manual version, got %+v", binding)
	}
	var assignment model.SupplyChainAccountGroupAssignment
	if err := database.Where("tenant_id = ? AND channel_account_id = ?", 7, accountID).First(&assignment).Error; err != nil {
		t.Fatal(err)
	}
	if assignment.GroupID != autoGroupID || assignment.GroupVersion != 1 {
		t.Fatalf("account assignment must point to implicit owner group, got %+v", assignment)
	}
	var scope model.SupplyChainMatchScopeAuthorization
	if err := database.Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", 7, autoGroupID, model.SupplyChainStatusActive).First(&scope).Error; err != nil {
		t.Fatal(err)
	}
	var scopedAccounts []string
	if err := json.Unmarshal([]byte(scope.AccountIDsJSON), &scopedAccounts); err != nil {
		t.Fatal(err)
	}
	if scope.Version != 1 || len(scopedAccounts) != 1 || scopedAccounts[0] != accountID {
		t.Fatalf("auto scope must contain enabled account with stable internal version, got %+v accounts=%v", scope, scopedAccounts)
	}
	contextRepository := repository.NewSupplyChainNotificationAccountContextRepositoryWithDB(database)
	accountContext, err := contextRepository.LoadSupplyChainNotificationAccountContext(ctx, 7, accountID)
	if err != nil {
		t.Fatal(err)
	}
	if len(accountContext.Snapshots) != 2 {
		t.Fatalf("owner channels must produce wecom + in_app snapshots, got %+v", accountContext.Snapshots)
	}
	matchedWeCom := false
	for _, snapshot := range accountContext.Snapshots {
		if snapshot.EmployeeUserID == owner.ID && strings.EqualFold(snapshot.IdentitySource, model.LeadNotifyChannelWeCom) && snapshot.ChannelIdentity == "owner-wecom-7" {
			matchedWeCom = true
		}
	}
	if !matchedWeCom {
		t.Fatalf("owner wecom identity must be derived from preference, got %+v", accountContext.Snapshots)
	}
	owned, err := repository.SupplyChainAccountOwnedByEmployee(ctx, database, 7, accountID, owner.ID)
	if err != nil || !owned {
		t.Fatalf("owner check failed: owned=%v err=%v", owned, err)
	}
	if err := database.Model(&model.ChannelAccount{}).Where("id = ?", account.ID).
		Update("owner_user_ids", model.JSONStrings{strconv.FormatUint(uint64(otherOwner.ID), 10)}).Error; err != nil {
		t.Fatal(err)
	}
	accountContext, err = contextRepository.LoadSupplyChainNotificationAccountContext(ctx, 7, accountID)
	if err != nil {
		t.Fatal(err)
	}
	hasOtherOwner := false
	for _, snapshot := range accountContext.Snapshots {
		if snapshot.EmployeeUserID == owner.ID {
			t.Fatalf("removed owner must not remain a snapshot member: %+v", snapshot)
		}
		if snapshot.EmployeeUserID == otherOwner.ID && strings.EqualFold(snapshot.IdentitySource, model.LeadNotifyChannelFeishu) && snapshot.ChannelIdentity == "ou_owner_other_7" {
			hasOtherOwner = true
		}
	}
	if !hasOtherOwner {
		t.Fatalf("new owner must be reflected dynamically, got %+v", accountContext.Snapshots)
	}
	if _, err := configRepository.SaveAccountBinding(ctx, admin.ID, 7, accountID, agent.ID, false, "disable account"); err != nil {
		t.Fatal(err)
	}
	var assignmentCount int64
	if err := database.Model(&model.SupplyChainAccountGroupAssignment{}).Where("tenant_id = ? AND channel_account_id = ?", 7, accountID).Count(&assignmentCount).Error; err != nil {
		t.Fatal(err)
	}
	if assignmentCount != 0 {
		t.Fatalf("disabled account must lose group assignment, count=%d", assignmentCount)
	}
	var activeScopeCount int64
	if err := database.Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND granted_to_group_id = ? AND status = ?", 7, autoGroupID, model.SupplyChainStatusActive).
		Count(&activeScopeCount).Error; err != nil {
		t.Fatal(err)
	}
	if activeScopeCount != 0 {
		t.Fatalf("disabling the last account must revoke the auto scope, active=%d", activeScopeCount)
	}
}

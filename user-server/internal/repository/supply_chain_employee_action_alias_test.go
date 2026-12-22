package repository_test

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainEmployeeActionRepositoryAcceptsCanonicalCustomerForRawItemCustomer(t *testing.T) {
	tenantID := uint(912223)
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t, &model.ChannelAccount{}, &model.MessageHub{}, &model.Customer{})
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed employee action alias fixture: %v", err)
		}
	}
	canonicalBuyer := "employee-action-canonical-buyer"
	rawBuyer := "employee-action-raw-buyer"
	mustCreate(&model.Customer{TenantID: tenantID, ID: canonicalBuyer, Name: "员工动作买方", UnifiedID: "personal_wx_v2:employee-action-buyer", SourceChannel: "personal_wx", SourceAccountID: "701", SourceConversationID: "employee-action-conv", SourceMessageID: "employee-action-msg"})
	hub := model.MessageHub{TenantID: tenantID, Platform: "personal_wx", AccountID: "701", ConversationID: "employee-action-conv", MsgID: "employee-action-msg", Direction: "inbound", Status: "received", MsgType: "text", SenderID: rawBuyer, Content: "求小学英语家教", Visibility: "private"}
	mustCreate(&hub)
	buyerItem := model.SupplyChainItem{ID: "employee-action-buyer", TenantID: tenantID, CustomerID: rawBuyer, Role: model.SupplyChainRoleBuyer, SourceAccountID: "701", Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1}
	sellerItem := model.SupplyChainItem{ID: "employee-action-seller", TenantID: tenantID, CustomerID: "employee-action-seller-customer", Role: model.SupplyChainRoleSeller, SourceAccountID: "702", Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1}
	mustCreate(&buyerItem)
	mustCreate(&sellerItem)
	mustCreate(&model.SupplyChainItemRevision{TenantID: tenantID, ItemID: buyerItem.ID, Revision: 1, Title: "求小学英语家教"})
	mustCreate(&model.SupplyChainItemRevision{TenantID: tenantID, ItemID: sellerItem.ID, Revision: 1, Title: "提供小学英语家教"})
	mustCreate(&model.SupplyChainItemEvidence{ID: "employee-action-evidence", TenantID: tenantID, ItemID: buyerItem.ID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "701", ConversationID: "employee-action-conv", SystemMessageID: uint64(hub.ID), AuthorID: rawBuyer, SupportedField: "title", QuoteReference: "求小学英语家教"})
	effectiveAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	scope := model.SupplyChainMatchScopeAuthorization{ID: "employee-action-scope", TenantID: tenantID, GrantedByUserID: 1, GrantedToGroupID: "employee-action-group", GroupVersion: 1, AccountIDsJSON: `["701","702"]`, Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &effectiveAt}
	mustCreate(&scope)
	mustCreate(&model.SupplyChainAgent{ID: 73, TenantID: tenantID, Name: "employee-action-agent", Status: model.SupplyChainStatusActive, Version: 1})
	for _, account := range []model.ChannelAccount{
		{ID: 701, TenantID: tenantID, ChannelID: 1, Name: "employee-action-buyer-account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "employee-action-code-701"},
		{ID: 702, TenantID: tenantID, ChannelID: 1, Name: "employee-action-seller-account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "employee-action-code-702"},
	} {
		mustCreate(&account)
	}
	for _, accountID := range []string{"701", "702"} {
		mustCreate(&model.SupplyChainAccountBinding{TenantID: tenantID, ChannelAccountID: accountID, AgentID: 73, AccountGroupID: "employee-action-group", AccountGroupVersion: 1, Enabled: true, Version: 1})
	}
	scopeID, scopeVersion := scope.ID, scope.Version
	mustCreate(&model.SupplyChainMatchPair{ID: "employee-action-pair", TenantID: tenantID, BuyerItemID: buyerItem.ID, BuyerRevision: 1, SellerItemID: sellerItem.ID, SellerRevision: 1, MatchScopeID: &scopeID, MatchScopeVersion: &scopeVersion, Status: "notified"})
	mustCreate(&model.SupplyChainNotificationEvent{ID: "employee-action-notification", TenantID: tenantID, PairID: "employee-action-pair", ChannelAccountID: "701", Channel: "in_app", GroupVersion: 1, ViewLevel: "safe_task", TemplateVersion: 1, Status: "sent"})
	mustCreate(&model.SupplyChainNotificationRecipient{TenantID: tenantID, NotificationID: "employee-action-notification", EmployeeUserID: 23, ChannelIdentity: "23", IdentityVersion: 1})
	actionRepository := repository.NewSupplyChainEmployeeActionRepositoryWithDB(database)
	action, err := actionRepository.RecordEmployeeAction(ctx, tenantID, "employee-action-notification", repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "opened", CustomerID: canonicalBuyer, Reason: "opened canonical customer",
	})
	if err != nil || action == nil || action.CustomerID != canonicalBuyer || action.Action != "opened" {
		t.Fatalf("canonical customer action must match item stored by raw source sender: action=%+v err=%v", action, err)
	}
	claimed, err := actionRepository.RecordEmployeeAction(ctx, tenantID, "employee-action-notification", repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "claimed", CustomerID: canonicalBuyer, Reason: "claim",
	})
	if err != nil || claimed == nil || claimed.Action != "claimed" {
		t.Fatalf("canonical customer disposition must match item stored by raw source sender: action=%+v err=%v", claimed, err)
	}
}

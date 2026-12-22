package repository_test

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenancyidx"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainQueryDataProviderLoadsLegacyScopePairsWithTenantContext(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	if err := tenancyidx.InitTenantRegistry(database); err != nil {
		t.Fatal(err)
	}
	tenancyidx.RegisterTenantCallbacks(database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed legacy query fixture: %v", err)
		}
	}
	for _, customer := range []model.Customer{
		{TenantID: 71, ID: "legacy-query-buyer", UnifiedID: "legacy-query:buyer", Name: "legacy buyer", SourceAccountID: "101"},
		{TenantID: 71, ID: "legacy-query-seller", UnifiedID: "legacy-query:seller", Name: "legacy seller", SourceAccountID: "102"},
	} {
		mustCreate(&customer)
	}
	for _, item := range []model.SupplyChainItem{
		{ID: "legacy-query-buyer-item", TenantID: 71, CustomerID: "legacy-query-buyer", Role: model.SupplyChainRoleBuyer, SourceAccountID: "101", Status: "active", CurrentRevision: 1},
		{ID: "legacy-query-seller-item", TenantID: 71, CustomerID: "legacy-query-seller", Role: model.SupplyChainRoleSeller, SourceAccountID: "102", Status: "active", CurrentRevision: 1},
	} {
		mustCreate(&item)
	}
	for _, revision := range []model.SupplyChainItemRevision{
		{TenantID: 71, ItemID: "legacy-query-buyer-item", Revision: 1, Title: "legacy buyer need", ProductServiceType: "tutoring", Description: "legacy buyer need", SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("a", 64)},
		{TenantID: 71, ItemID: "legacy-query-seller-item", Revision: 1, Title: "legacy seller supply", ProductServiceType: "tutoring", Description: "legacy seller supply", SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("b", 64)},
	} {
		mustCreate(&revision)
	}
	for _, account := range []model.ChannelAccount{
		{ID: 101, TenantID: 71, ChannelID: 1, Name: "legacy buyer account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "legacy-query-code-101"},
		{ID: 102, TenantID: 71, ChannelID: 1, Name: "legacy seller account", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}, IdentifyCode: "legacy-query-code-102"},
	} {
		mustCreate(&account)
	}
	scopeID := "legacy-query-scope"
	scopeVersion := uint(1)
	mustCreate(&model.SupplyChainMatchScopeAuthorization{
		ID: scopeID, TenantID: 71, AgentID: 0, GrantedByUserID: 1,
		GrantedToGroupID: "auto-tenant-71", GroupVersion: 1,
		AccountIDsJSON: `["101","102"]`, ExplicitAccountIDsJSON: `[]`,
		Version: scopeVersion, Status: model.SupplyChainStatusActive,
	})
	mustCreate(&model.SupplyChainAgent{ID: 71, TenantID: 71, Name: "legacy-query-agent", Status: model.SupplyChainStatusActive, Version: 1})
	for _, accountID := range []string{"101", "102"} {
		mustCreate(&model.SupplyChainAccountBinding{
			TenantID: 71, ChannelAccountID: accountID, AgentID: 71,
			AccountGroupID: "auto-tenant-71-agent-71", AccountGroupVersion: 1, Enabled: true, Version: 1,
		})
	}
	mustCreate(&model.SupplyChainMatchPair{
		ID: "legacy-query-pair", TenantID: 71,
		BuyerItemID: "legacy-query-buyer-item", BuyerRevision: 1,
		SellerItemID: "legacy-query-seller-item", SellerRevision: 1,
		MatchScopeID: &scopeID, MatchScopeVersion: &scopeVersion, Status: "notified",
	})
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"101": true, "102": true},
		map[string]bool{"legacy-query-buyer": true, "legacy-query-seller": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"101", "102"},
	})
	if err != nil {
		t.Fatalf("legacy query pair load failed: %v", err)
	}
	if len(data.Pairs) != 1 || data.Pairs[0].PairID != "legacy-query-pair" {
		t.Fatalf("legacy scope pair must remain readable: %+v", data.Pairs)
	}
}

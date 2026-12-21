package repository_test

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainQueryDataProviderTreatsReviewRequiredAndPausedAsCurrent(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-1").
		Update("status", "review_required").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-2").
		Update("status", "paused").Error; err != nil {
		t.Fatal(err)
	}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"account-a", "account-b", "account-c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]repository.SupplyChainQueryDataItem{}
	for _, item := range data.Items {
		found[item.ItemID] = item
	}
	if item, ok := found["item-buyer-1"]; !ok || item.Historical || item.Status != "review_required" || item.ProductServiceType != "投流" {
		t.Fatalf("review_required item must be current with revision type: %+v", item)
	}
	if item, ok := found["item-buyer-2"]; !ok || item.Historical || item.Status != "paused" {
		t.Fatalf("paused item must remain current: %+v", item)
	}
	if _, ok := found["item-buyer-3"]; ok {
		t.Fatalf("fulfilled item must stay hidden without historical permission: %+v", found["item-buyer-3"])
	}
	withHistorical, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"account-a", "account-b", "account-c"}, IncludeHistorical: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	historicalFound := false
	for _, item := range withHistorical.Items {
		if item.ItemID == "item-buyer-3" && item.Historical && item.Status == "fulfilled" {
			historicalFound = true
		}
	}
	if !historicalFound {
		t.Fatalf("fulfilled item must appear with historical permission: %+v", withHistorical.Items)
	}
}

func TestSupplyChainQueryDataProviderNormalizesAccountFilterAliasesWithinTenant(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	if err := database.WithContext(ctx).Create(&model.Channel{
		ID: 50, TenantID: 71, Name: "别名渠道", Code: "custom", Type: "web",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.ChannelAccount{
		ID: 501, TenantID: 71, ChannelID: 50, Name: "别名账号", IdentifyCode: "crm-alias-501", DataScope: "{}", Status: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-1").
		Update("source_account_id", "501").Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-2").
		Update("source_account_id", "crm-alias-501").Error; err != nil {
		t.Fatal(err)
	}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"501": true, "crm-alias-501": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	viewerAccounts := []string{"501", "crm-alias-501"}
	byCode, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, AccountID: "crm-alias-501",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(byCode.Items) != 2 {
		t.Fatalf("alias filter must match numeric and code source accounts: %+v", byCode.Items)
	}
	byID, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, AccountID: "501",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(byID.Items) != 2 {
		t.Fatalf("numeric filter must match code source alias: %+v", byID.Items)
	}
	unknown, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, AccountID: "crm-alias-unknown",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(unknown.Items) != 0 {
		t.Fatalf("unknown alias must not widen filter: %+v", unknown.Items)
	}
}

func TestSupplyChainQueryDataProviderReviewRequiredItemWithValidityWindowStillRespectsTime(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	expired := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-1").
		Updates(map[string]any{"status": "review_required", "valid_until": expired}).Error; err != nil {
		t.Fatal(err)
	}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true},
		map[string]bool{"customer-jia": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"account-a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range data.Items {
		if item.ItemID == "item-buyer-1" {
			t.Fatalf("expired review_required item must remain historical: %+v", item)
		}
	}
}

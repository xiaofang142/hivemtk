package migrations

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainOutboxClaimLeaseMigrationIsIdempotentAndRepairsPendingEvents(t *testing.T) {
	database := testutil.NewTestDB(t)
	tenantID := uint(912186)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	if err := NewSupplyChainMigration(database).Up(tenant.WithSystemScope(ctx)); err != nil {
		t.Fatal(err)
	}
	migration := NewSupplyChainOutboxClaimLeaseMigration(database)
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("first migration Up: %v", err)
	}
	buyer := model.SupplyChainItem{ID: "claim-lease-buyer", TenantID: tenantID, CustomerID: "claim-lease-customer-buyer", Role: model.SupplyChainRoleBuyer, Status: model.SupplyChainStatusActive}
	seller := model.SupplyChainItem{ID: "claim-lease-seller", TenantID: tenantID, CustomerID: "claim-lease-customer-seller", Role: model.SupplyChainRoleSeller, Status: model.SupplyChainStatusActive}
	if err := database.WithContext(ctx).Create(&buyer).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&seller).Error; err != nil {
		t.Fatal(err)
	}
	for _, revision := range []model.SupplyChainItemRevision{
		{TenantID: tenantID, ItemID: buyer.ID, Revision: 1},
		{TenantID: tenantID, ItemID: seller.ID, Revision: 1},
	} {
		if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
			t.Fatal(err)
		}
	}
	pair := model.SupplyChainMatchPair{ID: "claim-lease-pair", TenantID: tenantID, BuyerItemID: buyer.ID, BuyerRevision: 1, SellerItemID: seller.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	events := []model.SupplyChainNotificationEvent{
		{ID: "claim-lease-event-unknown", TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "claim-lease-account-1", GroupCode: "wecom", GroupVersion: 1, ViewLevel: "safe_task", TemplateVersion: 1, Status: "unknown"},
		{ID: "claim-lease-event-failed", TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "claim-lease-account-2", GroupCode: "wecom", GroupVersion: 1, ViewLevel: "safe_task", TemplateVersion: 1, Status: "failed"},
		{ID: "claim-lease-event-sent", TenantID: tenantID, PairID: pair.ID, ChannelAccountID: "claim-lease-account-3", GroupCode: "wecom", GroupVersion: 1, ViewLevel: "safe_task", TemplateVersion: 1, Status: "sent"},
	}
	for index := range events {
		if err := database.WithContext(ctx).Create(&events[index]).Error; err != nil {
			t.Fatal(err)
		}
		recipient := model.SupplyChainNotificationRecipient{
			TenantID: tenantID, NotificationID: events[index].ID, EmployeeUserID: uint(60 + index),
			ChannelIdentity: "claim-lease-identity", IdentityVersion: 1,
		}
		if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
			t.Fatal(err)
		}
		delivery := model.SupplyChainOutboxDelivery{TenantID: tenantID, RecipientID: recipient.ID, IdempotencyKey: "claim-lease-delivery-" + events[index].ID, Status: "pending"}
		if err := database.WithContext(ctx).Create(&delivery).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := migration.Up(ctx); err != nil {
		t.Fatalf("second migration Up: %v", err)
	}
	var claimTokenColumn, leaseUntilColumn bool
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_outbox_deliveries' AND column_name = 'claim_token')`).Scan(&claimTokenColumn).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Raw(`SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'supply_chain_outbox_deliveries' AND column_name = 'lease_until')`).Scan(&leaseUntilColumn).Error; err != nil {
		t.Fatal(err)
	}
	if !claimTokenColumn || !leaseUntilColumn {
		t.Fatalf("claim lease columns missing: claim_token=%t lease_until=%t", claimTokenColumn, leaseUntilColumn)
	}
	var indexDefinition string
	if err := database.Raw(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_supply_chain_outbox_lease'`).Scan(&indexDefinition).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(indexDefinition, "(tenant_id, status, lease_until)") {
		t.Fatalf("claim lease index definition mismatch: %q", indexDefinition)
	}
	for _, testCase := range []struct {
		eventID string
		want    string
	}{
		{eventID: "claim-lease-event-unknown", want: "pending"},
		{eventID: "claim-lease-event-failed", want: "failed"},
		{eventID: "claim-lease-event-sent", want: "pending"},
	} {
		var event model.SupplyChainNotificationEvent
		if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, testCase.eventID).First(&event).Error; err != nil {
			t.Fatal(err)
		}
		if event.Status != testCase.want {
			t.Fatalf("event %s status=%q, want %q", testCase.eventID, event.Status, testCase.want)
		}
	}
}

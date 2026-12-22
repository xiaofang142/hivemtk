package repository_test

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenancyidx"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainQueryDataProviderMatchesCanonicalCustomerThroughSourceSender(t *testing.T) {
	tenantID := uint(912222)
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.MessageHub{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainTask{},
	)
	if err := tenancyidx.InitTenantRegistry(database); err != nil {
		t.Fatal(err)
	}
	tenancyidx.RegisterTenantCallbacks(database)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	canonicalCustomerID := "supply-chain-canonical-customer"
	rawSenderID := "raw-source-sender-47b"
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed canonical customer alias fixture: %v", err)
		}
	}
	mustCreate(&model.Customer{
		TenantID: tenantID, ID: canonicalCustomerID, Name: "修复复核客户", UnifiedID: "personal_wx_v2:hashed-source-identity",
		SourceChannel: "personal_wx", SourceAccountID: "47", SourceConversationID: "conv-canonical-alias", SourceMessageID: "msg-canonical-alias",
	})
	hub := model.MessageHub{
		TenantID: tenantID, Platform: "personal_wx", AccountID: "47", ConversationID: "conv-canonical-alias", MsgID: "msg-canonical-alias",
		Direction: "inbound", Status: "received", MsgType: "text", SenderID: rawSenderID, SenderName: "修复复核客户",
		Content: "求上海徐汇区小学英语一对一家教", Visibility: "private", OccurredAt: ptrTime(time.Date(2026, 12, 22, 14, 0, 0, 0, time.UTC)),
	}
	mustCreate(&hub)
	mustCreate(&model.SupplyChainItem{
		ID: "canonical-alias-buyer-item", TenantID: tenantID, CustomerID: rawSenderID, Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "47", Status: "active", CurrentRevision: 1, SubstantiveRevision: 1,
	})
	mustCreate(&model.SupplyChainItemRevision{
		TenantID: tenantID, ItemID: "canonical-alias-buyer-item", Revision: 1, Title: "求上海徐汇区小学英语一对一家教",
		ProductServiceType: "家教", Description: "求上海徐汇区小学英语一对一家教", SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, ContentHash: "canonical-alias-hash",
	})
	mustCreate(&model.SupplyChainItemEvidence{
		ID: "canonical-alias-evidence", TenantID: tenantID, ItemID: "canonical-alias-buyer-item", ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "47", ConversationID: "conv-canonical-alias",
		SystemMessageID: uint64(hub.ID), AuthorID: rawSenderID, SupportedField: "title", QuoteReference: "求上海徐汇区小学英语一对一家教", OccurredAt: hub.CreatedAt,
	})
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"47": true},
		map[string]bool{canonicalCustomerID: true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, tenantID, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"47"}, CustomerID: canonicalCustomerID,
	})
	if err != nil {
		t.Fatalf("canonical customer query failed: %v", err)
	}
	if len(data.Items) != 1 || data.Items[0].ItemID != "canonical-alias-buyer-item" || data.Items[0].CustomerID != canonicalCustomerID || len(data.Items[0].Evidence) != 1 {
		t.Fatalf("canonical customer must resolve item stored by raw source sender: %+v", data.Items)
	}
}

func ptrTime(value time.Time) *time.Time { return &value }

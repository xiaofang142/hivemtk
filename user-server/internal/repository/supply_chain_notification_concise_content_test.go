package repository

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSupplyChainOutboxTemplateContentRequirements(t *testing.T) {
	revisionFor := func(policy string, names ...string) *model.SupplyChainNotificationTemplateRevision {
		variables := make([]map[string]any, 0, len(names))
		for _, name := range names {
			variables = append(variables, map[string]any{
				"name": name, "type": "text", "required": true,
				"sensitivity": "internal", "min_length": 1, "max_length": 1000,
			})
		}
		raw, err := json.Marshal(variables)
		if err != nil {
			t.Fatal(err)
		}
		return &model.SupplyChainNotificationTemplateRevision{TenantID: 713, TemplateKey: "wecom", Version: 1, SensitivityPolicy: policy, VariableSchemaJSON: string(raw)}
	}
	concise := revisionFor("full_lead", "buyer_lead", "seller_lead", "buyer_evidence_url", "seller_evidence_url", "buyer_conversation_url", "seller_conversation_url", "detail_url")
	if supplyChainOutboxTemplateRequiresFullContent(concise) {
		t.Fatal("concise-only full_lead template must not require legacy full content loading")
	}
	if !supplyChainOutboxTemplateUsesConciseContent(concise) {
		t.Fatal("concise-only template must be recognized as concise content")
	}
	legacy := revisionFor("full_lead", "buyer_profile", "seller_items", "match_summary")
	if !supplyChainOutboxTemplateRequiresFullContent(legacy) {
		t.Fatal("legacy full_lead template must still require full content loading")
	}
	if supplyChainOutboxTemplateUsesConciseContent(legacy) {
		t.Fatal("legacy template must not be treated as concise only")
	}
	mixed := revisionFor("full_lead", "buyer_lead", "buyer_profile", "seller_lead")
	if !supplyChainOutboxTemplateRequiresFullContent(mixed) || supplyChainOutboxTemplateUsesConciseContent(mixed) {
		t.Fatal("mixed legacy and concise template must keep legacy full loading")
	}
	safeSummary := revisionFor("safe_task", "buyer_summary", "seller_summary", "detail_url")
	if supplyChainOutboxTemplateRequiresFullContent(safeSummary) || supplyChainOutboxTemplateUsesConciseContent(safeSummary) {
		t.Fatal("safe_task summary template must not load full or concise content")
	}
}

func TestSupplyChainOutboxFullContentLoadingScope(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 713
	ctx := tenant.OnlyTenant(context.Background(), tenantID)
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.CustomerTag{},
		&model.CustomerTagAssignment{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
	)
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("create fixture %T: %v", value, err)
		}
	}
	buyerCustomer := model.Customer{TenantID: tenantID, ID: "concise-repo-buyer-customer", Name: "仓库买方客户", UnifiedID: "concise:repo:buyer", SourceAccountID: "11"}
	sellerCustomer := model.Customer{TenantID: tenantID, ID: "concise-repo-seller-customer", Name: "仓库卖方客户", UnifiedID: "concise:repo:seller", SourceAccountID: "12"}
	mustCreate(&buyerCustomer)
	mustCreate(&sellerCustomer)
	buyerItem := model.SupplyChainItem{ID: "concise-repo-buyer-item", TenantID: tenantID, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: "", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	sellerItem := model.SupplyChainItem{ID: "concise-repo-seller-item", TenantID: tenantID, CustomerID: sellerCustomer.ID, Role: model.SupplyChainRoleSeller, SourceAccountID: "", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	extraBuyerItem := model.SupplyChainItem{ID: "concise-repo-buyer-extra", TenantID: tenantID, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: "", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	extraSellerItem := model.SupplyChainItem{ID: "concise-repo-seller-extra", TenantID: tenantID, CustomerID: sellerCustomer.ID, Role: model.SupplyChainRoleSeller, SourceAccountID: "", PrincipalType: "self", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	for _, item := range []*model.SupplyChainItem{&buyerItem, &sellerItem, &extraBuyerItem, &extraSellerItem} {
		mustCreate(item)
	}
	occurred := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for _, row := range []model.SupplyChainItemRevision{
		{TenantID: tenantID, ItemID: buyerItem.ID, Revision: 1, Title: "仓库买方条目", ProductServiceType: "服务", Description: "配对买方描述"},
		{TenantID: tenantID, ItemID: sellerItem.ID, Revision: 1, Title: "仓库卖方条目", ProductServiceType: "服务", Description: "配对卖方描述"},
		{TenantID: tenantID, ItemID: extraBuyerItem.ID, Revision: 1, Title: "仓库买方无关条目", ProductServiceType: "服务", Description: "无关买方描述", PriceJSON: `{"raw":"99999"}`},
		{TenantID: tenantID, ItemID: extraSellerItem.ID, Revision: 1, Title: "仓库卖方无关条目", ProductServiceType: "服务", Description: "无关卖方描述", PriceJSON: `{"raw":"88888"}`},
	} {
		mustCreate(&row)
	}
	for _, row := range []model.SupplyChainItemEvidence{
		{ID: "concise-repo-buyer-evidence", TenantID: tenantID, ItemID: buyerItem.ID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "11", ConversationID: "concise-buyer-conv", SystemMessageID: 7101, AuthorID: "concise-buyer-author", SupportedField: "title", QuoteReference: "买方报价", OccurredAt: occurred},
		{ID: "concise-repo-seller-evidence", TenantID: tenantID, ItemID: sellerItem.ID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "12", ConversationID: "concise-seller-conv", SystemMessageID: 7102, AuthorID: "concise-seller-author", SupportedField: "title", QuoteReference: "卖方报价", OccurredAt: occurred},
		{ID: "concise-repo-buyer-extra-evidence", TenantID: tenantID, ItemID: extraBuyerItem.ID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "11", ConversationID: "concise-buyer-extra-conv", SystemMessageID: 7103, AuthorID: "concise-buyer-extra-author", SupportedField: "title", QuoteReference: "无关买方", OccurredAt: occurred},
		{ID: "concise-repo-seller-extra-evidence", TenantID: tenantID, ItemID: extraSellerItem.ID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "12", ConversationID: "concise-seller-extra-conv", SystemMessageID: 7104, AuthorID: "concise-seller-extra-author", SupportedField: "title", QuoteReference: "无关卖方", OccurredAt: occurred},
	} {
		mustCreate(&row)
	}
	mustCreate(&model.CustomerTag{ID: "concise-repo-tag", TenantID: tenantID, Name: "仓库标签", Category: model.TagCategoryBehavioral, Source: model.TagSourceAuto})
	mustCreate(&model.CustomerTagAssignment{TenantID: tenantID, ID: "concise-repo-tag-assignment", CustomerID: buyerCustomer.ID, Tag: "仓库标签", Category: "behavioral", Source: "auto", Sources: map[string]model.CRMTagSource{}})

	templateFor := func(policy string, names ...string) *model.SupplyChainNotificationTemplateRevision {
		variables := make([]map[string]any, 0, len(names))
		for _, name := range names {
			variables = append(variables, map[string]any{"name": name, "type": "text", "required": true, "sensitivity": "internal", "min_length": 1, "max_length": 1000})
		}
		raw, err := json.Marshal(variables)
		if err != nil {
			t.Fatal(err)
		}
		return &model.SupplyChainNotificationTemplateRevision{
			TenantID: tenantID, TemplateKey: "wecom", Version: 1,
			Title: "标题", Body: "正文", VariableSchemaJSON: string(raw), SensitivityPolicy: policy,
		}
	}
	newContext := func(template *model.SupplyChainNotificationTemplateRevision) *SupplyChainOutboxDispatchContext {
		return &SupplyChainOutboxDispatchContext{
			BuyerItem: buyerItem, BuyerRevision: model.SupplyChainItemRevision{TenantID: tenantID, ItemID: buyerItem.ID, Revision: 1},
			BuyerEvidence: []model.SupplyChainItemEvidence{{ID: "concise-repo-buyer-evidence", TenantID: tenantID, ItemID: buyerItem.ID, ItemRevision: 1}},
			SellerItem:    sellerItem, SellerRevision: model.SupplyChainItemRevision{TenantID: tenantID, ItemID: sellerItem.ID, Revision: 1},
			SellerEvidence: []model.SupplyChainItemEvidence{{ID: "concise-repo-seller-evidence", TenantID: tenantID, ItemID: sellerItem.ID, ItemRevision: 1}},
			Template:       template,
		}
	}

	concise := newContext(templateFor("full_lead", "buyer_lead", "seller_lead", "detail_url", "buyer_evidence_url", "seller_evidence_url", "buyer_conversation_url", "seller_conversation_url"))
	if err := loadSupplyChainOutboxFullContent(ctx, database, tenantID, concise); err != nil {
		t.Fatalf("load concise content: %v", err)
	}
	if concise.BuyerCustomer == nil || concise.BuyerCustomer.ID != buyerCustomer.ID || concise.BuyerCustomer.Name != buyerCustomer.Name ||
		concise.SellerCustomer == nil || concise.SellerCustomer.ID != sellerCustomer.ID || concise.SellerCustomer.Name != sellerCustomer.Name {
		t.Fatalf("concise content must load paired customers: buyer=%+v seller=%+v", concise.BuyerCustomer, concise.SellerCustomer)
	}
	if len(concise.BuyerItems) != 0 || len(concise.SellerItems) != 0 || concise.BuyerItemsOmitted != 0 || concise.SellerItemsOmitted != 0 {
		t.Fatalf("concise content must not load full item lists: buyer=%d seller=%d", len(concise.BuyerItems), len(concise.SellerItems))
	}
	if len(concise.BuyerTags) != 0 || len(concise.SellerTags) != 0 {
		t.Fatalf("concise content must not load customer tags: buyer=%d seller=%d", len(concise.BuyerTags), len(concise.SellerTags))
	}

	legacy := newContext(templateFor("full_lead", "buyer_profile", "seller_items", "match_summary"))
	if err := loadSupplyChainOutboxFullContent(ctx, database, tenantID, legacy); err != nil {
		t.Fatalf("load legacy content: %v", err)
	}
	if len(legacy.BuyerItems) != 2 || legacy.BuyerItems[0].Item.ID != buyerItem.ID || legacy.BuyerItems[1].Item.ID != extraBuyerItem.ID {
		t.Fatalf("legacy content must keep full side loading: %+v", legacy.BuyerItems)
	}
	if len(legacy.SellerItems) != 2 || legacy.SellerItems[0].Item.ID != sellerItem.ID || legacy.SellerItems[1].Item.ID != extraSellerItem.ID {
		t.Fatalf("legacy content must load seller full side: %+v", legacy.SellerItems)
	}
	if len(legacy.BuyerTags) == 0 || legacy.BuyerTags[0].Name != "仓库标签" {
		t.Fatalf("legacy content must still load customer tags: %+v", legacy.BuyerTags)
	}

	mixed := newContext(templateFor("full_lead", "buyer_lead", "buyer_profile", "seller_lead"))
	if err := loadSupplyChainOutboxFullContent(ctx, database, tenantID, mixed); err != nil {
		t.Fatalf("load mixed content: %v", err)
	}
	if len(mixed.BuyerItems) != 2 || len(mixed.SellerItems) != 2 {
		t.Fatalf("mixed template must keep legacy full side loading: buyer=%d seller=%d", len(mixed.BuyerItems), len(mixed.SellerItems))
	}
	mixedSummary := newContext(templateFor("full_lead", "buyer_lead", "buyer_summary", "detail_url"))
	if !supplyChainOutboxTemplateRequiresFullContent(mixedSummary.Template) || supplyChainOutboxTemplateUsesConciseContent(mixedSummary.Template) {
		t.Fatal("concise template mixed with legacy summary must keep legacy loading")
	}
	if err := loadSupplyChainOutboxFullContent(ctx, database, tenantID, mixedSummary); err != nil {
		t.Fatalf("load mixed summary content: %v", err)
	}
	if len(mixedSummary.BuyerItems) != 2 || len(mixedSummary.SellerItems) != 2 {
		t.Fatalf("mixed summary template must keep legacy full side loading: buyer=%d seller=%d", len(mixedSummary.BuyerItems), len(mixedSummary.SellerItems))
	}
}

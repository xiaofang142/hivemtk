package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

type supplyChainQueryProofStub struct {
	calls   int
	last    repository.SupplyChainQueryProofRequest
	resolve func(repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error)
}

func (stub *supplyChainQueryProofStub) LoadSupplyChainQueryProofs(_ context.Context, request repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
	stub.calls++
	stub.last = request
	return stub.resolve(request)
}

func supplyChainQueryAllowedProofResolver(allowedAccounts map[string]bool, allowedCustomers map[string]bool) func(repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
	return func(request repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
		set := repository.SupplyChainQueryProofSet{
			Tenant: repository.SupplyChainQueryTenantProof{TenantID: request.TenantID, Current: true},
		}
		for _, accountID := range request.AccountIDs {
			set.Accounts = append(set.Accounts, repository.SupplyChainQueryAccountProof{
				TenantID: request.TenantID, ViewerUserID: request.ViewerUserID, AccountID: accountID,
				Current: true, Allowed: allowedAccounts[accountID],
			})
		}
		for _, customerID := range request.CustomerIDs {
			set.Customers = append(set.Customers, repository.SupplyChainQueryCustomerProof{
				TenantID: request.TenantID, ViewerUserID: request.ViewerUserID, CustomerID: customerID,
				Current: true, Allowed: allowedCustomers[customerID],
			})
		}
		for _, source := range request.Sources {
			set.Sources = append(set.Sources, repository.SupplyChainQuerySourceProof{
				TenantID: request.TenantID, ViewerUserID: request.ViewerUserID, AccountID: source.AccountID,
				SessionID: source.SessionID, MessageID: source.MessageID, AuthorID: source.AuthorID,
				Current: true, Allowed: allowedAccounts[source.AccountID],
			})
		}
		return set, nil
	}
}

func supplyChainQueryTestDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.MessageHub{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.ChannelGroup{},
		&model.ChannelAccount{},
		&model.SupplyChainTask{},
		&model.SupplyChainOutboxDelivery{},
	)
	if database == nil {
		t.Fatal("test database unavailable")
	}
	return database
}

func createSupplyChainQueryFixture(t *testing.T, database *gorm.DB) {
	t.Helper()
	ctx71 := tenant.WithTenantID(context.Background(), 71)
	ctx72 := tenant.WithTenantID(context.Background(), 72)
	mustCreate := func(ctx context.Context, value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	customers := []model.Customer{
		{TenantID: 71, ID: "customer-jia", UnifiedID: "sc:jia", Name: "买方甲", SourceAccountID: "account-a"},
		{TenantID: 71, ID: "customer-yi", UnifiedID: "sc:yi", Name: "卖方乙", SourceAccountID: "account-b"},
		{TenantID: 71, ID: "customer-bing", UnifiedID: "sc:bing", Name: "买方丙", SourceAccountID: "account-a"},
		{TenantID: 71, ID: "customer-ding", UnifiedID: "sc:ding", Name: "隐藏买方丁", SourceAccountID: "account-d"},
		{TenantID: 71, ID: "customer-wu", UnifiedID: "sc:wu", Name: "隐藏卖方戊", SourceAccountID: "account-e"},
		{TenantID: 72, ID: "customer-jia-72", UnifiedID: "sc:jia:72", Name: "跨租户买方", SourceAccountID: "account-a"},
	}
	for index := range customers {
		ctx := ctx71
		if customers[index].TenantID == 72 {
			ctx = ctx72
		}
		mustCreate(ctx, &customers[index])
	}
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	items := []model.SupplyChainItem{
		{ID: "item-buyer-1", TenantID: 71, CustomerID: "customer-jia", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-a", Status: "active", CurrentRevision: 1},
		{ID: "item-buyer-2", TenantID: 71, CustomerID: "customer-jia", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-b", Status: "active", CurrentRevision: 1},
		{ID: "item-buyer-3", TenantID: 71, CustomerID: "customer-bing", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-a", Status: "fulfilled", CurrentRevision: 1},
		{ID: "item-seller-1", TenantID: 71, CustomerID: "customer-yi", Role: model.SupplyChainRoleSeller, SourceAccountID: "account-b", Status: "active", CurrentRevision: 1},
		{ID: "item-buyer-hidden", TenantID: 71, CustomerID: "customer-ding", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-d", Status: "active", CurrentRevision: 1},
		{ID: "item-seller-hidden", TenantID: 71, CustomerID: "customer-wu", Role: model.SupplyChainRoleSeller, SourceAccountID: "account-e", Status: "active", CurrentRevision: 1},
		{ID: "item-other-tenant", TenantID: 72, CustomerID: "customer-jia-72", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-a", Status: "active", CurrentRevision: 1},
	}
	for index := range items {
		ctx := ctx71
		if items[index].TenantID == 72 {
			ctx = ctx72
		}
		mustCreate(ctx, &items[index])
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 71, ItemID: "item-buyer-1", Revision: 1, Title: "抖音投流", ProductServiceType: "投流", Description: "上海美业抖音投流", SpecificationsJSON: `{"region":"上海美业"}`, PriceJSON: `{"raw":"预算8000"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("a", 64)},
		{TenantID: 71, ItemID: "item-buyer-2", Revision: 1, Title: "剪辑服务", ProductServiceType: "剪辑", Description: "短视频剪辑", SpecificationsJSON: `{}`, PriceJSON: `{"raw":"预算2800"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("b", 64)},
		{TenantID: 71, ItemID: "item-buyer-3", Revision: 1, Title: "英语家教", ProductServiceType: "家教", Description: "线上英语家教", SpecificationsJSON: `{"mode":"线上"}`, PriceJSON: `{"raw":"预算300每小时"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("c", 64)},
		{TenantID: 71, ItemID: "item-seller-1", Revision: 1, Title: "投流报价", ProductServiceType: "投流", Description: "上海美业投放报价", SpecificationsJSON: `{"region":"上海美业"}`, PriceJSON: `{"raw":"报价7000"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("d", 64)},
		{TenantID: 71, ItemID: "item-buyer-hidden", Revision: 1, Title: "隐藏需求", ProductServiceType: "隐藏", Description: "隐藏预算需求", SpecificationsJSON: `{"secret":"隐藏规格"}`, PriceJSON: `{"raw":"隐藏预算"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("e", 64)},
		{TenantID: 71, ItemID: "item-seller-hidden", Revision: 1, Title: "隐藏资源", ProductServiceType: "隐藏", Description: "隐藏资源描述", SpecificationsJSON: `{"secret":"隐藏规格"}`, PriceJSON: `{"raw":"隐藏报价"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("f", 64)},
		{TenantID: 72, ItemID: "item-other-tenant", Revision: 1, Title: "跨租户条目", ProductServiceType: "跨租户", Description: "跨租户需求", SpecificationsJSON: `{}`, PriceJSON: `{"raw":"跨租户预算"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("1", 64)},
	}
	for index := range revisions {
		ctx := ctx71
		if revisions[index].TenantID == 72 {
			ctx = ctx72
		}
		mustCreate(ctx, &revisions[index])
	}
	evidenceRows := []model.SupplyChainItemEvidence{
		{ID: "ev-1", TenantID: 71, ItemID: "item-buyer-1", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-a", ConversationID: "session-buyer-1", SystemMessageID: 101, AuthorID: "author-buyer-1", SupportedField: "title", QuoteReference: "需要上海投流", OccurredAt: occurred},
		{ID: "ev-2", TenantID: 71, ItemID: "item-buyer-1", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-b", ConversationID: "session-buyer-1", SystemMessageID: 102, AuthorID: "author-buyer-1", SupportedField: "price", QuoteReference: "买方预算八千原话", OccurredAt: occurred.Add(time.Minute)},
		{ID: "ev-3", TenantID: 71, ItemID: "item-buyer-2", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-b", ConversationID: "session-buyer-2", SystemMessageID: 103, AuthorID: "author-buyer-2", SupportedField: "title", QuoteReference: "需要短视频剪辑", OccurredAt: occurred},
		{ID: "ev-4", TenantID: 71, ItemID: "item-buyer-3", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-a", ConversationID: "session-buyer-3", SystemMessageID: 104, AuthorID: "author-buyer-3", SupportedField: "title", QuoteReference: "找线上英语家教", OccurredAt: occurred},
		{ID: "ev-5", TenantID: 71, ItemID: "item-seller-1", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-b", ConversationID: "session-seller-1", SystemMessageID: 105, AuthorID: "author-seller-1", SupportedField: "title", QuoteReference: "卖方报价原话", OccurredAt: occurred},
		{ID: "ev-6", TenantID: 71, ItemID: "item-buyer-hidden", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-d", ConversationID: "session-buyer-hidden", SystemMessageID: 106, AuthorID: "author-buyer-hidden", SupportedField: "title", QuoteReference: "隐藏买方原话", OccurredAt: occurred},
		{ID: "ev-7", TenantID: 71, ItemID: "item-seller-hidden", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-e", ConversationID: "session-seller-hidden", SystemMessageID: 107, AuthorID: "author-seller-hidden", SupportedField: "title", QuoteReference: "隐藏卖方原话", OccurredAt: occurred},
		{ID: "ev-8", TenantID: 72, ItemID: "item-other-tenant", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "account-a", ConversationID: "session-other-tenant", SystemMessageID: 108, AuthorID: "author-other-tenant", SupportedField: "title", QuoteReference: "跨租户原话", OccurredAt: occurred},
	}
	for index := range evidenceRows {
		ctx := ctx71
		if evidenceRows[index].TenantID == 72 {
			ctx = ctx72
		}
		mustCreate(ctx, &evidenceRows[index])
	}
	hubNames := map[uint]string{
		101: "买方原声", 102: "买方补充", 103: "剪辑买方", 104: "家教买方",
		105: "卖方原声", 106: "隐藏买方", 107: "隐藏卖方", 108: "跨租户买方",
	}
	for hubID, hubName := range hubNames {
		hubTenantID := uint(71)
		hubCtx := ctx71
		if hubID == 108 {
			hubTenantID = 72
			hubCtx = ctx72
		}
		mustCreate(hubCtx, &model.MessageHub{
			ID: hubID, TenantID: hubTenantID, GroupCode: "wecom", MsgID: fmt.Sprintf("query-hub-%d", hubID),
			Direction: "inbound", AccountID: "account-a", Status: "received", MsgType: "text",
			ConversationID: fmt.Sprintf("query-hub-conv-%d", hubID), SenderName: hubName, SentAt: occurred,
		})
	}
	scopeID := "query-scope-71"
	scopeVersion := uint(1)
	scopeEffective := occurred.Add(-time.Hour)
	mustCreate(ctx71, &model.SupplyChainMatchScopeAuthorization{
		ID: scopeID, TenantID: 71, GrantedByUserID: 1, GrantedToGroupID: "query-group", GroupVersion: 1,
		AccountIDsJSON: `["account-a","account-b","account-c"]`, Version: scopeVersion,
		Status: model.SupplyChainStatusActive, EffectiveAt: &scopeEffective,
	})
	mustCreate(ctx71, &model.SupplyChainAgent{ID: 71, TenantID: 71, Name: "query-agent", Status: model.SupplyChainStatusActive, Version: 1})
	mustCreate(ctx71, &model.ChannelAccount{ID: 10, TenantID: 71, GroupCode: "wecom", Name: "query-channel", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}})
	mustCreate(ctx71, &model.SupplyChainAccountBinding{
		TenantID: 71, ChannelAccountID: "10", AgentID: 71,
		AccountGroupID: "query-group", AccountGroupVersion: 1, Enabled: true, Version: 1,
	})
	pairScopeID := scopeID
	pairScopeVersion := scopeVersion
	pairs := []model.SupplyChainMatchPair{
		{ID: "pair-visible", TenantID: 71, BuyerItemID: "item-buyer-1", BuyerRevision: 1, SellerItemID: "item-seller-1", SellerRevision: 1, MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion, Status: "notified"},
		{ID: "pair-hidden-counterpart", TenantID: 71, BuyerItemID: "item-buyer-1", BuyerRevision: 1, SellerItemID: "item-seller-hidden", SellerRevision: 1, MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion, Status: "notified"},
		{ID: "pair-hidden-buyer", TenantID: 71, BuyerItemID: "item-buyer-hidden", BuyerRevision: 1, SellerItemID: "item-seller-1", SellerRevision: 1, MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion, Status: "notified"},
		{ID: "pair-invalidated", TenantID: 71, BuyerItemID: "item-buyer-1", BuyerRevision: 2, SellerItemID: "item-seller-1", SellerRevision: 2, MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion, Status: "invalidated"},
	}
	for index := range pairs {
		mustCreate(ctx71, &pairs[index])
	}
}

func createSupplyChainQueryTask(t *testing.T, database *gorm.DB, id string, tenantID uint, accountID string, messageID uint64, status string) {
	t.Helper()
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	task := model.SupplyChainTask{
		ID: id, TenantID: tenantID, EventID: "event-" + id, SystemMessageID: messageID,
		ChannelAccountID: accountID, Status: status,
	}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatalf("create task failed: %v", err)
	}
}

func supplyChainQueryProjectionFromData(
	t *testing.T,
	data *repository.SupplyChainQueryData,
	tenantID uint,
	viewerUserID uint,
	viewerAccounts []string,
	surface string,
	target *service.SupplyChainQueryTarget,
	pagination service.SupplyChainQueryPagination,
	includeHistorical bool,
) *service.SupplyChainQueryProjection {
	t.Helper()
	input := service.SupplyChainQueryInput{
		Surface: surface,
		Viewer: service.SupplyChainQueryViewerScope{
			TenantID: tenantID, UserID: viewerUserID, AccountIDs: viewerAccounts,
			IncludeHistorical: includeHistorical,
		},
		Target:            target,
		Pagination:        pagination,
		IncludeHistorical: includeHistorical,
		Task: service.SupplyChainQueryTaskState{
			TenantID: data.Task.TenantID, Status: data.Task.Status,
		},
		Proofs: service.SupplyChainQueryPermissionProofs{
			Tenant: service.SupplyChainQueryTenantPermissionProof{
				TenantID: data.Proofs.Tenant.TenantID, Current: data.Proofs.Tenant.Current,
			},
		},
	}
	for _, item := range data.Items {
		converted := service.SupplyChainQueryItem{
			TenantID: tenantID, ItemID: item.ItemID, CustomerID: item.CustomerID, CustomerName: item.CustomerName,
			Role: item.Role, SourceAccountID: item.SourceAccountID, SourceAccountName: item.SourceAccountName,
			Title: item.Title, Specification: item.Specification, Price: item.Price, Location: item.Location,
			ValidFrom: item.ValidFrom, ValidUntil: item.ValidUntil, Historical: item.Historical,
			ContextOnly: item.ContextOnly,
		}
		for _, evidence := range item.Evidence {
			converted.Evidence = append(converted.Evidence, service.SupplyChainQueryEvidence{
				TenantID: tenantID, EvidenceID: evidence.EvidenceID, SourceType: evidence.SourceType,
				SourceAccountID: evidence.SourceAccountID, SourceAccountName: evidence.SourceAccountName,
				SessionID: evidence.SessionID, MessageID: evidence.MessageID, AuthorID: evidence.AuthorID,
				AuthorName: evidence.AuthorName, SupportedField: evidence.SupportedField,
				OccurredAt: evidence.OccurredAt, Excerpt: evidence.Excerpt,
			})
		}
		input.Items = append(input.Items, converted)
	}
	for _, pair := range data.Pairs {
		input.Pairs = append(input.Pairs, service.SupplyChainQueryPair{
			TenantID: tenantID, PairID: pair.PairID, BuyerItemID: pair.BuyerItemID, SellerItemID: pair.SellerItemID,
		})
	}
	for _, proof := range data.Proofs.Accounts {
		input.Proofs.Accounts = append(input.Proofs.Accounts, service.SupplyChainQueryAccountPermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID, AccountID: proof.AccountID,
			Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	for _, proof := range data.Proofs.Customers {
		input.Proofs.Customers = append(input.Proofs.Customers, service.SupplyChainQueryCustomerPermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID, CustomerID: proof.CustomerID,
			Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	for _, proof := range data.Proofs.Sources {
		input.Proofs.Sources = append(input.Proofs.Sources, service.SupplyChainQuerySourcePermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID, AccountID: proof.AccountID,
			SessionID: proof.SessionID, MessageID: proof.MessageID, AuthorID: proof.AuthorID,
			Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	projection, err := service.ProjectSupplyChainQuery(input)
	if err != nil {
		t.Fatalf("project query failed: %v", err)
	}
	return projection
}

func supplyChainQueryDefaultPagination() service.SupplyChainQueryPagination {
	return service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 10, SellerPage: 1, SellerPageSize: 10}
}

func supplyChainQueryRendered(value any) string {
	return fmt.Sprintf("%#v", value)
}

func TestSupplyChainQueryDataProviderRejectsInvalidContextAndMissingProofs(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	request := repository.SupplyChainQueryDataRequest{ViewerUserID: 1001, AccountIDs: []string{"account-a", "account-b", "account-c"}}
	if _, err := provider.LoadSupplyChainQueryData(ctx, 71, request); err != nil {
		t.Fatalf("valid load failed: %v", err)
	}
	request.ViewerUserID = 0
	if _, err := provider.LoadSupplyChainQueryData(ctx, 71, request); !errors.Is(err, repository.ErrSupplyChainQueryScopeInvalid) {
		t.Fatalf("missing viewer must be rejected, got %v", err)
	}
	request.ViewerUserID = 1001
	for _, invalid := range []struct {
		name     string
		ctx      context.Context
		tenantID uint
	}{
		{"nil context", nil, 71},
		{"missing tenant", context.Background(), 71},
		{"system scope", tenant.WithSystemScope(ctx), 71},
		{"tenant mismatch", tenant.WithTenantID(context.Background(), 72), 71},
		{"zero tenant", ctx, 0},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			proofStub.calls = 0
			if _, err := provider.LoadSupplyChainQueryData(invalid.ctx, invalid.tenantID, request); !errors.Is(err, repository.ErrSupplyChainQueryScopeInvalid) {
				t.Fatalf("expected scope invalid, got %v", err)
			}
			if proofStub.calls != 0 {
				t.Fatalf("invalid scope must not call proof provider, calls=%d", proofStub.calls)
			}
		})
	}
	noProofProvider := repository.NewSupplyChainQueryDataProviderWithDB(database, nil)
	if _, err := noProofProvider.LoadSupplyChainQueryData(ctx, 71, request); !errors.Is(err, repository.ErrSupplyChainQueryProofUnavailable) {
		t.Fatalf("nil proof provider must fail closed, got %v", err)
	}
	failingProof := &supplyChainQueryProofStub{resolve: func(repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
		return repository.SupplyChainQueryProofSet{}, errors.New("proof backend unavailable")
	}}
	if _, err := repository.NewSupplyChainQueryDataProviderWithDB(database, failingProof).LoadSupplyChainQueryData(ctx, 71, request); !errors.Is(err, repository.ErrSupplyChainQueryProofUnavailable) {
		t.Fatalf("proof provider failure must fail closed, got %v", err)
	}
	staleTenantProof := &supplyChainQueryProofStub{resolve: func(repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
		return repository.SupplyChainQueryProofSet{Tenant: repository.SupplyChainQueryTenantProof{TenantID: 71, Current: false}}, nil
	}}
	if _, err := repository.NewSupplyChainQueryDataProviderWithDB(database, staleTenantProof).LoadSupplyChainQueryData(ctx, 71, request); !errors.Is(err, repository.ErrSupplyChainQueryProofInvalid) {
		t.Fatalf("stale tenant proof must be rejected, got %v", err)
	}
	wrongViewerProof := &supplyChainQueryProofStub{resolve: func(repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
		return repository.SupplyChainQueryProofSet{
			Tenant: repository.SupplyChainQueryTenantProof{TenantID: 71, Current: true},
			Accounts: []repository.SupplyChainQueryAccountProof{{
				TenantID: 71, ViewerUserID: 2002, AccountID: "account-a", Current: true, Allowed: true,
			}},
		}, nil
	}}
	if _, err := repository.NewSupplyChainQueryDataProviderWithDB(database, wrongViewerProof).LoadSupplyChainQueryData(ctx, 71, request); !errors.Is(err, repository.ErrSupplyChainQueryProofInvalid) {
		t.Fatalf("foreign viewer proof must be rejected, got %v", err)
	}
}

func TestSupplyChainQueryDataProviderFailsClosedForEmptyAccountScope(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	for _, accountIDs := range [][]string{nil, {}, {"", "   "}} {
		data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
			ViewerUserID: 1001, AccountIDs: accountIDs,
		})
		if err != nil {
			t.Fatalf("空账号集合不应报错，账号=%#v err=%v", accountIDs, err)
		}
		if len(data.Items) != 0 || len(data.Pairs) != 0 {
			t.Fatalf("空账号集合必须 fail-closed 返回空，账号=%#v items=%+v pairs=%+v", accountIDs, data.Items, data.Pairs)
		}
	}
}

func TestSupplyChainAssistantStoreListItemsAfterLimitsAndPaginates(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 93)
	for _, itemID := range []string{"assistant-item-a", "assistant-item-b", "assistant-item-c"} {
		if err := database.WithContext(ctx).Create(&model.SupplyChainItem{
			ID: itemID, TenantID: 93, CustomerID: "assistant-customer", Role: model.SupplyChainRoleBuyer,
			SourceAccountID: "assistant-account", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
		}).Error; err != nil {
			t.Fatalf("seed assistant item failed: %v", err)
		}
	}
	if err := database.WithContext(tenant.WithTenantID(context.Background(), 94)).Create(&model.SupplyChainItem{
		ID: "assistant-item-other-tenant", TenantID: 94, CustomerID: "assistant-customer", Role: model.SupplyChainRoleBuyer,
		SourceAccountID: "assistant-account", Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}).Error; err != nil {
		t.Fatalf("seed other tenant item failed: %v", err)
	}
	store := repository.NewSupplyChainAssistantStoreWithDB(database)
	empty, err := store.ListItemsAfter(ctx, 93, "", 0)
	if err != nil || len(empty) != 0 {
		t.Fatalf("non-positive limit must return empty, items=%+v err=%v", empty, err)
	}
	first, err := store.ListItemsAfter(ctx, 93, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || first[0].ID != "assistant-item-a" || first[1].ID != "assistant-item-b" {
		t.Fatalf("limit/cursor first page wrong: %+v", first)
	}
	second, err := store.ListItemsAfter(ctx, 93, first[1].ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].ID != "assistant-item-c" {
		t.Fatalf("limit/cursor second page wrong: %+v", second)
	}
	all, err := store.ListItems(ctx, 93)
	if err != nil || len(all) != 3 {
		t.Fatalf("legacy ListItems must remain compatible: items=%+v err=%v", all, err)
	}
}

func TestSupplyChainQueryDataProviderScopesTenantAndProjectsOnlyAuthorizedItems(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range data.Items {
		if item.ItemID == "item-other-tenant" || strings.Contains(item.Title, "跨租户") {
			t.Fatalf("cross-tenant item leaked into repository data: %+v", item)
		}
	}
	if proofStub.calls != 1 || proofStub.last.TenantID != 71 || proofStub.last.ViewerUserID != 1001 {
		t.Fatalf("proof provider must receive tenant and viewer identity: %+v", proofStub.last)
	}
	projection := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
	if projection.Status != service.SupplyChainQueryStatusMatched || projection.TaskStatus != service.SupplyChainQueryTaskStatusNone {
		t.Fatalf("unexpected status: %+v", projection)
	}
	if projection.Buyer.TotalItems != 2 || projection.Buyer.TotalCustomers != 1 || projection.Seller.TotalItems != 1 || projection.Seller.TotalCustomers != 1 {
		t.Fatalf("authorized visible counts are wrong: buyer=%+v seller=%+v", projection.Buyer, projection.Seller)
	}
	var buyerFirst *service.SupplyChainQueryProjectedItem
	for index := range projection.Buyer.Items {
		if projection.Buyer.Items[index].ItemID == "item-buyer-1" {
			buyerFirst = &projection.Buyer.Items[index]
		}
	}
	if buyerFirst == nil || buyerFirst.Title != "抖音投流" || buyerFirst.Price != "预算8000" || len(buyerFirst.Evidence) != 2 ||
		buyerFirst.Evidence[0].MessageID != "101" || buyerFirst.Evidence[0].AuthorName != "买方原声" ||
		buyerFirst.Evidence[0].SupportedField != "title" || buyerFirst.Evidence[0].OccurredAt == nil ||
		buyerFirst.Evidence[1].Excerpt != "买方预算八千原话" || buyerFirst.Evidence[1].AuthorName != "买方补充" ||
		buyerFirst.Evidence[1].SupportedField != "price" || buyerFirst.Evidence[1].OccurredAt == nil {
		t.Fatalf("item revision/evidence projection is wrong: %+v", buyerFirst)
	}
	if len(buyerFirst.Matches) != 1 || buyerFirst.Matches[0].PairID != "pair-visible" ||
		buyerFirst.Matches[0].Counterpart.ItemID != "item-seller-1" || buyerFirst.Matches[0].Counterpart.CustomerName != "卖方乙" {
		t.Fatalf("authorized pair projection is wrong: %+v", buyerFirst.Matches)
	}
	rendered := supplyChainQueryRendered(projection)
	for _, hidden := range []string{
		"item-buyer-hidden", "隐藏买方丁", "customer-ding", "隐藏需求", "隐藏预算", "隐藏买方原话",
		"item-seller-hidden", "隐藏卖方戊", "customer-wu", "隐藏资源", "隐藏规格", "隐藏报价", "隐藏卖方原话",
		"pair-hidden-counterpart", "pair-hidden-buyer", "pair-invalidated",
		"item-other-tenant", "跨租户买方", "跨租户需求", "跨租户原话",
	} {
		if strings.Contains(rendered, hidden) {
			t.Fatalf("projection leaked hidden content %q: %s", hidden, rendered)
		}
	}
}

func TestSupplyChainQueryDataProviderIncludesAuthorizedMatchCounterpartsForCustomer360(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	withoutCounterparts, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, CustomerID: "customer-jia",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(withoutCounterparts.Items) != 2 || len(withoutCounterparts.Pairs) != 0 {
		t.Fatalf("default customer load must not include counterpart items: items=%+v pairs=%+v", withoutCounterparts.Items, withoutCounterparts.Pairs)
	}
	withCounterparts, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, CustomerID: "customer-jia", IncludeMatchCounterparts: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	loadedItemIDs := make(map[string]bool, len(withCounterparts.Items))
	for _, item := range withCounterparts.Items {
		loadedItemIDs[item.ItemID] = true
	}
	if len(withCounterparts.Items) != 3 || !loadedItemIDs["item-buyer-1"] || !loadedItemIDs["item-seller-1"] || loadedItemIDs["item-seller-hidden"] {
		t.Fatalf("counterpart context must contain only authorized in-scope counterpart: %+v", withCounterparts.Items)
	}
	if len(withCounterparts.Pairs) != 1 || withCounterparts.Pairs[0].PairID != "pair-visible" {
		t.Fatalf("counterpart context must include visible pair only: %+v", withCounterparts.Pairs)
	}
	projection := supplyChainQueryProjectionFromData(
		t, withCounterparts, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceCustomer360,
		&service.SupplyChainQueryTarget{CustomerID: "customer-jia"}, supplyChainQueryDefaultPagination(), false,
	)
	if projection.Buyer.TotalItems != 2 || projection.Seller.TotalItems != 0 {
		t.Fatalf("customer360 target must return only target customer's items: buyer=%+v seller=%+v", projection.Buyer, projection.Seller)
	}
	var matchedBuyer *service.SupplyChainQueryProjectedItem
	for index := range projection.Buyer.Items {
		if projection.Buyer.Items[index].ItemID == "item-buyer-1" {
			matchedBuyer = &projection.Buyer.Items[index]
		}
	}
	if matchedBuyer == nil || matchedBuyer.VisibleMatchCount != 1 || len(matchedBuyer.Matches) != 1 ||
		matchedBuyer.Matches[0].PairID != "pair-visible" || matchedBuyer.Matches[0].Counterpart.ItemID != "item-seller-1" ||
		matchedBuyer.Matches[0].Counterpart.CustomerName != "卖方乙" || matchedBuyer.Matches[0].Counterpart.Title != "投流报价" {
		t.Fatalf("customer360 target must keep authorized visible match: %+v", matchedBuyer)
	}
	rendered := supplyChainQueryRendered(projection)
	for _, hidden := range []string{"item-seller-hidden", "隐藏卖方戊", "pair-hidden", "pair-invalidated"} {
		if strings.Contains(rendered, hidden) {
			t.Fatalf("customer360 projection leaked hidden content %q: %s", hidden, rendered)
		}
	}
}

func TestSupplyChainQueryDataProviderRoleFilterAndAccountNames(t *testing.T) {
	tenantID := uint(912231)
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.ChannelAccount{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainTask{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
	)
	ctx := tenant.WithTenantID(context.Background(), tenantID)
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed account-name fixture: %v", err)
		}
	}
	mustCreate(&model.ChannelAccount{ID: 47, TenantID: tenantID, GroupCode: "wecom", Name: "家教-家长-林", Type: "dm", Status: 1, IdentifyCode: "alias-test-47", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}})
	mustCreate(&model.ChannelAccount{ID: 49, TenantID: tenantID, GroupCode: "wecom", Name: "家教-机构-吴", Type: "dm", Status: 1, IdentifyCode: "alias-test-49", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}})
	mustCreate(&model.Customer{TenantID: tenantID, ID: "alias-buyer", UnifiedID: "alias:buyer", Name: "家长客户", SourceAccountID: "47"})
	mustCreate(&model.Customer{TenantID: tenantID, ID: "alias-seller", UnifiedID: "alias:seller", Name: "机构客户", SourceAccountID: "49"})
	mustCreate(&model.SupplyChainItem{ID: "alias-buyer-item", TenantID: tenantID, CustomerID: "alias-buyer", Role: model.SupplyChainRoleBuyer, SourceAccountID: "47", Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1})
	mustCreate(&model.SupplyChainItem{ID: "alias-seller-item", TenantID: tenantID, CustomerID: "alias-seller", Role: model.SupplyChainRoleSeller, SourceAccountID: "49", Status: model.SupplyChainStatusActive, CurrentRevision: 1, SubstantiveRevision: 1})
	effective := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	scopeID := "alias-scope"
	scopeVersion := uint(1)
	agentID := uint64(912)
	groupID := repository.SupplyChainAgentAutoGroupID(tenantID, agentID)
	mustCreate(&model.SupplyChainAgent{ID: agentID, TenantID: tenantID, Name: "alias-agent", Status: model.SupplyChainStatusActive, Version: 1})
	for _, accountID := range []string{"47", "49"} {
		mustCreate(&model.SupplyChainAccountBinding{TenantID: tenantID, ChannelAccountID: accountID, AgentID: agentID, AccountGroupID: groupID, AccountGroupVersion: 1, Enabled: true, Version: 1})
	}
	mustCreate(&model.SupplyChainMatchScopeAuthorization{ID: scopeID, TenantID: tenantID, AgentID: agentID, GrantedByUserID: 1, GrantedToGroupID: groupID, GroupVersion: 1, AccountIDsJSON: `["47","49"]`, Version: scopeVersion, Status: model.SupplyChainStatusActive, EffectiveAt: &effective})
	mustCreate(&model.SupplyChainItemRevision{TenantID: tenantID, ItemID: "alias-buyer-item", Revision: 1, Title: "求徐汇区家教", ProductServiceType: "家教", Description: "需求", SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, ContentHash: "alias-buyer-hash"})
	mustCreate(&model.SupplyChainItemRevision{TenantID: tenantID, ItemID: "alias-seller-item", Revision: 1, Title: "小班课服务", ProductServiceType: "家教", Description: "服务", SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, ContentHash: "alias-seller-hash"})
	mustCreate(&model.SupplyChainItemEvidence{ID: "alias-buyer-evidence", TenantID: tenantID, ItemID: "alias-buyer-item", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "47", ConversationID: "alias-conv-buyer", SystemMessageID: 184779, AuthorID: "alias-author-buyer", SupportedField: "title", QuoteReference: "求徐汇区家教", OccurredAt: effective})
	mustCreate(&model.SupplyChainItemEvidence{ID: "alias-seller-evidence", TenantID: tenantID, ItemID: "alias-seller-item", ItemRevision: 1, SourceType: "system_message", ChannelAccountID: "49", ConversationID: "alias-conv-seller", SystemMessageID: 177864, AuthorID: "alias-author-seller", SupportedField: "title", QuoteReference: "小班课服务", OccurredAt: effective})
	mustCreate(&model.SupplyChainMatchPair{ID: "alias-pair", TenantID: tenantID, BuyerItemID: "alias-buyer-item", BuyerRevision: 1, SellerItemID: "alias-seller-item", SellerRevision: 1, MatchScopeID: &scopeID, MatchScopeVersion: &scopeVersion, Status: "notified"})
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"47": true, "49": true},
		map[string]bool{"alias-buyer": true, "alias-seller": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, tenantID, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"47", "49"}, Role: model.SupplyChainRoleBuyer,
	})
	if err != nil {
		t.Fatal(err)
	}
	roleProjection := supplyChainQueryProjectionFromData(t, data, tenantID, 1001, []string{"47", "49"}, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
	if roleProjection.Buyer.TotalItems != 1 || roleProjection.Seller.TotalItems != 0 || len(roleProjection.Buyer.Items) != 1 {
		t.Fatalf("role filter must output only buyer item while loading counterpart context: %+v", roleProjection)
	}
	buyer := roleProjection.Buyer.Items[0]
	if buyer.SourceAccountName != "家教-家长-林" || len(buyer.Evidence) != 1 || buyer.Evidence[0].SourceAccountName != "家教-家长-林" {
		t.Fatalf("buyer source account name missing: %+v", buyer)
	}
	if len(buyer.Matches) != 1 || buyer.VisibleMatchCount != 1 || buyer.Matches[0].PairID != "alias-pair" ||
		buyer.Matches[0].Counterpart.ItemID != "alias-seller-item" ||
		buyer.Matches[0].Counterpart.SourceAccountName != "家教-机构-吴" ||
		len(buyer.Matches[0].Counterpart.Evidence) != 1 ||
		buyer.Matches[0].Counterpart.Evidence[0].SourceAccountName != "家教-机构-吴" {
		t.Fatalf("buyer match counterpart or source account name missing: %+v", buyer.Matches)
	}
}

func TestSupplyChainQueryDataProviderFailsClosedWithoutProofsAndRestrictsTargets(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	tenantOnlyProof := &supplyChainQueryProofStub{resolve: func(request repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
		return repository.SupplyChainQueryProofSet{Tenant: repository.SupplyChainQueryTenantProof{TenantID: request.TenantID, Current: true}}, nil
	}}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, tenantOnlyProof)
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{ViewerUserID: 1001, AccountIDs: viewerAccounts})
	if err != nil {
		t.Fatal(err)
	}
	emptyProjection := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
	if emptyProjection.Status != service.SupplyChainQueryStatusNoVisibleMatch || emptyProjection.Buyer.TotalItems != 0 || emptyProjection.Seller.TotalItems != 0 {
		t.Fatalf("missing object proofs must yield no visible match: %+v", emptyProjection)
	}
	rendered := supplyChainQueryRendered(emptyProjection)
	for _, hidden := range []string{"item-buyer-1", "买方甲", "抖音投流", "预算8000", "需要上海投流", "item-seller-1", "隐藏"} {
		if strings.Contains(rendered, hidden) {
			t.Fatalf("missing proofs leaked %q: %s", hidden, rendered)
		}
	}
	target := &service.SupplyChainQueryTarget{ItemID: "item-buyer-1"}
	restricted := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, target, supplyChainQueryDefaultPagination(), false)
	if restricted.Status != service.SupplyChainQueryStatusRestricted || restricted.Buyer.TotalItems != 0 || restricted.Seller.TotalItems != 0 {
		t.Fatalf("denied target must be restricted: %+v", restricted)
	}
	allowedProof := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	noSourceProvider := repository.NewSupplyChainQueryDataProviderWithDB(database, allowedProof)
	data, err = noSourceProvider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{ViewerUserID: 1001, AccountIDs: viewerAccounts})
	if err != nil {
		t.Fatal(err)
	}
	data.Proofs.Sources = nil
	noSourceProjection := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
	if noSourceProjection.Status != service.SupplyChainQueryStatusMatched || noSourceProjection.Buyer.TotalItems != 2 {
		t.Fatalf("object-visible item should remain with restricted sources: %+v", noSourceProjection)
	}
	for _, item := range noSourceProjection.Buyer.Items {
		if len(item.Evidence) != 0 || !item.SourceRestricted {
			t.Fatalf("missing source proof must hide evidence: %+v", item)
		}
	}
	sourceRendered := supplyChainQueryRendered(noSourceProjection)
	for _, hidden := range []string{"需要上海投流", "买方预算八千原话", "session-buyer-1", "message-buyer"} {
		if strings.Contains(sourceRendered, hidden) {
			t.Fatalf("missing source proofs leaked %q: %s", hidden, sourceRendered)
		}
	}
	sourceTarget := &service.SupplyChainQueryTarget{SessionID: "session-buyer-1", MessageID: "101"}
	sourceRestricted := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceChat, sourceTarget, supplyChainQueryDefaultPagination(), false)
	if sourceRestricted.Status != service.SupplyChainQueryStatusRestricted {
		t.Fatalf("source target without source proof must be restricted: %+v", sourceRestricted)
	}
	customerTarget := &service.SupplyChainQueryTarget{CustomerID: "customer-ding"}
	customerRestricted := supplyChainQueryProjectionFromData(t, noSourceProjectionData(t, data), 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceCustomer360, customerTarget, supplyChainQueryDefaultPagination(), false)
	if customerRestricted.Status != service.SupplyChainQueryStatusRestricted || strings.Contains(supplyChainQueryRendered(customerRestricted), "隐藏买方丁") {
		t.Fatalf("denied customer target must be restricted without leak: %+v", customerRestricted)
	}
}

func noSourceProjectionData(t *testing.T, data *repository.SupplyChainQueryData) *repository.SupplyChainQueryData {
	t.Helper()
	cloned := *data
	cloned.Proofs.Sources = nil
	return &cloned
}

func TestSupplyChainQueryDataProviderFiltersRoleStatusAccountCustomerAndPagination(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	validFrom := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	validUntil := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-1").
		Updates(map[string]any{"valid_from": validFrom, "valid_until": validUntil}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItemRevision{}).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", 71, "item-buyer-1", 1).
		Updates(map[string]any{
			"location_remote_json": `{"location":"上海","delivery_mode":"onsite_required"}`,
			"price_json":           `{"raw":"预算8000元/项目","min_amount":6000.25,"max_amount":8000.75,"currency":"CNY","unit":"项目"}`,
		}).Error; err != nil {
		t.Fatal(err)
	}
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	allowedAccounts := map[string]bool{"account-a": true, "account-b": true, "account-c": true}
	allowedCustomers := map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(allowedAccounts, allowedCustomers)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	load := func(request repository.SupplyChainQueryDataRequest) *service.SupplyChainQueryProjection {
		t.Helper()
		request.ViewerUserID = 1001
		request.AccountIDs = viewerAccounts
		data, err := provider.LoadSupplyChainQueryData(ctx, 71, request)
		if err != nil {
			t.Fatal(err)
		}
		return supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), request.IncludeHistorical)
	}
	roleProjection := load(repository.SupplyChainQueryDataRequest{Role: model.SupplyChainRoleSeller})
	if roleProjection.Buyer.TotalItems != 0 || roleProjection.Seller.TotalItems != 1 || roleProjection.Seller.Items[0].ItemID != "item-seller-1" {
		t.Fatalf("role filter must apply before projection: %+v", roleProjection)
	}
	if len(roleProjection.Seller.Items[0].Matches) != 1 || roleProjection.Seller.Items[0].VisibleMatchCount != 1 ||
		roleProjection.Seller.Items[0].Matches[0].PairID != "pair-visible" ||
		roleProjection.Seller.Items[0].Matches[0].Counterpart.ItemID != "item-buyer-1" {
		t.Fatalf("role filter must keep visible counterpart matches: %+v", roleProjection.Seller.Items[0])
	}
	searchData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, ItemID: "item-buyer-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(searchData.Items) != 1 || searchData.Items[0].Location != "上海" ||
		searchData.Items[0].PriceMin != "6000.25" || searchData.Items[0].PriceMax != "8000.75" ||
		searchData.Items[0].Currency != "CNY" || searchData.Items[0].Unit != "项目" ||
		searchData.Items[0].ValidFrom == nil || !searchData.Items[0].ValidFrom.Equal(validFrom) ||
		searchData.Items[0].ValidUntil == nil || !searchData.Items[0].ValidUntil.Equal(validUntil) {
		t.Fatalf("当前版本地点与有效期应传入搜索投影，得到 %+v", searchData.Items)
	}
	statusProjection := load(repository.SupplyChainQueryDataRequest{Status: "fulfilled", IncludeHistorical: true})
	if statusProjection.Buyer.TotalItems != 1 || statusProjection.Buyer.Items[0].ItemID != "item-buyer-3" || !statusProjection.Buyer.Items[0].Historical {
		t.Fatalf("status filter with historical permission is wrong: %+v", statusProjection)
	}
	statusWithoutHistory := load(repository.SupplyChainQueryDataRequest{Status: "fulfilled"})
	if statusWithoutHistory.Status != service.SupplyChainQueryStatusNoVisibleMatch || statusWithoutHistory.Buyer.TotalItems != 0 {
		t.Fatalf("historical status must stay hidden without permission: %+v", statusWithoutHistory)
	}
	activeProjection := load(repository.SupplyChainQueryDataRequest{Status: "active", IncludeHistorical: true})
	if activeProjection.Buyer.TotalItems != 2 || activeProjection.Buyer.TotalCustomers != 1 || activeProjection.Seller.TotalItems != 1 {
		t.Fatalf("active status filter included historical item: %+v", activeProjection)
	}
	accountProjection := load(repository.SupplyChainQueryDataRequest{AccountID: "account-b"})
	if accountProjection.Buyer.TotalItems != 1 || accountProjection.Buyer.Items[0].ItemID != "item-buyer-2" || accountProjection.Seller.TotalItems != 1 {
		t.Fatalf("account filter is wrong: %+v", accountProjection)
	}
	hiddenAccountProjection := load(repository.SupplyChainQueryDataRequest{AccountID: "account-d"})
	if hiddenAccountProjection.Status != service.SupplyChainQueryStatusNoVisibleMatch || hiddenAccountProjection.Buyer.TotalItems != 0 {
		t.Fatalf("hidden account filter must not reveal items: %+v", hiddenAccountProjection)
	}
	if strings.Contains(supplyChainQueryRendered(hiddenAccountProjection), "隐藏需求") {
		t.Fatal("hidden account filter leaked item text")
	}
	customerProjection := load(repository.SupplyChainQueryDataRequest{CustomerID: "customer-jia"})
	if customerProjection.Buyer.TotalItems != 2 || customerProjection.Buyer.TotalCustomers != 1 || customerProjection.Seller.TotalItems != 0 {
		t.Fatalf("customer filter is wrong: %+v", customerProjection)
	}
	for _, item := range customerProjection.Buyer.Items {
		if len(item.Matches) != 0 {
			t.Fatalf("pairs requiring filtered-out counterpart must be excluded before projection: %+v", item)
		}
	}
	fullData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, IncludeHistorical: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	page1 := supplyChainQueryProjectionFromData(t, fullData, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil,
		service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 2, SellerPage: 1, SellerPageSize: 1}, true)
	if page1.Buyer.TotalItems != 3 || page1.Buyer.TotalCustomers != 2 || len(page1.Buyer.Items) != 2 || !page1.Buyer.HasMore ||
		page1.Seller.TotalItems != 1 || len(page1.Seller.Items) != 1 || page1.Seller.HasMore {
		t.Fatalf("first page counts are wrong: buyer=%+v seller=%+v", page1.Buyer, page1.Seller)
	}
	page2 := supplyChainQueryProjectionFromData(t, fullData, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil,
		service.SupplyChainQueryPagination{BuyerPage: 2, BuyerPageSize: 2, SellerPage: 2, SellerPageSize: 1}, true)
	if page2.Buyer.TotalItems != 3 || len(page2.Buyer.Items) != 1 || page2.Buyer.HasMore ||
		page2.Seller.TotalItems != 1 || len(page2.Seller.Items) != 0 || page2.Seller.HasMore {
		t.Fatalf("second page counts are wrong: buyer=%+v seller=%+v", page2.Buyer, page2.Seller)
	}
	seen := map[string]bool{}
	for _, item := range append(append([]service.SupplyChainQueryProjectedItem{}, page1.Buyer.Items...), page2.Buyer.Items...) {
		seen[item.ItemID] = true
	}
	if len(seen) != 3 || !seen["item-buyer-1"] || !seen["item-buyer-2"] || !seen["item-buyer-3"] {
		t.Fatalf("pagination must cover visible items exactly: %+v", seen)
	}
	for _, invalid := range []repository.SupplyChainQueryDataRequest{
		{Role: "manager"},
		{Status: "unknown"},
	} {
		invalid.ViewerUserID = 1001
		invalid.AccountIDs = viewerAccounts
		if _, err := provider.LoadSupplyChainQueryData(ctx, 71, invalid); !errors.Is(err, repository.ErrSupplyChainQueryDataInvalid) {
			t.Fatalf("invalid filter must be rejected, got %v", err)
		}
	}
}

func TestSupplyChainQueryDataProviderSurfacesTaskStatesAndRestrictedStatus(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	tenantOnlyProof := &supplyChainQueryProofStub{resolve: func(request repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
		return repository.SupplyChainQueryProofSet{Tenant: repository.SupplyChainQueryTenantProof{TenantID: request.TenantID, Current: true}}, nil
	}}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, tenantOnlyProof)
	clearTasks := func() {
		t.Helper()
		if err := database.WithContext(ctx).Where("tenant_id = ?", 71).Delete(&model.SupplyChainTask{}).Error; err != nil {
			t.Fatalf("clear tasks failed: %v", err)
		}
	}
	cases := []struct {
		name           string
		insertTask     bool
		taskID         string
		taskAccount    string
		messageID      uint64
		taskStatus     string
		wantStatus     string
		wantTaskStatus string
	}{
		{"no task", false, "", "", 0, "", service.SupplyChainQueryStatusNoVisibleMatch, service.SupplyChainQueryTaskStatusNone},
		{"pending", true, "task-pending", "account-a", 201, model.SupplyChainStatusPending, service.SupplyChainQueryStatusProcessing, service.SupplyChainQueryTaskStatusPending},
		{"running", true, "task-running", "account-b", 202, model.SupplyChainStatusRunning, service.SupplyChainQueryStatusProcessing, service.SupplyChainQueryTaskStatusRunning},
		{"failed", true, "task-failed", "account-a", 203, model.SupplyChainStatusFailed, service.SupplyChainQueryStatusFailed, service.SupplyChainQueryTaskStatusFailed},
		{"completed", true, "task-completed", "account-a", 204, model.SupplyChainStatusComplete, service.SupplyChainQueryStatusNoVisibleMatch, service.SupplyChainQueryTaskStatusCompleted},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			clearTasks()
			if testCase.insertTask {
				createSupplyChainQueryTask(t, database, testCase.taskID, 71, testCase.taskAccount, testCase.messageID, testCase.taskStatus)
			}
			data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{ViewerUserID: 1001, AccountIDs: viewerAccounts})
			if err != nil {
				t.Fatal(err)
			}
			projection := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
			if projection.Status != testCase.wantStatus || projection.TaskStatus != testCase.wantTaskStatus {
				t.Fatalf("expected %s/%s, got %+v", testCase.wantStatus, testCase.wantTaskStatus, projection)
			}
			if projection.Buyer.TotalItems != 0 || projection.Seller.TotalItems != 0 {
				t.Fatalf("unproved items must not appear: %+v", projection)
			}
		})
	}
	clearTasks()
	createSupplyChainQueryTask(t, database, "task-hidden-account", 71, "account-d", 205, model.SupplyChainStatusRunning)
	hiddenTaskData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{ViewerUserID: 1001, AccountIDs: viewerAccounts})
	if err != nil {
		t.Fatal(err)
	}
	hiddenTaskProjection := supplyChainQueryProjectionFromData(t, hiddenTaskData, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
	if hiddenTaskProjection.Status != service.SupplyChainQueryStatusNoVisibleMatch || hiddenTaskProjection.TaskStatus != service.SupplyChainQueryTaskStatusNone {
		t.Fatalf("task from hidden account must not leak processing state: %+v", hiddenTaskProjection)
	}
	allowedProof := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	allowedProvider := repository.NewSupplyChainQueryDataProviderWithDB(database, allowedProof)
	allowedData, err := allowedProvider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{ViewerUserID: 1001, AccountIDs: viewerAccounts})
	if err != nil {
		t.Fatal(err)
	}
	restricted := supplyChainQueryProjectionFromData(t, allowedData, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceCustomer360,
		&service.SupplyChainQueryTarget{ItemID: "item-buyer-hidden"}, supplyChainQueryDefaultPagination(), false)
	if restricted.Status != service.SupplyChainQueryStatusRestricted || restricted.Buyer.TotalItems != 0 || restricted.Seller.TotalItems != 0 {
		t.Fatalf("denied target with visible items elsewhere must be restricted: %+v", restricted)
	}
	if strings.Contains(supplyChainQueryRendered(restricted), "隐藏需求") {
		t.Fatal("restricted target leaked hidden text")
	}
}

func TestSupplyChainQueryPriceDetailsTreatsAmountAsAnExactRange(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	if err := database.WithContext(ctx).Model(&model.SupplyChainItemRevision{}).
		Where("tenant_id = ? AND item_id = ? AND revision = ?", 71, "item-buyer-1", 1).
		Update("price_json", `{"amount":"1250.50","currency":"CNY","unit":"项目"}`).Error; err != nil {
		t.Fatal(err)
	}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true}, map[string]bool{"customer-jia": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	queryData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"account-a", "account-b", "account-c"}, ItemID: "item-buyer-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(queryData.Items) != 1 || queryData.Items[0].PriceMin != "1250.50" || queryData.Items[0].PriceMax != "1250.50" {
		t.Fatalf("单值价格应作为精确区间进入搜索，得到 %+v", queryData.Items)
	}
}

func TestSupplyChainQueryDataProviderFiltersExpiredPairScopesAndKeepsManualEvidence(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	manual := model.SupplyChainItemEvidence{
		ID: "ev-manual-1", TenantID: 71, ItemID: "item-buyer-2", ItemRevision: 1,
		SourceType: "manual", AuthorID: "operator-9", SupportedField: "title",
		QuoteReference: "人工录入剪辑需求", ContentHash: strings.Repeat("9", 64), OccurredAt: time.Now().UTC(),
	}
	if err := database.WithContext(ctx).Create(&manual).Error; err != nil {
		t.Fatal(err)
	}
	forgedManual := model.SupplyChainItemEvidence{
		ID: "ev-manual-forged", TenantID: 71, ItemID: "item-buyer-2", ItemRevision: 1,
		SourceType: "manual", AuthorID: "operator-9", SupportedField: "title",
		QuoteReference: "伪造人工证据", SystemMessageID: 999, ContentHash: strings.Repeat("8", 64), OccurredAt: time.Now().UTC(),
	}
	if err := database.WithContext(ctx).Create(&forgedManual).Error; err != nil {
		t.Fatal(err)
	}
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	manualFound := false
	forgedFound := false
	for _, item := range data.Items {
		if item.ItemID != "item-buyer-2" {
			continue
		}
		for _, evidence := range item.Evidence {
			if evidence.EvidenceID == "ev-manual-forged" || strings.Contains(evidence.Excerpt, "伪造人工证据") {
				forgedFound = true
			}
			if evidence.EvidenceID == "ev-manual-1" && evidence.SourceType == "manual" &&
				evidence.MessageID == "manual:ev-manual-1" && strings.Contains(evidence.Excerpt, "人工录入剪辑需求") {
				manualFound = true
			}
		}
	}
	if !manualFound || forgedFound {
		t.Fatalf("manual evidence projection wrong: manualFound=%v forgedFound=%v data=%+v", manualFound, forgedFound, data)
	}
	projection := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceSearch, nil, supplyChainQueryDefaultPagination(), false)
	foundManual := false
	for _, item := range projection.Buyer.Items {
		if item.ItemID != "item-buyer-2" {
			continue
		}
		for _, evidence := range item.Evidence {
			if evidence.EvidenceID == "ev-manual-1" && strings.Contains(evidence.Excerpt, "人工录入剪辑需求") {
				foundManual = true
			}
			if strings.Contains(evidence.Excerpt, "伪造人工证据") {
				t.Fatal("forged manual evidence leaked")
			}
		}
	}
	if !foundManual {
		t.Fatalf("manual evidence must be projected with evidence_id: %+v", projection.Buyer.Items)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", 71, "query-scope-71").
		Update("status", model.SupplyChainStatusRevoked).Error; err != nil {
		t.Fatal(err)
	}
	revokedData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(revokedData.Pairs) != 0 {
		t.Fatalf("revoked match scope must hide pairs, got %+v", revokedData.Pairs)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", 71, "query-scope-71").
		Updates(map[string]any{"status": model.SupplyChainStatusActive, "expires_at": time.Now().UTC().Add(-time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	expiredData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(expiredData.Pairs) != 0 {
		t.Fatalf("expired match scope must hide pairs, got %+v", expiredData.Pairs)
	}
}

func TestSupplyChainQueryDataProviderVisibleRevisionProjection(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	for _, itemID := range []string{"item-buyer-1", "item-seller-1"} {
		if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", 71, itemID).
			Updates(map[string]any{"current_revision": 2, "substantive_revision": 1}).Error; err != nil {
			t.Fatal(err)
		}
		revision := model.SupplyChainItemRevision{
			TenantID: 71, ItemID: itemID, Revision: 2,
			Title: "不可见当前修订", ProductServiceType: "投流", Description: "不可见当前修订",
			SpecificationsJSON: `{}`, PriceJSON: `{"raw":"不可见价格"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("7", 64),
		}
		if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 71, "item-buyer-2").
		Updates(map[string]any{"current_revision": 5, "substantive_revision": 9}).Error; err != nil {
		t.Fatal(err)
	}
	for _, revision := range []model.SupplyChainItemRevision{
		{TenantID: 71, ItemID: "item-buyer-2", Revision: 5, Title: "可见当前五", ProductServiceType: "剪辑", Description: "可见当前五", SpecificationsJSON: `{}`, PriceJSON: `{"raw":"预算5000"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("5", 64)},
		{TenantID: 71, ItemID: "item-buyer-2", Revision: 9, Title: "越界实质九", ProductServiceType: "剪辑", Description: "越界实质九", SpecificationsJSON: `{}`, PriceJSON: `{"raw":"预算9000"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("9", 64)},
	} {
		if err := database.WithContext(ctx).Create(&revision).Error; err != nil {
			t.Fatal(err)
		}
	}
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	data, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	foundBuyer := false
	foundSeller := false
	foundFifth := false
	for _, item := range data.Items {
		switch item.ItemID {
		case "item-buyer-1":
			foundBuyer = true
			if item.Title != "抖音投流" || item.Price != "预算8000" || len(item.Evidence) != 2 {
				t.Fatalf("buyer item must project visible revision one: %+v", item)
			}
		case "item-seller-1":
			foundSeller = true
			if item.Title != "投流报价" || item.Price != "报价7000" {
				t.Fatalf("seller item must project visible revision one: %+v", item)
			}
		case "item-buyer-2":
			foundFifth = true
			if item.Title != "可见当前五" || item.Price != "预算5000" {
				t.Fatalf("substantive beyond current must fall back to current revision five: %+v", item)
			}
		}
		if strings.Contains(item.Title, "不可见") || strings.Contains(item.Title, "越界") {
			t.Fatalf("non-visible revision leaked into query data: %+v", item)
		}
	}
	if !foundBuyer || !foundSeller || !foundFifth {
		t.Fatalf("expected projected items missing: buyer=%v seller=%v fifth=%v", foundBuyer, foundSeller, foundFifth)
	}
	visiblePair := false
	for _, pair := range data.Pairs {
		if pair.PairID == "pair-visible" {
			visiblePair = true
		}
	}
	if !visiblePair {
		t.Fatalf("pair pinned to visible revision must stay visible: %+v", data.Pairs)
	}
}

func TestSupplyChainQueryDataProviderDoesNotTouchPendingOutbox(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	nextAttempt := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	outbox := model.SupplyChainOutboxDelivery{
		TenantID: 71, RecipientID: 1, IdempotencyKey: "supply-chain-query-outbox",
		Status: "pending", AttemptCount: 0, NextAttemptAt: &nextAttempt,
	}
	if err := database.WithContext(ctx).Create(&outbox).Error; err != nil {
		t.Fatal(err)
	}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	if _, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: []string{"account-a", "account-b", "account-c"},
	}); err != nil {
		t.Fatal(err)
	}
	var stored model.SupplyChainOutboxDelivery
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 71, outbox.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "pending" || stored.AttemptCount != 0 || stored.LastAttemptAt != nil || stored.NextAttemptAt == nil || !stored.NextAttemptAt.Equal(nextAttempt) {
		t.Fatalf("query must not claim or mutate outbox: %+v", stored)
	}
}

func TestSupplyChainQueryDataProviderResolvesCRMCustomerAndLegacySenderIdentifiers(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	ctx := tenant.WithTenantID(context.Background(), 91)
	seed := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	const crmCustomerID = "fa419bcf-c98a-4ab1-8073-fcbf1c736ffc"
	const senderID = "sc-online-buyer2-1221123132"
	seed(&model.Customer{TenantID: 91, ID: crmCustomerID, UnifiedID: "douyin:" + senderID, Name: "解析买方", SourceAccountID: "account-a"})
	seed(&model.SupplyChainItem{ID: "item-sender", TenantID: 91, CustomerID: senderID, Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-a", Status: "active", CurrentRevision: 1})
	seed(&model.SupplyChainItemRevision{TenantID: 91, ItemID: "item-sender", Revision: 1, Title: "解析需求", ProductServiceType: "投流", Description: "按统一身份关联", SpecificationsJSON: `{}`, PriceJSON: `{}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("9", 64)})
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true},
		map[string]bool{crmCustomerID: true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	resolved, err := provider.ResolveQueryCustomerID(ctx, 91, senderID)
	if err != nil || resolved != crmCustomerID {
		t.Fatalf("legacy sender id must resolve to CRM customer, got %q err=%v", resolved, err)
	}
	resolved, err = provider.ResolveQueryCustomerID(ctx, 91, crmCustomerID)
	if err != nil || resolved != crmCustomerID {
		t.Fatalf("CRM customer id must stay unchanged, got %q err=%v", resolved, err)
	}
	for _, customerID := range []string{crmCustomerID, senderID} {
		data, err := provider.LoadSupplyChainQueryData(ctx, 91, repository.SupplyChainQueryDataRequest{
			ViewerUserID: 1001, AccountIDs: []string{"account-a"}, CustomerID: customerID,
		})
		if err != nil {
			t.Fatalf("load by %q failed: %v", customerID, err)
		}
		if len(data.Items) != 1 || data.Items[0].CustomerID != crmCustomerID || data.Items[0].CustomerName != "解析买方" {
			t.Fatalf("load by %q must project CRM customer, got %#v", customerID, data.Items)
		}
		allowed := false
		for _, proof := range data.Proofs.Customers {
			if proof.CustomerID == crmCustomerID && proof.Allowed {
				allowed = true
			}
		}
		if !allowed {
			t.Fatalf("load by %q must request proof for CRM customer, got %#v", customerID, data.Proofs.Customers)
		}
	}
}

func TestSupplyChainQueryDataProviderCanonicalizesMergedCustomersAndExcludesDeleted(t *testing.T) {
	database := supplyChainQueryTestDatabase(t)
	createSupplyChainQueryFixture(t, database)
	ctx := tenant.WithTenantID(context.Background(), 71)
	create := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("seed fixture failed: %v", err)
		}
	}
	create(&model.Customer{TenantID: 71, ID: "merge-primary", UnifiedID: "merge:primary", Name: "合并主客户", SourceAccountID: "account-a"})
	create(&model.Customer{TenantID: 71, ID: "merge-secondary", UnifiedID: "merge:secondary", Name: "合并旧名称", SourceAccountID: "account-b", MergedIntoID: "merge-primary"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 71, "merge-secondary").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	create(&model.Customer{TenantID: 71, ID: "deleted-customer", UnifiedID: "deleted:customer", Name: "已删除旧客户名", SourceAccountID: "account-a"})
	if err := database.WithContext(ctx).Where("tenant_id = ? AND id = ?", 71, "deleted-customer").Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	items := []model.SupplyChainItem{
		{ID: "item-merge-primary", TenantID: 71, CustomerID: "merge-primary", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-a", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "item-merge-secondary", TenantID: 71, CustomerID: "merge-secondary", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-b", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "item-deleted-customer", TenantID: 71, CustomerID: "deleted-customer", Role: model.SupplyChainRoleBuyer, SourceAccountID: "account-a", Status: model.SupplyChainStatusActive, CurrentRevision: 1},
	}
	for index := range items {
		create(&items[index])
		create(&model.SupplyChainItemRevision{
			TenantID: 71, ItemID: items[index].ID, Revision: 1,
			Title: "合并客户条目" + items[index].ID, ProductServiceType: "投流", Description: "合并客户条目",
			SpecificationsJSON: `{}`, PriceJSON: `{"raw":"预算1000"}`, TimeWindowJSON: `{}`, ContentHash: strings.Repeat("6", 64),
		})
	}
	viewerAccounts := []string{"account-a", "account-b", "account-c"}
	proofStub := &supplyChainQueryProofStub{resolve: supplyChainQueryAllowedProofResolver(
		map[string]bool{"account-a": true, "account-b": true, "account-c": true},
		map[string]bool{"merge-primary": true, "deleted-customer": true, "customer-jia": true, "customer-yi": true, "customer-bing": true},
	)}
	provider := repository.NewSupplyChainQueryDataProviderWithDB(database, proofStub)
	resolved, err := provider.ResolveQueryCustomerID(ctx, 71, "merge-secondary")
	if err != nil || resolved != "merge-primary" {
		t.Fatalf("merged query customer must resolve canonical primary, got %q err=%v", resolved, err)
	}
	if _, err := provider.ResolveQueryCustomerID(ctx, 71, "deleted-customer"); !errors.Is(err, repository.ErrSupplyChainQueryDataInvalid) {
		t.Fatalf("deleted query customer must be rejected, got %v", err)
	}
	for _, customerID := range []string{"merge-primary", "merge-secondary"} {
		proofStub.last = repository.SupplyChainQueryProofRequest{}
		data, loadErr := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
			ViewerUserID: 1001, AccountIDs: viewerAccounts, CustomerID: customerID,
		})
		if loadErr != nil {
			t.Fatalf("load by %q failed: %v", customerID, loadErr)
		}
		if len(data.Items) != 2 {
			t.Fatalf("load by %q must return both merged origins, got %+v", customerID, data.Items)
		}
		for _, item := range data.Items {
			if item.CustomerID != "merge-primary" || item.CustomerName != "合并主客户" {
				t.Fatalf("load by %q must canonicalize item customer, got %+v", customerID, item)
			}
		}
		if len(proofStub.last.CustomerIDs) != 1 || proofStub.last.CustomerIDs[0] != "merge-primary" {
			t.Fatalf("proof request must use canonical customer, got %+v", proofStub.last.CustomerIDs)
		}
		projection := supplyChainQueryProjectionFromData(t, data, 71, 1001, viewerAccounts, service.SupplyChainQuerySurfaceCustomer360,
			&service.SupplyChainQueryTarget{CustomerID: resolved}, supplyChainQueryDefaultPagination(), false)
		if projection.Buyer.TotalItems != 2 || projection.Buyer.TotalCustomers != 1 {
			t.Fatalf("merged customers must count once, got buyer=%+v", projection.Buyer)
		}
		if strings.Contains(supplyChainQueryRendered(projection), "合并旧名称") {
			t.Fatal("merged secondary customer name leaked")
		}
	}
	deletedData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts, CustomerID: "deleted-customer",
	})
	if err != nil || len(deletedData.Items) != 0 {
		t.Fatalf("deleted customer filter must yield no items, items=%+v err=%v", deletedData.Items, err)
	}
	allData, err := provider.LoadSupplyChainQueryData(ctx, 71, repository.SupplyChainQueryDataRequest{
		ViewerUserID: 1001, AccountIDs: viewerAccounts,
	})
	if err != nil {
		t.Fatal(err)
	}
	foundPrimary := false
	foundSecondary := false
	for _, item := range allData.Items {
		if item.ItemID == "item-deleted-customer" || item.CustomerID == "deleted-customer" {
			t.Fatalf("deleted customer item must be excluded: %+v", item)
		}
		if item.ItemID == "item-merge-primary" && item.CustomerID == "merge-primary" && item.CustomerName == "合并主客户" {
			foundPrimary = true
		}
		if item.ItemID == "item-merge-secondary" && item.CustomerID == "merge-primary" && item.CustomerName == "合并主客户" {
			foundSecondary = true
		}
	}
	if !foundPrimary || !foundSecondary {
		t.Fatalf("merged items must be visible under canonical customer: primary=%v secondary=%v", foundPrimary, foundSecondary)
	}
	if strings.Contains(supplyChainQueryRendered(allData), "已删除旧客户名") || strings.Contains(supplyChainQueryRendered(allData), "item-deleted-customer") {
		t.Fatal("deleted customer item leaked")
	}
}

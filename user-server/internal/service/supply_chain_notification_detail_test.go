package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type supplyChainNotificationDetailRepositoryStub struct {
	calls  int
	last   repository.SupplyChainNotificationDetailQuery
	record *repository.SupplyChainNotificationDetailRecord
	err    error
}

func (stub *supplyChainNotificationDetailRepositoryStub) LoadSupplyChainNotificationDetail(_ context.Context, query repository.SupplyChainNotificationDetailQuery) (*repository.SupplyChainNotificationDetailRecord, error) {
	stub.calls++
	stub.last = query
	if stub.record == nil {
		return nil, stub.err
	}
	copied := *stub.record
	copied.Buyer.Sources = append([]repository.SupplyChainNotificationDetailSource(nil), stub.record.Buyer.Sources...)
	copied.Seller.Sources = append([]repository.SupplyChainNotificationDetailSource(nil), stub.record.Seller.Sources...)
	copied.EmployeeTimeline = append([]repository.SupplyChainNotificationDetailEmployeeAction(nil), stub.record.EmployeeTimeline...)
	return &copied, stub.err
}

type supplyChainNotificationDetailAuthorizerStub struct {
	calls    int
	requests []SupplyChainNotificationDetailAuthorizationRequest
	resolve  func(SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error)
}

func (stub *supplyChainNotificationDetailAuthorizerStub) AuthorizeSupplyChainNotificationDetail(_ context.Context, request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
	stub.calls++
	stub.requests = append(stub.requests, request)
	if stub.resolve == nil {
		return SupplyChainNotificationDetailAuthorization{}, nil
	}
	return stub.resolve(request)
}

func supplyChainNotificationDetailRecordFixture() *repository.SupplyChainNotificationDetailRecord {
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	matchExists := true
	matchCount := uint64(1)
	return &repository.SupplyChainNotificationDetailRecord{
		TenantID: 71, EventID: "event-1", RecipientID: 88, EmployeeUserID: 7,
		EventStatus: "notified", EventViewLevel: "full", TemplateVersion: 1, GroupVersion: 5,
		PairID: "pair-1", PairStatus: "notified", FitClass: "fit",
		QualificationJSON: `{"hard":"pass"}`, PriceReason: "预算内",
		MatchScopeID: "scope-1", MatchScopeVersion: 2,
		MatchExists: &matchExists, MatchCount: &matchCount,
		Buyer: repository.SupplyChainNotificationDetailSide{
			TenantID: 71, CustomerID: "customer-buyer", CustomerName: "买方甲", Channel: "微信", AccountID: "account-a", AccountName: "买方账号",
			Role: "buyer", ItemID: "item-buyer", ItemName: "投流服务", Specification: "上海美业抖音", Price: "预算8000元/项目", TimeLocation: "12月21日上海",
			ItemStatus: "active", Historical: false,
			GroupID: "group-a", GroupVersion: 3, CurrentMember: true,
			Sources: []repository.SupplyChainNotificationDetailSource{
				{EvidenceID: "evidence-buyer-1", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer-1", ExternalEventID: "hub:501", AuthorID: "author-buyer", OccurredAt: occurred, ContentHash: "hash-buyer-1", SupportedField: "title", Excerpt: "买方原话"},
				{EvidenceID: "evidence-buyer-2", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer-2", AuthorID: "author-buyer", OccurredAt: occurred.Add(time.Minute), ContentHash: "hash-buyer-2", SupportedField: "price", Excerpt: "买方补充"},
			},
		},
		Seller: repository.SupplyChainNotificationDetailSide{
			TenantID: 71, CustomerID: "customer-seller", CustomerName: "卖方乙", Channel: "微信", AccountID: "account-d", AccountName: "卖方账号",
			Role: "seller", ItemID: "item-seller", ItemName: "投流服务", Specification: "上海美业抖音", Price: "报价7000元/项目", TimeLocation: "12月20日上海",
			ItemStatus: "paused", Historical: true,
			GroupID: "group-d", GroupVersion: 5, CurrentMember: true,
			Sources: []repository.SupplyChainNotificationDetailSource{
				{EvidenceID: "evidence-seller-1", AccountID: "account-d", SourceType: "system_message", SessionID: "session-seller", MessageID: "message-seller", AuthorID: "author-seller", OccurredAt: occurred, ContentHash: "hash-seller-1", SupportedField: "title", Excerpt: "卖方原话"},
			},
		},
	}
}

func supplyChainNotificationDetailRequestFixture() SupplyChainNotificationDetailRequest {
	return SupplyChainNotificationDetailRequest{TenantID: 71, ViewerUserID: 7, NotificationID: "event-1", RecipientID: 88}
}

func supplyChainNotificationDetailContext(tenantID uint) context.Context {
	return tenant.WithTenantID(context.Background(), tenantID)
}

func supplyChainNotificationDetailVisibleSources(side SupplyChainNotificationDetailSideAuthorizationRequest, visible bool) []SupplyChainNotificationDetailSourceAuthorization {
	sources := make([]SupplyChainNotificationDetailSourceAuthorization, 0, len(side.Sources))
	for _, source := range side.Sources {
		sources = append(sources, SupplyChainNotificationDetailSourceAuthorization{
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
			AuthorID: source.AuthorID, Visible: visible,
		})
	}
	return sources
}

func supplyChainNotificationDetailFullAuthorization(request SupplyChainNotificationDetailAuthorizationRequest) SupplyChainNotificationDetailAuthorization {
	return SupplyChainNotificationDetailAuthorization{
		TenantID: request.TenantID, ViewerUserID: request.ViewerUserID, NotificationID: request.NotificationID, RecipientID: request.RecipientID,
		BuyerGroup:  SupplyChainNotificationGroupMembershipProof{GroupID: request.Buyer.GroupID, Version: request.Buyer.GroupVersion, Current: true},
		SellerGroup: SupplyChainNotificationGroupMembershipProof{GroupID: request.Seller.GroupID, Version: request.Seller.GroupVersion, Current: true},
		Buyer: SupplyChainNotificationDetailObjectAuthorization{
			TenantID: request.TenantID, Proven: true, Customer: true, Item: true,
			Sources: supplyChainNotificationDetailVisibleSources(request.Buyer, true),
		},
		Seller: SupplyChainNotificationDetailObjectAuthorization{
			TenantID: request.TenantID, Proven: true, Customer: true, Item: true,
			Sources: supplyChainNotificationDetailVisibleSources(request.Seller, true),
		},
	}
}

func TestSupplyChainNotificationDetailServiceReturnsFullViewForBilateralCurrentAuthorization(t *testing.T) {
	record := supplyChainNotificationDetailRecordFixture()
	occurred := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	record.EmployeeState = "contacted"
	record.NotificationRead = true
	record.EmployeeTimeline = []repository.SupplyChainNotificationDetailEmployeeAction{
		{ID: "action-1", Action: "claimed", BeforeState: "unhandled", AfterState: "claimed", Reason: "跟进", OccurredAt: occurred},
		{ID: "action-2", Action: "contacted", BeforeState: "claimed", AfterState: "contacted", OccurredAt: occurred.Add(time.Minute)},
	}
	repo := &supplyChainNotificationDetailRepositoryStub{record: record}
	authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
		return supplyChainNotificationDetailFullAuthorization(request), nil
	}}
	detailService := NewSupplyChainNotificationDetailService(repo, authorizer)
	view, err := detailService.ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
	if err != nil {
		t.Fatalf("read detail: %v", err)
	}
	if view == nil || view.Kind != SupplyChainNotificationFullView || view.TenantID != 71 || view.EventID != "event-1" ||
		view.RecipientID != "88" || view.Buyer == nil || view.Seller == nil {
		t.Fatalf("unexpected full view: %+v", view)
	}
	if view.Buyer.CustomerName != "买方甲" || view.Buyer.ItemID != "item-buyer" || view.Buyer.Price != "预算8000元/项目" ||
		len(view.Buyer.Sources) != 2 || view.Buyer.Sources[0].Excerpt != "买方原话" ||
		view.Seller.CustomerName != "卖方乙" || view.Seller.Sources[0].MessageID != "message-seller" || view.Seller.Sources[0].Excerpt != "卖方原话" {
		t.Fatalf("full view whitelist fields are wrong: %+v", view)
	}
	if view.EventStatus != "notified" || view.EventViewLevel != "full" || view.TemplateVersion != 1 || view.GroupVersion != 5 ||
		view.PairID != "pair-1" || view.PairStatus != "notified" || view.FitClass != "fit" ||
		view.QualificationJSON != `{"hard":"pass"}` || view.PriceReason != "预算内" ||
		view.MatchScopeID != "scope-1" || view.MatchScopeVersion != 2 || view.MatchExists == nil || !*view.MatchExists ||
		view.MatchCount == nil || *view.MatchCount != 1 {
		t.Fatalf("full view metadata is wrong: %+v", view)
	}
	if view.EmployeeState != "contacted" || !view.NotificationRead || len(view.EmployeeTimeline) != 2 ||
		view.EmployeeTimeline[0].ID != "action-1" || view.EmployeeTimeline[1].AfterState != "contacted" || view.EmployeeTimeline[1].OccurredAt.IsZero() {
		t.Fatalf("full view persisted employee state/timeline is wrong: %+v", view)
	}
	buyerSource := view.Buyer.Sources[0]
	if buyerSource.EvidenceID != "evidence-buyer-1" || buyerSource.AccountID != "account-a" ||
		buyerSource.SourceType != "system_message" || buyerSource.AuthorID != "author-buyer" ||
		buyerSource.ExternalEventID != "hub:501" ||
		buyerSource.ContentHash != "hash-buyer-1" || buyerSource.SupportedField != "title" ||
		buyerSource.OccurredAt.IsZero() || view.Buyer.ItemStatus != "active" || view.Buyer.Historical ||
		view.Seller.ItemStatus != "paused" || !view.Seller.Historical {
		t.Fatalf("full view source or side fields are wrong: %+v", view)
	}
	if repo.calls != 1 || repo.last.TenantID != 71 || repo.last.NotificationID != "event-1" || repo.last.RecipientID != 88 || repo.last.EmployeeUserID != 7 {
		t.Fatalf("repository query not bound to authenticated identity: %+v", repo.last)
	}
	if authorizer.calls != 1 {
		t.Fatalf("authorizer must be called once, got %d", authorizer.calls)
	}
	request := authorizer.requests[0]
	if request.TenantID != 71 || request.ViewerUserID != 7 || request.NotificationID != "event-1" || request.RecipientID != 88 ||
		request.Buyer.GroupID != "group-a" || request.Buyer.GroupVersion != 3 || request.Buyer.CustomerID != "customer-buyer" || request.Buyer.ItemID != "item-buyer" ||
		request.Seller.GroupID != "group-d" || request.Seller.GroupVersion != 5 || request.Seller.SourceAccountID != "account-d" ||
		len(request.Buyer.Sources) != 2 || len(request.Seller.Sources) != 1 ||
		request.Buyer.Sources[1].AccountID != "account-a" || request.Buyer.Sources[1].MessageID != "message-buyer-2" || request.Buyer.Sources[1].AuthorID != "author-buyer" ||
		request.Seller.Sources[0].SessionID != "session-seller" || request.Seller.Sources[0].AuthorID != "author-seller" {
		t.Fatalf("authorization request lost typed identities: %+v", request)
	}
}

func TestSupplyChainNotificationDetailServiceReturnsHistoricalSideWithoutPrice(t *testing.T) {
	record := supplyChainNotificationDetailRecordFixture()
	record.Seller.Price = ""
	record.Seller.ItemStatus = "archived"
	record.Seller.Historical = true
	repo := &supplyChainNotificationDetailRepositoryStub{record: record}
	authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
		return supplyChainNotificationDetailFullAuthorization(request), nil
	}}
	view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
	if err != nil {
		t.Fatalf("historical detail: %v", err)
	}
	if view == nil || view.Kind != SupplyChainNotificationFullView || view.Seller == nil ||
		view.Seller.Price != "" || view.Seller.ItemStatus != "archived" || !view.Seller.Historical {
		t.Fatalf("historical side without price should be readable: %+v", view)
	}
}

func TestSupplyChainNotificationDetailServiceReturnsFullViewForSharedGroup(t *testing.T) {
	record := supplyChainNotificationDetailRecordFixture()
	record.Buyer.GroupID = "group-shared"
	record.Buyer.GroupVersion = 7
	record.Seller.GroupID = "group-shared"
	record.Seller.GroupVersion = 7
	repo := &supplyChainNotificationDetailRepositoryStub{record: record}
	authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
		return supplyChainNotificationDetailFullAuthorization(request), nil
	}}
	view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
	if err != nil {
		t.Fatalf("shared group detail: %v", err)
	}
	if view == nil || view.Kind != SupplyChainNotificationFullView || view.Buyer == nil || view.Seller == nil {
		t.Fatalf("shared group full view expected, got %+v", view)
	}
}

func TestSupplyChainNotificationDetailServiceKeepsSingleSideAndDeniedSourceGeneric(t *testing.T) {
	forbiddenTexts := []string{"customer-seller", "卖方乙", "account-d", "卖方账号", "item-seller", "报价7000元/项目", "session-seller", "message-seller", "卖方原话", "13.5", "匹配数量",
		"pair-1", `{"hard":"pass"}`, "预算内", "scope-1", "hash-seller-1", "evidence-seller-1", "message-buyer-1", "hash-buyer-1"}
	t.Run("single side member", func(t *testing.T) {
		record := supplyChainNotificationDetailRecordFixture()
		record.Seller.CurrentMember = false
		repo := &supplyChainNotificationDetailRepositoryStub{record: record}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.BuyerGroup.Current = true
			result.SellerGroup.Current = false
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
		if err != nil {
			t.Fatalf("single side detail: %v", err)
		}
		assertSupplyChainNotificationDetailSafeTask(t, view, forbiddenTexts)
	})
	t.Run("source ACL denied", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.Seller.Sources[0].Visible = false
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
		if err != nil {
			t.Fatalf("source ACL denial detail: %v", err)
		}
		assertSupplyChainNotificationDetailSafeTask(t, view, forbiddenTexts)
	})
	t.Run("source proof omitted", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.Seller.Sources = nil
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
		if err != nil {
			t.Fatalf("omitted source proof detail: %v", err)
		}
		assertSupplyChainNotificationDetailSafeTask(t, view, forbiddenTexts)
	})
	t.Run("group membership without source proof", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.Buyer.Sources = supplyChainNotificationDetailVisibleSources(request.Buyer, false)
			result.Seller.Sources = supplyChainNotificationDetailVisibleSources(request.Seller, false)
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
		if err != nil {
			t.Fatalf("group only detail: %v", err)
		}
		assertSupplyChainNotificationDetailSafeTask(t, view, forbiddenTexts)
	})
}

func assertSupplyChainNotificationDetailSafeTask(t *testing.T, view *SupplyChainNotificationView, forbiddenTexts []string) {
	t.Helper()
	if view == nil || view.Kind != SupplyChainNotificationSafeTaskView || view.Task != "有一条新的供需线索待处理" ||
		view.Buyer != nil || view.Seller != nil || view.MatchExists != nil || view.MatchCount != nil ||
		view.EventStatus != "" || view.EventViewLevel != "" || view.TemplateVersion != 0 || view.GroupVersion != 0 ||
		view.PairID != "" || view.PairStatus != "" || view.FitClass != "" || view.QualificationJSON != "" ||
		view.PriceReason != "" || view.MatchScopeID != "" || view.MatchScopeVersion != 0 ||
		view.TenantID != 71 || view.EventID != "event-1" || view.RecipientID != "88" ||
		view.EmployeeState != "" || view.NotificationRead || len(view.EmployeeTimeline) != 0 {
		t.Fatalf("safe task view is wrong: %+v", view)
	}
	rendered := fmt.Sprintf("%#v", *view)
	for _, forbidden := range forbiddenTexts {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("safe task leaked %q: %s", forbidden, rendered)
		}
	}
}

func TestSupplyChainNotificationDetailServiceFailsClosedWithoutAuthorizer(t *testing.T) {
	repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
	view, err := NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
	if err != nil {
		t.Fatalf("missing authorizer should fail closed to safe task: %v", err)
	}
	assertSupplyChainNotificationDetailSafeTask(t, view, []string{"customer-buyer", "买方甲", "item-buyer", "预算8000元/项目", "买方原话", "customer-seller", "卖方乙", "item-seller", "卖方原话"})
	record := supplyChainNotificationDetailRecordFixture()
	record.Buyer.CurrentMember = false
	record.Seller.CurrentMember = false
	repo = &supplyChainNotificationDetailRepositoryStub{record: record}
	view, err = NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), supplyChainNotificationDetailRequestFixture())
	if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
		t.Fatalf("missing membership must be rejected, got view=%+v err=%v", view, err)
	}
}

func TestSupplyChainNotificationDetailServiceRejectsUnauthenticatedAndUnprovenProofs(t *testing.T) {
	request := supplyChainNotificationDetailRequestFixture()
	cases := []struct {
		name   string
		ctx    context.Context
		mutate func(*SupplyChainNotificationDetailRequest)
		want   error
	}{
		{"background context", context.Background(), nil, ErrSupplyChainNotificationDetailUnavailable},
		{"system scope", tenant.WithSystemScope(supplyChainNotificationDetailContext(71)), nil, ErrSupplyChainNotificationDetailUnavailable},
		{"tenant context mismatch", supplyChainNotificationDetailContext(72), nil, ErrSupplyChainNotificationDetailUnavailable},
		{"missing viewer", supplyChainNotificationDetailContext(71), func(r *SupplyChainNotificationDetailRequest) { r.ViewerUserID = 0 }, ErrSupplyChainNotificationDetailUnavailable},
		{"missing notification", supplyChainNotificationDetailContext(71), func(r *SupplyChainNotificationDetailRequest) { r.NotificationID = " " }, ErrSupplyChainNotificationDetailUnavailable},
		{"missing recipient", supplyChainNotificationDetailContext(71), func(r *SupplyChainNotificationDetailRequest) { r.RecipientID = 0 }, ErrSupplyChainNotificationDetailUnavailable},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
			detailRequest := request
			if testCase.mutate != nil {
				testCase.mutate(&detailRequest)
			}
			view, err := NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(testCase.ctx, detailRequest)
			if !errors.Is(err, testCase.want) || view != nil || repo.calls != 0 {
				t.Fatalf("expected %v without repository access, got view=%+v err=%v calls=%d", testCase.want, view, err, repo.calls)
			}
		})
	}
	t.Run("repository forbidden", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{err: repository.ErrSupplyChainNotificationDetailForbidden}
		view, err := NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("repository denial must propagate uniformly, got view=%+v err=%v", view, err)
		}
	})
	t.Run("record viewer mismatch", func(t *testing.T) {
		record := supplyChainNotificationDetailRecordFixture()
		record.EmployeeUserID = 99
		repo := &supplyChainNotificationDetailRepositoryStub{record: record}
		view, err := NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("record viewer mismatch must reject, got view=%+v err=%v", view, err)
		}
	})
	t.Run("record recipient mismatch", func(t *testing.T) {
		record := supplyChainNotificationDetailRecordFixture()
		record.RecipientID = 89
		repo := &supplyChainNotificationDetailRepositoryStub{record: record}
		view, err := NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("record recipient mismatch must reject, got view=%+v err=%v", view, err)
		}
	})
	t.Run("record tenant mismatch", func(t *testing.T) {
		record := supplyChainNotificationDetailRecordFixture()
		record.TenantID = 72
		repo := &supplyChainNotificationDetailRepositoryStub{record: record}
		view, err := NewSupplyChainNotificationDetailService(repo, nil).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("record tenant mismatch must reject, got view=%+v err=%v", view, err)
		}
	})
	t.Run("authorizer error", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			return SupplyChainNotificationDetailAuthorization{}, errors.New("acl backend failed")
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailUnavailable) || view != nil {
			t.Fatalf("authorizer failure must reject, got view=%+v err=%v", view, err)
		}
	})
	t.Run("stale group proof version", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.BuyerGroup.Version = request.Buyer.GroupVersion + 1
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("stale group proof must reject, got view=%+v err=%v", view, err)
		}
	})
	t.Run("proof identity mismatch", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.ViewerUserID = request.ViewerUserID + 1
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("mismatched proof identity must reject, got view=%+v err=%v", view, err)
		}
	})
	t.Run("object proof tenant mismatch", func(t *testing.T) {
		repo := &supplyChainNotificationDetailRepositoryStub{record: supplyChainNotificationDetailRecordFixture()}
		authorizer := &supplyChainNotificationDetailAuthorizerStub{resolve: func(request SupplyChainNotificationDetailAuthorizationRequest) (SupplyChainNotificationDetailAuthorization, error) {
			result := supplyChainNotificationDetailFullAuthorization(request)
			result.Seller.TenantID = 72
			return result, nil
		}}
		view, err := NewSupplyChainNotificationDetailService(repo, authorizer).ReadSupplyChainNotificationDetail(supplyChainNotificationDetailContext(71), request)
		if !errors.Is(err, ErrSupplyChainNotificationDetailForbidden) || view != nil {
			t.Fatalf("cross-tenant object proof must reject, got view=%+v err=%v", view, err)
		}
	})
}

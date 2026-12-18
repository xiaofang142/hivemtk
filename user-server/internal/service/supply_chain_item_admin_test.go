package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type supplyChainItemAdminRepositoryStub struct {
	createTenantID uint
	createWrite    repository.SupplyChainManualItemWrite
	createCalls    int
	createResult   *model.SupplyChainItem
	createErr      error

	appendTenantID uint
	appendItemID   string
	appendWrite    repository.SupplyChainManualItemWrite
	appendCalls    int
	appendResult   *model.SupplyChainItem
	appendErr      error

	transitionTenantID uint
	transitionItemID   string
	transitionStatus   string
	transitionReason   string
	transitionActorID  string
	transitionVersion  uint
	transitionCalls    int
	transitionResult   *model.SupplyChainItem
	transitionErr      error
}

func (stub *supplyChainItemAdminRepositoryStub) CreateManualSupplyChainItem(_ context.Context, tenantID uint, write repository.SupplyChainManualItemWrite) (*model.SupplyChainItem, error) {
	stub.createCalls++
	stub.createTenantID = tenantID
	stub.createWrite = write
	return stub.createResult, stub.createErr
}

func (stub *supplyChainItemAdminRepositoryStub) AppendManualSupplyChainRevision(_ context.Context, tenantID uint, itemID string, write repository.SupplyChainManualItemWrite) (*model.SupplyChainItem, error) {
	stub.appendCalls++
	stub.appendTenantID = tenantID
	stub.appendItemID = itemID
	stub.appendWrite = write
	return stub.appendResult, stub.appendErr
}

func (stub *supplyChainItemAdminRepositoryStub) TransitionSupplyChainItemStatus(_ context.Context, tenantID uint, itemID string, status string, reason string, actorID string) (*model.SupplyChainItem, error) {
	stub.transitionCalls++
	stub.transitionTenantID = tenantID
	stub.transitionItemID = itemID
	stub.transitionStatus = status
	stub.transitionReason = reason
	stub.transitionActorID = actorID
	return stub.transitionResult, stub.transitionErr
}

func (stub *supplyChainItemAdminRepositoryStub) TransitionSupplyChainItemStatusWithVersion(_ context.Context, tenantID uint, itemID string, expectedVersion uint, status string, reason string, actorID string) (*model.SupplyChainItem, error) {
	stub.transitionCalls++
	stub.transitionTenantID = tenantID
	stub.transitionItemID = itemID
	stub.transitionVersion = expectedVersion
	stub.transitionStatus = status
	stub.transitionReason = reason
	stub.transitionActorID = actorID
	return stub.transitionResult, stub.transitionErr
}

type supplyChainItemAdminAuthorizerStub struct {
	calls   []SupplyChainManualItemAuthorization
	allowed bool
	err     error
}

func (stub *supplyChainItemAdminAuthorizerStub) AuthorizeSupplyChainManualItem(_ context.Context, authorization SupplyChainManualItemAuthorization) (bool, error) {
	stub.calls = append(stub.calls, authorization)
	return stub.allowed, stub.err
}

func supplyChainItemAdminTestRequest() SupplyChainManualItemRequest {
	return SupplyChainManualItemRequest{
		TenantID:           17,
		ExpectedVersion:    1,
		Role:               model.SupplyChainRoleBuyer,
		CustomerID:         " customer-7 ",
		SourceAccountID:    " account-9 ",
		Status:             "review_required",
		Title:              " 采购合成钢材 ",
		ProductServiceType: " 钢材 ",
		Description:        " 需要合成规格钢材 ",
		Specifications:     map[string]string{"grade": "synthetic"},
		QuantityDelivery:   map[string]string{"quantity": "10"},
		LocationRemote:     map[string]string{"city": "synthetic-city"},
		Price:              " 1000 ",
		TimeWindow:         " 本周 ",
		Constraints:        map[string]string{"hard": "delivery"},
		StatusReason:       " manual_entry ",
		Evidence:           []SupplyChainManualEvidenceRequest{{Field: " title ", Value: " 人工录入采购合成钢材 "}},
	}
}

func supplyChainItemAdminTestContext(tenantID uint) context.Context {
	return tenant.WithTenantID(context.Background(), tenantID)
}

func TestSupplyChainItemAdminService_CreateManualItemForwardsActorTenantAndManualEvidence(t *testing.T) {
	fixed := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	item := &model.SupplyChainItem{ID: "item-1", TenantID: 17, Status: "review_required"}
	repositoryStub := &supplyChainItemAdminRepositoryStub{createResult: item}
	authorizerStub := &supplyChainItemAdminAuthorizerStub{allowed: true}
	adminService := NewSupplyChainItemAdminService(repositoryStub, authorizerStub).(*supplyChainItemAdminService)
	adminService.now = func() time.Time { return fixed }
	request := supplyChainItemAdminTestRequest()
	created, err := adminService.CreateManualItem(supplyChainItemAdminTestContext(17), 23, request)
	if err != nil {
		t.Fatal(err)
	}
	if created != item {
		t.Fatalf("unexpected created item: %+v", created)
	}
	if len(authorizerStub.calls) != 1 {
		t.Fatalf("expected one authorization call, got %+v", authorizerStub.calls)
	}
	authorization := authorizerStub.calls[0]
	if authorization != (SupplyChainManualItemAuthorization{TenantID: 17, ActorUserID: 23, CustomerID: "customer-7", SourceAccountID: "account-9"}) {
		t.Fatalf("unexpected authorization request: %+v", authorization)
	}
	if repositoryStub.createCalls != 1 || repositoryStub.createTenantID != 17 {
		t.Fatalf("repository create not forwarded with tenant: calls=%d tenant=%d", repositoryStub.createCalls, repositoryStub.createTenantID)
	}
	write := repositoryStub.createWrite
	if write.ActorID != "23" || !write.OccurredAt.Equal(fixed) || write.Role != model.SupplyChainRoleBuyer ||
		write.CustomerID != "customer-7" || write.SourceAccountID != "account-9" || write.Status != "review_required" ||
		write.Title != "采购合成钢材" || write.ProductServiceType != "钢材" || write.Description != "需要合成规格钢材" ||
		write.Price != "1000" || write.TimeWindow != "本周" || write.StatusReason != "manual_entry" {
		t.Fatalf("unexpected repository write: %+v", write)
	}
	if len(write.Evidence) != 1 || write.Evidence[0].Field != "title" || write.Evidence[0].Value != "人工录入采购合成钢材" {
		t.Fatalf("unexpected manual evidence: %+v", write.Evidence)
	}
}

func TestSupplyChainItemAdminService_RejectsInvalidManualItemRequests(t *testing.T) {
	fixed := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	validFrom := fixed
	validUntil := fixed.Add(time.Hour)
	cases := []struct {
		name   string
		mutate func(*SupplyChainManualItemRequest)
	}{
		{name: "missing_role", mutate: func(request *SupplyChainManualItemRequest) { request.Role = "" }},
		{name: "invalid_role", mutate: func(request *SupplyChainManualItemRequest) { request.Role = "both" }},
		{name: "missing_customer", mutate: func(request *SupplyChainManualItemRequest) { request.CustomerID = " " }},
		{name: "missing_source_account", mutate: func(request *SupplyChainManualItemRequest) { request.SourceAccountID = "" }},
		{name: "default_source_account", mutate: func(request *SupplyChainManualItemRequest) { request.SourceAccountID = "default" }},
		{name: "invalid_status", mutate: func(request *SupplyChainManualItemRequest) { request.Status = "bogus" }},
		{name: "missing_title", mutate: func(request *SupplyChainManualItemRequest) { request.Title = " " }},
		{name: "long_title", mutate: func(request *SupplyChainManualItemRequest) { request.Title = string(make([]byte, 241)) }},
		{name: "missing_product_service_type", mutate: func(request *SupplyChainManualItemRequest) { request.ProductServiceType = "" }},
		{name: "missing_description", mutate: func(request *SupplyChainManualItemRequest) { request.Description = "" }},
		{name: "long_status_reason", mutate: func(request *SupplyChainManualItemRequest) { request.StatusReason = string(make([]byte, 161)) }},
		{name: "missing_evidence", mutate: func(request *SupplyChainManualItemRequest) { request.Evidence = nil }},
		{name: "empty_evidence_field", mutate: func(request *SupplyChainManualItemRequest) {
			request.Evidence = []SupplyChainManualEvidenceRequest{{Field: " ", Value: "quote"}}
		}},
		{name: "empty_evidence_value", mutate: func(request *SupplyChainManualItemRequest) {
			request.Evidence = []SupplyChainManualEvidenceRequest{{Field: "title", Value: " "}}
		}},
		{name: "long_evidence_field", mutate: func(request *SupplyChainManualItemRequest) {
			request.Evidence = []SupplyChainManualEvidenceRequest{{Field: string(make([]byte, 129)), Value: "quote"}}
		}},
		{name: "reversed_validity", mutate: func(request *SupplyChainManualItemRequest) {
			request.ValidFrom = &validFrom
			request.ValidUntil = &validUntil
			request.ValidFrom, request.ValidUntil = request.ValidUntil, request.ValidFrom
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			repositoryStub := &supplyChainItemAdminRepositoryStub{}
			authorizerStub := &supplyChainItemAdminAuthorizerStub{allowed: true}
			adminService := NewSupplyChainItemAdminService(repositoryStub, authorizerStub).(*supplyChainItemAdminService)
			adminService.now = func() time.Time { return fixed }
			request := supplyChainItemAdminTestRequest()
			test.mutate(&request)
			if _, err := adminService.CreateManualItem(supplyChainItemAdminTestContext(17), 23, request); !errors.Is(err, ErrSupplyChainItemAdminInvalid) {
				t.Fatalf("expected invalid error, got %v", err)
			}
			if len(authorizerStub.calls) != 0 || repositoryStub.createCalls != 0 {
				t.Fatalf("invalid request must not authorize or write: auth=%d repo=%d", len(authorizerStub.calls), repositoryStub.createCalls)
			}
		})
	}
}

func TestSupplyChainItemAdminService_FailsClosedOnContextAndAuthorization(t *testing.T) {
	request := supplyChainItemAdminTestRequest()
	cases := []struct {
		name       string
		context    context.Context
		actor      uint
		request    SupplyChainManualItemRequest
		authorizer SupplyChainManualItemAuthorizer
		expected   error
	}{
		{name: "nil_context", context: nil, actor: 23, request: request, authorizer: &supplyChainItemAdminAuthorizerStub{allowed: true}, expected: ErrSupplyChainItemAdminUnauthorized},
		{name: "missing_tenant", context: context.Background(), actor: 23, request: request, authorizer: &supplyChainItemAdminAuthorizerStub{allowed: true}, expected: ErrSupplyChainItemAdminUnauthorized},
		{name: "system_scope", context: tenant.WithSystemScope(supplyChainItemAdminTestContext(17)), actor: 23, request: request, authorizer: &supplyChainItemAdminAuthorizerStub{allowed: true}, expected: ErrSupplyChainItemAdminUnauthorized},
		{name: "missing_actor", context: supplyChainItemAdminTestContext(17), actor: 0, request: request, authorizer: &supplyChainItemAdminAuthorizerStub{allowed: true}, expected: ErrSupplyChainItemAdminUnauthorized},
		{name: "tenant_mismatch", context: supplyChainItemAdminTestContext(17), actor: 23, request: func() SupplyChainManualItemRequest {
			mismatch := request
			mismatch.TenantID = 18
			return mismatch
		}(), authorizer: &supplyChainItemAdminAuthorizerStub{allowed: true}, expected: ErrSupplyChainItemAdminForbidden},
		{name: "nil_authorizer", context: supplyChainItemAdminTestContext(17), actor: 23, request: request, authorizer: nil, expected: ErrSupplyChainItemAdminForbidden},
		{name: "authorizer_error", context: supplyChainItemAdminTestContext(17), actor: 23, request: request, authorizer: &supplyChainItemAdminAuthorizerStub{allowed: true, err: errors.New("permission store unavailable")}, expected: ErrSupplyChainItemAdminForbidden},
		{name: "authorizer_denied", context: supplyChainItemAdminTestContext(17), actor: 23, request: request, authorizer: &supplyChainItemAdminAuthorizerStub{allowed: false}, expected: ErrSupplyChainItemAdminForbidden},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			repositoryStub := &supplyChainItemAdminRepositoryStub{createResult: &model.SupplyChainItem{ID: "should-not-exist"}}
			adminService := NewSupplyChainItemAdminService(repositoryStub, test.authorizer)
			if _, err := adminService.CreateManualItem(test.context, test.actor, test.request); !errors.Is(err, test.expected) {
				t.Fatalf("expected %v, got %v", test.expected, err)
			}
			if repositoryStub.createCalls != 0 {
				t.Fatalf("denied request must not write repository: calls=%d", repositoryStub.createCalls)
			}
		})
	}
}

func TestSupplyChainItemAdminService_AppendRevisionForwardsIdentityAndMapsConflicts(t *testing.T) {
	fixed := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	request := supplyChainItemAdminTestRequest()
	request.Status = "active"
	request.Title = "修订标题"
	repositoryStub := &supplyChainItemAdminRepositoryStub{appendResult: &model.SupplyChainItem{ID: "item-7", CurrentRevision: 2}}
	authorizerStub := &supplyChainItemAdminAuthorizerStub{allowed: true}
	adminService := NewSupplyChainItemAdminService(repositoryStub, authorizerStub).(*supplyChainItemAdminService)
	adminService.now = func() time.Time { return fixed }
	updated, err := adminService.AppendManualItemRevision(supplyChainItemAdminTestContext(17), 23, " item-7 ", request)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ID != "item-7" || updated.CurrentRevision != 2 {
		t.Fatalf("unexpected updated item: %+v", updated)
	}
	if repositoryStub.appendCalls != 1 || repositoryStub.appendTenantID != 17 || repositoryStub.appendItemID != "item-7" || repositoryStub.appendWrite.ActorID != "23" {
		t.Fatalf("unexpected append call: calls=%d tenant=%d item=%s actor=%s", repositoryStub.appendCalls, repositoryStub.appendTenantID, repositoryStub.appendItemID, repositoryStub.appendWrite.ActorID)
	}
	if len(authorizerStub.calls) != 1 || authorizerStub.calls[0].ItemID != "item-7" || authorizerStub.calls[0].CustomerID != "customer-7" || authorizerStub.calls[0].SourceAccountID != "account-9" {
		t.Fatalf("unexpected authorization request: %+v", authorizerStub.calls)
	}

	for _, test := range []struct {
		name     string
		repoErr  error
		expected error
	}{
		{name: "not_found", repoErr: repository.ErrSupplyChainManualItemNotFound, expected: ErrSupplyChainItemAdminNotFound},
		{name: "identity_changed", repoErr: repository.ErrSupplyChainManualItemIdentityChanged, expected: ErrSupplyChainItemAdminConflict},
		{name: "invalid", repoErr: repository.ErrSupplyChainManualItemInvalid, expected: ErrSupplyChainItemAdminInvalid},
		{name: "unavailable", repoErr: repository.ErrSupplyChainManualItemUnavailable, expected: ErrSupplyChainItemAdminUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			errorRepository := &supplyChainItemAdminRepositoryStub{appendErr: test.repoErr}
			errorService := NewSupplyChainItemAdminService(errorRepository, &supplyChainItemAdminAuthorizerStub{allowed: true})
			if _, err := errorService.AppendManualItemRevision(supplyChainItemAdminTestContext(17), 23, "item-7", request); !errors.Is(err, test.expected) {
				t.Fatalf("expected %v, got %v", test.expected, err)
			}
		})
	}
	if _, err := adminService.AppendManualItemRevision(supplyChainItemAdminTestContext(17), 23, " ", request); !errors.Is(err, ErrSupplyChainItemAdminInvalid) {
		t.Fatalf("blank item id must be rejected, got %v", err)
	}
}

func TestSupplyChainItemAdminService_TransitionStatusValidatesAndForwardsActor(t *testing.T) {
	fixed := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	request := supplyChainItemAdminTestStatusRequest(" active ", " 人工恢复 ")
	request.ExpectedVersion = 1
	repositoryStub := &supplyChainItemAdminRepositoryStub{transitionResult: &model.SupplyChainItem{ID: "item-7", Status: "active"}}
	authorizerStub := &supplyChainItemAdminAuthorizerStub{allowed: true}
	adminService := NewSupplyChainItemAdminService(repositoryStub, authorizerStub).(*supplyChainItemAdminService)
	adminService.now = func() time.Time { return fixed }
	updated, err := adminService.TransitionItemStatus(supplyChainItemAdminTestContext(17), 23, " item-7 ", request)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "active" || repositoryStub.transitionCalls != 1 || repositoryStub.transitionTenantID != 17 ||
		repositoryStub.transitionItemID != "item-7" || repositoryStub.transitionStatus != "active" ||
		repositoryStub.transitionReason != "人工恢复" || repositoryStub.transitionActorID != "23" || repositoryStub.transitionVersion != 1 {
		t.Fatalf("unexpected transition call: item=%+v stub=%+v", updated, repositoryStub)
	}
	if len(authorizerStub.calls) != 1 || authorizerStub.calls[0] != (SupplyChainManualItemAuthorization{TenantID: 17, ActorUserID: 23, ItemID: "item-7"}) {
		t.Fatalf("unexpected authorization request: %+v", authorizerStub.calls)
	}
	for _, test := range []struct {
		name     string
		itemID   string
		status   string
		reason   string
		expected error
	}{
		{name: "missing_item", itemID: "", status: "active", reason: "reason", expected: ErrSupplyChainItemAdminInvalid},
		{name: "invalid_status", itemID: "item-7", status: "reopened", reason: "reason", expected: ErrSupplyChainItemAdminInvalid},
		{name: "missing_reason", itemID: "item-7", status: "active", reason: " ", expected: ErrSupplyChainItemAdminInvalid},
		{name: "long_reason", itemID: "item-7", status: "active", reason: string(make([]byte, 161)), expected: ErrSupplyChainItemAdminInvalid},
	} {
		t.Run(test.name, func(t *testing.T) {
			invalidRepository := &supplyChainItemAdminRepositoryStub{}
			invalidService := NewSupplyChainItemAdminService(invalidRepository, &supplyChainItemAdminAuthorizerStub{allowed: true})
			if _, err := invalidService.TransitionItemStatus(supplyChainItemAdminTestContext(17), 23, test.itemID, SupplyChainItemStatusRequest{TenantID: 17, ExpectedVersion: 1, Status: test.status, Reason: test.reason}); !errors.Is(err, test.expected) {
				t.Fatalf("expected %v, got %v", test.expected, err)
			}
			if invalidRepository.transitionCalls != 0 {
				t.Fatalf("invalid status request must not write repository")
			}
		})
	}
}

func supplyChainItemAdminTestStatusRequest(status, reason string) SupplyChainItemStatusRequest {
	return SupplyChainItemStatusRequest{TenantID: 17, ExpectedVersion: 1, Status: status, Reason: reason}
}

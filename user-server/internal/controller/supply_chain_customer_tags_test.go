package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"
)

type supplyChainCustomerTagsExecutorStub struct {
	calls   int
	tenant  uint
	user    uint
	request SupplyChainCustomerTagsViewRequest
	result  *service.SupplyChainCustomerTags
	err     error
}

func (stub *supplyChainCustomerTagsExecutorStub) QuerySupplyChainCustomerTags(_ context.Context, tenantID, userID uint, request SupplyChainCustomerTagsViewRequest) (*service.SupplyChainCustomerTags, error) {
	stub.calls++
	stub.tenant, stub.user, stub.request = tenantID, userID, request
	return stub.result, stub.err
}

func TestSupplyChainCustomerTagsControllerReturnsTraceableTags(t *testing.T) {
	stub := &supplyChainCustomerTagsExecutorStub{result: &service.SupplyChainCustomerTags{
		CustomerID: "customer-jia", Total: 1,
		Items: []service.SupplyChainCustomerTag{{
			Tag: "需求方", Category: "role", ItemID: "item-1", ItemRevision: 2,
			Role: service.SupplyChainQueryRoleBuyer, EvidenceID: "ev-1", SourceType: "system_message", Excerpt: "需要上海投流",
		}},
	}}
	controller := NewSupplyChainCustomerTagsController(stub)
	ctx, recorder := supplyChainQueryTestContext(http.MethodGet,
		"/api/supply-chain/customer-tags?customer_id=%20customer-jia%20&include_historical=true", 17, 23)
	controller.CustomerTags(ctx)
	if recorder.Code != http.StatusOK || stub.calls != 1 || stub.tenant != 17 || stub.user != 23 ||
		stub.request.CustomerID != "customer-jia" || !stub.request.IncludeHistorical {
		t.Fatalf("customer tags request not propagated: status=%d stub=%+v body=%s", recorder.Code, stub, recorder.Body.String())
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			CustomerID string `json:"customer_id"`
			Total      int    `json:"total"`
			Items      []struct {
				Tag          string `json:"tag"`
				Category     string `json:"category"`
				ItemID       string `json:"item_id"`
				ItemRevision uint   `json:"item_revision"`
				Role         string `json:"role"`
				EvidenceID   string `json:"evidence_id"`
				SourceType   string `json:"source_type"`
				Excerpt      string `json:"excerpt"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode response failed: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 0 || envelope.Data.CustomerID != "customer-jia" || envelope.Data.Total != 1 ||
		len(envelope.Data.Items) != 1 {
		t.Fatalf("customer tags response envelope wrong: %s", recorder.Body.String())
	}
	item := envelope.Data.Items[0]
	if item.Tag != "需求方" || item.Category != "role" || item.ItemID != "item-1" || item.ItemRevision != 2 ||
		item.Role != service.SupplyChainQueryRoleBuyer || item.EvidenceID != "ev-1" ||
		item.SourceType != "system_message" || item.Excerpt != "需要上海投流" {
		t.Fatalf("customer tag response fields wrong: %+v", item)
	}
}

func TestSupplyChainCustomerTagsControllerRejectsInvalidRequests(t *testing.T) {
	cases := []struct {
		name      string
		target    string
		tenantID  uint
		userID    uint
		system    bool
		result    *service.SupplyChainCustomerTags
		err       error
		wantCode  int
		wantCalls int
	}{
		{name: "missing customer", target: "/api/supply-chain/customer-tags", tenantID: 17, userID: 23, result: &service.SupplyChainCustomerTags{}, wantCode: http.StatusBadRequest},
		{name: "invalid include historical", target: "/api/supply-chain/customer-tags?customer_id=customer-jia&include_historical=maybe", tenantID: 17, userID: 23, result: &service.SupplyChainCustomerTags{}, wantCode: http.StatusBadRequest},
		{name: "missing user", target: "/api/supply-chain/customer-tags?customer_id=customer-jia", tenantID: 17, userID: 0, result: &service.SupplyChainCustomerTags{}, wantCode: http.StatusUnauthorized},
		{name: "system scope", target: "/api/supply-chain/customer-tags?customer_id=customer-jia", tenantID: 17, userID: 23, system: true, result: &service.SupplyChainCustomerTags{}, wantCode: http.StatusForbidden},
		{name: "scope invalid", target: "/api/supply-chain/customer-tags?customer_id=customer-jia", tenantID: 17, userID: 23, err: service.ErrSupplyChainQueryScopeInvalid, wantCode: http.StatusForbidden, wantCalls: 1},
		{name: "input invalid", target: "/api/supply-chain/customer-tags?customer_id=customer-jia", tenantID: 17, userID: 23, err: service.ErrSupplyChainQueryInputInvalid, wantCode: http.StatusBadRequest, wantCalls: 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stub := &supplyChainCustomerTagsExecutorStub{result: testCase.result, err: testCase.err}
			controller := NewSupplyChainCustomerTagsController(stub)
			ctx, recorder := supplyChainQueryTestContext(http.MethodGet, testCase.target, testCase.tenantID, testCase.userID)
			if testCase.system {
				ctx.Request = ctx.Request.WithContext(tenant.WithSystemScope(ctx.Request.Context()))
			}
			controller.CustomerTags(ctx)
			if recorder.Code != testCase.wantCode || stub.calls != testCase.wantCalls {
				t.Fatalf("unexpected rejection: code=%d want=%d calls=%d body=%s",
					recorder.Code, testCase.wantCode, stub.calls, recorder.Body.String())
			}
		})
	}
}

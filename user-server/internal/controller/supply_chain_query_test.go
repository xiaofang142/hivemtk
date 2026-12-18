package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type supplyChainQueryExecutorStub struct {
	calls      int
	tenantID   uint
	userID     uint
	request    SupplyChainQueryViewRequest
	projection *service.SupplyChainQueryProjection
	err        error
}

func (stub *supplyChainQueryExecutorStub) QuerySupplyChainView(_ context.Context, tenantID, userID uint, request SupplyChainQueryViewRequest) (*service.SupplyChainQueryProjection, error) {
	stub.calls++
	stub.tenantID, stub.userID, stub.request = tenantID, userID, request
	if stub.projection != nil {
		projected := *stub.projection
		projected.Surface = request.Surface
		return &projected, stub.err
	}
	return stub.projection, stub.err
}

func supplyChainQueryTestContext(method, target string, tenantID, userID uint) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, target, nil)
	request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	ctx.Request = request
	if userID > 0 {
		ctx.Set("user_id", userID)
	}
	return ctx, recorder
}

func sampleSupplyChainQueryProjection() *service.SupplyChainQueryProjection {
	return &service.SupplyChainQueryProjection{
		TenantID: 17, Surface: service.SupplyChainQuerySurfaceSearch,
		Status: service.SupplyChainQueryStatusMatched, TaskStatus: service.SupplyChainQueryTaskStatusRunning,
		Buyer: service.SupplyChainQueryListPage{
			Role: service.SupplyChainQueryRoleBuyer, Page: 1, PageSize: 10,
			TotalItems: 1, TotalCustomers: 1, HasMore: false,
			Items: []service.SupplyChainQueryProjectedItem{{
				SupplyChainQueryProjectedSide: service.SupplyChainQueryProjectedSide{
					ItemID: "item-buyer-1", CustomerID: "customer-jia", CustomerName: "买方甲",
					Role: service.SupplyChainQueryRoleBuyer, SourceAccountID: "account-a",
					Title: "抖音投流", Specification: "上海美业", Price: "预算8000",
					SourceRestricted: true,
					Evidence: []service.SupplyChainQueryProjectedEvidence{{
						SourceAccountID: "account-a", SessionID: "session-buyer-1",
						MessageID: "101", AuthorID: "author-buyer-1", Excerpt: "需要上海投流",
					}},
				},
				Historical: false,
				Matches: []service.SupplyChainQueryProjectedMatch{{
					PairID: "pair-visible",
					Counterpart: service.SupplyChainQueryProjectedSide{
						ItemID: "item-seller-1", CustomerID: "customer-yi", CustomerName: "卖方乙",
						Role: service.SupplyChainQueryRoleSeller, SourceAccountID: "account-b",
						Title: "投流报价", Specification: "上海美业", Price: "报价7000",
					},
				}},
				VisibleMatchCount: 1,
			}},
		},
		Seller: service.SupplyChainQueryListPage{
			Role: service.SupplyChainQueryRoleSeller, Page: 1, PageSize: 10,
		},
	}
}

func TestSupplyChainQueryControllerQueriesAllSurfacesWithAuthenticatedIdentityAndFilters(t *testing.T) {
	cases := []struct {
		name        string
		invoke      func(*SupplyChainQueryController, *gin.Context)
		wantSurface string
	}{
		{"search", func(controller *SupplyChainQueryController, ctx *gin.Context) { controller.Search(ctx) }, service.SupplyChainQuerySurfaceSearch},
		{"customer360", func(controller *SupplyChainQueryController, ctx *gin.Context) { controller.Customer360(ctx) }, service.SupplyChainQuerySurfaceCustomer360},
		{"chat", func(controller *SupplyChainQueryController, ctx *gin.Context) { controller.Chat(ctx) }, service.SupplyChainQuerySurfaceChat},
		{"items", func(controller *SupplyChainQueryController, ctx *gin.Context) { controller.Items(ctx) }, service.SupplyChainQuerySurfaceSearch},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stub := &supplyChainQueryExecutorStub{projection: sampleSupplyChainQueryProjection()}
			controller := NewSupplyChainQueryController(stub)
			ctx, recorder := supplyChainQueryTestContext(http.MethodGet,
				"/api/supply-chain/query?role=buyer&status=active&account_id=account-a&customer_id=customer-jia&item_id=item-buyer-1&session_id=session-buyer-1&message_id=101&include_historical=true&page=2&page_size=5&seller_page=4&seller_page_size=6",
				17, 23)
			testCase.invoke(controller, ctx)
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
			}
			if stub.calls != 1 || stub.tenantID != 17 || stub.userID != 23 {
				t.Fatalf("authenticated identity was not propagated: %+v", stub)
			}
			request := stub.request
			if request.Surface != testCase.wantSurface || request.Role != "buyer" || request.Status != "active" ||
				request.AccountID != "account-a" || request.CustomerID != "customer-jia" ||
				request.ItemID != "item-buyer-1" || request.SessionID != "session-buyer-1" || request.MessageID != "101" ||
				!request.IncludeHistorical ||
				request.Pagination.BuyerPage != 2 || request.Pagination.BuyerPageSize != 5 ||
				request.Pagination.SellerPage != 4 || request.Pagination.SellerPageSize != 6 {
				t.Fatalf("query parameters were not propagated: %+v", request)
			}
			var envelope struct {
				Code int            `json:"code"`
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("invalid response json: %v body=%s", err, recorder.Body.String())
			}
			if envelope.Code != 0 || envelope.Data["status"] != service.SupplyChainQueryStatusMatched ||
				envelope.Data["task_status"] != service.SupplyChainQueryTaskStatusRunning ||
				envelope.Data["surface"] != testCase.wantSurface ||
				envelope.Data["tenant_id"] != float64(17) {
				t.Fatalf("unexpected response data: %s", recorder.Body.String())
			}
			buyer, ok := envelope.Data["buyer"].(map[string]any)
			if !ok || buyer["total_items"] != float64(1) || buyer["total_customers"] != float64(1) || buyer["has_more"] != false {
				t.Fatalf("buyer page response is wrong: %s", recorder.Body.String())
			}
			items, ok := buyer["items"].([]any)
			if !ok || len(items) != 1 {
				t.Fatalf("buyer items response is wrong: %s", recorder.Body.String())
			}
			item := items[0].(map[string]any)
			if item["item_id"] != "item-buyer-1" || item["title"] != "抖音投流" || item["source_restricted"] != true ||
				item["visible_match_count"] != float64(1) {
				t.Fatalf("item response fields are wrong: %s", recorder.Body.String())
			}
			matches := item["matches"].([]any)
			counterpart := matches[0].(map[string]any)["counterpart"].(map[string]any)
			if counterpart["item_id"] != "item-seller-1" || counterpart["customer_name"] != "卖方乙" {
				t.Fatalf("match counterpart response is wrong: %s", recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "隐藏") {
				t.Fatalf("response leaked hidden content: %s", recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainQueryControllerDefaultsPaginationAndRejectsInvalidContext(t *testing.T) {
	stub := &supplyChainQueryExecutorStub{projection: sampleSupplyChainQueryProjection()}
	controller := NewSupplyChainQueryController(stub)
	ctx, recorder := supplyChainQueryTestContext(http.MethodGet, "/api/supply-chain/search", 17, 23)
	controller.Search(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("default query failed: %d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.request.Pagination.BuyerPage != 1 || stub.request.Pagination.BuyerPageSize != 20 ||
		stub.request.Pagination.SellerPage != 1 || stub.request.Pagination.SellerPageSize != 20 ||
		stub.request.IncludeHistorical {
		t.Fatalf("default pagination/history flags are wrong: %+v", stub.request)
	}
	stub.calls = 0
	noTenantCtx, noTenantRecorder := supplyChainQueryTestContext(http.MethodGet, "/api/supply-chain/search", 0, 23)
	controller.Search(noTenantCtx)
	if noTenantRecorder.Code != http.StatusForbidden || stub.calls != 0 {
		t.Fatalf("missing tenant must be forbidden without executor call: status=%d calls=%d", noTenantRecorder.Code, stub.calls)
	}
	noUserCtx, noUserRecorder := supplyChainQueryTestContext(http.MethodGet, "/api/supply-chain/search", 17, 0)
	controller.Search(noUserCtx)
	if noUserRecorder.Code != http.StatusUnauthorized || stub.calls != 0 {
		t.Fatalf("missing user must be unauthorized without executor call: status=%d calls=%d", noUserRecorder.Code, stub.calls)
	}
	systemCtx, systemRecorder := supplyChainQueryTestContext(http.MethodGet, "/api/supply-chain/search", 17, 23)
	systemCtx.Request = systemCtx.Request.WithContext(tenant.WithSystemScope(systemCtx.Request.Context()))
	controller.Search(systemCtx)
	if systemRecorder.Code != http.StatusForbidden || stub.calls != 0 {
		t.Fatalf("system scope must be forbidden without executor call: status=%d calls=%d", systemRecorder.Code, stub.calls)
	}
}

func TestSupplyChainQueryControllerRejectsInvalidQueryParameters(t *testing.T) {
	cases := []string{
		"role=manager",
		"status=unknown",
		"include_historical=maybe",
		"page=0",
		"page_size=0",
		"buyer_page=-1",
		"seller_page_size=abc",
		"session_id=session-buyer-1",
		"message_id=101",
		"page_size=1000",
	}
	for _, query := range cases {
		t.Run(query, func(t *testing.T) {
			stub := &supplyChainQueryExecutorStub{projection: sampleSupplyChainQueryProjection()}
			controller := NewSupplyChainQueryController(stub)
			ctx, recorder := supplyChainQueryTestContext(http.MethodGet, "/api/supply-chain/search?"+query, 17, 23)
			controller.Search(ctx)
			if recorder.Code != http.StatusBadRequest || stub.calls != 0 {
				t.Fatalf("invalid query must return 400 without executor call: status=%d calls=%d body=%s", recorder.Code, stub.calls, recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainQueryControllerMapsDomainErrors(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"scope", service.ErrSupplyChainQueryScopeInvalid, http.StatusForbidden},
		{"proof", service.ErrSupplyChainQueryProofInvalid, http.StatusForbidden},
		{"input", service.ErrSupplyChainQueryInputInvalid, http.StatusBadRequest},
		{"unexpected", errors.New("synthetic query backend failure"), http.StatusInternalServerError},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stub := &supplyChainQueryExecutorStub{err: testCase.err}
			controller := NewSupplyChainQueryController(stub)
			ctx, recorder := supplyChainQueryTestContext(http.MethodGet, "/api/supply-chain/chat?session_id=s-1&message_id=m-1", 17, 23)
			controller.Chat(ctx)
			if recorder.Code != testCase.status || stub.calls != 1 {
				t.Fatalf("expected status %d with executor call, got status=%d calls=%d body=%s", testCase.status, recorder.Code, stub.calls, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "synthetic query backend failure") {
				t.Fatalf("internal error detail leaked: %s", recorder.Body.String())
			}
		})
	}
}

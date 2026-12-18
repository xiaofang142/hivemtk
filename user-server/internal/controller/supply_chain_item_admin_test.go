package controller

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type supplyChainItemAdminServiceStub struct {
	createActor   uint
	createRequest service.SupplyChainManualItemRequest
	createResult  *model.SupplyChainItem
	createCalls   int
	createErr     error

	appendActor   uint
	appendItemID  string
	appendRequest service.SupplyChainManualItemRequest
	appendResult  *model.SupplyChainItem
	appendCalls   int
	appendErr     error

	transitionActor   uint
	transitionItemID  string
	transitionRequest service.SupplyChainItemStatusRequest
	transitionResult  *model.SupplyChainItem
	transitionCalls   int
	transitionErr     error
}

func (stub *supplyChainItemAdminServiceStub) CreateManualItem(_ context.Context, actorUserID uint, request service.SupplyChainManualItemRequest) (*model.SupplyChainItem, error) {
	stub.createCalls++
	stub.createActor = actorUserID
	stub.createRequest = request
	return stub.createResult, stub.createErr
}

func (stub *supplyChainItemAdminServiceStub) AppendManualItemRevision(_ context.Context, actorUserID uint, itemID string, request service.SupplyChainManualItemRequest) (*model.SupplyChainItem, error) {
	stub.appendCalls++
	stub.appendActor = actorUserID
	stub.appendItemID = itemID
	stub.appendRequest = request
	return stub.appendResult, stub.appendErr
}

func (stub *supplyChainItemAdminServiceStub) TransitionItemStatus(_ context.Context, actorUserID uint, itemID string, request service.SupplyChainItemStatusRequest) (*model.SupplyChainItem, error) {
	stub.transitionCalls++
	stub.transitionActor = actorUserID
	stub.transitionItemID = itemID
	stub.transitionRequest = request
	return stub.transitionResult, stub.transitionErr
}

func supplyChainItemAdminHTTPContext(method, target, body string, tenantID uint, userID uint, itemID string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if tenantID != 0 {
		request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	}
	ctx.Request = request
	if userID != 0 {
		ctx.Set("user_id", userID)
	}
	if itemID != "" {
		ctx.Params = gin.Params{{Key: "item_id", Value: itemID}}
	}
	return ctx, recorder
}

const supplyChainItemAdminValidBody = `{"expected_version":1,"role":"buyer","customer_id":"customer-1","source_account_id":"account-1","status":"review_required","title":"采购钢材","product_service_type":"钢材","description":"需要钢材","evidence":[{"field":"title","value":"人工录入采购钢材"}]}`

func TestSupplyChainItemAdminController_CreateManualUsesTenantAndAuthenticatedActor(t *testing.T) {
	stub := &supplyChainItemAdminServiceStub{createResult: &model.SupplyChainItem{ID: "item-1", TenantID: 17, Status: "review_required"}}
	controller := NewSupplyChainItemAdminController(stub)
	ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/manual", supplyChainItemAdminValidBody, 17, 23, "")
	controller.CreateManual(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("create should succeed: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.createCalls != 1 || stub.createActor != 23 || stub.createRequest.TenantID != 17 ||
		stub.createRequest.CustomerID != "customer-1" || stub.createRequest.SourceAccountID != "account-1" ||
		len(stub.createRequest.Evidence) != 1 || stub.createRequest.Evidence[0].Field != "title" {
		t.Fatalf("request was not forwarded with authenticated actor and tenant: calls=%d actor=%d request=%+v", stub.createCalls, stub.createActor, stub.createRequest)
	}
	if !strings.Contains(recorder.Body.String(), `"item-1"`) {
		t.Fatalf("unexpected response body: %s", recorder.Body.String())
	}
}

func TestSupplyChainItemAdminController_AppendRevisionAndTransitionUsePathItemID(t *testing.T) {
	t.Run("append", func(t *testing.T) {
		stub := &supplyChainItemAdminServiceStub{appendResult: &model.SupplyChainItem{ID: "item-9", CurrentRevision: 2}}
		controller := NewSupplyChainItemAdminController(stub)
		ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/item-9/revisions", supplyChainItemAdminValidBody, 17, 23, "item-9")
		controller.AppendRevision(ctx)
		if recorder.Code != http.StatusOK {
			t.Fatalf("append should succeed: status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		if stub.appendCalls != 1 || stub.appendActor != 23 || stub.appendItemID != "item-9" || stub.appendRequest.TenantID != 17 || stub.appendRequest.Title != "采购钢材" {
			t.Fatalf("append request not forwarded: calls=%d actor=%d item=%s request=%+v", stub.appendCalls, stub.appendActor, stub.appendItemID, stub.appendRequest)
		}
	})

	t.Run("transition", func(t *testing.T) {
		stub := &supplyChainItemAdminServiceStub{transitionResult: &model.SupplyChainItem{ID: "item-9", Status: "active"}}
		controller := NewSupplyChainItemAdminController(stub)
		ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/item-9/status", `{"expected_version":1,"status":"active","reason":"人工恢复"}`, 17, 23, "item-9")
		controller.TransitionStatus(ctx)
		if recorder.Code != http.StatusOK {
			t.Fatalf("transition should succeed: status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		if stub.transitionCalls != 1 || stub.transitionActor != 23 || stub.transitionItemID != "item-9" ||
			stub.transitionRequest.TenantID != 17 || stub.transitionRequest.ExpectedVersion != 1 ||
			stub.transitionRequest.Status != "active" || stub.transitionRequest.Reason != "人工恢复" {
			t.Fatalf("transition request not forwarded: calls=%d actor=%d item=%s request=%+v", stub.transitionCalls, stub.transitionActor, stub.transitionItemID, stub.transitionRequest)
		}
	})
	t.Run("if_match", func(t *testing.T) {
		stub := &supplyChainItemAdminServiceStub{appendResult: &model.SupplyChainItem{ID: "item-9", CurrentRevision: 3}}
		controller := NewSupplyChainItemAdminController(stub)
		ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/item-9/revisions", `{"role":"buyer","customer_id":"customer-1","source_account_id":"account-1","status":"active","title":"采购钢材","product_service_type":"钢材","description":"需要钢材","evidence":[{"field":"title","value":"人工录入采购钢材"}]}`, 17, 23, "item-9")
		ctx.Request.Header.Set("If-Match", `"3"`)
		controller.AppendRevision(ctx)
		if recorder.Code != http.StatusOK || stub.appendRequest.ExpectedVersion != 3 {
			t.Fatalf("If-Match should supply expected version: status=%d body=%s request=%+v", recorder.Code, recorder.Body.String(), stub.appendRequest)
		}
	})
}

func TestSupplyChainItemAdminController_MapsErrorsAndRejectsMissingAuth(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{name: "invalid", err: service.ErrSupplyChainItemAdminInvalid, status: http.StatusBadRequest},
		{name: "unauthorized", err: service.ErrSupplyChainItemAdminUnauthorized, status: http.StatusUnauthorized},
		{name: "forbidden", err: service.ErrSupplyChainItemAdminForbidden, status: http.StatusForbidden},
		{name: "not_found", err: service.ErrSupplyChainItemAdminNotFound, status: http.StatusNotFound},
		{name: "conflict", err: service.ErrSupplyChainItemAdminConflict, status: http.StatusConflict},
		{name: "unavailable", err: service.ErrSupplyChainItemAdminUnavailable, status: http.StatusInternalServerError},
		{name: "unexpected", err: errors.New("synthetic storage failure"), status: http.StatusInternalServerError},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			stub := &supplyChainItemAdminServiceStub{createErr: test.err}
			controller := NewSupplyChainItemAdminController(stub)
			ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/manual", supplyChainItemAdminValidBody, 17, 23, "")
			controller.CreateManual(ctx)
			if recorder.Code != test.status {
				t.Fatalf("expected status %d, got %d body=%s", test.status, recorder.Code, recorder.Body.String())
			}
		})
	}

	t.Run("missing_auth_user", func(t *testing.T) {
		stub := &supplyChainItemAdminServiceStub{createResult: &model.SupplyChainItem{ID: "item-1"}}
		controller := NewSupplyChainItemAdminController(stub)
		ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/manual", supplyChainItemAdminValidBody, 17, 0, "")
		controller.CreateManual(ctx)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		if stub.createCalls != 0 {
			t.Fatalf("missing auth must not call service")
		}
	})

	t.Run("invalid_json", func(t *testing.T) {
		stub := &supplyChainItemAdminServiceStub{}
		controller := NewSupplyChainItemAdminController(stub)
		ctx, recorder := supplyChainItemAdminHTTPContext(http.MethodPost, "/supply-chain/items/manual", `{`, 17, 23, "")
		controller.CreateManual(ctx)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		if stub.createCalls != 0 {
			t.Fatalf("invalid json must not call service")
		}
	})
}

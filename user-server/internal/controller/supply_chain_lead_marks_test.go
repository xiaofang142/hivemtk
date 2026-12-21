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

type supplyChainLeadMarkServiceStub struct {
	calls   int
	request service.SupplyChainLeadMarkRequest
	marks   []service.SupplyChainLeadMark
	err     error
}

func (stub *supplyChainLeadMarkServiceStub) ListSupplyChainLeadMarks(_ context.Context, request service.SupplyChainLeadMarkRequest) ([]service.SupplyChainLeadMark, error) {
	stub.calls++
	stub.request = request
	if stub.err != nil {
		return nil, stub.err
	}
	return stub.marks, nil
}

func supplyChainLeadMarkControllerTestContext(method, target string, tenantID, userID uint) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, target, nil)
	if tenantID != 0 {
		request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	}
	ctx.Request = request
	if userID > 0 {
		ctx.Set("user_id", userID)
	}
	return ctx, recorder
}

func TestSupplyChainLeadMarkControllerReturnsUnifiedEnvelopeWithItems(t *testing.T) {
	stub := &supplyChainLeadMarkServiceStub{
		marks: []service.SupplyChainLeadMark{
			{MessageHubID: 102, IsLead: true, Roles: []string{"buyer", "seller"}, ItemCount: 2},
			{MessageHubID: 101, IsLead: true, Roles: []string{"buyer"}, ItemCount: 1},
		},
	}
	leadMarkController := NewSupplyChainLeadMarkController(stub)
	ctx, recorder := supplyChainLeadMarkControllerTestContext(
		http.MethodGet, "/api/supply-chain/lead-marks?message_ids=102,%20101,%20102", 17, 23,
	)
	leadMarkController.List(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.calls != 1 || stub.request.TenantID != 17 || stub.request.ViewerUserID != 23 ||
		len(stub.request.MessageHubIDs) != 2 ||
		stub.request.MessageHubIDs[0] != 102 || stub.request.MessageHubIDs[1] != 101 {
		t.Fatalf("request was not propagated correctly: %+v", stub.request)
	}
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("invalid response json: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Code != 0 || len(envelope.Data.Items) != 2 {
		t.Fatalf("unexpected response envelope: %s", recorder.Body.String())
	}
	first := envelope.Data.Items[0]
	if first["message_hub_id"] != float64(102) || first["is_supply_chain_lead"] != true ||
		first["item_count"] != float64(2) {
		t.Fatalf("unexpected lead mark fields: %+v", first)
	}
	roles, ok := first["roles"].([]any)
	if !ok || len(roles) != 2 || roles[0] != "buyer" || roles[1] != "seller" {
		t.Fatalf("unexpected roles payload: %+v", first["roles"])
	}
	second := envelope.Data.Items[1]
	if second["message_hub_id"] != float64(101) || second["is_supply_chain_lead"] != true ||
		second["item_count"] != float64(1) {
		t.Fatalf("unexpected second lead mark fields: %+v", second)
	}
}

func TestSupplyChainLeadMarkControllerReturnsEmptyItemsArray(t *testing.T) {
	for _, query := range []string{"", "?message_ids=", "?message_ids=%20%20"} {
		t.Run(query, func(t *testing.T) {
			stub := &supplyChainLeadMarkServiceStub{}
			leadMarkController := NewSupplyChainLeadMarkController(stub)
			ctx, recorder := supplyChainLeadMarkControllerTestContext(
				http.MethodGet, "/api/supply-chain/lead-marks"+query, 17, 23,
			)
			leadMarkController.List(ctx)
			if recorder.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
			}
			if stub.calls != 0 {
				t.Fatalf("empty message_ids must not call service, calls=%d", stub.calls)
			}
			var envelope struct {
				Code int                        `json:"code"`
				Data map[string]json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("invalid response json: %v body=%s", err, recorder.Body.String())
			}
			if envelope.Code != 0 || string(envelope.Data["items"]) != "[]" {
				t.Fatalf("empty items must serialize as array: %s", recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainLeadMarkControllerRejectsInvalidMessageIDs(t *testing.T) {
	overLimit := strings.TrimSuffix(strings.Repeat("1,", service.SupplyChainLeadMarkMessageIDLimit+1), ",")
	longRaw := strings.Repeat("1", supplyChainLeadMarkMessageIDsQueryLengthLimit+1)
	cases := []string{
		"message_ids=abc",
		"message_ids=0",
		"message_ids=-1",
		"message_ids=1,,2",
		"message_ids=1,",
		"message_ids=,1",
		"message_ids=%2B1",
		"message_ids=01",
		"message_ids=1.5",
		"message_ids=999999999999999999999999999",
		"message_ids=" + overLimit,
		"message_ids=" + longRaw,
	}
	for _, query := range cases {
		t.Run(query, func(t *testing.T) {
			stub := &supplyChainLeadMarkServiceStub{}
			leadMarkController := NewSupplyChainLeadMarkController(stub)
			ctx, recorder := supplyChainLeadMarkControllerTestContext(
				http.MethodGet, "/api/supply-chain/lead-marks?"+query, 17, 23,
			)
			leadMarkController.List(ctx)
			if recorder.Code != http.StatusBadRequest || stub.calls != 0 {
				t.Fatalf("invalid message_ids must return 400 without service call: status=%d calls=%d body=%s",
					recorder.Code, stub.calls, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "invalid syntax") ||
				strings.Contains(recorder.Body.String(), "value out of range") {
				t.Fatalf("internal parse detail leaked: %s", recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainLeadMarkControllerRejectsMissingContextAndSystemScope(t *testing.T) {
	stub := &supplyChainLeadMarkServiceStub{}
	leadMarkController := NewSupplyChainLeadMarkController(stub)
	noTenantCtx, noTenantRecorder := supplyChainLeadMarkControllerTestContext(
		http.MethodGet, "/api/supply-chain/lead-marks", 0, 23,
	)
	leadMarkController.List(noTenantCtx)
	if noTenantRecorder.Code != http.StatusForbidden || stub.calls != 0 {
		t.Fatalf("missing tenant must be forbidden without service call: status=%d calls=%d",
			noTenantRecorder.Code, stub.calls)
	}
	systemCtx, systemRecorder := supplyChainLeadMarkControllerTestContext(
		http.MethodGet, "/api/supply-chain/lead-marks?message_ids=1", 17, 23,
	)
	systemCtx.Request = systemCtx.Request.WithContext(tenant.WithSystemScope(systemCtx.Request.Context()))
	leadMarkController.List(systemCtx)
	if systemRecorder.Code != http.StatusForbidden || stub.calls != 0 {
		t.Fatalf("system scope must be forbidden without service call: status=%d calls=%d",
			systemRecorder.Code, stub.calls)
	}
	noUserCtx, noUserRecorder := supplyChainLeadMarkControllerTestContext(
		http.MethodGet, "/api/supply-chain/lead-marks", 17, 0,
	)
	leadMarkController.List(noUserCtx)
	if noUserRecorder.Code != http.StatusUnauthorized || stub.calls != 0 {
		t.Fatalf("missing user must be unauthorized without service call: status=%d calls=%d",
			noUserRecorder.Code, stub.calls)
	}
}

func TestSupplyChainLeadMarkControllerMapsErrorsWithoutLeakingDetails(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"scope", service.ErrSupplyChainLeadMarkScopeInvalid, http.StatusForbidden},
		{"input", service.ErrSupplyChainLeadMarkInputInvalid, http.StatusBadRequest},
		{"unexpected", errors.New("synthetic lead mark backend failure"), http.StatusInternalServerError},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			stub := &supplyChainLeadMarkServiceStub{err: testCase.err}
			leadMarkController := NewSupplyChainLeadMarkController(stub)
			ctx, recorder := supplyChainLeadMarkControllerTestContext(
				http.MethodGet, "/api/supply-chain/lead-marks?message_ids=101", 17, 23,
			)
			leadMarkController.List(ctx)
			if recorder.Code != testCase.status || stub.calls != 1 {
				t.Fatalf("expected status %d with one service call, got status=%d calls=%d body=%s",
					testCase.status, recorder.Code, stub.calls, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "synthetic lead mark backend failure") ||
				strings.Contains(recorder.Body.String(), "supply-chain lead mark") {
				t.Fatalf("internal error detail leaked: %s", recorder.Body.String())
			}
		})
	}
	nilController := NewSupplyChainLeadMarkController(nil)
	ctx, recorder := supplyChainLeadMarkControllerTestContext(
		http.MethodGet, "/api/supply-chain/lead-marks?message_ids=101", 17, 23,
	)
	nilController.List(ctx)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("missing service must return 500, got %d body=%s", recorder.Code, recorder.Body.String())
	}
}

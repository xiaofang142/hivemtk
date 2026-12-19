package controller

import (
	"context"
	"encoding/json"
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

type supplyChainOutboxReconciliationServiceStub struct {
	request service.SupplyChainOutboxManualResolutionRequest
	calls   int
	err     error
}

func (stub *supplyChainOutboxReconciliationServiceStub) ManuallyResolveUnknown(_ context.Context, request service.SupplyChainOutboxManualResolutionRequest) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error) {
	stub.calls++
	stub.request = request
	if stub.err != nil {
		return nil, nil, stub.err
	}
	return &model.SupplyChainOutboxDelivery{ID: request.DeliveryID, TenantID: request.TenantID, Status: request.NextStatus}, &model.SupplyChainOutboxDeliveryHistory{
		DeliveryID: request.DeliveryID, ActorUserID: request.ActorUserID, NextStatus: request.NextStatus,
		Reason: request.Reason, VerificationReference: request.VerificationReference,
	}, nil
}

func supplyChainOutboxReconciliationContext(tenantID, userID uint, deliveryID string, body string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(http.MethodPost, "/api/supply-chain/outbox/deliveries/"+deliveryID+"/reconcile", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	ctx.Request = request
	ctx.Params = gin.Params{{Key: "delivery_id", Value: deliveryID}}
	if userID > 0 {
		ctx.Set("user_id", userID)
	}
	return ctx, recorder
}

func TestSupplyChainOutboxReconciliationControllerUsesAuthenticatedIdentity(t *testing.T) {
	stub := &supplyChainOutboxReconciliationServiceStub{}
	controller := NewSupplyChainOutboxReconciliationController(stub)
	ctx, recorder := supplyChainOutboxReconciliationContext(41, 77, "19", `{"next_status":"delivered","reason":"receipt verified","verification_reference":"receipt://19","tenant_id":999,"actor_user_id":888}`)
	controller.Reconcile(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.calls != 1 || stub.request.TenantID != 41 || stub.request.ActorUserID != 77 || stub.request.DeliveryID != 19 ||
		stub.request.NextStatus != "delivered" || stub.request.Reason != "receipt verified" || stub.request.VerificationReference != "receipt://19" {
		t.Fatalf("request identity/data was not derived from authenticated context: %+v", stub.request)
	}
	var envelope struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("invalid response: %v", err)
	}
	if envelope.Code != 0 || envelope.Data["status"] != "delivered" {
		t.Fatalf("unexpected response: %s", recorder.Body.String())
	}
}

func TestSupplyChainOutboxReconciliationControllerRejectsMissingIdentityAndMapsErrors(t *testing.T) {
	t.Run("missing actor", func(t *testing.T) {
		stub := &supplyChainOutboxReconciliationServiceStub{}
		controller := NewSupplyChainOutboxReconciliationController(stub)
		ctx, recorder := supplyChainOutboxReconciliationContext(41, 0, "19", `{"next_status":"failed","reason":"checked","verification_reference":"provider://19"}`)
		controller.Reconcile(ctx)
		if recorder.Code != http.StatusUnauthorized || stub.calls != 0 {
			t.Fatalf("missing actor must fail closed: status=%d calls=%d body=%s", recorder.Code, stub.calls, recorder.Body.String())
		}
	})
	for _, testCase := range []struct {
		name string
		err  error
		want int
	}{
		{name: "invalid", err: service.ErrSupplyChainManualResolutionInvalid, want: http.StatusBadRequest},
		{name: "forbidden", err: service.ErrSupplyChainManualResolutionForbidden, want: http.StatusForbidden},
		{name: "not found", err: service.ErrSupplyChainManualResolutionNotFound, want: http.StatusNotFound},
		{name: "conflict", err: service.ErrSupplyChainManualResolutionConflict, want: http.StatusConflict},
		{name: "unavailable", err: service.ErrSupplyChainManualResolutionUnavailable, want: http.StatusServiceUnavailable},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			stub := &supplyChainOutboxReconciliationServiceStub{err: testCase.err}
			controller := NewSupplyChainOutboxReconciliationController(stub)
			ctx, recorder := supplyChainOutboxReconciliationContext(41, 77, "19", `{"next_status":"failed","reason":"checked","verification_reference":"provider://19"}`)
			controller.Reconcile(ctx)
			if recorder.Code != testCase.want {
				t.Fatalf("expected %d, got %d body=%s", testCase.want, recorder.Code, recorder.Body.String())
			}
		})
	}
	t.Run("unexpected error", func(t *testing.T) {
		stub := &supplyChainOutboxReconciliationServiceStub{err: errors.New("storage failure")}
		controller := NewSupplyChainOutboxReconciliationController(stub)
		ctx, recorder := supplyChainOutboxReconciliationContext(41, 77, "19", `{"next_status":"failed","reason":"checked","verification_reference":"provider://19"}`)
		controller.Reconcile(ctx)
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d body=%s", recorder.Code, recorder.Body.String())
		}
	})
}

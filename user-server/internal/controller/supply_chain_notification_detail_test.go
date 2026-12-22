package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func supplyChainNotificationDetailBool(value bool) *bool {
	return &value
}

func supplyChainNotificationDetailUint64(value uint64) *uint64 {
	return &value
}

type supplyChainNotificationDetailServiceStub struct {
	calls   int
	request service.SupplyChainNotificationDetailRequest
	view    *service.SupplyChainNotificationView
	err     error
}

func (stub *supplyChainNotificationDetailServiceStub) ReadSupplyChainNotificationDetail(_ context.Context, request service.SupplyChainNotificationDetailRequest) (*service.SupplyChainNotificationView, error) {
	stub.calls++
	stub.request = request
	return stub.view, stub.err
}

func supplyChainNotificationDetailTestContext(tenantID, userID uint, notificationID, recipientID string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(http.MethodGet, "/api/supply-chain/notifications/"+notificationID+"/recipients/"+recipientID, nil)
	request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	ctx.Request = request
	if userID > 0 {
		ctx.Set("user_id", userID)
	}
	ctx.Params = gin.Params{{Key: "notification_id", Value: notificationID}, {Key: "recipient_id", Value: recipientID}}
	return ctx, recorder
}

func TestSupplyChainNotificationDetailControllerReturnsWhitelistedFullView(t *testing.T) {
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	stub := &supplyChainNotificationDetailServiceStub{view: &service.SupplyChainNotificationView{
		TenantID: 19, EventID: "event-1", RecipientID: "55", Kind: service.SupplyChainNotificationFullView,
		EventStatus: "notified", EventViewLevel: "full", TemplateVersion: 1, GroupVersion: 5,
		PairID: "pair-1", PairStatus: "notified", FitClass: "fit", QualificationJSON: `{"hard":"pass"}`,
		PriceReason: "预算内", MatchScopeID: "scope-1", MatchScopeVersion: 2,
		MatchExists: supplyChainNotificationDetailBool(true), MatchCount: supplyChainNotificationDetailUint64(1),
		EmployeeState: "contacted", NotificationRead: true,
		EmployeeTimeline: []service.SupplyChainEmployeeActionSummary{
			{ID: "action-1", Action: "claimed", BeforeState: "unhandled", AfterState: "claimed", Reason: "跟进", OccurredAt: occurred},
			{ID: "action-2", Action: "contacted", BeforeState: "claimed", AfterState: "contacted", OccurredAt: occurred.Add(time.Minute)},
		},
		Buyer: &service.SupplyChainNotificationSideSummary{
			TenantID: 19, CustomerID: "customer-buyer", CustomerName: "买方甲", Channel: "微信", AccountID: "account-a", AccountName: "买方账号",
			Role: "buyer", ItemID: "item-buyer", ItemName: "投流服务", Specification: "上海美业", Price: "预算8000", TimeLocation: "12月21日上海",
			ItemStatus: "active", Historical: false,
			Sources: []service.SupplyChainNotificationSourceSummary{{EvidenceID: "evidence-buyer-1", AccountID: "account-a", SourceType: "system_message", SessionID: "session-buyer", MessageID: "message-buyer", ExternalEventID: "hub:501", AuthorID: "author-buyer", AuthorName: "买方本人", OccurredAt: occurred, ContentHash: "hash-buyer-1", SupportedField: "title", Excerpt: "买方原话"}},
		},
		Seller: &service.SupplyChainNotificationSideSummary{
			TenantID: 19, CustomerID: "customer-seller", CustomerName: "卖方乙", Channel: "微信", AccountID: "account-d", AccountName: "卖方账号",
			Role: "seller", ItemID: "item-seller", ItemName: "投流服务", Specification: "上海美业", Price: "报价7000", TimeLocation: "12月20日上海",
			ItemStatus: "paused", Historical: true,
			Sources: []service.SupplyChainNotificationSourceSummary{{EvidenceID: "evidence-seller-1", AccountID: "account-d", SourceType: "system_message", SessionID: "session-seller", MessageID: "message-seller", AuthorID: "author-seller", OccurredAt: occurred.Add(time.Minute), ContentHash: "hash-seller-1", SupportedField: "price", Excerpt: "卖方原话"}},
		},
	}}
	detailController := NewSupplyChainNotificationDetailController(stub)
	ctx, recorder := supplyChainNotificationDetailTestContext(19, 23, "event-1", "55")
	detailController.Read(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.calls != 1 || stub.request.TenantID != 19 || stub.request.ViewerUserID != 23 ||
		stub.request.NotificationID != "event-1" || stub.request.RecipientID != 55 {
		t.Fatalf("authenticated identity was not propagated: %+v", stub.request)
	}
	var envelope struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("invalid response json: %v body=%s", err, recorder.Body.String())
	}
	data := envelope.Data
	if envelope.Code != 0 || data["tenant_id"] != float64(19) || data["event_id"] != "event-1" ||
		data["recipient_id"] != "55" || data["kind"] != service.SupplyChainNotificationFullView {
		t.Fatalf("unexpected detail response: %s", recorder.Body.String())
	}
	if data["event_status"] != "notified" || data["event_view_level"] != "full" || data["template_version"] != float64(1) ||
		data["group_version"] != float64(5) || data["pair_id"] != "pair-1" || data["pair_status"] != "notified" ||
		data["fit_class"] != "fit" || data["qualification_json"] != `{"hard":"pass"}` || data["price_reason"] != "预算内" ||
		data["match_scope_id"] != "scope-1" || data["match_scope_version"] != float64(2) ||
		data["match_exists"] != true || data["match_count"] != float64(1) {
		t.Fatalf("detail metadata is wrong: %s", recorder.Body.String())
	}
	if data["employee_state"] != "contacted" || data["notification_read"] != true {
		t.Fatalf("detail employee state is wrong: %s", recorder.Body.String())
	}
	timeline, ok := data["timeline"].([]any)
	if !ok || len(timeline) != 2 || timeline[0].(map[string]any)["action"] != "claimed" ||
		timeline[1].(map[string]any)["after_state"] != "contacted" || timeline[1].(map[string]any)["occurred_at"] != "2026-12-18T09:01:00Z" {
		t.Fatalf("detail employee timeline is wrong: %s", recorder.Body.String())
	}
	buyer, ok := data["buyer"].(map[string]any)
	if !ok || buyer["customer_id"] != "customer-buyer" || buyer["customer_name"] != "买方甲" ||
		buyer["item_id"] != "item-buyer" || buyer["price"] != "预算8000" || buyer["specification"] != "上海美业" ||
		buyer["item_status"] != "active" || buyer["historical"] != false {
		t.Fatalf("buyer whitelist summary is wrong: %s", recorder.Body.String())
	}
	sources, ok := buyer["sources"].([]any)
	if !ok || len(sources) != 1 {
		t.Fatalf("buyer sources are wrong: %s", recorder.Body.String())
	}
	source := sources[0].(map[string]any)
	if source["evidence_id"] != "evidence-buyer-1" || source["account_id"] != "account-a" ||
		source["source_type"] != "system_message" || source["session_id"] != "session-buyer" ||
		source["message_id"] != "message-buyer" || source["external_event_id"] != "hub:501" || source["author_id"] != "author-buyer" ||
		source["author_name"] != "买方本人" ||
		source["content_hash"] != "hash-buyer-1" || source["supported_field"] != "title" || source["excerpt"] != "买方原话" ||
		source["occurred_at"] != "2026-12-18T09:00:00Z" {
		t.Fatalf("source whitelist fields are wrong: %s", recorder.Body.String())
	}
	seller, ok := data["seller"].(map[string]any)
	if !ok || seller["customer_name"] != "卖方乙" || seller["item_status"] != "paused" || seller["historical"] != true {
		t.Fatalf("seller whitelist summary is wrong: %s", recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, forbidden := range []string{"updated_at", "created_at", "raw", "recipient_member", "group_id", "account_id_author"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("response leaked internal field %q: %s", forbidden, body)
		}
	}
}

func TestSupplyChainNotificationDetailControllerSafeTaskAndUniformDenial(t *testing.T) {
	t.Run("safe task", func(t *testing.T) {
		stub := &supplyChainNotificationDetailServiceStub{view: &service.SupplyChainNotificationView{
			TenantID: 19, EventID: "event-1", RecipientID: "55",
			Kind: service.SupplyChainNotificationSafeTaskView, Task: "有一条新的供需线索待处理",
		}}
		detailController := NewSupplyChainNotificationDetailController(stub)
		ctx, recorder := supplyChainNotificationDetailTestContext(19, 23, "event-1", "55")
		detailController.Read(ctx)
		if recorder.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d body=%s", recorder.Code, recorder.Body.String())
		}
		var envelope struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("invalid response json: %v", err)
		}
		if envelope.Data["kind"] != service.SupplyChainNotificationSafeTaskView || envelope.Data["task"] != "有一条新的供需线索待处理" {
			t.Fatalf("safe task response wrong: %s", recorder.Body.String())
		}
		if _, exists := envelope.Data["buyer"]; exists {
			t.Fatalf("safe task must not include buyer: %s", recorder.Body.String())
		}
		if _, exists := envelope.Data["seller"]; exists {
			t.Fatalf("safe task must not include seller: %s", recorder.Body.String())
		}
		for _, key := range []string{"event_status", "event_view_level", "template_version", "group_version", "pair_id", "pair_status", "fit_class", "qualification_json", "price_reason", "match_scope_id", "match_scope_version", "match_exists", "match_count", "employee_state", "notification_read", "timeline"} {
			if _, exists := envelope.Data[key]; exists {
				t.Fatalf("safe task must not include %s: %s", key, recorder.Body.String())
			}
		}
	})
	t.Run("forbidden maps to uniform not found", func(t *testing.T) {
		stub := &supplyChainNotificationDetailServiceStub{err: service.ErrSupplyChainNotificationDetailForbidden}
		detailController := NewSupplyChainNotificationDetailController(stub)
		ctx, recorder := supplyChainNotificationDetailTestContext(19, 23, "event-1", "55")
		detailController.Read(ctx)
		if recorder.Code != http.StatusNotFound {
			t.Fatalf("expected uniform 404, got %d body=%s", recorder.Code, recorder.Body.String())
		}
	})
	t.Run("unavailable maps to unauthorized", func(t *testing.T) {
		stub := &supplyChainNotificationDetailServiceStub{err: service.ErrSupplyChainNotificationDetailUnavailable}
		detailController := NewSupplyChainNotificationDetailController(stub)
		ctx, recorder := supplyChainNotificationDetailTestContext(19, 23, "event-1", "55")
		detailController.Read(ctx)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d body=%s", recorder.Code, recorder.Body.String())
		}
	})
	t.Run("invalid recipient id", func(t *testing.T) {
		stub := &supplyChainNotificationDetailServiceStub{}
		detailController := NewSupplyChainNotificationDetailController(stub)
		ctx, recorder := supplyChainNotificationDetailTestContext(19, 23, "event-1", "not-a-number")
		detailController.Read(ctx)
		if recorder.Code != http.StatusBadRequest || stub.calls != 0 {
			t.Fatalf("invalid recipient id must reject before service, got %d calls=%d body=%s", recorder.Code, stub.calls, recorder.Body.String())
		}
	})
	t.Run("missing user identity", func(t *testing.T) {
		stub := &supplyChainNotificationDetailServiceStub{err: service.ErrSupplyChainNotificationDetailUnavailable}
		detailController := NewSupplyChainNotificationDetailController(stub)
		ctx, recorder := supplyChainNotificationDetailTestContext(19, 0, "event-1", "55")
		detailController.Read(ctx)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("missing user identity must fail closed, got %d body=%s", recorder.Code, recorder.Body.String())
		}
	})
	t.Run("unexpected error", func(t *testing.T) {
		stub := &supplyChainNotificationDetailServiceStub{err: errors.New("boom")}
		detailController := NewSupplyChainNotificationDetailController(stub)
		ctx, recorder := supplyChainNotificationDetailTestContext(19, 23, "event-1", "55")
		detailController.Read(ctx)
		if recorder.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d body=%s", recorder.Code, recorder.Body.String())
		}
	})
}

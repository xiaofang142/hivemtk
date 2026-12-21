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
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type supplyChainNotificationTemplateServiceStub struct {
	listTenantID  uint
	listActorID   uint
	listKey       string
	listResult    []model.SupplyChainNotificationTemplateRevision
	listErr       error
	createRequest service.SupplyChainNotificationTemplateCreateRequest
	createResult  *model.SupplyChainNotificationTemplateRevision
	createErr     error
	actionErr     error
	previewTenant uint
	previewActor  uint
	previewKey    string
	previewVer    uint
	previewModel  service.SupplyChainNotificationSafeViewModel
	previewResult service.SupplyChainNotificationRenderedNotification
	previewErr    error
}

func (stub *supplyChainNotificationTemplateServiceStub) List(_ context.Context, tenantID uint, actorUserID uint, templateKey string) ([]model.SupplyChainNotificationTemplateRevision, error) {
	stub.listTenantID, stub.listActorID, stub.listKey = tenantID, actorUserID, templateKey
	return stub.listResult, stub.listErr
}

func (stub *supplyChainNotificationTemplateServiceStub) Create(_ context.Context, actorUserID uint, request service.SupplyChainNotificationTemplateCreateRequest) (*model.SupplyChainNotificationTemplateRevision, error) {
	stub.createRequest = request
	stub.listActorID = actorUserID
	return stub.createResult, stub.createErr
}

func (stub *supplyChainNotificationTemplateServiceStub) Publish(context.Context, uint, uint, string, uint, string) (*model.SupplyChainNotificationTemplateRelease, error) {
	return nil, stub.actionErr
}

func (stub *supplyChainNotificationTemplateServiceStub) Rollback(context.Context, uint, uint, string, uint, string) (*model.SupplyChainNotificationTemplateRelease, error) {
	return nil, stub.actionErr
}

func (stub *supplyChainNotificationTemplateServiceStub) Disable(context.Context, uint, uint, string, string) (*model.SupplyChainNotificationTemplateRelease, error) {
	return nil, stub.actionErr
}

func (stub *supplyChainNotificationTemplateServiceStub) Preview(_ context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, viewModel service.SupplyChainNotificationSafeViewModel) (service.SupplyChainNotificationRenderedNotification, error) {
	stub.previewTenant, stub.previewActor, stub.previewKey, stub.previewVer, stub.previewModel = tenantID, actorUserID, templateKey, version, viewModel
	return stub.previewResult, stub.previewErr
}

func supplyChainNotificationTemplateTestContext(method, target, body string, tenantID uint) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	ctx.Request = request.WithContext(tenant.WithTenantID(request.Context(), tenantID))
	ctx.Set("user_id", uint(23))
	return ctx, recorder
}

func TestSupplyChainNotificationTemplateControllerErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
	}{
		{"unauthorized", service.ErrSupplyChainNotificationTemplateUnauthorized, http.StatusUnauthorized},
		{"forbidden", service.ErrSupplyChainNotificationTemplateForbidden, http.StatusForbidden},
		{"invalid request", service.ErrSupplyChainNotificationTemplateInvalidRequest, http.StatusBadRequest},
		{"storage invalid", service.ErrSupplyChainNotificationTemplateStorageInvalid, http.StatusBadRequest},
		{"invalid schema", service.ErrSupplyChainNotificationTemplateInvalidSchema, http.StatusBadRequest},
		{"invalid version", service.ErrSupplyChainNotificationTemplateInvalidVersion, http.StatusBadRequest},
		{"invalid snapshot", service.ErrSupplyChainNotificationTemplateInvalidSnapshot, http.StatusBadRequest},
		{"sensitive variable forbidden", service.ErrSupplyChainNotificationTemplateSensitiveVariableForbidden, http.StatusBadRequest},
		{"unknown channel", service.ErrSupplyChainNotificationTemplateUnknownChannel, http.StatusBadRequest},
		{"variable missing", service.ErrSupplyChainNotificationVariableMissing, http.StatusBadRequest},
		{"variable unauthorized", service.ErrSupplyChainNotificationVariableUnauthorized, http.StatusBadRequest},
		{"variable type mismatch", service.ErrSupplyChainNotificationVariableTypeMismatch, http.StatusBadRequest},
		{"variable too long", service.ErrSupplyChainNotificationVariableTooLong, http.StatusBadRequest},
		{"link invalid", service.ErrSupplyChainNotificationLinkInvalid, http.StatusBadRequest},
		{"body too long", service.ErrSupplyChainNotificationBodyTooLong, http.StatusBadRequest},
		{"token forbidden", service.ErrSupplyChainNotificationTokenForbidden, http.StatusBadRequest},
		{"view model invalid", service.ErrSupplyChainNotificationViewModelInvalid, http.StatusBadRequest},
		{"unknown version", service.ErrSupplyChainNotificationTemplateUnknownVersion, http.StatusNotFound},
		{"storage not found", service.ErrSupplyChainNotificationTemplateStorageNotFound, http.StatusNotFound},
		{"duplicate version", service.ErrSupplyChainNotificationTemplateDuplicateVersion, http.StatusConflict},
		{"storage conflict", service.ErrSupplyChainNotificationTemplateStorageConflict, http.StatusConflict},
		{"disabled", service.ErrSupplyChainNotificationTemplateDisabled, http.StatusConflict},
		{"not published", service.ErrSupplyChainNotificationTemplateNotPublished, http.StatusConflict},
		{"storage unavailable", service.ErrSupplyChainNotificationTemplateStorageUnavailable, http.StatusServiceUnavailable},
		{"unexpected", errors.New("raw-internal-error-marker"), http.StatusInternalServerError},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			ctx, recorder := supplyChainNotificationTemplateTestContext(http.MethodGet, "/supply-chain/notification-templates", "", 17)
			respondSupplyChainNotificationTemplateError(ctx, test.err)
			if recorder.Code != test.status {
				t.Fatalf("expected status %d, got %d body=%s", test.status, recorder.Code, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "raw-internal-error-marker") ||
				strings.Contains(recorder.Body.String(), "supply-chain notification template") {
				t.Fatalf("error response must not leak internal error text: %s", recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainNotificationTemplateControllerListRejectsInvalidKey(t *testing.T) {
	stub := &supplyChainNotificationTemplateServiceStub{listErr: service.ErrSupplyChainNotificationTemplateStorageInvalid}
	controller := NewSupplyChainNotificationTemplateController(stub)
	ctx, recorder := supplyChainNotificationTemplateTestContext(http.MethodGet, "/supply-chain/notification-templates?template_key=", "", 17)
	controller.List(ctx)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("invalid list template key must return 400, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.listKey != "" || stub.listTenantID != 17 || stub.listActorID != 23 {
		t.Fatalf("list identity and key not propagated: tenant=%d actor=%d key=%q", stub.listTenantID, stub.listActorID, stub.listKey)
	}
}

func TestSupplyChainNotificationTemplateControllerCreateBindsSnakeCaseVariablesAndMapsConflict(t *testing.T) {
	stub := &supplyChainNotificationTemplateServiceStub{
		createResult: &model.SupplyChainNotificationTemplateRevision{ID: "rev-1", TenantID: 17, TemplateKey: "wecom", Version: 1, Status: "draft"},
	}
	controller := NewSupplyChainNotificationTemplateController(stub)
	body := `{
		"template_key":"wecom","version":1,"title":"标题",
		"body":"需求 {{ buyer_summary }} 供给 {{ seller_summary }} 详情 {{ detail_url }}",
		"variables":[
			{"name":"buyer_summary","type":"text","required":true,"sensitivity":"internal","min_length":2,"max_length":500},
			{"name":"seller_summary","type":"string","required":true,"sensitivity":"internal","min_length":3,"max_length":600},
			{"name":"detail_url","type":"link","required":true,"sensitivity":"internal","min_length":1,"max_length":256}
		],
		"sensitivity_policy":"safe_task","render_mode":"multipart","reason":"initial"
	}`
	ctx, recorder := supplyChainNotificationTemplateTestContext(http.MethodPost, "/supply-chain/notification-templates", body, 17)
	controller.Create(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("create should succeed, status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	request := stub.createRequest
	if request.TenantID != 17 || request.TemplateKey != "wecom" || request.SensitivityPolicy != "safe_task" ||
		request.RenderMode != "multipart" || len(request.Variables) != 3 || request.Reason != "initial" {
		t.Fatalf("create body not bound correctly: %+v", request)
	}
	if request.Variables[0].Name != "buyer_summary" || request.Variables[0].Type != service.SupplyChainNotificationVariableTypeText ||
		request.Variables[0].MinLength != 2 || request.Variables[0].MaxLength != 500 {
		t.Fatalf("snake_case min_length/max_length were not bound: %+v", request.Variables[0])
	}
	if request.Variables[1].MinLength != 3 || request.Variables[1].MaxLength != 600 || request.Variables[2].MaxLength != 256 {
		t.Fatalf("snake_case lengths for remaining variables were not bound: %+v", request.Variables)
	}
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{"duplicate version", service.ErrSupplyChainNotificationTemplateDuplicateVersion, http.StatusConflict},
		{"concurrent storage conflict", service.ErrSupplyChainNotificationTemplateStorageConflict, http.StatusConflict},
		{"storage unavailable", service.ErrSupplyChainNotificationTemplateStorageUnavailable, http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			stub := &supplyChainNotificationTemplateServiceStub{createErr: test.err}
			controller := NewSupplyChainNotificationTemplateController(stub)
			ctx, recorder := supplyChainNotificationTemplateTestContext(http.MethodPost, "/supply-chain/notification-templates", body, 17)
			controller.Create(ctx)
			if recorder.Code != test.status {
				t.Fatalf("expected status %d, got %d body=%s", test.status, recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestSupplyChainNotificationTemplateControllerCreateReasonMapping(t *testing.T) {
	templateRepository := &supplyChainNotificationTemplateCreateRepositorySpy{}
	adminChecker := &supplyChainNotificationTemplateAdminCheckerStub{}
	controller := NewSupplyChainNotificationTemplateController(
		service.NewSupplyChainNotificationTemplateService(templateRepository, adminChecker),
	)
	missingReasonBody := `{
		"template_key":"in_app","version":1,"title":"标题","body":"正文 {{ buyer_summary }}",
		"variables":[{"name":"buyer_summary","type":"text","required":true,"sensitivity":"internal","min_length":1,"max_length":100}],
		"sensitivity_policy":"safe_task"
	}`
	ctx, recorder := supplyChainNotificationTemplateTestContext(http.MethodPost, "/supply-chain/notification-templates", missingReasonBody, 17)
	controller.Create(ctx)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("create without reason must return 400, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if templateRepository.createCalls != 0 {
		t.Fatalf("create without reason must not reach repository, calls=%d", templateRepository.createCalls)
	}
	validBody := `{
		"template_key":"in_app","version":1,"title":"标题","body":"正文 {{ buyer_summary }}",
		"variables":[{"name":"buyer_summary","type":"text","required":true,"sensitivity":"internal","min_length":1,"max_length":100}],
		"sensitivity_policy":"safe_task","reason":"initial"
	}`
	ctx, recorder = supplyChainNotificationTemplateTestContext(http.MethodPost, "/supply-chain/notification-templates", validBody, 17)
	controller.Create(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("create with reason must return 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}
	if templateRepository.createCalls != 1 || templateRepository.createActorID != 23 ||
		templateRepository.createReason != "initial" || templateRepository.createdTenantID != 17 ||
		templateRepository.createdTemplateKey != "in_app" {
		t.Fatalf("create identity and reason not propagated: calls=%d actor=%d reason=%q tenant=%d key=%q",
			templateRepository.createCalls, templateRepository.createActorID, templateRepository.createReason, templateRepository.createdTenantID, templateRepository.createdTemplateKey)
	}
}

type supplyChainNotificationTemplateCreateRepositorySpy struct {
	repository.SupplyChainNotificationTemplateRepository
	createCalls        int
	createActorID      uint
	createReason       string
	createdTenantID    uint
	createdTemplateKey string
}

func (spy *supplyChainNotificationTemplateCreateRepositorySpy) CreateRevision(_ context.Context, actorUserID uint, revision model.SupplyChainNotificationTemplateRevision, reason string) (*model.SupplyChainNotificationTemplateRevision, error) {
	spy.createCalls++
	spy.createActorID = actorUserID
	spy.createReason = reason
	spy.createdTenantID = revision.TenantID
	spy.createdTemplateKey = revision.TemplateKey
	created := revision
	created.ID = "template-revision-1"
	created.Status = "draft"
	created.CreatedBy = actorUserID
	return &created, nil
}

type supplyChainNotificationTemplateAdminCheckerStub struct {
	repository.SupplyChainConfigRepository
}

func (*supplyChainNotificationTemplateAdminCheckerStub) IsTenantAdmin(context.Context, uint, uint) (bool, error) {
	return true, nil
}

func TestSupplyChainNotificationTemplateControllerPreviewUsesSnakeCaseContract(t *testing.T) {
	stub := &supplyChainNotificationTemplateServiceStub{
		previewResult: service.SupplyChainNotificationRenderedNotification{
			TenantID: 17, Channel: service.SupplyChainNotificationChannelWeCom, TemplateVersion: 3,
			NotificationID: "notice-1", EventID: "event-1", Title: "标题", Body: "正文",
		},
	}
	controller := NewSupplyChainNotificationTemplateController(stub)
	body := `{
		"template_key":"wecom","version":3,"notification_id":"notice-1","event_id":"event-1",
		"fields":[{"name":"detail_url","value":"/supply-chain/notifications/e/r/1","sensitivity":"internal","authorized":true}]
	}`
	ctx, recorder := supplyChainNotificationTemplateTestContext(http.MethodPost, "/supply-chain/notification-templates/preview", body, 17)
	controller.Preview(ctx)
	if recorder.Code != http.StatusOK {
		t.Fatalf("preview should succeed, status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if stub.previewTenant != 17 || stub.previewActor != 23 || stub.previewKey != "wecom" || stub.previewVer != 3 {
		t.Fatalf("preview identity not propagated: %+v", stub)
	}
	if len(stub.previewModel.Fields) != 1 || stub.previewModel.Fields[0].Name != "detail_url" ||
		stub.previewModel.Fields[0].Value != "/supply-chain/notifications/e/r/1" ||
		stub.previewModel.Fields[0].Sensitivity != service.SupplyChainNotificationSensitivityInternal || !stub.previewModel.Fields[0].Authorized {
		t.Fatalf("preview snake_case fields not bound: %+v", stub.previewModel)
	}
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("preview response is not valid json: %v body=%s", err, recorder.Body.String())
	}
	if envelope.Data["tenant_id"] != float64(17) || envelope.Data["channel"] != string(service.SupplyChainNotificationChannelWeCom) ||
		envelope.Data["template_version"] != float64(3) || envelope.Data["notification_id"] != "notice-1" ||
		envelope.Data["event_id"] != "event-1" || envelope.Data["title"] != "标题" || envelope.Data["body"] != "正文" {
		t.Fatalf("preview response must use snake_case DTO tags: %s", recorder.Body.String())
	}
	for _, forbidden := range []string{"TenantID", "TemplateVersion", "NotificationID"} {
		if strings.Contains(recorder.Body.String(), forbidden) {
			t.Fatalf("preview response leaked PascalCase field %q: %s", forbidden, recorder.Body.String())
		}
	}
}

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type supplyChainNotificationTemplateRepositoryStub struct {
	createCalls     int
	createActorID   uint
	createReason    string
	createdRevision model.SupplyChainNotificationTemplateRevision
	createErr       error
	getCalls        int
	revision        *model.SupplyChainNotificationTemplateRevision
	getErr          error
	listErr         error
	publishCalls    int
	publishErr      error
}

func (stub *supplyChainNotificationTemplateRepositoryStub) CreateRevision(_ context.Context, actorUserID uint, revision model.SupplyChainNotificationTemplateRevision, reason string) (*model.SupplyChainNotificationTemplateRevision, error) {
	stub.createCalls++
	stub.createActorID = actorUserID
	stub.createReason = reason
	stub.createdRevision = revision
	if stub.createErr != nil {
		return nil, stub.createErr
	}
	created := revision
	created.ID = "template-revision-1"
	created.Status = "draft"
	return &created, nil
}

func (stub *supplyChainNotificationTemplateRepositoryStub) GetRevision(_ context.Context, tenantID uint, templateKey string, version uint) (*model.SupplyChainNotificationTemplateRevision, error) {
	stub.getCalls++
	if stub.getErr != nil {
		return nil, stub.getErr
	}
	if stub.revision == nil || stub.revision.TenantID != tenantID || stub.revision.TemplateKey != templateKey || stub.revision.Version != version {
		return nil, repository.ErrSupplyChainNotificationTemplateNotFound
	}
	return stub.revision, nil
}

func (stub *supplyChainNotificationTemplateRepositoryStub) ListRevisions(context.Context, uint, string) ([]model.SupplyChainNotificationTemplateRevision, error) {
	if stub.listErr != nil {
		return nil, stub.listErr
	}
	return nil, nil
}

func (stub *supplyChainNotificationTemplateRepositoryStub) PublishRevision(_ context.Context, tenantID uint, actorUserID uint, templateKey string, version uint, reason string) (*model.SupplyChainNotificationTemplateRelease, error) {
	stub.publishCalls++
	if stub.publishErr != nil {
		return nil, stub.publishErr
	}
	return &model.SupplyChainNotificationTemplateRelease{
		ID: "release-1", TenantID: tenantID, TemplateKey: templateKey, Action: "publish",
		ToVersion: version, ActorUserID: actorUserID, Reason: reason,
	}, nil
}

func (stub *supplyChainNotificationTemplateRepositoryStub) RollbackRevision(context.Context, uint, uint, string, uint, string) (*model.SupplyChainNotificationTemplateRelease, error) {
	return nil, nil
}

func (stub *supplyChainNotificationTemplateRepositoryStub) DisableTemplate(context.Context, uint, uint, string, string) (*model.SupplyChainNotificationTemplateRelease, error) {
	return nil, nil
}

func (stub *supplyChainNotificationTemplateRepositoryStub) FindActiveRevision(context.Context, uint, string) (*model.SupplyChainNotificationTemplateRevision, error) {
	return nil, repository.ErrSupplyChainNotificationTemplateNotFound
}

func (stub *supplyChainNotificationTemplateRepositoryStub) ListReleases(context.Context, uint, string) ([]model.SupplyChainNotificationTemplateRelease, error) {
	return nil, nil
}

type supplyChainNotificationTemplateAdminCheckerStub struct {
	repository.SupplyChainConfigRepository
	admin bool
	err   error
}

func (stub *supplyChainNotificationTemplateAdminCheckerStub) IsTenantAdmin(context.Context, uint, uint) (bool, error) {
	return stub.admin, stub.err
}

func newSupplyChainNotificationTemplateServiceForTest(
	templateRepository *supplyChainNotificationTemplateRepositoryStub,
	adminChecker *supplyChainNotificationTemplateAdminCheckerStub,
) SupplyChainNotificationTemplateService {
	if adminChecker == nil {
		adminChecker = &supplyChainNotificationTemplateAdminCheckerStub{admin: true}
	}
	return NewSupplyChainNotificationTemplateService(templateRepository, adminChecker)
}

func supplyChainNotificationTemplateTestContext() context.Context {
	return tenant.WithTenantID(context.Background(), 71)
}

func TestSupplyChainNotificationTemplateServiceCreateValidatesWhitelistTypePolicyAndDryRun(t *testing.T) {
	validRequest := func() SupplyChainNotificationTemplateCreateRequest {
		return SupplyChainNotificationTemplateCreateRequest{
			TenantID: 71, TemplateKey: "wecom", Version: 1,
			Title: "供应链线索待处理",
			Body:  "需求 {{ buyer_summary }}，供给 {{ seller_summary }}，详情 {{ detail_url }}",
			Variables: []SupplyChainNotificationVariableSchema{
				{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
				{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 1000},
				{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 512},
			},
			SensitivityPolicy: "safe_task", Reason: "initial",
		}
	}
	repositoryStub := &supplyChainNotificationTemplateRepositoryStub{}
	service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
	created, err := service.Create(supplyChainNotificationTemplateTestContext(), 9, validRequest())
	if err != nil {
		t.Fatalf("valid whitelisted template create must succeed: %v", err)
	}
	if created == nil || created.ID == "" || repositoryStub.createCalls != 1 {
		t.Fatalf("valid create must persist once: created=%+v calls=%d", created, repositoryStub.createCalls)
	}
	if repositoryStub.createActorID != 9 || repositoryStub.createReason != "initial" {
		t.Fatalf("create must pass actor and reason to repository: actor=%d reason=%q", repositoryStub.createActorID, repositoryStub.createReason)
	}
	if strings.Contains(repositoryStub.createdRevision.VariableSchemaJSON, `"MinLength"`) ||
		!strings.Contains(repositoryStub.createdRevision.VariableSchemaJSON, `"min_length":1`) ||
		!strings.Contains(repositoryStub.createdRevision.VariableSchemaJSON, `"max_length":1000`) {
		t.Fatalf("stored variable schema must use snake_case tags: %s", repositoryStub.createdRevision.VariableSchemaJSON)
	}
	var storedVariables []SupplyChainNotificationVariableSchema
	if err := json.Unmarshal([]byte(repositoryStub.createdRevision.VariableSchemaJSON), &storedVariables); err != nil {
		t.Fatal(err)
	}
	if len(storedVariables) != 3 || storedVariables[0].MinLength != 1 || storedVariables[0].MaxLength != 1000 ||
		storedVariables[0].Type != SupplyChainNotificationVariableTypeText || storedVariables[2].Type != SupplyChainNotificationVariableTypeLink {
		t.Fatalf("stored variable schema round-trip mismatch: %+v", storedVariables)
	}
	rejectCases := []struct {
		name   string
		mutate func(*SupplyChainNotificationTemplateCreateRequest)
	}{
		{
			name: "unknown variable name",
			mutate: func(request *SupplyChainNotificationTemplateCreateRequest) {
				request.Body = "账号 {{ account_name }}"
				request.Variables = []SupplyChainNotificationVariableSchema{
					{Name: "account_name", Type: SupplyChainNotificationVariableTypeString, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 32},
				}
			},
		},
		{
			name: "detail url wrong type",
			mutate: func(request *SupplyChainNotificationTemplateCreateRequest) {
				request.Body = "详情 {{ detail_url }}"
				request.Variables = []SupplyChainNotificationVariableSchema{
					{Name: "detail_url", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
				}
			},
		},
		{
			name: "buyer summary wrong type",
			mutate: func(request *SupplyChainNotificationTemplateCreateRequest) {
				request.Body = "需求 {{ buyer_summary }}"
				request.Variables = []SupplyChainNotificationVariableSchema{
					{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
				}
			},
		},
		{
			name: "seller summary integer type",
			mutate: func(request *SupplyChainNotificationTemplateCreateRequest) {
				request.Body = "供给 {{ seller_summary }}"
				request.Variables = []SupplyChainNotificationVariableSchema{
					{Name: "seller_summary", Type: SupplyChainNotificationVariableTypeInteger, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
				}
			},
		},
		{
			name: "unsafe sensitivity policy",
			mutate: func(request *SupplyChainNotificationTemplateCreateRequest) {
				request.SensitivityPolicy = "internal"
			},
		},
		{
			name: "dry run body exceeds channel limit",
			mutate: func(request *SupplyChainNotificationTemplateCreateRequest) {
				request.TemplateKey = "feishu"
				request.Body = strings.Repeat("长", 1001) + "{{ detail_url }}"
				request.Variables = []SupplyChainNotificationVariableSchema{
					{Name: "detail_url", Type: SupplyChainNotificationVariableTypeLink, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 256},
				}
			},
		},
	}
	for _, test := range rejectCases {
		t.Run(test.name, func(t *testing.T) {
			request := validRequest()
			test.mutate(&request)
			repositoryStub := &supplyChainNotificationTemplateRepositoryStub{}
			service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
			_, err := service.Create(supplyChainNotificationTemplateTestContext(), 9, request)
			if err == nil {
				t.Fatal("invalid template create must be rejected")
			}
			if !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) && !errors.Is(err, ErrSupplyChainNotificationBodyTooLong) {
				t.Fatalf("invalid template create must return parameter validation error, got %v", err)
			}
			if repositoryStub.createCalls != 0 {
				t.Fatalf("invalid template must not reach repository, calls=%d", repositoryStub.createCalls)
			}
		})
	}
}

func TestSupplyChainNotificationTemplateServiceCreateRequiresValidReason(t *testing.T) {
	validRequest := func() SupplyChainNotificationTemplateCreateRequest {
		return SupplyChainNotificationTemplateCreateRequest{
			TenantID: 71, TemplateKey: "in_app", Version: 1, Title: "供应链线索待处理",
			Body: "正文 {{ buyer_summary }}",
			Variables: []SupplyChainNotificationVariableSchema{
				{Name: "buyer_summary", Type: SupplyChainNotificationVariableTypeText, Required: true, Sensitivity: SupplyChainNotificationSensitivityInternal, MinLength: 1, MaxLength: 100},
			},
			SensitivityPolicy: "safe_task", Reason: "initial",
		}
	}
	for _, test := range []struct {
		name   string
		reason string
	}{
		{name: "missing reason", reason: ""},
		{name: "blank reason", reason: "   "},
		{name: "whitespace only reason", reason: " \t\n "},
		{name: "reason over 500 bytes", reason: strings.Repeat("a", 501)},
		{name: "multibyte reason over 500 bytes", reason: strings.Repeat("长", 167)},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := validRequest()
			request.Reason = test.reason
			repositoryStub := &supplyChainNotificationTemplateRepositoryStub{}
			service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
			_, err := service.Create(supplyChainNotificationTemplateTestContext(), 9, request)
			if !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidRequest) {
				t.Fatalf("invalid create reason must return invalid request, got %v", err)
			}
			if repositoryStub.createCalls != 0 {
				t.Fatalf("invalid create reason must not reach repository, calls=%d", repositoryStub.createCalls)
			}
		})
	}
	request := validRequest()
	request.Reason = "  approved draft  "
	repositoryStub := &supplyChainNotificationTemplateRepositoryStub{}
	service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
	created, err := service.Create(supplyChainNotificationTemplateTestContext(), 9, request)
	if err != nil {
		t.Fatalf("valid create reason must succeed: %v", err)
	}
	if created == nil || created.ID == "" || repositoryStub.createCalls != 1 {
		t.Fatalf("valid create must persist once: created=%+v calls=%d", created, repositoryStub.createCalls)
	}
	if repositoryStub.createActorID != 9 || repositoryStub.createReason != "approved draft" {
		t.Fatalf("create must pass trimmed actor and reason to repository: actor=%d reason=%q", repositoryStub.createActorID, repositoryStub.createReason)
	}
}

func TestSupplyChainNotificationTemplateServicePublishRevalidatesStoredSchema(t *testing.T) {
	validRevision := func() *model.SupplyChainNotificationTemplateRevision {
		return &model.SupplyChainNotificationTemplateRevision{
			ID: "template-revision-1", TenantID: 71, TemplateKey: "wecom", Version: 2,
			Title: "供应链线索待处理",
			Body:  "需求 {{ buyer_summary }}，供给 {{ seller_summary }}，详情 {{ detail_url }}",
			VariableSchemaJSON: `[{"Name":"buyer_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":1000},` +
				`{"Name":"seller_summary","Type":"text","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":1000},` +
				`{"Name":"detail_url","Type":"link","Required":true,"Sensitivity":"internal","MinLength":1,"MaxLength":512}]`,
			SensitivityPolicy: "safe_task", Status: "draft",
		}
	}
	repositoryStub := &supplyChainNotificationTemplateRepositoryStub{revision: validRevision()}
	service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
	release, err := service.Publish(supplyChainNotificationTemplateTestContext(), 71, 9, "wecom", 2, "publish validated")
	if err != nil {
		t.Fatalf("publish of valid stored PascalCase schema must succeed: %v", err)
	}
	if release == nil || release.Action != "publish" || release.ToVersion != 2 || repositoryStub.publishCalls != 1 || repositoryStub.getCalls != 1 {
		t.Fatalf("unexpected publish result: release=%+v getCalls=%d publishCalls=%d", release, repositoryStub.getCalls, repositoryStub.publishCalls)
	}
	rejectCases := []struct {
		name   string
		mutate func(*model.SupplyChainNotificationTemplateRevision)
	}{
		{
			name: "unknown variable in historical schema",
			mutate: func(revision *model.SupplyChainNotificationTemplateRevision) {
				revision.Body = "账号 {{ account_name }}"
				revision.VariableSchemaJSON = `[{"name":"account_name","type":"string","required":true,"sensitivity":"internal","min_length":1,"max_length":32}]`
			},
		},
		{
			name: "detail url with text type",
			mutate: func(revision *model.SupplyChainNotificationTemplateRevision) {
				revision.Body = "详情 {{ detail_url }}"
				revision.VariableSchemaJSON = `[{"name":"detail_url","type":"text","required":true,"sensitivity":"internal","min_length":1,"max_length":256}]`
			},
		},
		{
			name: "buyer summary with link type",
			mutate: func(revision *model.SupplyChainNotificationTemplateRevision) {
				revision.Body = "需求 {{ buyer_summary }}"
				revision.VariableSchemaJSON = `[{"name":"buyer_summary","type":"link","required":true,"sensitivity":"internal","min_length":1,"max_length":256}]`
			},
		},
		{
			name: "non safe task sensitivity policy",
			mutate: func(revision *model.SupplyChainNotificationTemplateRevision) {
				revision.SensitivityPolicy = "internal"
			},
		},
		{
			name: "malformed variable schema json",
			mutate: func(revision *model.SupplyChainNotificationTemplateRevision) {
				revision.VariableSchemaJSON = `[{`
			},
		},
	}
	for _, test := range rejectCases {
		t.Run(test.name, func(t *testing.T) {
			revision := validRevision()
			test.mutate(revision)
			repositoryStub := &supplyChainNotificationTemplateRepositoryStub{revision: revision}
			service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
			_, err := service.Publish(supplyChainNotificationTemplateTestContext(), 71, 9, "wecom", 2, "publish invalid")
			if !errors.Is(err, ErrSupplyChainNotificationTemplateInvalidSchema) {
				t.Fatalf("bad stored schema publish must fail with invalid schema, got %v", err)
			}
			if repositoryStub.publishCalls != 0 {
				t.Fatalf("bad stored schema must not reach publish repository, calls=%d", repositoryStub.publishCalls)
			}
		})
	}
	missingRepository := &supplyChainNotificationTemplateRepositoryStub{getErr: repository.ErrSupplyChainNotificationTemplateNotFound}
	missingService := newSupplyChainNotificationTemplateServiceForTest(missingRepository, nil)
	if _, err := missingService.Publish(supplyChainNotificationTemplateTestContext(), 71, 9, "wecom", 2, "missing"); !errors.Is(err, ErrSupplyChainNotificationTemplateStorageNotFound) {
		t.Fatalf("missing stored revision must map to storage not found, got %v", err)
	}
}

func TestSupplyChainNotificationTemplateServiceListMapsInvalidRepositoryKey(t *testing.T) {
	repositoryStub := &supplyChainNotificationTemplateRepositoryStub{listErr: repository.ErrSupplyChainNotificationTemplateInvalid}
	service := newSupplyChainNotificationTemplateServiceForTest(repositoryStub, nil)
	if _, err := service.List(supplyChainNotificationTemplateTestContext(), 71, 9, ""); !errors.Is(err, ErrSupplyChainNotificationTemplateStorageInvalid) {
		t.Fatalf("invalid list template key must map to storage invalid, got %v", err)
	}
}

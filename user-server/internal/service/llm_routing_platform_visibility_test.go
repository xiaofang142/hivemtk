package service

import (
	"context"
	"errors"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/pkg/tenant"
)

func platformVisibilityDispatcher() *llm.Dispatcher {
	d := llm.NewDispatcher(llm.NewLLMService())
	d.AddProvider(llm.ProviderConfig{Name: "own-a", DisplayName: "Own A", BaseURL: "https://own.example.com/v1", Model: "same-model", Enabled: true, TenantID: 901})
	d.AddProvider(llm.ProviderConfig{Name: "private-b", DisplayName: "Private B", BaseURL: "https://private.example.com/v1", Model: "same-model", Enabled: true, TenantID: 902})
	d.AddProvider(llm.ProviderConfig{Name: "platform-shared", DisplayName: "Platform Shared", Model: "platform-model", Source: "platform", Enabled: true, TenantID: tenant.DefaultTenantID})
	d.AddProvider(llm.ProviderConfig{Name: "tenant-default-self", DisplayName: "Default Self", BaseURL: "https://default.example.com/v1", Model: "default-model", Enabled: true, TenantID: tenant.DefaultTenantID})
	return d
}

func TestLLMRouting_ListModelsIncludesVisiblePlatformProviders(t *testing.T) {
	setMultiTenantForTest(t)
	d := platformVisibilityDispatcher()
	svcA := NewLLMRoutingService(d, &fakeProviderLookup{names: []string{"own-a"}})
	gotA := svcA.ListModels(tenant.WithTenantID(context.Background(), 901))
	assertModelNames(t, gotA, "own-a", "platform-shared")
	for _, m := range gotA {
		if m.Name == "private-b" || m.Name == "tenant-default-self" {
			t.Fatalf("unexpected provider leaked: %v", namesOfModels(gotA))
		}
	}

	svcEmpty := NewLLMRoutingService(d, &fakeProviderLookup{names: []string{}})
	gotEmpty := svcEmpty.ListModels(tenant.WithTenantID(context.Background(), 903))
	assertModelNames(t, gotEmpty, "platform-shared")
}

func TestLLMRouting_ListModelsPlatformFailClosedOnLookupFailure(t *testing.T) {
	setMultiTenantForTest(t)
	d := platformVisibilityDispatcher()
	for name, lookup := range map[string]*fakeProviderLookup{
		"lookup-error": {err: errors.New("db down")},
		"nil-lookup":   nil,
	} {
		var svc *LLMRoutingService
		if lookup == nil {
			svc = NewLLMRoutingService(d, nil)
		} else {
			svc = NewLLMRoutingService(d, lookup)
		}
		got := svc.ListModels(tenant.WithTenantID(context.Background(), 901))
		if len(got) != 0 {
			t.Fatalf("%s: expected fail-closed empty list, got %v", name, namesOfModels(got))
		}
	}
}

func TestLLMRouting_SharedPlatformProviderNotManageableByOtherTenant(t *testing.T) {
	setMultiTenantForTest(t)
	d := platformVisibilityDispatcher()
	svc := NewLLMRoutingService(d, &fakeProviderLookup{names: []string{"own-a"}})
	ctx := tenant.WithTenantID(context.Background(), 901)
	if err := svc.UpdateModel(ctx, "platform-shared", LLMProviderInfo{Enabled: false}); !errors.Is(err, ErrLLMProviderForbidden) {
		t.Fatalf("shared platform provider update should be forbidden, got %v", err)
	}
	if err := svc.DeleteModel(ctx, "platform-shared"); !errors.Is(err, ErrLLMProviderForbidden) {
		t.Fatalf("shared platform provider delete should be forbidden, got %v", err)
	}
	if _, err := svc.TestModel(ctx, TestModelRequest{Provider: "platform-shared", Prompt: "hi"}); !errors.Is(err, ErrLLMProviderForbidden) {
		t.Fatalf("shared platform provider test should be forbidden, got %v", err)
	}
}

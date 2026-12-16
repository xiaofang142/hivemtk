package service

import (
	"context"
	"hivemtk-user/internal/aiagent/llm"
	rag_core "hivemtk-user/internal/aiagent/rag/core"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"testing"
)

func TestAnswerFromReferences_UsesReferencedProviderConfig(t *testing.T) {
	dispatcher := llm.GetGlobalDispatcher()
	providerName := "test-rag-provider-ref"
	dispatcher.AddProvider(llm.ProviderConfig{
		Name:    providerName,
		APIKey:  "provider-secret",
		BaseURL: "https://provider.example.com/v1",
		APIType: "openai",
		Model:   "provider-model",
		Enabled: true,
	})
	defer dispatcher.RemoveProvider(providerName)

	stub := &stubRAGQuery{answer: "ok"}
	svc := &RagConfigService{ragService: stub}
	product := &model.RagProduct{
		ID:                "prod-ref",
		Temperature:       0.4,
		MaxTokens:         512,
		ResponseFormat:    "text",
		LLMProviderConfig: model.LLMProviderConfig{ProviderRef: providerName, Model: "legacy-model"},
	}

	got := svc.answerFromReferences(context.Background(), product, product.ID, "q", []rag_core.Chunk{{Content: "chunk"}}, nil)
	if got != "ok" || stub.calls != 1 {
		t.Fatalf("answer=%q calls=%d", got, stub.calls)
	}
	if stub.llmCfg == nil {
		t.Fatal("llm config not forwarded")
	}
	if stub.llmCfg.APIKey != "provider-secret" || stub.llmCfg.BaseURL != "https://provider.example.com/v1" || stub.llmCfg.Model != "provider-model" || stub.llmCfg.APIType != "openai" {
		t.Fatalf("unexpected provider config: %+v", stub.llmCfg)
	}
	if stub.llmCfg.Temperature != 0.4 || stub.llmCfg.MaxTokens != 512 || stub.llmCfg.ResponseFormat != "text" {
		t.Fatalf("sampling fields not preserved: %+v", stub.llmCfg)
	}
}

func TestAnswerFromReferences_ReferencedProviderUnavailableFallbacks(t *testing.T) {
	stub := &stubRAGQuery{answer: "should-not-call"}
	svc := &RagConfigService{ragService: stub}
	product := &model.RagProduct{
		ID:                "prod-missing",
		LLMProviderConfig: model.LLMProviderConfig{ProviderRef: "missing-provider-ref"},
	}
	if !svc.llmServiceConfigured(product) {
		t.Fatal("provider ref must count as configured")
	}
	if got := svc.answerFromReferences(context.Background(), product, product.ID, "q", []rag_core.Chunk{{Content: "chunk"}}, nil); got != "" {
		t.Fatalf("answer=%q want empty", got)
	}
	if stub.calls != 0 {
		t.Fatalf("calls=%d want 0", stub.calls)
	}
}

func TestAnswerFromReferences_RejectsProviderOutsideTenant(t *testing.T) {
	providerName := "test-other-tenant-provider-ref"
	dispatcher := llm.GetGlobalDispatcher()
	dispatcher.AddProvider(llm.ProviderConfig{
		Name:     providerName,
		APIKey:   "other-secret",
		BaseURL:  "https://provider.example.com/v1",
		APIType:  "openai",
		Model:    "provider-model",
		Enabled:  true,
		TenantID: 99,
	})
	defer dispatcher.RemoveProvider(providerName)
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	defer tenant.SetMode(previousMode)

	stub := &stubRAGQuery{answer: "should-not-call"}
	svc := &RagConfigService{ragService: stub}
	product := &model.RagProduct{
		ID:                "prod-other-tenant",
		TenantID:          7,
		LLMProviderConfig: model.LLMProviderConfig{ProviderRef: providerName},
	}
	if got := svc.answerFromReferences(context.Background(), product, product.ID, "q", nil, nil); got != "" {
		t.Fatalf("answer=%q want empty", got)
	}
	if stub.calls != 0 {
		t.Fatalf("calls=%d want 0", stub.calls)
	}
}

func TestValidateTenantProviderBaseURLs_SkipsReferencedProviders(t *testing.T) {
	product := &model.RagProduct{
		LLMProviderConfig:       model.LLMProviderConfig{ProviderRef: "custom-provider", BaseURL: "http://127.0.0.1:9000/v1"},
		EmbeddingProviderConfig: model.EmbeddingProviderConfig{ProviderRef: model.RagProviderRefTenant, BaseURL: "http://127.0.0.1:9001/v1"},
		RerankProviderConfig:    model.RerankProviderConfig{ProviderRef: model.RagProviderRefTenant, BaseURL: "http://127.0.0.1:9002/v1"},
	}
	if err := validateTenantProviderBaseURLs(product); err != nil {
		t.Fatalf("referenced providers must ignore legacy base urls: %v", err)
	}
	product.EmbeddingProviderConfig.ProviderRef = ""
	if err := validateTenantProviderBaseURLs(product); err == nil {
		t.Fatal("legacy embedding base url must still be validated")
	}
}

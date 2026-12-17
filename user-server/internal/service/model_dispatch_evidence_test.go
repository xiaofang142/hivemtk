package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestModelDispatchEvidence_PersistsRequestAttemptAndRouteAuthorization(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	service := NewModelDispatchOutcomeService(repository.NewModelDispatchOutcomeRepositoryWithDB(database))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if strings.Contains(request.URL.Path, "/first/") {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"synthetic-private-output"},"finish_reason":"length"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(server.Close)
	dispatcher := llm.NewDispatcher(llm.NewLLMService())
	for _, provider := range dispatcher.GetProviderList() {
		dispatcher.RemoveProvider(provider.Name)
	}
	for _, candidate := range []struct{ name, model string }{{"first", "target"}, {"backup", "other"}} {
		dispatcher.AddProvider(llm.ProviderConfig{Name: candidate.name, Model: candidate.model, Enabled: true, APIKey: "synthetic-secret",
			BaseURL: server.URL + "/" + candidate.name, AllowPrivateBaseURL: true})
	}
	dispatcher.SetRoute(llm.ScenarioRoute{Scenario: llm.ScenarioLowCost, Provider: "first", Fallbacks: []string{"backup"}, Version: 19})
	meta := ModelDispatchMeta{AccountID: 21, AgentID: 42, Module: "profile", TaskID: "task-fixture", Stage: "judge", RequestID: "evidence-fixture", PolicyVersion: 8,
		AllowedFallbacks: map[string]uint64{"other": 8}}
	request := llm.DispatchRequest{Scenario: llm.ScenarioLowCost, Model: "target", Prompt: "synthetic-private-prompt", StrictOutput: true}
	validate := func(*llm.DispatchResult) error { return nil }
	if _, err := service.Dispatch(ctx, meta, request, dispatcher.Dispatch, validate); err != nil {
		t.Fatal(err)
	}
	var outcome model.ModelDispatchOutcome
	if err := database.WithContext(ctx).Where("tenant_id = ? AND request_id = ?", 7, meta.RequestID).Take(&outcome).Error; err != nil {
		t.Fatal(err)
	}
	var evidence llm.ModelDispatchEvidence
	if err := json.Unmarshal([]byte(outcome.EvidenceJSON), &evidence); err != nil {
		t.Fatal(err)
	}
	if !outcome.Effective || outcome.RequestedSuccess || outcome.AttemptCount != 2 || evidence.RequestID != meta.RequestID || len(evidence.Attempts) != 2 || len(evidence.Selections) != 1 {
		t.Fatalf("有效fallback与请求证据需同事务保存，实际 %+v %+v", outcome, evidence)
	}
	selection := evidence.Selections[0]
	if selection.Route.Version != 19 || selection.PolicyVersion != 8 || selection.FallbackSource != "versioned_policy" || len(selection.AuthorizationHash) != 64 || len(selection.AllowedModels) != 1 || selection.AllowedModels[0] != "other" {
		t.Fatalf("应冻结版本化授权与实际路由，实际 %+v", selection)
	}
	var attempts []model.ModelDispatchAttempt
	if err := database.WithContext(ctx).Where("tenant_id = ? AND request_id = ?", 7, meta.RequestID).Order("sequence").Find(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	for index, recorded := range evidence.Attempts {
		if recorded.Sequence != attempts[index].Sequence || recorded.Provider != attempts[index].Provider || recorded.Model != attempts[index].Model || recorded.SelectionSequence != selection.Sequence {
			t.Fatalf("JSON与attempt表序号必须精确相联，实际 %+v %+v", recorded, attempts[index])
		}
	}
	if evidence.Attempts[0].Failure.Category != "output_truncated" || evidence.Attempts[1].Failure.Category != "" || !evidence.Attempts[1].FallbackPermitted || evidence.Failure.Category != "" {
		t.Fatalf("首失败不得被fallback成功抹去，实际 %+v", evidence)
	}
	for _, private := range []string{"synthetic-private", "synthetic-secret", server.URL} {
		if strings.Contains(outcome.EvidenceJSON, private) {
			t.Fatalf("持久证据不得包含 %q", private)
		}
	}
	meta.RequestID, meta.AllowedFallbacks = "wrong-policy-fixture", map[string]uint64{"other": 7}
	if _, err := service.Dispatch(ctx, meta, request, dispatcher.Dispatch, validate); err == nil {
		t.Fatal("版本不一致不得授权fallback")
	}
}

func TestModelDispatchEvidence_BusinessValidationIsNotProviderFailure(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.ModelDispatchOutcome{}, &model.ModelDispatchAttempt{})
	ctx := tenant.WithTenantID(t.Context(), 7)
	service := NewModelDispatchOutcomeService(repository.NewModelDispatchOutcomeRepositoryWithDB(database))
	meta := ModelDispatchMeta{AccountID: 21, AgentID: 42, Module: "profile", TaskID: "task-fixture", Stage: "judge", RequestID: "business-fixture"}
	_, err := service.Dispatch(ctx, meta, llm.DispatchRequest{Model: "target"}, func(_ context.Context, request llm.DispatchRequest) (*llm.DispatchResult, error) {
		request.Trace.Attempts = append(request.Trace.Attempts, llm.ModelAttempt{Provider: "fixture", Model: "target"})
		return &llm.DispatchResult{Provider: "fixture", Model: "target", Content: "ok", FinishReason: "stop"}, nil
	}, func(*llm.DispatchResult) error { return errors.New("synthetic-private-validator") })
	if err == nil || strings.Contains(err.Error(), "synthetic-private") {
		t.Fatalf("业务校验错误不得透出原文，实际 %v", err)
	}
	var outcome model.ModelDispatchOutcome
	if err := database.WithContext(ctx).Where("tenant_id = ? AND request_id = ?", 7, meta.RequestID).Take(&outcome).Error; err != nil {
		t.Fatal(err)
	}
	var evidence llm.ModelDispatchEvidence
	if err := json.Unmarshal([]byte(outcome.EvidenceJSON), &evidence); err != nil {
		t.Fatal(err)
	}
	if outcome.Effective || outcome.Failure != "invalid_response" || evidence.Failure.Source != "local_business_validator" || evidence.Attempts[0].Failure.Stage != "business_validation" {
		t.Fatalf("本地业务校验不能归咎模型，实际 %+v %+v", outcome, evidence)
	}
}

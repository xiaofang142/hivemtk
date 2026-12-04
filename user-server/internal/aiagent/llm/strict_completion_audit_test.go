package llm

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestStrictTruncatedFlashCompletionRecordsFailure(t *testing.T) {
	database := testutil.NewTestDB(t, &model.LLMRoutingLog{})
	previousAuditDB := getAuditDB()
	setAuditDB(database)
	t.Cleanup(func() { setAuditDB(previousAuditDB) })
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		if _, ok := request["thinking"]; ok {
			t.Error("strict validation alone must not change thinking mode")
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"","reasoning_content":"` + strings.Repeat("x", 8189) + `"}}],"usage":{"prompt_tokens":32,"completion_tokens":2048,"total_tokens":2080}}`))
	}))
	t.Cleanup(upstream.Close)
	dispatcher := newDispatcherBase(NewLLMService())
	provider := ProviderConfig{Name: "strict-flash-audit", Model: "deepseek-flash", APIType: "openai", BaseURL: upstream.URL, Enabled: true, AllowPrivateBaseURL: true}
	dispatcher.AddProvider(provider)
	dispatcher.SetRoute(ScenarioRoute{Scenario: ScenarioLongSummary, Provider: provider.Name})
	ctx := tenant.WithTenantID(t.Context(), 1)
	_, err := dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLongSummary, Prompt: "synthetic json", StrictOutput: true, JSONMode: true})
	if !errors.Is(err, ErrLLMOutputTruncated) {
		t.Fatalf("expected truncation, got %v", err)
	}
	var records []model.LLMRoutingLog
	if err := database.WithContext(ctx).Where("provider = ?", provider.Name).Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Success || !strings.Contains(records[0].ErrorMsg, "finish_reason=length") {
		t.Fatal("expected one failed routing record with the truncation reason")
	}
}

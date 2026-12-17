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
	trace := &ModelDispatchTrace{}
	_, err := dispatcher.Dispatch(ctx, DispatchRequest{Scenario: ScenarioLongSummary, Prompt: "synthetic json", StrictOutput: true, JSONMode: true, Trace: trace})
	expected := ModelFailureEvidence{Category: "output_truncated", Source: "response_metadata", Stage: "output_completeness"}
	var classified *modelDispatchError
	if !errors.Is(err, ErrLLMOutputTruncated) || !errors.Is(err, ErrLLMOutputInvalid) || !errors.As(err, &classified) || DispatchFailureEvidence(err) != expected || ModelDispatchFailure(err) != "invalid_response" {
		t.Fatalf("长度截断必须保留两个 sentinel 及元数据阶段，实际 %v %+v", err, DispatchFailureEvidence(err))
	}
	if len(trace.Attempts) != 1 || trace.Attempts[0].Failure != "invalid_response" || trace.Attempts[0].FailureEvidence != expected {
		t.Fatalf("失败尝试必须精确记录截断事实，实际 %+v", trace.Attempts)
	}
	var records []model.LLMRoutingLog
	if err := database.WithContext(ctx).Where("provider = ?", provider.Name).Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 {
		t.Fatalf("应保存恰好一条失败路由记录，实际 %+v", records)
	}
	if records[0].Success || records[0].Model != provider.Model || records[0].ErrorClass != "unknown" || records[0].ErrorMsg != "llm dispatch failed: output_truncated" || records[0].ErrorMsg != err.Error() {
		t.Fatalf("审计必须保存固定截断类别并保留既有未知汇总类，实际 %+v", records[0])
	}
	if strings.Contains(records[0].ErrorMsg, strings.Repeat("x", 16)) || strings.Contains(err.Error(), "synthetic json") {
		t.Fatal("审计与公开错误不得包含推理原文或提示词")
	}
}

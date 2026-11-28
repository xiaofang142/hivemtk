package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestCallProviderForTestFillsLegacyExecutionScenario 回归管理后台「测试模型连通性」：
// TestModel 构造的 DispatchRequest 只带业务场景（low_cost），没有 ExecutionScenarioID；
// 旧 CallProviderForTest 绕过 Dispatch 的 fillLegacyExecutionScenario，导致每次都报
// "执行场景非法：invalid execution scenario \"\""，任何 provider 都测不通。
func TestCallProviderForTestFillsLegacyExecutionScenario(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer srv.Close()

	d, p := newRetryDispatcher(t, srv.URL)
	result, err := d.CallProviderForTest(context.Background(), p, DispatchRequest{
		Scenario: ScenarioLowCost,
		Prompt:   "Reply with exactly: OK",
	}, &ScenarioRoute{Scenario: ScenarioLowCost, Provider: p.Name, MaxLatency: 20000})
	if err != nil {
		t.Fatalf("CallProviderForTest should fill legacy execution scenario, got %v", err)
	}
	if result == nil || result.Content != "OK" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

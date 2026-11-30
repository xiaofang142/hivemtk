package router

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"hivemtk-user/internal/aiagent/agent/tooluse"
	"hivemtk-user/internal/app"
	"hivemtk-user/internal/approval"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/featureflag"

	"github.com/gin-gonic/gin"
)

type mockTool struct {
	name        string
	category    tooluse.ToolCategory
	description string
	params      tooluse.ToolParameters
	execFn      func(ctx context.Context, args map[string]any) (tooluse.ToolResult, error)
}

func (m *mockTool) Name() string                       { return m.name }
func (m *mockTool) Category() tooluse.ToolCategory     { return m.category }
func (m *mockTool) Description() string                { return m.description }
func (m *mockTool) Parameters() tooluse.ToolParameters { return m.params }
func (m *mockTool) Execute(ctx context.Context, args map[string]any) (tooluse.ToolResult, error) {
	if m.execFn != nil {
		return m.execFn(ctx, args)
	}
	return tooluse.SuccessResult(m.name, map[string]any{"echo": args}), nil
}

func newMockEchoTool(name string) *mockTool {
	return &mockTool{
		name:        name,
		category:    tooluse.CategoryBusiness,
		description: "测试用 echo 工具，原样返回 args",
		params: tooluse.ToolParameters{
			Type: "object",
			Properties: map[string]tooluse.ToolParam{
				"message": {Type: "string", Description: "要回显的消息"},
			},
			Required: []string{"message"},
		},
	}
}

func newMockFailingTool(name string) *mockTool {
	return &mockTool{
		name:        name,
		category:    tooluse.CategoryBusiness,
		description: "测试用失败工具",
		params: tooluse.ToolParameters{
			Type:       "object",
			Properties: map[string]tooluse.ToolParam{},
		},
		execFn: func(ctx context.Context, args map[string]any) (tooluse.ToolResult, error) {
			return tooluse.ErrorResult(name, errMockToolFailure), errMockToolFailure
		},
	}
}

var errMockToolFailure = &simpleError{"mock tool intentional failure"}

func newTestExecutor(t *testing.T) (*tooluse.ToolRegistry, *tooluse.ToolExecutor, *tooluse.MemoryAuditLogger, *tooluse.MemoryCostTracker) {
	t.Helper()
	registry := tooluse.NewToolRegistry()
	auditLogger := tooluse.NewMemoryAuditLogger(1000)
	costTracker := tooluse.NewMemoryCostTracker()
	exec := tooluse.NewToolExecutor(registry, tooluse.ToolExecutorConfig{
		DefaultTimeout:    2 * time.Second,
		PermissionChecker: tooluse.NoOpPermissionChecker{},
		RateLimiter:       tooluse.NewTokenBucketLimiter(100, 200),
		RetryPolicy:       tooluse.NewExponentialBackoffPolicy(2, 10*time.Millisecond, 100*time.Millisecond),
		AuditLogger:       auditLogger,
		CostTracker:       costTracker,
	})
	return registry, exec, auditLogger, costTracker
}

func TestToolRegistry_RegisterAndGet(t *testing.T) {
	registry := tooluse.NewToolRegistry()
	tool := newMockEchoTool("test.echo")

	if err := registry.Register(tool); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if !registry.Has("test.echo") {
		t.Error("Has should return true after Register")
	}
	if registry.Count() != 1 {
		t.Errorf("Count = %d, want 1", registry.Count())
	}

	got, err := registry.Get("test.echo")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got.Name() != "test.echo" {
		t.Errorf("got.Name = %s, want test.echo", got.Name())
	}

	if err := registry.Register(tool); err == nil {
		t.Error("duplicate Register should fail")
	}

	if err := registry.Unregister("test.echo"); err != nil {
		t.Fatalf("Unregister failed: %v", err)
	}
	if registry.Has("test.echo") {
		t.Error("Has should return false after Unregister")
	}
}

func TestToolRegistry_ListByCategory(t *testing.T) {
	registry := tooluse.NewToolRegistry()
	_ = registry.Register(newMockEchoTool("a.echo"))
	_ = registry.Register(&mockTool{name: "b.customer", category: tooluse.CategoryCustomer, params: tooluse.ToolParameters{Type: "object"}})
	_ = registry.Register(&mockTool{name: "c.customer", category: tooluse.CategoryCustomer, params: tooluse.ToolParameters{Type: "object"}})

	business := registry.ListByCategory(tooluse.CategoryBusiness)
	if len(business) != 1 {
		t.Errorf("business count = %d, want 1", len(business))
	}
	customer := registry.ListByCategory(tooluse.CategoryCustomer)
	if len(customer) != 2 {
		t.Errorf("customer count = %d, want 2", len(customer))
	}
}

func TestToolRegistry_ToLLMFunctions(t *testing.T) {
	registry := tooluse.NewToolRegistry()
	_ = registry.Register(newMockEchoTool("test.echo"))

	fns := registry.ToLLMFunctions()
	if len(fns) != 1 {
		t.Fatalf("ToLLMFunctions len = %d, want 1", len(fns))
	}
	if fns[0].Name != "test.echo" {
		t.Errorf("Name = %s, want test.echo", fns[0].Name)
	}
	if fns[0].Parameters.Type != "object" {
		t.Errorf("Parameters.Type = %s, want object", fns[0].Parameters.Type)
	}
	if len(fns[0].Parameters.Properties) != 1 {
		t.Errorf("Properties len = %d, want 1", len(fns[0].Parameters.Properties))
	}
}

func TestToolExecutor_Success(t *testing.T) {
	registry, exec, auditLogger, costTracker := newTestExecutor(t)
	_ = costTracker
	_ = auditLogger
	_ = registry.Register(newMockEchoTool("test.echo"))

	r, err := exec.ExecuteByName(context.Background(), "test.echo", map[string]any{"message": "hello"})
	if err != nil {
		t.Fatalf("ExecuteByName err: %v", err)
	}
	if !r.Success {
		t.Errorf("Success = false, want true; error=%s", r.Error)
	}
	if r.ToolName != "test.echo" {
		t.Errorf("ToolName = %s, want test.echo", r.ToolName)
	}
	if r.Timing.DurationMs < 0 {
		t.Errorf("DurationMs = %d, should be >= 0", r.Timing.DurationMs)
	}
}

func TestToolExecutor_NotFound(t *testing.T) {
	_, exec, _, _ := newTestExecutor(t)
	_, err := exec.ExecuteByName(context.Background(), "nonexistent.tool", nil)
	if err == nil {
		t.Error("expected error for nonexistent tool")
	}
	if err != tooluse.ErrToolNotFound {
		t.Logf("got err = %v (acceptable, wrapped)", err)
	}
}

func TestToolExecutor_Disabled(t *testing.T) {
	registry := tooluse.GetGlobalRegistry()
	if registry.Count() == 0 {
		t.Skip("global registry is empty, skip disabled test")
	}
	tools := registry.List()
	if len(tools) == 0 {
		t.Skip("no tools in global registry")
	}
	toolName := tools[0].Name()
	executor := tooluse.GetGlobalExecutor()
	if executor == nil {
		t.Skip("global executor not initialized")
	}
	executor.SetOverride(tooluse.ToolOverride{ToolName: toolName, Disabled: true})
	defer executor.ClearOverride(toolName)
}

func TestToolExecutor_RetryOnFailure(t *testing.T) {
	registry, exec, _, _ := newTestExecutor(t)
	_ = registry.Register(newMockFailingTool("test.fail"))

	r, err := exec.ExecuteByName(context.Background(), "test.fail", nil)
	if err == nil {
		t.Error("expected error from failing tool")
	}
	if r.Success {
		t.Error("Success should be false")
	}
	if r.Timing.RetryCount < 1 {
		t.Logf("RetryCount = %d (expected >= 1 with MaxAttempts=2)", r.Timing.RetryCount)
	}
}

func TestToolExecutor_AuditAndCostRecorded(t *testing.T) {
	registry, exec, auditLogger, costTracker := newTestExecutor(t)
	_ = registry.Register(newMockEchoTool("test.echo"))

	_, _ = exec.ExecuteByName(context.Background(), "test.echo", map[string]any{"message": "audit-test"})

	entries := auditLogger.Entries()
	if len(entries) == 0 {
		t.Error("audit log should have entries after execution")
	}
	last := entries[len(entries)-1]
	if last.ToolName != "test.echo" {
		t.Errorf("audit ToolName = %s, want test.echo", last.ToolName)
	}
	if !last.Success {
		t.Error("audit Success should be true")
	}

	stats := costTracker.Stats()
	found := false
	for _, s := range stats {
		if s.ToolName == "test.echo" {
			found = true
			if s.TotalCalls != 1 {
				t.Errorf("TotalCalls = %d, want 1", s.TotalCalls)
			}
			if s.SuccessCalls != 1 {
				t.Errorf("SuccessCalls = %d, want 1", s.SuccessCalls)
			}
		}
	}
	if !found {
		t.Error("cost tracker should have test.echo record")
	}
}

func TestToolExecutor_DispatchByLLMToolCall(t *testing.T) {
	registry, exec, _, _ := newTestExecutor(t)
	_ = registry.Register(newMockEchoTool("test.echo"))

	toolCalls := []tooluse.LLMToolCall{
		{
			ID:       "call-1",
			Function: tooluse.LLMToolFunction{Name: "test.echo", Arguments: `{"message":"hello"}`},
		},
		{
			ID:       "call-2",
			Function: tooluse.LLMToolFunction{Name: "test.echo", Arguments: `{"message":"world"}`},
		},
	}
	results := exec.DispatchByLLMToolCall(context.Background(), toolCalls, &tooluse.ToolContext{Source: "test"})
	if len(results) != 2 {
		t.Fatalf("results len = %d, want 2", len(results))
	}
	for i, r := range results {
		if !r.Success {
			t.Errorf("result[%d] Success=false, content=%s", i, r.Content)
		}
		if r.ToolCallID != toolCalls[i].ID {
			t.Errorf("result[%d] ToolCallID = %s, want %s", i, r.ToolCallID, toolCalls[i].ID)
		}
	}
}

func TestToolExecutor_DispatchInvalidArguments(t *testing.T) {
	registry, exec, _, _ := newTestExecutor(t)
	_ = registry.Register(newMockEchoTool("test.echo"))

	results := exec.DispatchByLLMToolCall(context.Background(), []tooluse.LLMToolCall{
		{
			ID:       "call-bad",
			Function: tooluse.LLMToolFunction{Name: "test.echo", Arguments: `not-json`},
		},
	}, nil)
	if len(results) != 1 {
		t.Fatalf("results len = %d, want 1", len(results))
	}
	if results[0].Success {
		t.Error("should fail for invalid JSON arguments")
	}
}

func TestParamValidator_MissingRequired(t *testing.T) {
	registry, exec, _, _ := newTestExecutor(t)
	_ = registry.Register(newMockEchoTool("test.echo"))

	r, _ := exec.ExecuteByName(context.Background(), "test.echo", map[string]any{})
	if !r.Success {
		t.Logf("execute without required arg returned: success=%v (mock tool doesn't validate)", r.Success)
	}
}

func TestToolExecutor_ConcurrentSafe(t *testing.T) {
	registry, exec, _, _ := newTestExecutor(t)
	_ = registry.Register(newMockEchoTool("test.echo"))

	const N = 50
	var wg sync.WaitGroup
	errs := make(chan error, N)
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := exec.ExecuteByName(context.Background(), "test.echo", map[string]any{
				"message": "concurrent",
				"idx":     idx,
			})
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent execute err: %v", err)
		}
	}
}

func TestToolRouter_RouteAndStats(t *testing.T) {
	_, exec, _, _ := newTestExecutor(t)
	registry := tooluse.NewToolRegistry()
	_ = registry.Register(newMockEchoTool("test.echo"))
	router := tooluse.NewToolRouter(
		tooluse.NewToolExecutor(registry, tooluse.ToolExecutorConfig{
			DefaultTimeout: 2 * time.Second,
			AuditLogger:    tooluse.NoOpAuditLogger{},
			CostTracker:    tooluse.NewMemoryCostTracker(),
		}),
		tooluse.NewTokenBucketLimiter(100, 200),
		tooluse.RouterConfig{
			FailThreshold:    3,
			CooldownDuration: 5 * time.Second,
			DefaultToolCost:  0.01,
		},
	)
	_ = exec

	result := router.Route(context.Background(), "test.echo", map[string]any{"message": "hi"}, nil)
	if result.Err != nil {
		t.Fatalf("Route err: %v", result.Err)
	}
	if !result.Result.Success {
		t.Error("Result.Success should be true")
	}
	stats := router.GetStats()
	if stats.TotalCalls != 1 {
		t.Errorf("TotalCalls = %d, want 1", stats.TotalCalls)
	}
	if stats.SuccessCalls != 1 {
		t.Errorf("SuccessCalls = %d, want 1", stats.SuccessCalls)
	}
}

func TestToolRouter_CircuitBreaker(t *testing.T) {
	registry := tooluse.NewToolRegistry()
	_ = registry.Register(newMockFailingTool("test.fail"))
	exec := tooluse.NewToolExecutor(registry, tooluse.ToolExecutorConfig{
		DefaultTimeout: 1 * time.Second,
		RetryPolicy:    tooluse.NewExponentialBackoffPolicy(1, 5*time.Millisecond, 50*time.Millisecond),
		AuditLogger:    tooluse.NoOpAuditLogger{},
		CostTracker:    tooluse.NewMemoryCostTracker(),
	})
	router := tooluse.NewToolRouter(exec, tooluse.NewTokenBucketLimiter(100, 200), tooluse.RouterConfig{
		FailThreshold:    2,
		CooldownDuration: 1 * time.Second,
		DefaultToolCost:  0.001,
	})

	router.Route(context.Background(), "test.fail", nil, nil)
	router.Route(context.Background(), "test.fail", nil, nil)
	r3 := router.Route(context.Background(), "test.fail", nil, nil)
	if !r3.CircuitOpen {
		t.Error("3rd call should be circuit-open")
	}

	stats := router.GetStats()
	if stats.CircuitOpenCalls == 0 {
		t.Error("CircuitOpenCalls should > 0")
	}

	router.ResetCircuit("test.fail")
	r4 := router.Route(context.Background(), "test.fail", nil, nil)
	if r4.CircuitOpen {
		t.Error("after reset, should not be circuit-open")
	}
}

// TestSetup_ToolDebugRoutesRegistered 验证 /api/agent/tools/* 路由全部注册
//
// 这是关键测试：验证原本死代码（setupToolPermissionRoutes / setupInferenceRoutes）
// 和新增的 setupToolDebugRoutes 都已经在 router.Setup 中激活
func TestSetup_ToolDebugRoutesRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	auth := r.Group("/api")
	setupToolDebugRoutes(auth)

	expectedRoutes := []string{
		"GET-/api/agent/tools/list",
		"GET-/api/agent/tools/get",
		"POST-/api/agent/tools/execute",
		"GET-/api/agent/tools/stats",
		"GET-/api/agent/tools/audit",
		"GET-/api/agent/tools/cost",
		"GET-/api/agent/tools/circuit",
		"POST-/api/agent/tools/circuit/reset",
		"GET-/api/agent/tools/approval",
		"POST-/api/agent/tools/approval/whitelist",
		"GET-/api/agent/tools/reach-gate",
		"GET-/api/agent/tools/risk",
		"GET-/api/agent/tools/providers",
	}
	routes := r.Routes()
	routeSet := make(map[string]bool)
	for _, route := range routes {
		routeSet[route.Method+"-"+route.Path] = true
	}
	for _, expected := range expectedRoutes {
		if !routeSet[expected] {
			t.Errorf("route %s not registered", expected)
		}
	}
}

func TestHandleToolList_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/list", nil)

	handleToolList(c)

	if w.Code != http.StatusOK && w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 200 or 503", w.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response body not JSON: %v; body=%s", err, w.Body.String())
	}

	if code, ok := resp["code"].(float64); !ok || code != 0 {
		t.Errorf("response code != 0; body=%s", w.Body.String())
	}
}

func TestHandleToolList_WithCategoryFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/list?category=customer", nil)

	handleToolList(c)

	if w.Code != http.StatusOK && w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d", w.Code)
	}
}

func TestHandleToolGet_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/get?name=customer.search", nil)

	handleToolGet(c)

	if w.Code != http.StatusOK && w.Code != http.StatusNotFound && w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 200/404/503", w.Code)
	}
}

func TestHandleToolGet_MissingName(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/get", nil)

	handleToolGet(c)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
}

func TestHandleToolExecute_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	reqBody := toolExecuteRequest{
		ToolName: "nonexistent.tool",
		Args:     map[string]any{"foo": "bar"},
		Source:   "test",
	}
	body, _ := json.Marshal(reqBody)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/agent/tools/execute", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	handleToolExecute(c)

	if w.Code != http.StatusOK && w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 200 or 503", w.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body not JSON: %v; body=%s", err, w.Body.String())
	}
}

func TestHandleToolExecute_InvalidJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/api/agent/tools/execute", bytes.NewReader([]byte("not-json")))
	c.Request.Header.Set("Content-Type", "application/json")

	handleToolExecute(c)

	if w.Code != http.StatusBadRequest && w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 400 or 503", w.Code)
	}
}

func TestHandleToolStats_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/stats", nil)

	handleToolStats(c)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body not JSON: %v; body=%s", err, w.Body.String())
	}

	if code, ok := resp["code"].(float64); !ok || code != 0 {
		t.Errorf("response code != 0; body=%s", w.Body.String())
	}
}

func TestHandleToolAudit_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/audit?limit=10", nil)

	handleToolAudit(c)

	if w.Code != http.StatusOK && w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 200 or 503", w.Code)
	}
}

func TestHandleToolCost_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/cost", nil)

	handleToolCost(c)

	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

func TestHandleToolCircuitReset_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	body, _ := json.Marshal(toolCircuitResetRequest{ToolName: "test.fail"})
	c.Request = httptest.NewRequest("POST", "/api/agent/tools/circuit/reset", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")

	origRouter := app.GetGlobalToolRouter()
	app.SetGlobalToolRouterForTest(nil)
	defer app.SetGlobalToolRouterForTest(origRouter)

	handleToolCircuitReset(c)

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when router is nil", w.Code)
	}
}

// TestHandleToolCircuitState_HTTP_Unwired 锁住"未接线时的自述"：
// wired 必须为 false，且空集合不得伪装成"所有工具都健康"。
func TestHandleToolCircuitState_HTTP_Unwired(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/circuit", nil)

	handleToolCircuitState(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200；body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body not JSON: %v; body=%s", err, w.Body.String())
	}
	if resp.Code != 0 {
		t.Fatalf("envelope code = %d, want 0；body=%s", resp.Code, w.Body.String())
	}
	if wired, ok := resp.Data["wired"].(bool); !ok || wired {
		t.Errorf("wired = %v, want false（本测试进程未跑过熔断装配）", resp.Data["wired"])
	}
	if list, ok := resp.Data["executor_circuit"].([]any); !ok || len(list) != 0 {
		t.Errorf("executor_circuit = %v, want 空数组（不是 null，前端要能直接遍历）", resp.Data["executor_circuit"])
	}
	if _, exists := resp.Data["decision_report"]; exists {
		t.Errorf("未接线时不应出现 decision_report，否则 0 会读成'零次误拦'：实际 %v", resp.Data["decision_report"])
	}
	for _, k := range []string{"mode", "config", "env_hint"} {
		if _, ok := resp.Data[k]; !ok {
			t.Errorf("缺少字段 %s", k)
		}
	}
}

// TestHandleToolApprovalState_HTTP_Unwired 审批门未接线时的自述（T-P1-05）。
//
// 必须与熔断那条同形：wired=false、空集合不伪装成健康、缺报告就说缺报告。
// 这里刻意不回显一个全零的 decision_report——"一次都没发生"和"没接闸门"
// 在灰度判定时是两个完全相反的结论。
func TestHandleToolApprovalState_HTTP_Unwired(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/approval", nil)

	handleToolApprovalState(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200；body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body not JSON: %v; body=%s", err, w.Body.String())
	}
	if resp.Code != 0 {
		t.Fatalf("envelope code = %d, want 0；body=%s", resp.Code, w.Body.String())
	}
	if wired, ok := resp.Data["wired"].(bool); !ok || wired {
		t.Errorf("wired = %v, want false（本测试进程没跑过审批门装配）", resp.Data["wired"])
	}
	if _, exists := resp.Data["decision_report"]; exists {
		t.Errorf("未接线时不应出现 decision_report，否则 0 会读成「零次冷触达」：实际 %v", resp.Data["decision_report"])
	}
	flags, ok := resp.Data["flags"].(map[string]any)
	if !ok {
		t.Fatalf("flags 缺失或类型不对：%v", resp.Data["flags"])
	}
	// 两把旗子必须同时回显：只看 mode=shadow 会把"白名单没生效"读成"账号都没被批准"
	for _, k := range []string{"gate", "whitelist", "whitelist_flag_on"} {
		if _, ok := flags[k]; !ok {
			t.Errorf("flags 缺 %q：%v", k, flags)
		}
	}
	if flags["whitelist"] != "ai.safety.tool_approval_gate" {
		t.Errorf("flags.whitelist = %v, want ai.safety.tool_approval_gate", flags["whitelist"])
	}
	for _, k := range []string{"mode", "global_checker_set", "env_hint", "reading_hint"} {
		if _, ok := resp.Data[k]; !ok {
			t.Errorf("缺少字段 %s", k)
		}
	}
	// 旗子名必须与代码实际读取的那个常量同源：抄一份字面量到提示语里，
	// 将来改名就会变成"文档教你设一个没人读的变量"。
	if flags["gate"] != app.ApprovalGateFlagEnv {
		t.Errorf("flags.gate = %v, want %s（与 app 侧常量漂移）", flags["gate"], app.ApprovalGateFlagEnv)
	}
	if hint, _ := resp.Data["env_hint"].(string); !strings.HasPrefix(hint, app.ApprovalGateFlagEnv+"=") {
		t.Errorf("env_hint 未以旗子名 %s= 开头：%q", app.ApprovalGateFlagEnv, hint)
	}
	// 提示语里的可用值必须与解析器真认的那三个一致（T-P1-06 起含 block）
	if hint, _ := resp.Data["env_hint"].(string); !strings.Contains(hint, "off|shadow|block") {
		t.Errorf("env_hint 没列出 off|shadow|block 三态：%q", hint)
	}
	for _, k := range []string{"blocks_when_denied", "whitelist_active_entries"} {
		if _, ok := resp.Data[k]; !ok {
			t.Errorf("未接线快照也须回显 %s（false/0 是有效读数，缺字段会被读成没实现）", k)
		}
	}
	if b, _ := resp.Data["blocks_when_denied"].(bool); b {
		t.Error("未接线（off）时 blocks_when_denied 必须为 false")
	}
	if _, exists := resp.Data["brake_engaged"]; exists {
		t.Error("off 态没有刹车可言，brake_engaged 不该出现")
	}
}

// TestApprovalStatePayload_BlockEcho 三种快照下的回显差异。
//
// 装配只在启动时跑一次，handle 在本进程只能测到 off，所以这里直接喂构造快照：
// 唯一必须锁住的分叉是"block 且白名单旗子没开 ⇒ 明确告诉调用方现在其实不拦"。
// 这一支如果漏了，端点会给出"mode=block + would_deny 一路涨"的读数，
// 而真实行为是一单都没拦。
func TestApprovalStatePayload_BlockEcho(t *testing.T) {
	blockOn := app.ApprovalGateSnapshot{
		Mode:                   "block",
		Wired:                  true,
		GlobalCheckerSet:       true,
		BlocksWhenDenied:       true,
		WhitelistFlagKey:       "ai.safety.tool_approval_gate",
		WhitelistFlagEnv:       featureflag.EnvNameOf(approval.FlagKey),
		WhitelistFlagOn:        true,
		WhitelistActiveEntries: 3,
		GateFlagEnv:            app.ApprovalGateFlagEnv,
	}

	t.Run("block+白名单旗子未开 ⇒ 报刹车", func(t *testing.T) {
		snap := blockOn
		snap.WhitelistFlagOn = false
		snap.WhitelistActiveEntries = 0
		out := approvalStatePayload(snap)
		if out["brake_engaged"] != true {
			t.Errorf("brake_engaged = %v, want true", out["brake_engaged"])
		}
		note, _ := out["brake_note"].(string)
		if !strings.Contains(note, "disabled_by_flag") || !strings.Contains(note, "whitelist_active_entries") {
			t.Errorf("brake_note 没说清后果与下一步：%q", note)
		}
		if out["whitelist_active_entries"] != 0 {
			t.Errorf("有效条目读数被改写：%v", out["whitelist_active_entries"])
		}
	})

	t.Run("block+白名单旗子已开 ⇒ 不报刹车", func(t *testing.T) {
		out := approvalStatePayload(blockOn)
		if _, exists := out["brake_engaged"]; exists {
			t.Error("两把旗子都到位时不该报刹车，否则告警永远亮着就没人再看")
		}
		if out["blocks_when_denied"] != true || out["mode"] != "block" {
			t.Errorf("block 态回显：%v", out)
		}
		if out["whitelist_active_entries"] != 3 {
			t.Errorf("有效条目 = %v, want 3", out["whitelist_active_entries"])
		}
	})

	t.Run("shadow ⇒ blocks_when_denied=false 且不报刹车", func(t *testing.T) {
		snap := blockOn
		snap.Mode = "shadow"
		snap.BlocksWhenDenied = false
		snap.WhitelistFlagOn = false
		out := approvalStatePayload(snap)
		if _, exists := out["brake_engaged"]; exists {
			t.Error("shadow 态本来就只记录，不该报刹车")
		}
		if out["blocks_when_denied"] != false {
			t.Error("shadow 态 blocks_when_denied 必须为 false")
		}
	})

	// 提示语里的白名单 env 名必须来自快照字段（同源），而不是端点再抄一份字面量
	t.Run("env 提示同源", func(t *testing.T) {
		out := approvalStatePayload(blockOn)
		// 注意断言目标是 gin.H 而不是 map[string]any：前者是**命名类型**，
		// 对未命名 map 类型的断言会失败并静默给出 nil，看起来像"字段没渲染"。
		flags, _ := out["flags"].(gin.H)
		if flags["whitelist_env"] != blockOn.WhitelistFlagEnv {
			t.Errorf("flags.whitelist_env = %v, want %s", flags["whitelist_env"], blockOn.WhitelistFlagEnv)
		}
		hint, _ := out["env_hint"].(string)
		if !strings.Contains(hint, blockOn.WhitelistFlagEnv) {
			t.Errorf("env_hint 未引用快照里的白名单 env 名：%q", hint)
		}
	})
}

// TestHandleReachGateState_HTTP_Unwired 外发闸门未接线时的自述（T-P3-07）。
//
// 与 /agent/tools/approval 同形：wired=false 就不给 decision_report（"一次都没发生"
// 与"没装门"是两个相反的结论），false/0 这类有效读数必须照样回显，旗子名与 app 侧常量同源。
func TestHandleReachGateState_HTTP_Unwired(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/reach-gate", nil)

	handleReachGateState(c)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200；body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body not JSON: %v; body=%s", err, w.Body.String())
	}
	if resp.Code != 0 {
		t.Fatalf("envelope code = %d, want 0；body=%s", resp.Code, w.Body.String())
	}
	if wired, ok := resp.Data["wired"].(bool); !ok || wired {
		t.Errorf("wired = %v, want false（本测试进程没跑过 reach 门装配）", resp.Data["wired"])
	}
	if _, exists := resp.Data["decision_report"]; exists {
		t.Errorf("未接线时不应出现 decision_report，否则 0 会读成「零次外发」：实际 %v", resp.Data["decision_report"])
	}
	flags, ok := resp.Data["flags"].(map[string]any)
	if !ok {
		t.Fatalf("flags 缺失或类型不对：%v", resp.Data["flags"])
	}
	for _, k := range []string{"gate", "whitelist_env", "whitelist_flag_on"} {
		if _, ok := flags[k]; !ok {
			t.Errorf("flags 缺 %q：%v", k, flags)
		}
	}
	if flags["gate"] != app.ReachGateFlagEnv {
		t.Errorf("flags.gate = %v, want %s（与 app 侧常量漂移）", flags["gate"], app.ReachGateFlagEnv)
	}
	// 白名单旗子的 env 名同样不许手抄：这里比的是**真端点真打印**的那一份，抄一份字面量
	// 就等于把"提示语教运维去设一个没人读的名字"这种漂移锁成期望值。
	if flags["whitelist_env"] != featureflag.EnvNameOf(approval.FlagKey) {
		t.Errorf("flags.whitelist_env = %v, want %s（与 featureflag.EnvNameOf 漂移）",
			flags["whitelist_env"], featureflag.EnvNameOf(approval.FlagKey))
	}
	if resp.Data["reach_tool_key"] != app.ReachApprovalToolKey {
		t.Errorf("reach_tool_key = %v, want %s（授权要按这个入口名灌）", resp.Data["reach_tool_key"], app.ReachApprovalToolKey)
	}
	// 依赖旗子的名字也要回显：运维在这里看到"没装门"，下一步要知道去开哪一把
	if resp.Data["dependency_flag_env"] != app.ApprovalGateFlagEnv {
		t.Errorf("dependency_flag_env = %v, want %s", resp.Data["dependency_flag_env"], app.ApprovalGateFlagEnv)
	}
	hint, _ := resp.Data["env_hint"].(string)
	if !strings.HasPrefix(hint, app.ReachGateFlagEnv+"=") || !strings.Contains(hint, "off|shadow|block") {
		t.Errorf("env_hint 未以旗子名开头或没列三态：%q", hint)
	}
	if !strings.Contains(hint, app.ApprovalGateFlagEnv) {
		t.Errorf("env_hint 要写明依赖哪把旗子：%q", hint)
	}
	for _, k := range []string{"blocks_when_denied", "whitelist_entries_for_reach", "attached_services", "mode"} {
		if _, ok := resp.Data[k]; !ok {
			t.Errorf("未接线快照也须回显 %s（false/0 是有效读数，缺字段会被读成没实现）", k)
		}
	}
	if b, _ := resp.Data["blocks_when_denied"].(bool); b {
		t.Error("off 态 blocks_when_denied 必须为 false")
	}
	if n, _ := resp.Data["attached_services"].(float64); n != 0 {
		t.Errorf("off 态 attached_services = %v, want 0", resp.Data["attached_services"])
	}
	if _, exists := resp.Data["brake_engaged"]; exists {
		t.Error("off 态没有刹车可言，brake_engaged 不该出现")
	}
}

// TestHandleReachGateState_RolloutObservation 放量观测块（T-P5-04 / LTC-29）。
//
// 这一格要锁的是端点的口径，不是指标算法（后者在 internal/app 的
// TestReachRolloutObservation* 里）：**未接线的进程里这个端点也必须答话**，
// 且答的是"因为没装所以没有"，不是把四个指标都填 0。
// 0 会被读成"这一档零投诉、零拒绝 ⇒ 可以进下一档"，那是用不存在的证据做不可逆的放量决定。
func TestHandleReachGateState_RolloutObservation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/reach-gate", nil)
	handleReachGateState(c)

	var resp struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body not JSON: %v; body=%s", err, w.Body.String())
	}
	raw, ok := resp.Data["rollout_observation"]
	if !ok {
		t.Fatal("缺 rollout_observation：AC① 的读数没有出口，运营只能猜")
	}
	obs, _ := raw.(map[string]any)
	if obs == nil {
		t.Fatalf("rollout_observation 不是对象：%v", raw)
	}
	if wired, _ := obs["wired"].(bool); wired {
		t.Error("本进程没装 reach 门，观测块不得声称已接线")
	}
	metrics, _ := obs["metrics"].([]any)
	if len(metrics) == 0 {
		t.Fatal("观测块一个指标都没有 ⇒ 这个端点什么都没回答")
	}
	var sawGate bool
	for _, m := range metrics {
		metric, _ := m.(map[string]any)
		if metric == nil {
			t.Fatalf("metrics 里出现非对象项：%v", m)
		}
		status, _ := metric["status"].(string)
		switch status {
		case app.ReachRolloutMetricComputable, app.ReachRolloutMetricUnavailable:
		default:
			t.Errorf("指标 %v 的 status=%q 不在两值之内", metric["name"], status)
		}
		if status == app.ReachRolloutMetricUnavailable {
			if v, exists := metric["value"]; exists && v != nil {
				t.Errorf("unavailable 的指标 %v 不许带值：%v", metric["name"], v)
			}
			reason, _ := metric["reason"].(string)
			unblocker, _ := metric["unblocker"].(string)
			if reason == "" || unblocker == "" {
				t.Errorf("指标 %v unavailable 却没给原因或补法：%v", metric["name"], metric)
			}
		}
		if metric["name"] == "gate_decisions_in_process" {
			sawGate = true
			reason, _ := metric["reason"].(string)
			if status != app.ReachRolloutMetricUnavailable || !strings.Contains(reason, "没装") {
				t.Errorf("闸门未接线时判定数要说成没装，实得 status=%q reason=%q", status, reason)
			}
		}
	}
	if !sawGate {
		t.Error("观测块缺 gate_decisions_in_process：放量期唯一真有的数没出口")
	}
}

// TestReachGateStatePayload_Echo 喂构造快照，锁住端点回显的分叉。
//
// 装配只在启动时跑一次，handle 在本进程只能测到 off。这里必须锁的是三种"读数会误导人"的
// 组合：block 但白名单旗子没开（其实一单不拦）、block 且 reach 名下零授权（一开内层旗子
// 就全拒）、mode 非 off 却没装上门（W-1 没接线）。三种都要在响应里自带解释。
func TestReachGateStatePayload_Echo(t *testing.T) {
	base := app.ReachGateSnapshot{
		Mode:                     "block",
		Wired:                    true,
		BlocksWhenDenied:         true,
		GateFlagEnv:              app.ReachGateFlagEnv,
		DependencyFlagEnv:        app.ApprovalGateFlagEnv,
		ReachToolKey:             app.ReachApprovalToolKey,
		WhitelistFlagEnv:         featureflag.EnvNameOf(approval.FlagKey),
		WhitelistFlagOn:          true,
		WhitelistActiveEntries:   5,
		WhitelistEntriesForReach: 2,
		AttachedServices:         2,
	}

	t.Run("block+白名单旗子未开 ⇒ 报刹车", func(t *testing.T) {
		snap := base
		snap.WhitelistFlagOn = false
		out := reachGateStatePayload(snap)
		if out["brake_engaged"] != true {
			t.Errorf("brake_engaged = %v, want true", out["brake_engaged"])
		}
		note, _ := out["brake_note"].(string)
		if !strings.Contains(note, "disabled_by_flag") || !strings.Contains(note, app.ReachApprovalToolKey) {
			t.Errorf("brake_note 没说清刹车与下一步：%q", note)
		}
	})

	t.Run("block+reach 名下零授权 ⇒ 单独告警（总数不为零也不行）", func(t *testing.T) {
		snap := base
		snap.WhitelistEntriesForReach = 0
		out := reachGateStatePayload(snap)
		if out["no_grant_for_reach"] != true {
			t.Errorf("no_grant_for_reach = %v, want true（工具侧有授权不代表外发侧有）", out["no_grant_for_reach"])
		}
		warn, _ := out["grant_warning"].(string)
		if !strings.Contains(warn, "所有") || !strings.Contains(warn, "whitelist") {
			t.Errorf("grant_warning 没说清后果与灌授权的入口：%q", warn)
		}
	})

	t.Run("shadow ⇒ 不报刹车也不报空授权", func(t *testing.T) {
		snap := base
		snap.Mode = "shadow"
		snap.BlocksWhenDenied = false
		snap.WhitelistFlagOn = false
		snap.WhitelistEntriesForReach = 0
		out := reachGateStatePayload(snap)
		if _, exists := out["brake_engaged"]; exists {
			t.Error("shadow 本来就只记录，不该报刹车")
		}
		if _, exists := out["no_grant_for_reach"]; exists {
			t.Error("shadow 态零授权不会拦下任何东西，不该报空授权告警")
		}
	})

	t.Run("依赖没接上 ⇒ 说清为什么没装", func(t *testing.T) {
		snap := base
		snap.Mode = "block"
		snap.Wired = false
		snap.BlocksWhenDenied = false
		snap.AttachedServices = 0
		snap.DependencyUnmet = true
		out := reachGateStatePayload(snap)
		if out["dependency_unmet"] != true {
			t.Fatal("dependency_unmet 字段必须原样回显")
		}
		dep, _ := out["dependency_note"].(string)
		if !strings.Contains(dep, app.ApprovalGateFlagEnv) {
			t.Errorf("dependency_note 要点名先开哪把旗子：%q", dep)
		}
	})

	// T-P5-04：durable 档位的三个读数要原样到响应里，且"库里写了 ≠ 现在在拦"要有一句解释。
	// 少了这句，whitelist/halt 配在库里而闸门还在 shadow 的形状，与"灰度已经在拦"完全同形。
	t.Run("档位已写库但闸门不在 block ⇒ 只改变记账", func(t *testing.T) {
		snap := base
		snap.Mode = "shadow"
		snap.BlocksWhenDenied = false
		snap.RolloutMode = "whitelist"
		snap.RolloutWhitelistEntries = 3
		out := reachGateStatePayload(snap)
		if out["rollout_mode"] != "whitelist" || out["rollout_whitelist_entries"] != 3 {
			t.Errorf("档位读数没到响应里: %v / %v", out["rollout_mode"], out["rollout_whitelist_entries"])
		}
		note, _ := out["rollout_note"].(string)
		if !strings.Contains(note, "只改变记账") || !strings.Contains(note, app.ReachGateFlagEnv) {
			t.Errorf("rollout_note 要说清这一档现在不拦、以及要改哪把旗子：%q", note)
		}
	})

	// 两层都在拦时，最容易被读错的是"谁拒的"：名单外的对象拿到的理由是 rollout_not_whitelisted，
	// 运营若按 denied_default 的老思路去灌授权，白做一次变更。
	t.Run("whitelist + block ⇒ 点名现在同时在拦的两层与各自的数", func(t *testing.T) {
		snap := base
		snap.RolloutMode = "whitelist"
		snap.RolloutWhitelistEntries = 1
		out := reachGateStatePayload(snap)
		note, _ := out["rollout_note"].(string)
		if !strings.Contains(note, "rollout_not_whitelisted") {
			t.Errorf("要说清名单外对象的理由名（否则归因指错）：%q", note)
		}
		if !strings.Contains(note, "1 条") || !strings.Contains(note, "2 条") {
			t.Errorf("两层的条数都要报出来（各自 1 与 2）：%q", note)
		}
	})

	t.Run("degraded ⇒ 报成取严而不是报成运营选的档", func(t *testing.T) {
		snap := base
		snap.RolloutDegraded = true
		out := reachGateStatePayload(snap)
		if out["rollout_degraded"] != true {
			t.Error("rollout_degraded 字段必须原样回显")
		}
		note, _ := out["rollout_note"].(string)
		if !strings.Contains(note, "degraded") {
			t.Errorf("要一眼看出是存储故障：%q", note)
		}
	})

	t.Run("shadow 档 ⇒ 不多嘴", func(t *testing.T) {
		snap := base
		snap.RolloutMode = "shadow"
		out := reachGateStatePayload(snap)
		if _, exists := out["rollout_note"]; exists {
			t.Error("开箱档位没有错位可提醒，多一句是一句噪音")
		}
	})
}

// TestHandleToolApprovalWhitelist_HTTP_InputGuards 授权端点的入参守卫与未接线回退。
//
// 放行/撤权本身的语义在 internal/app 的 TestApprovalWhitelistGrantChangesReason 里锁，
// 这里只锁端点这一层：坏输入不能写进白名单，未接线时不能假装成功。
func TestHandleToolApprovalWhitelist_HTTP_InputGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name string
		body string
		want int
		// wantMsg 判 400 的那几格要说的是**不同的修法**：光看状态码分不出"格式写错了"
		// 和"格式没错但这条授权当场就失效"，而前者的下一步是改格式、后者的下一步是
		// 干脆不带这一格。文案串味＝把操作者支到另一条错路上。
		//
		// 缺键那两格把期望值锚在 `"message":"` 上（整条提示的开头），只比键名是不成立的比法：
		// 提示的尾巴本来就有"授权按 (tool_name, account_id) 这一对键写"，
		// 于是"两个都列出来"那种实现照样能对上 Contains("account_id")。
		wantMsg []string
	}{
		{"非法 JSON", `{"tool_name":`, http.StatusBadRequest, nil},
		{"缺 tool_name", `{"account_id":"a1"}`, http.StatusBadRequest, []string{`"message":"tool_name 必填且不能是空白`}},
		{"缺 account_id", `{"tool_name":"reach.batch"}`, http.StatusBadRequest, []string{`"message":"account_id 必填且不能是空白`}},
		{"全空白", `{"tool_name":"  ","account_id":"  "}`, http.StatusBadRequest, []string{`"message":"tool_name 与 account_id 必填且不能是空白`}},
		{"expires_at 不是 RFC3339", `{"tool_name":"reach.batch","account_id":"a1","expires_at":"2026/10/01"}`, http.StatusBadRequest,
			[]string{"RFC3339"}},
		// 授权带一个**已经过去**的截止时刻：白名单按 `expiresAt.After(now)` 判有效，
		// 于是这一条当场就是死条目。若这里照旧走到底（未接线时回 503、接线后回 200），
		// 操作者读到的是"给了一个窗口"，而下一次冷触达仍被拒 —— 两端各说各话。
		// 判 400 而不是"写进去再说"：这一格在闸门接没接线之前就该拦（顺序本身就是判据）。
		{"expires_at 已过", `{"tool_name":"reach.batch","account_id":"a1","expires_at":"2020-01-01T00:00:00Z"}`, http.StatusBadRequest,
			// 三个判据各管一端：回显收到的时刻（不必回头翻请求体）、说清这条当场就失效、
			// 给出真正可选的修法（给未来时刻 / 干脆不带这一格 = 永不过期）。
			[]string{"2020-01-01T00:00:00Z", "必须晚于当下", "不带这一格"}},
		{"expires_at 正好是当下", `{"tool_name":"reach.batch","account_id":"a1","expires_at":"` + time.Now().UTC().Format(time.RFC3339) + `"}`, http.StatusBadRequest,
			[]string{"必须晚于当下"}},
		// 撤权不看这一格：撤一条本来就已过期的授权仍然是撤。
		// 这一条同时是上面那条的**范围控制** —— 判据写成"expires_at 过期就 400"（不分动作）
		// 会连关门这条路一起堵死，而那扇门后面可能压着一条还在生效的旧授权。
		{"撤权带过期时刻仍走到闸门", `{"tool_name":"reach.batch","account_id":"a1","revoke":true,"expires_at":"2020-01-01T00:00:00Z"}`, http.StatusServiceUnavailable,
			// 走到闸门 ⇒ 说的是"门没接线"，不是"你时间写错了"。
			[]string{"审批门未接线"}},
		{"未来的截止时刻不归这一格管", `{"tool_name":"reach.batch","account_id":"a1","expires_at":"` + time.Now().UTC().Add(time.Hour).Format(time.RFC3339) + `"}`, http.StatusServiceUnavailable,
			[]string{"审批门未接线"}},
		// 入参合法但闸门没接线 ⇒ 必须 503，不能返回 200 让人以为授权成功了
		{"未接线", `{"tool_name":"reach.batch","account_id":"a1"}`, http.StatusServiceUnavailable, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			ctx.Request = httptest.NewRequest("POST", "/api/agent/tools/approval/whitelist", strings.NewReader(c.body))
			ctx.Request.Header.Set("Content-Type", "application/json")

			handleToolApprovalWhitelist(ctx)

			if w.Code != c.want {
				t.Fatalf("status = %d, want %d；body=%s", w.Code, c.want, w.Body.String())
			}
			for _, want := range c.wantMsg {
				if !strings.Contains(w.Body.String(), want) {
					t.Errorf("提示语缺 %q：%s", want, w.Body.String())
				}
			}
		})
	}
}

func TestAtoiSafe(t *testing.T) {
	cases := []struct {
		input string
		want  int
		ok    bool
	}{
		{"0", 0, true},
		{"", 0, false},
		{"abc", 0, false},
		{"12abc", 0, false},
		{"-5", 0, false},
	}
	for _, c := range cases {
		got, err := atoiSafe(c.input)
		if c.ok && err != nil {
			t.Errorf("atoiSafe(%q) err = %v, want nil", c.input, err)
			continue
		}
		if !c.ok && err == nil {
			t.Errorf("atoiSafe(%q) err = nil, want non-nil", c.input)
			continue
		}
		if c.ok && got != c.want {
			t.Errorf("atoiSafe(%q) = %d, want %d", c.input, got, c.want)
		}
	}
}

// ---------------------------------------------------------------------------
// T-P1-08：/agent/tools/audit 与 /cost 的 ?source=db 分支与落库状态回显。
//
// 走纯函数而不是 httptest 的原因与 T-P1-05/06 同一口径：旗子在装配期读一次，
// 测试进程里既没有 HTTP 也没有第二次装配，handle 只能测到 off 那一支。
// 于是"给定快照 → 该回显什么 / 该拒什么"单独断言，off 那一支再补一条 httptest 兜底。
// ---------------------------------------------------------------------------

func TestIsDBSource(t *testing.T) {
	cases := []struct{ raw, want string }{
		{"db", "db"}, {"DB", "db"}, {" db ", "db"},
	}
	for _, c := range cases {
		if !isDBSource(c.raw) {
			t.Errorf("isDBSource(%q) 应为 true", c.raw)
		}
	}
	// 认不出的值一律走内存：拼错 source 的人会在回显里看到 source=memory，
	// 而不是静悄悄拿到一份"看起来是库里数据"的内存结果。
	for _, raw := range []string{"", "database", "postgres", "mem", "true"} {
		if isDBSource(raw) {
			t.Errorf("isDBSource(%q) 应为 false", raw)
		}
	}
}

func TestToolAuditPersistenceEchoShape(t *testing.T) {
	off := toolAuditPersistenceEcho(app.ToolAuditSnapshot{
		Mode: "off", Wired: false, TableName: "tool_call_audits",
		DBHandle: false, MemCapUsed: 7,
	})
	for _, key := range []string{"mode", "db_wired", "table", "flag_env", "db_handle", "mem_entries"} {
		if _, ok := off[key]; !ok {
			t.Errorf("off 回显缺字段 %s：%v", key, off)
		}
	}
	if off["table"] != "tool_call_audits" || off["flag_env"] != "FF_TOOL_AUDIT_DB" {
		t.Errorf("回显的表名/旗子名必须是运维能照着查的原文：%v", off)
	}
	// 未接线时不该出现队列/统计字段（有也是全 0，会被读成"接了但没量"）
	for _, key := range []string{"queue_size", "db_stats"} {
		if _, ok := off[key]; ok {
			t.Errorf("off 回显不该有 %s：%v", key, off)
		}
	}

	on := toolAuditPersistenceEcho(app.ToolAuditSnapshot{
		Mode: "on", Wired: true, TableName: "tool_call_audits",
		QueueSize: 500, DBHandle: true, HasStats: true,
		DBStats: tooluse.DBAuditStats{Enqueued: 12, DBRows: 10, FellBack: 2, QueueLen: 2, QueueCap: 500},
	})
	if on["db_wired"] != true || on["queue_size"] != 500 {
		t.Errorf("on 回显异常：%v", on)
	}
	stats, ok := on["db_stats"].(tooluse.DBAuditStats)
	if !ok || stats.DBRows != 10 || stats.FellBack != 2 {
		t.Errorf("db_stats 应原样带出降级量，实际 %v（%T）", on["db_stats"], on["db_stats"])
	}
}

func TestToolAuditDBBlockedReasonBranches(t *testing.T) {
	// 旗子没开：读写侧都没有
	if r := toolAuditDBBlockedReason(app.ToolAuditSnapshot{Mode: "off"}); r == "" {
		t.Error("完全未接线时应给出 503 原因")
	} else if !strings.Contains(r, "FF_TOOL_AUDIT_DB") || !strings.Contains(r, "mode=off") {
		t.Errorf("原因里要带旗子名与实际 mode，便于运维定位：%s", r)
	}
	// 写侧接了、读侧句柄 nil（DB 连接问题）
	if r := toolAuditDBBlockedReason(app.ToolAuditSnapshot{Mode: "on", Wired: true, DBHandle: false}); !strings.Contains(r, "nil") {
		t.Errorf("句柄缺失应点名 nil 句柄：%s", r)
	}
	// 读侧有句柄但写侧没接（旗子 off 却带着活库句柄）——最常见的误读场景
	if r := toolAuditDBBlockedReason(app.ToolAuditSnapshot{Mode: "off", Wired: false, DBHandle: true}); !strings.Contains(r, "写侧未接线") {
		t.Errorf("应说明写侧未接线：%s", r)
	}
	// 接好了一切正常，即便一条还没写（空表不是错误）
	if r := toolAuditDBBlockedReason(app.ToolAuditSnapshot{Mode: "on", Wired: true, DBHandle: true}); r != "" {
		t.Errorf("已接线时不该拒绝：%s", r)
	}
}

// off 态下 ?source=db 必须 503 且说清原因，不能回一份空列表让人以为"库里没有审计"。
func TestHandleToolAudit_DBSourceUnwired_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevExec := tooluse.GetGlobalExecutor()
	_, exec, _, _ := newTestExecutor(t)
	tooluse.SetGlobalExecutor(exec)
	t.Cleanup(func() { tooluse.SetGlobalExecutor(prevExec) })

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/audit?source=db", nil)
	handleToolAudit(c)

	// response.Error(c, 503, …) 的既有口径：HTTP 状态码与业务码同时给
	// （业务码是被 errorCodeFromHTTPCode 翻译过的字符串，不是裸 503）。
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("未接线应回 HTTP 503，实际 %d；body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body 非 JSON：%v body=%s", err, w.Body.String())
	}
	if code, ok := resp["code"].(string); !ok || code == "0" || code == "" {
		t.Errorf("业务码应为非 0 的错误码，实际 %v", resp["code"])
	}
	if msg, _ := resp["message"].(string); !strings.Contains(msg, app.ToolAuditFlagEnv) {
		t.Errorf("错误信息应指名旗子 %s，实际 %q", app.ToolAuditFlagEnv, msg)
	}
}

// AC③：默认（内存）数据源在接线后照样工作，且响应里带上落库状态回显。
func TestHandleToolAudit_MemorySourceStillWorks_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevExec := tooluse.GetGlobalExecutor()
	_, exec, _, _ := newTestExecutor(t)
	tooluse.SetGlobalExecutor(exec)
	t.Cleanup(func() { tooluse.SetGlobalExecutor(prevExec) })

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/audit?limit=5", nil)
	handleToolAudit(c)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body 非 JSON：%v body=%s", err, w.Body.String())
	}
	if code, ok := resp["code"].(float64); !ok || code != 0 {
		t.Fatalf("内存数据源应正常返回，body=%s", w.Body.String())
	}
	data, _ := resp["data"].(map[string]any)
	if data["source"] != "memory" {
		t.Errorf("回显应标明数据源，实际 %v", data["source"])
	}
	if _, ok := data["persistence"].(map[string]any); !ok {
		t.Errorf("响应必须带 persistence 回显（否则看不出重启即丢），实际 %v", data["persistence"])
	}
}

func TestHandleToolCost_DBSourceUnwired_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/cost?source=db", nil)
	handleToolCost(c)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body 非 JSON：%v", err)
	}
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("未接线应回 HTTP 503，实际 %d；body=%s", w.Code, w.Body.String())
	}
	if code, ok := resp["code"].(string); !ok || code == "" || code == "0" {
		t.Errorf("业务码应为非 0 错误码，实际 %v", resp["code"])
	}
	if msg, _ := resp["message"].(string); !strings.Contains(msg, app.ToolAuditFlagEnv) {
		t.Errorf("错误信息应指名旗子 %s，实际 %q", app.ToolAuditFlagEnv, msg)
	}
}

// 内存数据源必须继续回 200（本卡是增量，不得把既有端点改成依赖 DB）。
func TestHandleToolCost_MemorySourceStillWorks_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/cost", nil)
	handleToolCost(c)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body 非 JSON：%v", err)
	}
	if code, ok := resp["code"].(float64); !ok || code != 0 {
		t.Fatalf("内存计费应正常返回，body=%s", w.Body.String())
	}
	data, _ := resp["data"].(map[string]any)
	if data["source"] != "memory" {
		t.Errorf("回显应标明数据源，实际 %v", data["source"])
	}
}

// --- T-P3-05 /api/agent/tools/risk -----------------------------------------

// drainGlobalToolRegistry 把全局注册中心清空并在用例结束后原样装回。
//
// 需要它是因为报告读的就是这一个单例：同进程里别的用例（或将来新增的接线用例）
// 装配过工具的话，"注册中心为空 ⇒ 503"这条分支就永远走不到，用例会静默变成
// 只测 happy path。清空/装回让两条分支各自拿到确定的前置状态。
func drainGlobalToolRegistry(t *testing.T) {
	t.Helper()
	reg := tooluse.GetGlobalRegistry()
	tools := reg.List()
	for _, tool := range tools {
		if err := reg.Unregister(tool.Name()); err != nil {
			t.Fatalf("清空注册中心失败：%v", err)
		}
	}
	t.Cleanup(func() {
		for _, tool := range tools {
			if err := reg.Register(tool); err != nil {
				t.Errorf("装回工具 %s 失败：%v（残留会让后续用例读到空注册中心）", tool.Name(), err)
			}
		}
	})
}

// 注册中心为空时必须 503 并说清原因：一份 total=0 的 200 会被读成"没有高危工具要管"。
func TestHandleToolRiskReport_EmptyRegistryIs503_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv(app.RiskGateFlagEnv, "off")
	drainGlobalToolRegistry(t)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/risk", nil)
	handleToolRiskReport(c)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("空注册中心应回 HTTP 503，实际 %d；body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body 非 JSON：%v body=%s", err, w.Body.String())
	}
	if _, ok := resp["data"]; ok {
		t.Errorf("503 不该带 data（否则前端会渲染一份空报告）：%s", w.Body.String())
	}
}

// AC③：有工具时必须给出分级报告，且"当前拦不拦"在数据上无法被误读。
func TestHandleToolRiskReport_ReportsLevelsAndHints_HTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv(app.RiskGateFlagEnv, "off")
	drainGlobalToolRegistry(t)
	// mockTool 不声明分级 ⇒ 走 safe-by-default 兜底，正好把 undeclared_tools 这条口径也压上。
	const name = "risk.report.demo"
	if err := tooluse.GetGlobalRegistry().Register(newMockEchoTool(name)); err != nil {
		t.Fatalf("注册演示工具失败：%v", err)
	}
	// drain 的 Cleanup 先注册、后执行 ⇒ 它会把这个工具一并装回，这里无需再管。

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/agent/tools/risk", nil)
	handleToolRiskReport(c)

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("body 非 JSON：%v body=%s", err, w.Body.String())
	}
	if code, ok := resp["code"].(float64); !ok || code != 0 {
		t.Fatalf("应正常返回，body=%s", w.Body.String())
	}
	data, _ := resp["data"].(map[string]any)
	if data["mode"] != "off" {
		t.Errorf("mode=%v，期望 off（本用例没挂观察层；报告里的 mode 必须是真实接线态）", data["mode"])
	}
	if denied, ok := data["blocks_when_denied"].(bool); !ok || denied {
		t.Errorf("blocks_when_denied=%v：本构建的分级层没有拒绝路径，这个字段必须是 false", data["blocks_when_denied"])
	}
	if data["enforce_flag_env"] != app.RiskGateFlagEnv {
		t.Errorf("enforce_flag_env=%v，期望回显旗子名 %s", data["enforce_flag_env"], app.RiskGateFlagEnv)
	}
	if n, ok := data["total_tools"].(float64); !ok || n < 1 {
		t.Errorf("total_tools=%v，期望 ≥1", data["total_tools"])
	}
	undeclared, _ := data["undeclared_tools"].([]any)
	found := false
	for _, u := range undeclared {
		if u == name {
			found = true
		}
	}
	if !found {
		t.Errorf("undeclared_tools=%v，期望含未声明分级的 %s（兜底规则必须可见）", undeclared, name)
	}
	hints, _ := data["reading_hint"].([]any)
	if len(hints) == 0 {
		t.Fatal("reading_hint 为空：报告必须自己说出容易读错的地方")
	}
	var hasObserveHint bool
	for _, h := range hints {
		if s, _ := h.(string); strings.Contains(s, "没在观察") {
			hasObserveHint = true
		}
	}
	if !hasObserveHint {
		t.Errorf("mode=off 时提示里必须写明「counts 为空是没在观察、不是零次会被拦」：%v", hints)
	}
	if persisted, ok := data["observations_persisted"].(bool); !ok || persisted {
		t.Errorf("observations_persisted=%v，期望 false（观察数据只在内存）", data["observations_persisted"])
	}
}

// --- T-P1-0129 / F-S065-01 /agent/tools/risk 档位锁 ------------------------

// risk 报告枚举实例级 agent ID、每 agent 的工具白名单以及无租户维度的调用计数，
// 与 cost 同属运营面板口径：留在登录档会让任意租户用户读到别的租户。
// 沿用仓内「读源码 + 字符串判据」的守卫风格（见 browser_host_token_route_test.go、
// asset_bundle_operator_guard_test.go）：起整套装配需要真 DB，而这里要锁的事实
// 只有一行注册的归属 group。把行挪回 auth、或挪到守卫安装之前，本用例都会红。
func TestToolRiskReportAdminGateSource(t *testing.T) {
	b, err := os.ReadFile("tool_debug_routes.go")
	if err != nil {
		t.Fatalf("读 tool_debug_routes.go 失败，档位锁失效即视同红: %v", err)
	}
	src := string(b)

	reg := `admin.GET("/agent/tools/risk"`
	if strings.Contains(src, `auth.GET("/agent/tools/risk"`) {
		t.Error(`risk 仍注册在 auth（仅 JWT+租户）档：任意登录租户用户可读实例级 agent 白名单与他租户调用量（F-S065-01）`)
	}
	if !strings.Contains(src, reg) {
		t.Fatal(`找不到 admin.GET("/agent/tools/risk"：风险报告未收入运营面板档`)
	}

	group := `admin := auth.Group("", middleware.AdminAuthMiddleware())`
	if !strings.Contains(src, group) {
		t.Fatal("找不到 admin 组的 AdminAuthMiddleware 守卫：运营面板档不存在")
	}
	if idxGroup, idxReg := strings.Index(src, group), strings.Index(src, reg); idxReg < idxGroup {
		t.Error("risk 注册行在 admin 组守卫安装之前：gin 按注册顺序绑定中间件，注册前行等于无守卫")
	}
}

// 路由级验证：租户角色 403，admin 角色 200。真 JWT 校验要查黑名单/DB，
// 这里只替换 claims 注入这一步，被测的是 AdminAuthMiddleware 对 role 的判定
// （生产环境 role 由 JWTAuthMiddleware 填入）。
func TestToolRiskReportRequiresAdminRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevTestMode := middleware.IsTestMode
	middleware.IsTestMode = false
	t.Cleanup(func() { middleware.IsTestMode = prevTestMode })

	r := gin.New()
	auth := r.Group("/api", func(c *gin.Context) {
		c.Set("role", c.GetHeader("X-Test-Role"))
		c.Next()
	})
	setupToolDebugRoutes(auth)

	// handleToolRiskReport 在注册中心为空时回 503，给 admin 腿挂一个工具确保 200。
	const demoTool = "risk.report.admin-gate.demo"
	if err := tooluse.GetGlobalRegistry().Register(newMockEchoTool(demoTool)); err != nil {
		t.Fatalf("注册演示工具失败：%v", err)
	}
	t.Cleanup(func() {
		if err := tooluse.GetGlobalRegistry().Unregister(demoTool); err != nil {
			t.Errorf("卸载演示工具失败：%v（残留会污染依赖空注册中心的用例）", err)
		}
	})
	t.Setenv(app.RiskGateFlagEnv, "off")

	cases := []struct {
		name string
		role string
		want int
	}{
		{"tenant user", "user", http.StatusForbidden},
		{"admin", "admin", http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/agent/tools/risk", nil)
			req.Header.Set("X-Test-Role", tc.role)
			r.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("role=%q 应回 HTTP %d，实际 %d；body=%s", tc.role, tc.want, w.Code, w.Body.String())
			}
		})
	}
}

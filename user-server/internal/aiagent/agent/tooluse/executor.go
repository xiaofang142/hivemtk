package tooluse

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/trace"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
)

// ===== 可观测性 observer（与追踪系统解耦：默认 nil，由 router 在启动时接线） =====
//
// 设计意图：工具执行引擎暴露一个可选 observer 钩子，事件类型来自 tracing 包。
// router 启动时接线：tooluse.ToolTraceSink = tracing.ReportToolCall。
// 从而以「观察者模式」自动记录 agent 多轮（agent_turn）/ 多工具（tool_call）调用，
// 业务代码与工具调用点均无需手写追踪埋点。
var ToolTraceSink func(ctx context.Context, ev tracing.ToolTraceEvent)

type turnIndexKey struct{}

var turnCounters sync.Map

// WithTurnIndex 把当前 agent 轮次序号注入 context，供其下所有 tool_call 继承。
func WithTurnIndex(ctx context.Context, idx int) context.Context {
	return context.WithValue(ctx, turnIndexKey{}, idx)
}

// GetTurnIndex 取出当前 agent 轮次序号。
func GetTurnIndex(ctx context.Context) int {
	if v, ok := ctx.Value(turnIndexKey{}).(int); ok {
		return v
	}
	return 0
}

func nextTurnIndex(ctx context.Context) int {
	key := traceIDFromContext(ctx)
	if key == "" {
		key = "default"
	}
	v, _ := turnCounters.LoadOrStore(key, new(int64))
	return int(atomic.AddInt64(v.(*int64), 1))
}

func traceIDFromContext(ctx context.Context) string {
	if c := tracing.CarrierFromContext(ctx); c != nil && c.TraceID != "" {
		return c.TraceID
	}
	return trace.TraceIDFromContext(ctx)
}

// ToolAdmissionChecker 在每次真正执行（包括重试）前查询管理侧权威状态。
type ToolAdmissionChecker interface {
	CheckToolAdmission(ctx context.Context, name string) error
}

// ToolExecutorConfig 执行器全局配置
type ToolExecutorConfig struct {
	DefaultTimeout    time.Duration
	AdmissionChecker  ToolAdmissionChecker
	PermissionChecker PermissionChecker
	RateLimiter       RateLimiter
	RetryPolicy       RetryPolicy
	AuditLogger       AuditLogger
	CostTracker       CostTracker
	CircuitBreaker    *CircuitBreakerRegistry

	// CircuitBreakerShadow true 时熔断装饰器走观察态：照常判定与记账，但不拦下请求。
	// 由接线方按 FF_TOOL_CIRCUIT_BREAKER 设定；CircuitBreaker 为 nil 时无意义。
	CircuitBreakerShadow bool
	// OnCircuitDecision 每次熔断判定回调一次（nil = 不上报）。用于观察期累计与告警。
	OnCircuitDecision CircuitDecisionFunc

	// ApprovalChecker 冷触达审批门检查器；nil = 不接线，行为与现状一致。
	// 仅对 IsColdOutreachTool 为真的工具生效。
	ApprovalChecker ApprovalChecker
	// ApprovalShadow true 时只经 checker 留痕、不拦下请求（FF_LTC_APPROVAL_GATE=shadow）。
	// 由接线方设定；本字段为 true 时 ApprovalGateDecorator 不存在任何拒绝路径。
	ApprovalShadow bool

	// RiskGrants/RiskObserver 工具后果分级判定。任一为 nil 时该层不挂。
	// RiskEnforce=true 时挂 RiskGateBlockDecorator（deny ⟺ WouldDeny）；
	// 为 false（默认）时挂 RiskGateDecorator（纯观察，永远透传）。
	// FF_TOOL_PERMISSION_ENFORCE=block 置 true，off/shadow 置 false。
	RiskGrants   AgentGrantReader
	RiskObserver RiskObserver
	RiskEnforce  bool

	FeedbackSink FeedbackSink
}

// ToolOverride 工具级别配置覆盖
type ToolOverride struct {
	ToolName   string
	Timeout    time.Duration
	MaxRetries int
	BaseDelay  time.Duration
	Disabled   bool
}

// ToolExecutor 工具执行引擎
// 线程安全；按可信租户、注册表来源和登记代际缓存完整装饰链。
type ToolExecutor struct {
	registry      *ToolRegistry
	config        ToolExecutorConfig
	retryPolicies *ToolRetryPolicies

	mu        sync.RWMutex
	overrides map[string]ToolOverride
	cache     map[toolHandlerKey]toolHandlerEntry
}

type toolHandlerKey struct {
	tenantID uint
	registry *ToolRegistry
	name     string
}

type toolHandlerEntry struct {
	generation uint64
	handler    ToolHandler
}

// NewToolExecutor 创建工具执行器
func NewToolExecutor(registry *ToolRegistry, config ToolExecutorConfig) *ToolExecutor {
	if config.DefaultTimeout <= 0 {
		config.DefaultTimeout = 30 * time.Second
	}
	return &ToolExecutor{
		registry:  registry,
		config:    config,
		overrides: make(map[string]ToolOverride),
		cache:     make(map[toolHandlerKey]toolHandlerEntry),
	}
}

// SetOverride 设置工具级别覆盖
// 设置后会清除该工具的 handler 缓存，下次执行时重建
func (e *ToolExecutor) SetOverride(override ToolOverride) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.overrides[override.ToolName] = override
	e.invalidateToolLocked(override.ToolName)
}

// GetOverride 获取工具级别覆盖
func (e *ToolExecutor) GetOverride(toolName string) (ToolOverride, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	o, ok := e.overrides[toolName]
	return o, ok
}

// ClearOverride 清除工具级别覆盖
func (e *ToolExecutor) ClearOverride(toolName string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.overrides, toolName)
	e.invalidateToolLocked(toolName)
}

// ClearCache 清空所有 handler 缓存（用于配置变更后）
func (e *ToolExecutor) ClearCache() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clearCacheLocked()
}

func (e *ToolExecutor) clearCacheLocked() {
	e.cache = make(map[toolHandlerKey]toolHandlerEntry)
}

func (e *ToolExecutor) invalidateToolLocked(name string) {
	for key := range e.cache {
		if key.name == name {
			delete(e.cache, key)
		}
	}
}

// SetRetryPolicies 注入按工具名配置的重试策略
func (e *ToolExecutor) SetRetryPolicies(policies *ToolRetryPolicies) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.retryPolicies = policies
	e.clearCacheLocked()
}

// Registry 返回关联的注册中心
func (e *ToolExecutor) Registry() *ToolRegistry {
	return e.registry
}

// ExecuteRequest 执行请求
type ExecuteRequest struct {
	ToolName string         `json:"tool_name"`
	Args     map[string]any `json:"args"`
	ToolCtx  *ToolContext   `json:"-"`
}

// ExecuteResult 执行结果
type ExecuteResult struct {
	ToolResult
	Err error `json:"-"`
}

// Execute 执行单个工具
// 流程：
//  1. 从 registry 取工具
//  2. 检查 override.Disabled
//  3. 取出（或构造并缓存）装饰后 handler
//  4. 注入 toolName + toolCtx 到 context
//  5. 调用 handler
func (e *ToolExecutor) Execute(ctx context.Context, req ExecuteRequest) ExecuteResult {
	if req.ToolName == "" {
		return ExecuteResult{
			ToolResult: ErrorResult("", fmt.Errorf("tool_name 不能为空")),
			Err:        fmt.Errorf("tool_name 不能为空"),
		}
	}
	// 内置工具优先；未命中时回落到「当前请求租户」的叠加层（多租户下
	// custom_tools / mcp_servers 的工具不放进全局注册表，见 tenant_registry.go）。
	snapshot, err := e.registry.getSnapshot(req.ToolName)
	if err != nil {
		snapshot, err = getToolSnapshotForTenant(ctx, req.ToolName)
	}
	if err != nil {
		return ExecuteResult{
			ToolResult: ErrorResult(req.ToolName, err),
			Err:        err,
		}
	}
	if o, ok := e.GetOverride(req.ToolName); ok && o.Disabled {
		err := fmt.Errorf("tool %s is disabled", req.ToolName)
		return ExecuteResult{
			ToolResult: ErrorResult(req.ToolName, err),
			Err:        err,
		}
	}
	handler := e.getOrBuildHandler(ScopeFor(ctx), snapshot)
	execCtx := WithToolName(ctx, req.ToolName)
	if req.ToolCtx != nil {
		execCtx = WithToolContext(execCtx, req.ToolCtx)
	}
	start := time.Now()
	result, err := handler(execCtx, req.Args)
	completed := time.Now()
	if result.Timing.DurationMs == 0 {
		result.Timing.DurationMs = time.Since(start).Milliseconds()
	}
	if result.AuditTrace == "" && req.ToolCtx != nil {
		result.AuditTrace = req.ToolCtx.AuditTrace
	}
	if err != nil || !result.Success {
		if result.ToolName == "" {
			result.ToolName = req.ToolName
		}
		if result.Error == "" {
			if err != nil {
				result.Error = err.Error()
			} else {
				result.Error = "tool execution failed without error detail"
			}
		}
		result.Success = false
	}
	if ToolTraceSink != nil {
		status := "ok"
		if !result.Success || err != nil {
			status = "abnormal"
		}
		ev := redactToolTraceEvent(tracing.ToolTraceEvent{
			Kind:             model.SpanKindToolCall,
			TraceID:          traceIDFromContext(execCtx),
			ToolName:         req.ToolName,
			TurnIndex:        GetTurnIndex(execCtx),
			Input:            req.Args,
			Output:           result.Data,
			Error:            result.Error,
			DurationMs:       completed.Sub(start).Milliseconds(),
			StartedAt:        &start,
			CompletedAt:      &completed,
			DurationMeasured: true,
			Status:           status,
		})
		if tc := GetToolContext(execCtx); tc != nil {
			ev.AgentID = tc.AgentID
			ev.SessionID = tc.SessionID
			ev.CustomerID = tc.CustomerID
			ev.CallerID = tc.CallerID
		}
		ToolTraceSink(execCtx, ev)
	}
	return ExecuteResult{ToolResult: result, Err: err}
}

func (e *ToolExecutor) getOrBuildHandler(tenantID uint, snapshot toolSnapshot) ToolHandler {
	key := toolHandlerKey{tenantID: tenantID, registry: snapshot.registry, name: snapshot.name}
	e.mu.RLock()
	if entry, ok := e.cache[key]; ok && entry.generation == snapshot.generation {
		e.mu.RUnlock()
		return entry.handler
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	entry, exists := e.cache[key]
	if exists && entry.generation == snapshot.generation {
		return entry.handler
	}
	h := e.buildHandler(snapshot.tool)
	// 旧在途快照仍可执行，但不能把已经缓存的新代际覆盖回旧代际。
	if !exists || entry.generation < snapshot.generation {
		e.cache[key] = toolHandlerEntry{generation: snapshot.generation, handler: h}
	}
	return h
}

func (e *ToolExecutor) buildHandler(tool Tool) ToolHandler {
	raw := func(ctx context.Context, args map[string]any) (ToolResult, error) {
		if e.config.AdmissionChecker != nil {
			if err := e.config.AdmissionChecker.CheckToolAdmission(ctx, tool.Name()); err != nil {
				return ErrorResult(tool.Name(), err), err
			}
		}
		start := time.Now()
		r, err := tool.Execute(ctx, args)
		dur := time.Since(start)
		if r.ToolName == "" {
			r.ToolName = tool.Name()
		}
		if r.ExecutedAt.IsZero() {
			r.ExecutedAt = start
		}
		if r.Timing.DurationMs == 0 {
			r.Timing.DurationMs = dur.Milliseconds()
		}
		return r, err
	}

	timeout := e.config.DefaultTimeout
	policy := e.config.RetryPolicy
	if e.retryPolicies != nil {
		policy = e.retryPolicies.Get(tool.Name())
	}
	if o, ok := e.overrides[tool.Name()]; ok {
		if o.Timeout > 0 {
			timeout = o.Timeout
		}
		if o.MaxRetries >= 0 {
			policy = NewExponentialBackoffPolicy(
				o.MaxRetries+1,
				func() time.Duration {
					if o.BaseDelay > 0 {
						return o.BaseDelay
					}
					return 100 * time.Millisecond
				}(),
				10*time.Second,
			)
		}
	}

	chain := BuildChainWithBreakerDecorator(raw,
		e.config.PermissionChecker,
		e.config.RateLimiter,
		e.circuitBreakerDecorator(),
		policy,
		timeout,
		e.config.AuditLogger,
		e.config.CostTracker,
	)
	if e.config.FeedbackSink != nil {
		chain = FeedbackCollectorDecorator(e.config.FeedbackSink)(chain)
	}
	if IsApprovalGatedTool(tool) {
		// 审批门放在整条链之外（含 feedback）：被拒的冷触达/高危写不消耗限流令牌、不进重试、
		// 不被 audit 记成"执行过一次外发"、也不产生工具反馈（留痕走 checker 自己的 OnDecision）。
		// shadow 态这一层纯透传；block 态开始真拦，观察期攒下的 would_deny 与
		// 阻断期的实际拦截量因此可比。
		//
		// F-S063-03：判据从"外部 checker 非 nil 且冷触达"扩为 IsApprovalGatedTool。
		// checker 为 nil 时高危写不会因此被跳过——checkToolApproval 按全局 checker /
		// 服务端策略决定，未接线即 fail-closed（冷触达仍保持既有 fail-open）。
		chain = ApprovalGateDecorator(tool, e.config.ApprovalChecker, e.config.ApprovalShadow)(chain)
	}
	if e.config.RiskGrants != nil && e.config.RiskObserver != nil {
		// 分级判定放在比审批门还外层：它要观察到的是"有人发起了这次调用"，
		// 与调用最终被审批门拒掉还是被执行无关；挪到里层会让被审批拒掉的高危调用
		// 从 would_deny 统计里消失。RiskEnforce=false（默认）时这一层永远透传，
		// 外层与否不改变任何放行结果。
		if e.config.RiskEnforce {
			chain = RiskGateBlockDecorator(tool, e.config.RiskGrants, e.config.RiskObserver)(chain)
		} else {
			chain = RiskGateDecorator(tool, e.config.RiskGrants, e.config.RiskObserver)(chain)
		}
	}
	return chain
}

// circuitBreakerDecorator 按配置选出熔断装饰器；未接熔断时返回 nil，
// 使 BuildChainWithBreakerDecorator 退化为 BuildDefaultChain。
func (e *ToolExecutor) circuitBreakerDecorator() ToolDecorator {
	if e.config.CircuitBreaker == nil {
		return nil
	}
	if e.config.CircuitBreakerShadow {
		return CircuitBreakerShadowDecorator(e.config.CircuitBreaker, e.config.OnCircuitDecision)
	}
	return CircuitBreakerDecoratorWithObserver(e.config.CircuitBreaker, e.config.OnCircuitDecision)
}

// BatchExecuteRequest 批量执行请求
type BatchExecuteRequest struct {
	Requests       []ExecuteRequest `json:"requests"`
	Parallel       bool             `json:"parallel"`
	MaxConcurrency int              `json:"max_concurrency,omitempty"`
	StopOnError    bool             `json:"stop_on_error,omitempty"`
}

// BatchExecuteResponse 批量执行响应
type BatchExecuteResponse struct {
	Results         []ExecuteResult `json:"results"`
	SuccessCount    int             `json:"success_count"`
	FailedCount     int             `json:"failed_count"`
	TotalDurationMs int64           `json:"total_duration_ms"`
}

// BatchExecute 批量执行工具
func (e *ToolExecutor) BatchExecute(ctx context.Context, req BatchExecuteRequest) BatchExecuteResponse {
	start := time.Now()
	n := len(req.Requests)
	if n == 0 {
		return BatchExecuteResponse{}
	}

	results := make([]ExecuteResult, n)

	if req.Parallel {

		var sem chan struct{}
		if req.MaxConcurrency > 0 {
			sem = make(chan struct{}, req.MaxConcurrency)
		}
		var wg sync.WaitGroup
		for i, r := range req.Requests {
			wg.Add(1)
			if sem != nil {
				sem <- struct{}{}
			}
			// utils.SafeGo 收口（Go 1.22+ 循环变量逐迭代语义下闭包捕获与原参数传递等价）：
			// 并行工具执行体 panic 不击穿进程，该结果槽保留零值由 wg.Wait 后既有汇总逻辑兜底
			utils.SafeGo(ctx, "tooluse.executor.parallel", func(ctx context.Context) {
				defer wg.Done()
				if sem != nil {
					defer func() { <-sem }()
				}
				results[i] = e.Execute(ctx, r)
			})
		}
		wg.Wait()
	} else {
		for i, r := range req.Requests {
			results[i] = e.Execute(ctx, r)
			if req.StopOnError && results[i].Err != nil {
				for j := i + 1; j < n; j++ {
					results[j] = ExecuteResult{
						ToolResult: ErrorResult(r.ToolName, fmt.Errorf("skipped due to previous error")),
						Err:        fmt.Errorf("skipped due to previous error"),
					}
				}
				break
			}
		}
	}

	resp := BatchExecuteResponse{
		Results:         results,
		TotalDurationMs: time.Since(start).Milliseconds(),
	}
	for _, r := range results {
		if r.Err == nil && r.Success {
			resp.SuccessCount++
		} else {
			resp.FailedCount++
		}
	}
	return resp
}

// LLMToolCall LLM 返回的 tool_call（OpenAI 兼容格式）
type LLMToolCall struct {
	ID       string          `json:"id"`
	Function LLMToolFunction `json:"function"`
}

// LLMToolFunction LLM 工具调用 function 部分
type LLMToolFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// LLMToolResult 工具执行结果（回传给 LLM 的格式）
type LLMToolResult struct {
	ToolCallID string          `json:"tool_call_id"`
	Content    string          `json:"content"`
	Success    bool            `json:"success"`
	Card       *model.RichCard `json:"card,omitempty"`
}

// DispatchByLLMToolCall 根据 LLM 返回的 tool_call 调度执行
// 一次接收多个 tool_call，并发执行，返回每个 tool_call 的结果
//
// 并发上限见 MaxConcurrent()：防止 LLM 一次返回大量 tool_calls 时打爆下游服务。
func (e *ToolExecutor) DispatchByLLMToolCall(ctx context.Context, toolCalls []LLMToolCall, toolCtx *ToolContext) []LLMToolResult {
	if len(toolCalls) == 0 {
		return nil
	}
	turnIdx := nextTurnIndex(ctx)
	dispatchCtx := WithTurnIndex(ctx, turnIdx)
	agentID := ""
	if toolCtx != nil {
		agentID = toolCtx.AgentID
	}
	start := time.Now()
	results := make([]LLMToolResult, len(toolCalls))

	sem := make(chan struct{}, MaxConcurrent())
	var wg sync.WaitGroup
	for i, call := range toolCalls {
		wg.Add(1)
		sem <- struct{}{}
		// utils.SafeGo 收口（Go 1.22+ 循环变量逐迭代语义下闭包捕获与原参数传递等价）：
		// 并行 LLM 工具调用（HTTP/JSON）panic 不击穿进程，结果槽零值由既有汇总兜底
		utils.SafeGo(dispatchCtx, "tooluse.executor.llmCall", func(_ context.Context) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = e.executeSingleLLMToolCall(dispatchCtx, call, toolCtx)
		})
	}
	wg.Wait()
	completed := time.Now()
	turnStatus := tracing.StatusOk
	turnErr := ""
	if dispatchCtx.Err() != nil {
		turnStatus = tracing.StatusAbnormal
		turnErr = dispatchCtx.Err().Error()
	} else {
		for _, r := range results {
			if !r.Success {
				turnStatus = tracing.StatusAbnormal
				break
			}
		}
	}
	if ToolTraceSink != nil {
		ev := redactToolTraceEvent(tracing.ToolTraceEvent{
			Kind:             model.SpanKindAgentTurn,
			TraceID:          traceIDFromContext(dispatchCtx),
			AgentID:          agentID,
			TurnIndex:        turnIdx,
			Input:            map[string]any{"tool_calls": len(toolCalls)},
			DurationMs:       completed.Sub(start).Milliseconds(),
			StartedAt:        &start,
			CompletedAt:      &completed,
			DurationMeasured: true,
			Status:           turnStatus,
			Error:            turnErr,
		})
		if turnStatus == tracing.StatusAbnormal && turnErr == "" {
			for _, r := range results {
				if !r.Success {
					if er := extractToolError(r); er != "" {
						ev.Error = er
					}
					break
				}
			}
		}
		ToolTraceSink(dispatchCtx, ev)
	}
	return results
}

func extractToolError(r LLMToolResult) string {
	if r.Content == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(r.Content), &m); err != nil {
		return ""
	}
	if e, ok := m["error"]; ok {
		if s, ok := e.(string); ok {
			return s
		}
	}
	return ""
}

func mustToolErrorJSON(code, msg string) string {
	b, err := json.Marshal(map[string]string{"error": msg, "error_code": code})
	if err != nil {
		return fmt.Sprintf(`{"error":%s,"error_code":%s}`, quoteJSON(msg), quoteJSON(code))
	}
	return string(b)
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func (e *ToolExecutor) executeSingleLLMToolCall(ctx context.Context, call LLMToolCall, toolCtx *ToolContext) LLMToolResult {
	args := make(map[string]any)
	if call.Function.Arguments != "" {
		if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
			return LLMToolResult{
				ToolCallID: call.ID,

				Content: mustToolErrorJSON(ToolErrInvalidParams, fmt.Sprintf("arguments JSON 解析失败：%s", err.Error())),
				Success: false,
			}
		}
	}
	if err := e.preflightToolCall(ctx, call.Function.Name); err != nil {
		return LLMToolResult{
			ToolCallID: call.ID,
			Content:    mustToolErrorJSON(ClassifyToolError(err), fmt.Sprintf("preflight_check_failed: %s", err.Error())),
			Success:    false,
		}
	}
	execResult := e.Execute(ctx, ExecuteRequest{
		ToolName: call.Function.Name,
		Args:     args,
		ToolCtx:  toolCtx,
	})
	content, _ := json.Marshal(execResult.ToolResult)
	contentStr := string(content)

	maxContentLen := MaxContentLen()
	if len(contentStr) > maxContentLen {
		originalLen := len(contentStr)
		contentStr = contentStr[:maxContentLen] + fmt.Sprintf(`...[truncated, original_size=%d]`, originalLen)
	}
	return LLMToolResult{
		ToolCallID: call.ID,
		Content:    contentStr,
		Success:    execResult.Err == nil && execResult.Success,
		Card:       execResult.ToolResult.Card,
	}
}

// ExecuteByName 便捷执行：直接传 toolName + args
func (e *ToolExecutor) ExecuteByName(ctx context.Context, toolName string, args map[string]any) (ToolResult, error) {
	r := e.Execute(ctx, ExecuteRequest{
		ToolName: toolName,
		Args:     args,
	})
	return r.ToolResult, r.Err
}

// ExecuteByNameWithCtx 便捷执行：带 ToolContext
func (e *ToolExecutor) ExecuteByNameWithCtx(ctx context.Context, toolName string, args map[string]any, toolCtx *ToolContext) (ToolResult, error) {
	r := e.Execute(ctx, ExecuteRequest{
		ToolName: toolName,
		Args:     args,
		ToolCtx:  toolCtx,
	})
	return r.ToolResult, r.Err
}

// ListAvailableTools 列出所有可用工具（排除被 disabled 的）
func (e *ToolExecutor) ListAvailableTools() []Tool {
	all := e.registry.List()
	out := make([]Tool, 0, len(all))
	for _, t := range all {
		if o, ok := e.GetOverride(t.Name()); ok && o.Disabled {
			continue
		}
		out = append(out, t)
	}
	return out
}

// ListAvailableToolsForTenant 在本执行器注册表的基础上并入当前请求租户的
// 叠加层工具（custom_tools / mcp_servers），多租户下每个租户只看到自己的。
// 与 Execute 的取用顺序一致：注册表内优先（生产里即全局内置），租户工具只补缺。
func (e *ToolExecutor) ListAvailableToolsForTenant(ctx context.Context) []Tool {
	all := e.registry.List()
	if tid := ScopeFor(ctx); tid > 0 {
		seen := make(map[string]struct{}, len(all))
		for _, t := range all {
			seen[t.Name()] = struct{}{}
		}
		for _, t := range ListTenantTools(tid) {
			if _, dup := seen[t.Name()]; !dup {
				all = append(all, t)
			}
		}
	}
	out := make([]Tool, 0, len(all))
	for _, t := range all {
		if o, ok := e.GetOverride(t.Name()); ok && o.Disabled {
			continue
		}
		out = append(out, t)
	}
	return out
}

// ListAvailableLLMFunctions 列出所有可用工具的 LLM Function Calling 格式
func (e *ToolExecutor) ListAvailableLLMFunctions() []LLMFunction {
	tools := e.ListAvailableTools()
	out := make([]LLMFunction, 0, len(tools))
	for _, t := range tools {
		out = append(out, ToLLMFunction(t))
	}
	return out
}

// ListAvailableLLMFunctionsForTenant 同 ListAvailableLLMFunctions，但按请求租户合并叠加层工具。
func (e *ToolExecutor) ListAvailableLLMFunctionsForTenant(ctx context.Context) []LLMFunction {
	tools := e.ListAvailableToolsForTenant(ctx)
	out := make([]LLMFunction, 0, len(tools))
	for _, t := range tools {
		out = append(out, ToLLMFunction(t))
	}
	return out
}

var (
	globalExecutor     *ToolExecutor
	globalExecutorOnce sync.Once
)

// InitGlobalExecutor 初始化全局执行器（应用启动时调用一次）
func InitGlobalExecutor(registry *ToolRegistry, config ToolExecutorConfig) {
	globalExecutorOnce.Do(func() {
		globalExecutor = NewToolExecutor(registry, config)
	})
}

// GetGlobalExecutor 获取全局执行器
// 必须先调用 InitGlobalExecutor 初始化，否则返回 nil
func GetGlobalExecutor() *ToolExecutor {
	return globalExecutor
}

func (e *ToolExecutor) preflightToolCall(ctx context.Context, toolName string) error {
	if toolName == "" {
		return fmt.Errorf("tool_name is empty")
	}
	// 与 Execute 同一解析顺序：内置注册表优先，未命中时回落「当前请求租户」的
	// 叠加层（F-S063-05）。旧实现只查 e.registry，导致 ListAvailableLLMFunctionsForTenant
	// 广告出去的租户 custom/MCP 工具在派发时被 preflight 判成 not registered。
	if _, err := e.registry.getSnapshot(toolName); err != nil {
		if _, terr := getToolSnapshotForTenant(ctx, toolName); terr != nil {
			return fmt.Errorf("tool %q not registered", toolName)
		}
	}
	if o, ok := e.GetOverride(toolName); ok && o.Disabled {
		return fmt.Errorf("tool %q is disabled", toolName)
	}
	return nil
}

// SetGlobalExecutor 替换全局执行器（用于测试 / 热重载）
func SetGlobalExecutor(exec *ToolExecutor) {
	globalExecutor = exec
}

// DefaultMaxConcurrent 并发执行多个 tool_call 时的并发上限兜底值。
// 5 是权衡过的：足够覆盖常见业务场景（如 customer.search + order.query 并行），
// 又不至于让单次工具调用把所有下游配额一次吃掉。
const DefaultMaxConcurrent = 5

// DefaultMaxContentLen 单个工具结果回灌给模型前的最大字节数兜底值。
// 超出的部分会截断并附 original_size，模型据此知道结果被切过。
const DefaultMaxContentLen = 4000

var (
	maxConcurrentProvider func() int
	maxContentLenProvider func() int
)

// SetMaxConcurrentProvider 注入并发上限；传 nil 视为不注入。
func SetMaxConcurrentProvider(fn func() int) { maxConcurrentProvider = fn }

// SetMaxContentLenProvider 注入工具结果截断上限；传 nil 视为不注入。
func SetMaxContentLenProvider(fn func() int) { maxContentLenProvider = fn }

// MaxConcurrent 生效的并发上限。非正值一律回落兜底——信号量容量为 0 会让
// 每个 goroutine 永久阻塞在 sem <- struct{}{} 上，整个并发执行直接挂死。
func MaxConcurrent() int {
	if p := maxConcurrentProvider; p != nil {
		if n := p(); n > 0 {
			return n
		}
	}
	return DefaultMaxConcurrent
}

// MaxContentLen 生效的工具结果截断上限。非正值一律回落兜底——上限 0 会把每个
// 工具结果都削成只剩一条截断尾注，模型拿到的等于没有结果。
func MaxContentLen() int {
	if p := maxContentLenProvider; p != nil {
		if n := p(); n > 0 {
			return n
		}
	}
	return DefaultMaxContentLen
}

package llm

import (
	"context"
	"errors"
	"fmt"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	textutil "hivemtk-user/internal/pkg/utils/text"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type DispatchScenario string

const (
	ScenarioIntentRecognize DispatchScenario = "intent_recognize"

	ScenarioSOPReply DispatchScenario = "sop_reply"

	ScenarioObjection DispatchScenario = "objection"

	ScenarioFriendlyChat DispatchScenario = "friendly_chat"

	ScenarioLongSummary DispatchScenario = "long_summary"

	ScenarioHighQuality DispatchScenario = "high_quality"

	ScenarioLowCost DispatchScenario = "low_cost"

	ScenarioJevChoice DispatchScenario = "jev_choice"
)

type ProviderConfig struct {
	Name    string `json:"name"`
	APIKey  string `json:"api_key"`
	BaseURL string `json:"base_url"`
	APIType string `json:"api_type"`
	Model   string `json:"model"`
	// CostPer1k 单一单价（元 / 1k token，**不分输入输出**），为兼容旧口径保留：
	// 一次调用总价 = totalTokens/1000 × CostPer1k，再按 token 比例劈成输入/输出部分，
	// 数学上等价于输入输出同价。只填 CostPer1k 的 provider 仍按此口径计算，
	// 见 EffectiveInputCostPer1k / EffectiveOutputCostPer1k。
	CostPer1k float64 `json:"cost_per_1k"`
	// CostPer1kInput / CostPer1kOutput 分别计价单价（元 / 1k token）。
	// 任一为 0 时回落到 CostPer1k（见 Effective*）。
	CostPer1kInput  float64 `json:"cost_per_1k_input,omitempty"`
	CostPer1kOutput float64 `json:"cost_per_1k_output,omitempty"`
	// Source provider 来源：self=商户自带 Key（不计费）/ platform=平台垫资（计量）
	Source string `json:"source,omitempty"`
	// PlanCode 绑定的平台套餐（一期不用计量字段，二期用）
	PlanCode      string   `json:"plan_code,omitempty"`
	AvgLatencyMs  int      `json:"avg_latency_ms"`
	QualityScore  float64  `json:"quality_score"`
	MaxRPM        int      `json:"max_rpm"`
	MaxTPM        int      `json:"max_tpm"`
	Enabled       bool     `json:"enabled"`
	NoFC          bool     `json:"no_fc,omitempty"`
	DisplayName   string   `json:"display_name,omitempty"`
	Vendor        string   `json:"vendor,omitempty"`
	Tags          []string `json:"tags,omitempty"`
	ContextWindow int      `json:"context_window,omitempty"`

	MaxInputTokens         int      `json:"max_input_tokens,omitempty"`
	ProtocolInputLimit     int      `json:"protocol_input_limit,omitempty"`
	MaxOutputTokens        int      `json:"max_output_tokens,omitempty"`
	ReasoningReserveTokens int      `json:"reasoning_reserve_tokens,omitempty"`
	OutputSemantics        string   `json:"output_semantics,omitempty"`
	CacheMode              string   `json:"cache_mode,omitempty"`
	CacheMinTokens         int      `json:"cache_min_tokens,omitempty"`
	CacheTTLSeconds        int      `json:"cache_ttl_seconds,omitempty"`
	SessionMode            string   `json:"session_mode,omitempty"`
	NativeSessionAllowed   bool     `json:"native_session_allowed,omitempty"`
	StoreMode              string   `json:"store_mode,omitempty"`
	AllowedRegions         []string `json:"allowed_regions,omitempty"`
	SupportsIdempotencyKey bool     `json:"supports_idempotency_key,omitempty"`
	MaxRequestBytes        int64    `json:"max_request_bytes,omitempty"`
	RequestTimeoutSeconds  int      `json:"request_timeout_seconds,omitempty"`
	RouteMode              string   `json:"route_mode,omitempty"`
	ReliabilityTier        string   `json:"reliability_tier,omitempty"`
	Protocol               string   `json:"protocol,omitempty"`

	// KeyInvalid 表示库里存的 API Key 用当前主密钥解不开（主密钥轮换 / 多实例
	// 配置不一致）。此时 APIKey 已被置空——不置空的话上游只会回一个 401，
	// 运维看到的信息量等于零。置位后调用前显式回报可执行文案，前端也会打标。
	KeyInvalid bool `json:"key_invalid,omitempty"`

	// TenantID provider 归属租户（F-S090-01 / F-S069-05）。
	// 0 = 平台装配（config.yaml）；tenant.DefaultTenantID = 平台运营方配置，
	// 对该实例所有租户可见；其他值 = 该租户私有，只允许本租户请求选中。
	// 旧版仅内存字段，不从 llm_providers 的 tenant_id 列回写以外的地方赋值。
	TenantID uint `json:"tenant_id,omitempty"`
	// AllowPrivateBaseURL 允许私网基址（平台自有 provider：本地推理/内网网关）。
	// 租户创建的 provider 恒为 false（F-S090-02）。
	AllowPrivateBaseURL bool `json:"-"`
}

type ScenarioRoute struct {
	Scenario    DispatchScenario `json:"scenario"`
	Provider    string           `json:"provider"`
	Fallbacks   []string         `json:"fallbacks"`
	CostWeight  int              `json:"cost_weight"`
	MaxLatency  int              `json:"max_latency"`
	MinQuality  float64          `json:"min_quality"`
	Version     int              `json:"version"`
	Weight      int              `json:"weight"`
	CanaryKey   string           `json:"canary_key,omitempty"`
	CanaryRoute *ScenarioRoute   `json:"canary_route,omitempty"`
}

type Dispatcher struct {
	mu             sync.RWMutex
	providers      map[string]*ProviderConfig
	routes         map[DispatchScenario]*ScenarioRoute
	llmService     *LLMService
	rpmCounter     map[string]*rpmBucket
	reactAdapter   *ReActAdapter
	reactAdapterMu sync.Once
	testMode       atomic.Bool
}

func NewDispatcher(llmService *LLMService) *Dispatcher {
	d := newDispatcherBase(llmService)
	d.registerDefaultProviders()
	d.registerDefaultRoutes()
	return d
}

func NewDispatcherFromConfig(cfg config.AppConfig) *Dispatcher {

	timeoutSec := cfg.Inference.LLM.TimeoutSeconds
	if timeoutSec <= 0 {
		timeoutSec = 180
	}

	setDefaultHTTPTimeout(time.Duration(timeoutSec) * time.Second)
	d := newDispatcherBase(NewLLMService())
	d.registerLocalProvider(cfg.Inference.LLM)
	d.registerCloudProvidersFromConfig(cfg.Inference.LLM)
	d.registerLocalFirstRoutes(cfg.Inference.LLM.PrimaryProvider, timeoutSec*1000)
	return d
}

func (d *Dispatcher) AddProvider(p ProviderConfig) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.providers[p.Name] = &p
}

func (d *Dispatcher) SetRoute(r ScenarioRoute) ScenarioRoute {
	d.mu.Lock()
	defer d.mu.Unlock()
	prev, hasPrev := d.routes[r.Scenario]
	if r.Version == 0 {
		if hasPrev {
			r.Version = prev.Version + 1
		} else {
			r.Version = 1
		}
	}
	cp := r
	d.routes[r.Scenario] = &cp
	return cp
}

// providerWithGlobalOverride 返回本次调用实际使用的 provider 副本。
// 参数中心的管理端全局覆盖是热更新配置，不能写回注册表（会影响熔断/限流计数
// 与下一次没有覆盖时的恢复），因此每个候选在这里做一次不可变投影。
func providerWithGlobalOverride(registered *ProviderConfig) *ProviderConfig {
	if registered == nil {
		return nil
	}
	effective := *registered
	o := GetGlobalLLMOverride()
	if o == nil || !o.Enabled || strings.TrimSpace(o.BaseURL) == "" {
		return &effective
	}
	effective.BaseURL = strings.TrimSpace(o.BaseURL)
	effective.Model = strings.TrimSpace(o.Model)
	effective.APIKey = o.APIKey
	if p := strings.ToLower(strings.TrimSpace(o.APIType)); p != "" {
		effective.APIType = p
	} else {
		effective.APIType = "openai"
	}
	// 全局覆盖自带 key 且直连，避免被路由候选的 platform 来源强制送进代理。
	effective.Source = "self"
	effective.RouteMode = RouteModeDirect
	effective.KeyInvalid = false
	effective.Enabled = true
	// 覆盖值是平台运营方在参数中心配置的（可能指向内网网关），按平台自有
	// provider 对待：允许私网基址、对所有租户可见。
	effective.AllowPrivateBaseURL = true
	effective.TenantID = 0
	return &effective
}

func (d *Dispatcher) Dispatch(ctx context.Context, req DispatchRequest) (*DispatchResult, error) {
	// 空接收者保护：本类型指针常被塞进接口（例如 trace_learning.InsightLLM），
	// Go 里「值为 nil 的具名指针」装进接口后接口本身**非 nil**（typed-nil 陷阱），
	// 调用方惯用的 `if iface == nil` 判断失效，会把空指针一路带到方法体内炸掉。
	// 在方法入口兜底可一次性覆盖全部调用点。
	if d == nil {
		return nil, errors.New("llm dispatcher is nil")
	}
	// JSONMode 的调用点不止 DispatchStructured：意图/画像/检测等直连 Dispatch
	// 也带 JSONMode=true。OpenAI 兼容网关要求 messages 出现小写 "json"，
	// 在唯一出口统一兜底，避免逐调用点漏改。
	if req.JSONMode {
		ensureJSONWordForJSONMode(&req)
	}
	d.mu.RLock()
	route, ok := d.routes[req.Scenario]
	if !ok {
		d.mu.RUnlock()
		return nil, fmt.Errorf("no route for scenario: %s", req.Scenario)
	}
	d.mu.RUnlock()

	activeRoute := route
	if canary := DecideCanaryRoute(route, req.CanaryKey); canary != nil {
		activeRoute = canary
	}
	// 存量调用点尚未显式携带 ExecutionScenarioID 时按路由档位补一个确定值，
	// 避免新加的执行场景校验把旧链路全部拒绝；显式值仍然严格校验。
	fillLegacyExecutionScenario(&req)
	cacheRequest := req
	responseCacheKey := d.scopedResponseCacheKey(ctx, cacheRequest)
	// 只修改这次调用的局部副本；兼容调用方原有 CacheKey 生成接口。
	req.CacheKey = responseCacheKey

	if req.CacheKey != "" && req.CacheTTL > 0 {
		if c, hit := d.getCache(ctx, req.CacheKey); hit {

			if !d.testMode.Load() {

				ctid := ""
				if c := tracing.CarrierFromContext(ctx); c != nil {
					ctid = c.TraceID
				}
				if ctid == "" {
					ctid = tracing.TraceIDFromContext(ctx)
				}
				cacheEntry := &LogEntry{
					TraceID:          ctid,
					Scenario:         req.Scenario,
					Provider:         "cache",
					Model:            "cache",
					Success:          true,
					FromCache:        true,
					Source:           SourceCache,
					TokenSource:      TokenSourceActual,
					ScenarioProvider: string(req.Scenario) + "|cache",
					InternalLang:     req.InternalLang,
					TargetLang:       req.TargetLang,
					CrossLingual:     req.CrossLingual,
					GlossaryVersion:  req.GlossaryVersion,
					CacheHit:         req.CacheKey != "",
				}
				LogRoutingDecision(ctx, cacheEntry)
			}
			return &DispatchResult{Provider: "cache", Model: "cache", Content: c, FromCache: true}, nil
		}
	}

	candidates := []string{activeRoute.Provider}
	candidates = append(candidates, activeRoute.Fallbacks...)

	if (req.FanOut == nil || !req.FanOut.Enable) && req.Scenario == ScenarioHighQuality {
		if fanoutVoteEnabled() {
			if len(candidates) >= 2 {
				req.FanOut = &FanOutConfig{Enable: true, Strategy: "vote", Timeout: 8 * time.Second}
			}
		}
	}
	if req.FanOut != nil && req.FanOut.Enable && len(candidates) >= 2 {
		return d.dispatchFanOut(ctx, req, activeRoute, candidates)
	}

	traceID := ""
	if c := tracing.CarrierFromContext(ctx); c != nil {
		traceID = c.TraceID
	}
	if traceID == "" {
		traceID = tracing.TraceIDFromContext(ctx)
	}

	logger.Infof("[LLM] dispatch scenario=%s candidates=%v provider=%q fallbacks=%v minQuality=%.2f maxLatency=%d",
		req.Scenario, candidates, activeRoute.Provider, activeRoute.Fallbacks, activeRoute.MinQuality, activeRoute.MaxLatency)

	var lastErr error
	attempted := 0
	reqTenantID, _ := tenant.FromContext(ctx)
	for _, providerName := range candidates {
		d.mu.RLock()
		registered, exists := d.providers[providerName]
		d.mu.RUnlock()
		if !exists {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=not_in_registry", req.Scenario, providerName)
			continue
		}
		// F-S090-01：租户私有 provider 只能被本租户请求选中；平台装配
		// （TenantID=0）与平台运营方（DefaultTenantID）的 provider 对所有租户可见。
		if !ProviderVisibleToTenant(registered.TenantID, reqTenantID) {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=tenant_mismatch", req.Scenario, providerName)
			continue
		}
		provider := providerWithGlobalOverride(registered)
		if !provider.Enabled {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=disabled", req.Scenario, providerName)
			continue
		}
		// 平台垫资 provider 在「平台未配置」时直接跳过候选，让调度走 fallback：
		// 否则平台地址没配（离线部署、或平台改域名）时这些 provider 仍 Enabled，
		// 每次派发都发一次注定失败的请求，用户看到"AI 一直报错"而真实原因是平台没连上。
		if provider.IsPlatformProvider() && !IsPlatformProxyConfigured() {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=platform_not_configured",
				req.Scenario, providerName)
			continue
		}

		if activeRoute.MinQuality > 0 && provider.QualityScore < activeRoute.MinQuality {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=min_quality score=%.2f need=%.2f",
				req.Scenario, providerName, provider.QualityScore, activeRoute.MinQuality)
			continue
		}
		if activeRoute.MaxLatency > 0 && provider.AvgLatencyMs > activeRoute.MaxLatency {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=max_latency avg=%dms limit=%dms",
				req.Scenario, providerName, provider.AvgLatencyMs, activeRoute.MaxLatency)
			continue
		}

		if fo := GetGlobalFailover(); fo != nil && fo.IsCircuitOpen(providerName) {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=circuit_open", req.Scenario, providerName)
			continue
		}

		if !d.allowRequest(providerName, provider.MaxRPM) {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=rpm_limit max_rpm=%d",
				req.Scenario, providerName, provider.MaxRPM)
			continue
		}

		if provider.ContextWindow > 0 {
			estimatedTokens := estimateRequestTokens(req)
			if estimatedTokens > provider.ContextWindow {
				logger.Warnf("[LLM] context_window_exceeded provider=%s model=%s tokens=%d/%d, auto skip to next fallback",
					provider.Name, provider.Model, estimatedTokens, provider.ContextWindow)
				continue
			}
		}

		attempted++
		result, err := d.callProvider(ctx, provider, req, activeRoute)
		if err != nil {
			lastErr = err

			if d.testMode.Load() {
				continue
			}

			if fo := GetGlobalFailover(); fo != nil {
				fo.RecordFailure(providerName, err)
			}

			logger.Warnf("[LLM Fallback] scenario=%s provider=%s trace_id=%s failed (attempt %d/%d): %v",
				req.Scenario, providerName, traceID, attempted, len(candidates), err)

			AlertProviderFailure(string(req.Scenario), providerName, err, traceID)

			isFallback := attempted > 1
			failEntry := NewLogEntry(req.Scenario, provider, provider.Model,
				0, 0, 0, 0, 0, false, err.Error(), false, isFallback, traceID, "", SourceFallback)
			failEntry.InternalLang = req.InternalLang
			failEntry.TargetLang = req.TargetLang
			failEntry.CrossLingual = req.CrossLingual
			failEntry.GlossaryVersion = req.GlossaryVersion
			failEntry.CacheHit = req.CacheKey != ""
			LogRoutingDecision(ctx, failEntry)
			continue
		}

		if attempted > 1 {
			logger.Infof("[LLM Fallback] scenario=%s succeeded on provider=%s (after %d attempts) trace_id=%s",
				req.Scenario, providerName, attempted, traceID)
		}

		if d.testMode.Load() {
			return result, nil
		}

		AlertProviderSuccess(string(req.Scenario), providerName, traceID)

		if fo := GetGlobalFailover(); fo != nil {
			fo.RecordSuccess(providerName, int64(result.LatencyMs))
		}
		if req.CacheKey != "" && req.CacheTTL > 0 && d.scopedResponseCacheKey(ctx, cacheRequest) == responseCacheKey {
			d.setCache(ctx, req.CacheKey, req.CacheTTL, result.Content)
		}

		isFallback := attempted > 1
		successEntry := NewLogEntry(req.Scenario, provider, result.Model,
			result.Usage.PromptTokens, result.Usage.CompletionTokens, result.Usage.TotalTokens,
			result.Cost, result.LatencyMs, true, "", false, isFallback, traceID, result.Content, SourceDispatch)
		successEntry.InternalLang = req.InternalLang
		successEntry.TargetLang = req.TargetLang
		successEntry.CrossLingual = req.CrossLingual
		successEntry.GlossaryVersion = req.GlossaryVersion
		successEntry.CacheHit = req.CacheKey != ""
		LogRoutingDecision(ctx, successEntry)
		return result, nil
	}

	if attempted == 0 {
		if fb := d.pickGatedFallback(ctx, activeRoute); fb != "" {
			d.mu.RLock()
			registeredFallback, exists := d.providers[fb]
			d.mu.RUnlock()
			if exists {
				provider := providerWithGlobalOverride(registeredFallback)
				logger.Infof("[LLM] scenario=%s 路由候选全部不可用，兜底启用 provider=%s trace_id=%s", req.Scenario, fb, traceID)
				result, err := d.callProvider(ctx, provider, req, activeRoute)
				lastErr = err
				if err == nil {

					if fo := GetGlobalFailover(); fo != nil {
						fo.RecordSuccess(fb, int64(result.LatencyMs))
					}
					AlertProviderSuccess(string(req.Scenario), fb, traceID)
					if req.CacheKey != "" && req.CacheTTL > 0 && d.scopedResponseCacheKey(ctx, cacheRequest) == responseCacheKey {
						d.setCache(ctx, req.CacheKey, req.CacheTTL, result.Content)
					}
					fallbackEntry := NewLogEntry(req.Scenario, provider, result.Model,
						result.Usage.PromptTokens, result.Usage.CompletionTokens, result.Usage.TotalTokens,
						result.Cost, result.LatencyMs, true, "", false, true, traceID, result.Content, SourceDispatch)
					fallbackEntry.InternalLang = req.InternalLang
					fallbackEntry.TargetLang = req.TargetLang
					fallbackEntry.CrossLingual = req.CrossLingual
					fallbackEntry.GlossaryVersion = req.GlossaryVersion
					fallbackEntry.CacheHit = req.CacheKey != ""
					LogRoutingDecision(ctx, fallbackEntry)
					return result, nil
				}
				logger.Warnf("[LLM] scenario=%s 兜底 provider=%s 调用失败: %v", req.Scenario, fb, lastErr)
				AlertProviderFailure(string(req.Scenario), fb, lastErr, traceID)
			}
		}
	}

	if lastErr == nil {

		logger.Warnf("[LLM] scenario=%s 无可用 provider（全部被熔断/限流跳过），返回降级回复 trace_id=%s", req.Scenario, traceID)
		AlertAllProvidersFailed(string(req.Scenario), fmt.Errorf("no available provider"), traceID)
		return degradedReply(req), nil
	}

	logger.Errorf("[LLM Fallback] all providers failed scenario=%s trace_id=%s attempted=%d: %v",
		req.Scenario, traceID, attempted, lastErr)
	AlertAllProvidersFailed(string(req.Scenario), lastErr, traceID)
	return nil, lastErr
}

// OnProviderFailure 实现 AlertHook
func (f AlertHookFunc) OnProviderFailure(scenario, provider string, err error, traceID string) {
	if f.OnFailure != nil {
		f.OnFailure(scenario, provider, err, traceID)
	}
}

// OnProviderSuccess 实现 AlertHook
func (f AlertHookFunc) OnProviderSuccess(scenario, provider, traceID string) {
	if f.OnSuccess != nil {
		f.OnSuccess(scenario, provider, traceID)
	}
}

// OnAllProvidersFailed 实现 AlertHook
func (f AlertHookFunc) OnAllProvidersFailed(scenario string, err error, traceID string) {
	if f.OnAllFailed != nil {
		f.OnAllFailed(scenario, err, traceID)
	}
}

var (
	alertHookMu sync.RWMutex
	alertHook   AlertHook = NoopAlertHook{}
)

// OnProviderFailure 默认空实现
func (NoopAlertHook) OnProviderFailure(string, string, error, string) {}

// OnProviderSuccess 默认空实现
func (NoopAlertHook) OnProviderSuccess(string, string, string) {}

// OnAllProvidersFailed 默认空实现
func (NoopAlertHook) OnAllProvidersFailed(string, error, string) {}

// OnProviderFailure 写 WARN 日志
func (h LoggingAlertHook) OnProviderFailure(scenario, provider string, err error, traceID string) {
	logger.Warnf("[LLM Alert] provider failure scenario=%s provider=%s trace_id=%s err=%v",
		scenario, provider, traceID, err)
	if h.OnFailure != nil {
		h.OnFailure(scenario, provider, traceID, err)
	}
}

// OnProviderSuccess 写 INFO 日志
func (h LoggingAlertHook) OnProviderSuccess(scenario, provider, traceID string) {
	logger.Infof("[LLM Alert] provider recovered scenario=%s provider=%s trace_id=%s",
		scenario, provider, traceID)
	if h.OnSuccess != nil {
		h.OnSuccess(scenario, provider, traceID)
	}
}

// OnAllProvidersFailed 写 ERROR 日志
func (h LoggingAlertHook) OnAllProvidersFailed(scenario string, err error, traceID string) {
	logger.Errorf("[LLM Alert] all providers FAILED scenario=%s trace_id=%s err=%v",
		scenario, traceID, err)
	if h.OnAllFailed != nil {
		h.OnAllFailed(scenario, traceID, err)
	}
}

func (s *InMemoryAlertSink) record(ev AlertEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.buffer) >= s.cap {

		s.buffer = s.buffer[1:]
	}
	s.buffer = append(s.buffer, ev)
}

// OnProviderFailure 累计失败
func (s *InMemoryAlertSink) OnProviderFailure(scenario, provider string, err error, traceID string) {
	s.record(AlertEvent{
		Time: time.Now(), Severity: "warn", Scenario: scenario,
		Provider: provider, TraceID: traceID, Message: err.Error(),
	})
}

// OnProviderSuccess 累计成功（用于计算成功率）
func (s *InMemoryAlertSink) OnProviderSuccess(scenario, provider, traceID string) {
	s.record(AlertEvent{
		Time: time.Now(), Severity: "info", Scenario: scenario,
		Provider: provider, TraceID: traceID, Message: "recovered",
	})
}

// OnAllProvidersFailed 累计全部失败
func (s *InMemoryAlertSink) OnAllProvidersFailed(scenario string, err error, traceID string) {
	s.record(AlertEvent{
		Time: time.Now(), Severity: "error", Scenario: scenario,
		TraceID: traceID, Message: err.Error(),
	})
}

// Drain 消费所有告警（消费后清空）
func (s *InMemoryAlertSink) Drain() []AlertEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AlertEvent, len(s.buffer))
	copy(out, s.buffer)
	s.buffer = s.buffer[:0]
	return out
}

// Snapshot 快照
func (s *InMemoryAlertSink) Snapshot() []AlertEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AlertEvent, len(s.buffer))
	copy(out, s.buffer)
	return out
}
func estimateRequestTokens(req DispatchRequest) int {
	total := textutil.EstimateTokens(req.Prompt) + textutil.EstimateTokens(req.SystemPrompt)
	for _, m := range req.Messages {
		total += textutil.EstimateTokens(m.Content)
	}
	total += len(req.Tools) * 50
	return total
}

// fanOutStrategies 是已实现的 fan-out 策略集合；准入校验与下面的分派共用这一份名单，
// 免得加了新策略却忘了改校验（或反之）。
var fanOutStrategies = []string{"fastest", "vote"}

func fanOutStrategyImplemented(strategy string) bool {
	for _, s := range fanOutStrategies {
		if s == strategy {
			return true
		}
	}
	return false
}

func (d *Dispatcher) dispatchFanOut(ctx context.Context, req DispatchRequest, route *ScenarioRoute, candidates []string) (*DispatchResult, error) {
	// 与 Dispatch 同一套场景预处理：fan-out 也走 callProvider 的
	// applyDispatchCallContext，缺 ExecutionScenarioID 会被判「执行场景非法」。
	fillLegacyExecutionScenario(&req)
	strategy := "fastest"
	timeout := 5 * time.Second
	if req.FanOut.Strategy != "" {
		strategy = req.FanOut.Strategy
	}
	if req.FanOut.Timeout > 0 {
		timeout = req.FanOut.Timeout
	}

	// 准入校验排在并发发起**之前**：否则非法 strategy 要先把两路真请求打完
	// （花钱、吃限流额度、等 timeout），结果全部丢掉再报 "not implemented"。
	if !fanOutStrategyImplemented(strategy) {
		return nil, fmt.Errorf("fan-out strategy %q 不支持（已实现：%s）", strategy, strings.Join(fanOutStrategies, "、"))
	}

	fanCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type fanResult struct {
		r   *DispatchResult
		err error
		idx int
	}

	maxConcurrent := len(candidates)
	if maxConcurrent > 2 {
		maxConcurrent = 2
	}
	ch := make(chan fanResult, maxConcurrent)
	reqTenantID, _ := tenant.FromContext(ctx)
	for i := 0; i < maxConcurrent; i++ {
		providerName := candidates[i]
		d.mu.RLock()
		provider, exists := d.providers[providerName]
		d.mu.RUnlock()
		if !exists || !provider.Enabled || !ProviderVisibleToTenant(provider.TenantID, reqTenantID) {
			ch <- fanResult{idx: i, err: fmt.Errorf("provider %s not available", providerName)}
			continue
		}
		// utils.SafeGo 收口（Go 1.22+ 循环变量逐迭代语义下闭包捕获与原参数传递等价）：
		// provider HTTP/JSON 链 panic 不击穿进程（同包 dispatcher_observability.go 既有惯例）
		utils.SafeGo(fanCtx, "llm.dispatcher.fanout", func(_ context.Context) {
			r, err := d.callProvider(fanCtx, provider, req, route)
			ch <- fanResult{r: r, err: err, idx: i}
		})
	}

	switch strategy {
	case "fastest":
		var lastErr error
		for i := 0; i < maxConcurrent; i++ {
			select {
			case res := <-ch:
				if res.err == nil && res.r != nil {
					logger.Infof("[LLM] fan-out fastest wins provider=%s", candidates[res.idx])
					return res.r, nil
				}
				lastErr = res.err
			case <-fanCtx.Done():
				return nil, fmt.Errorf("fan-out timeout: %w", fanCtx.Err())
			}
		}
		return nil, lastErr
	case "vote":
		results := make([]*DispatchResult, 0, maxConcurrent)
		var lastErr error
		for i := 0; i < maxConcurrent; i++ {
			select {
			case res := <-ch:
				if res.err == nil && res.r != nil {
					results = append(results, res.r)
				} else if res.err != nil {
					lastErr = res.err
				}
			case <-fanCtx.Done():
				return nil, fmt.Errorf("fan-out timeout: %w", fanCtx.Err())
			}
		}
		if len(results) == 0 {
			return nil, lastErr
		}
		winner := d.MultiModelVote(results)
		agreement := float64(1)
		if len(results) > 1 {
			agreement = float64(1) / float64(len(results))
		}
		logger.Infof("[LLM] fan-out vote decided: providers=%d agreement~%.2f winner_provider=%s",
			len(results), agreement, results[0].Provider)
		for _, r := range results {
			if r.Content == winner {
				return r, nil
			}
		}
		return results[0], nil
	default:
		// 正常走不到：上面的准入校验用同一份名单先挡过。留着是为了「往 fanOutStrategies
		// 里加了新名字却忘了实现分支」时报错，而不是静默按 vote 执行。
		return nil, fmt.Errorf("fan-out strategy %q 在名单内但未实现分派分支", strategy)
	}
}

var fanoutVoteEnabledGetter = func() bool { return false }

func fanoutVoteEnabled() bool { return fanoutVoteEnabledGetter() }

// SetFanoutVoteEnabledGetter 装配层注入（config_param 就绪后调用）
func SetFanoutVoteEnabledGetter(fn func() bool) {
	if fn != nil {
		fanoutVoteEnabledGetter = fn
	}
}

// HasHealthyProvider 判断指定场景路由是否有至少一个健康（未熔断且启用）的候选 provider
func (d *Dispatcher) HasHealthyProvider(scenario DispatchScenario) bool {
	if d == nil {
		return false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	route, ok := d.routes[scenario]
	if !ok || route == nil {
		return false
	}
	fo := GetGlobalFailover()
	names := []string{route.Provider}
	names = append(names, route.Fallbacks...)
	for _, name := range names {
		if name == "" {
			continue
		}
		if fo != nil && fo.IsCircuitOpen(name) {
			continue
		}
		if fo != nil {
			if health := fo.GetHealth(name); health != nil {
				if health.Status == ProviderStatusDown || health.Status == ProviderStatusDegraded || health.ConsecutiveFailures >= FailureThreshold() {
					continue
				}
			}
		}
		if p, ok := d.providers[name]; ok && p.Enabled {
			return true
		}
	}
	return false
}

// ProviderVisibleToTenant 判断归属于 providerTenantID 的 provider 能否被
// requestTenantID 的请求选中（F-S090-01）。
//
//   - 单租户/ctx 未绑定租户（0）：不做过滤，沿用既有全局语义。
//   - 平台装配 provider（TenantID=0）与平台运营方 provider（DefaultTenantID）
//     对所有租户可见——它们是平台下发的公共通道。
//   - 其余租户私有 provider 仅对本租户可见，跨租户不可选中。
func ProviderVisibleToTenant(providerTenantID, requestTenantID uint) bool {
	if !tenant.IsMultiTenant() || requestTenantID == 0 {
		return true
	}
	if providerTenantID == 0 || providerTenantID == tenant.DefaultTenantID {
		return true
	}
	return providerTenantID == requestTenantID
}

// ProviderSource 取 provider 来源；空值按 self（商户自带 Key）处理：
// 漏填 Source 的 provider 绝大多数是用户自己在后台加的，落到 platform 会凭空产生"欠平台的账"。
func (p ProviderConfig) ProviderSource() string {
	if p.Source == "" {
		return "self"
	}
	return p.Source
}

// IsPlatformProvider 是否平台垫资的 provider（走平台代理 + 计量扣费）
func (p ProviderConfig) IsPlatformProvider() bool {
	return p.ProviderSource() == "platform"
}

// EffectiveInputCostPer1k 生效的输入单价：优先分列单价，回落单一单价
func (p ProviderConfig) EffectiveInputCostPer1k() float64 {
	if p.CostPer1kInput > 0 {
		return p.CostPer1kInput
	}
	return p.CostPer1k
}

// EffectiveOutputCostPer1k 生效的输出单价：优先分列单价，回落单一单价
func (p ProviderConfig) EffectiveOutputCostPer1k() float64 {
	if p.CostPer1kOutput > 0 {
		return p.CostPer1kOutput
	}
	return p.CostPer1k
}

// HasSeparatePricing 是否配置了输入/输出分列单价。
// 判据是"两个单价是否不同"而非"是否都填了"：填了两个相同的值效果上与只填单一单价等价。
func (p ProviderConfig) HasSeparatePricing() bool {
	return p.CostPer1kInput > 0 && p.CostPer1kOutput > 0 &&
		p.EffectiveInputCostPer1k() != p.EffectiveOutputCostPer1k()
}

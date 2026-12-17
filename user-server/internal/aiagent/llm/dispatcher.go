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
	Name                 string               `json:"name"`
	APIKey               string               `json:"api_key"`
	BaseURL              string               `json:"base_url"`
	APIType              string               `json:"api_type"`
	Model                string               `json:"model"`
	CostPer1k            float64              `json:"cost_per_1k"`
	CostPer1kInput       float64              `json:"cost_per_1k_input,omitempty"`
	CostPer1kOutput      float64              `json:"cost_per_1k_output,omitempty"`
	Source               string               `json:"source,omitempty"`
	PlatformProviderName string               `json:"platform_provider_name,omitempty"`
	Accounts             []LLMProviderAccount `json:"accounts,omitempty"`
	PlanCode             string               `json:"plan_code,omitempty"`
	AvgLatencyMs         int                  `json:"avg_latency_ms"`
	QualityScore         float64              `json:"quality_score"`
	MaxRPM               int                  `json:"max_rpm"`
	MaxTPM               int                  `json:"max_tpm"`
	Enabled              bool                 `json:"enabled"`
	NoFC                 bool                 `json:"no_fc,omitempty"`
	DisplayName          string               `json:"display_name,omitempty"`
	Vendor               string               `json:"vendor,omitempty"`
	Tags                 []string             `json:"tags,omitempty"`
	ContextWindow        int                  `json:"context_window,omitempty"`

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

	KeyInvalid bool `json:"key_invalid,omitempty"`

	TenantID            uint `json:"tenant_id,omitempty"`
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
	mu              sync.RWMutex
	providers       map[string]*ProviderConfig
	routes          map[DispatchScenario]*ScenarioRoute
	persistedRoutes map[DispatchScenario]bool
	llmService      *LLMService
	rpmCounter      map[string]*rpmBucket
	reactAdapter    *ReActAdapter
	reactAdapterMu  sync.Once
	accountCursorMu sync.Mutex
	accountCursor   map[string]uint64
	testMode        atomic.Bool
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

func (p ProviderConfig) PlatformProxyProviderName() string {
	if name := strings.TrimSpace(p.PlatformProviderName); name != "" {
		return name
	}
	return p.Name
}

func (d *Dispatcher) providerWithNextAccount(provider *ProviderConfig) *ProviderConfig {
	if provider == nil || len(provider.Accounts) == 0 {
		return provider
	}
	d.accountCursorMu.Lock()
	if d.accountCursor == nil {
		d.accountCursor = make(map[string]uint64)
	}
	index := d.accountCursor[provider.Name] % uint64(len(provider.Accounts))
	d.accountCursor[provider.Name] = index + 1
	d.accountCursorMu.Unlock()
	account := provider.Accounts[index]
	effective := *provider
	if baseURL := strings.TrimSpace(account.BaseURL); baseURL != "" {
		effective.BaseURL = baseURL
	}
	effective.APIKey = account.APIKey
	if model := strings.TrimSpace(account.Model); model != "" {
		effective.Model = model
	}
	if apiType := strings.TrimSpace(account.APIType); apiType != "" {
		effective.APIType = apiType
	}
	return &effective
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
	stored := cloneDispatchRoute(&r)
	d.routes[r.Scenario] = stored
	return *cloneDispatchRoute(stored)
}

func providerWithGlobalOverride(registered *ProviderConfig) *ProviderConfig {
	return providerWithLLMOverride(registered, GetGlobalLLMOverride())
}

func providerWithLLMOverride(registered *ProviderConfig, o *GlobalLLMOverride) *ProviderConfig {
	if registered == nil {
		return nil
	}
	effective := *registered
	if !globalLLMOverrideActive(o) {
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
	effective.Source = "self"
	effective.RouteMode = RouteModeDirect
	effective.KeyInvalid = false
	effective.Enabled = true
	effective.AllowPrivateBaseURL = true
	effective.TenantID = 0
	return &effective
}

func (d *Dispatcher) Dispatch(ctx context.Context, req DispatchRequest) (result *DispatchResult, err error) {
	defer func() { err = RedactModelDispatchError(err) }()
	if d == nil {
		return nil, errors.New("llm dispatcher is nil")
	}
	if requestTenantID, _ := tenant.FromContext(ctx); (tenant.IsMultiTenant() || req.Trace != nil) && requestTenantID == 0 {
		return nil, errors.New("llm dispatch requires tenant context")
	}
	reqTenantID, _ := tenant.FromContext(ctx)
	req.Model = strings.TrimSpace(req.Model)
	override := GetGlobalLLMOverride()
	overridden := globalLLMOverrideActive(override)
	selectionReason := "no_route"
	defer func() {
		recordDispatchModelSelection(req.Model, override, result, selectionReason)
		if req.Trace != nil {
			req.Trace.Overridden = req.Trace.Overridden || overridden
			if result != nil && result.ModelSelectionReason != "" {
				selectionReason = result.ModelSelectionReason
			}
			req.Trace.SelectionReason = selectionReason
		}
	}()
	if req.Model != "" || req.Trace != nil {
		req.CacheKey = ""
	}
	if req.JSONMode {
		ensureJSONWordForJSONMode(&req)
	}
	d.mu.RLock()
	route, ok := d.routes[req.Scenario]
	route = cloneDispatchRoute(route)
	persisted := d.persistedRoutes[req.Scenario]
	if !ok {
		d.mu.RUnlock()
		req.Trace.selectRoute(req, nil, nil, override, false)
		return nil, fmt.Errorf("%w: %s", ErrModelNoRoute, req.Scenario)
	}
	d.mu.RUnlock()

	activeRoute := route
	if canary := DecideCanaryRoute(route, req.CanaryKey); canary != nil {
		activeRoute = canary
	}
	selectionSequence := req.Trace.selectRoute(req, route, activeRoute, override, persisted)
	fillLegacyExecutionScenario(&req)
	cacheRequest := req
	responseCacheKey := d.scopedResponseCacheKey(ctx, cacheRequest)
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
					BillingSource:    d.getCacheBillingSource(ctx, req.CacheKey),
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
	candidates, selectionReason = d.modelPreferredCandidates(ctx, req.Model, candidates, override)
	if !overridden && !d.hasPersistedRoute(req.Scenario) && !d.hasMerchantOwnProvider(reqTenantID) {
		candidates = prependPlatformCandidates(candidates, d.platformProviderCandidates(reqTenantID, req.Model))
	}
	if req.Trace != nil && !overridden && req.Trace.RetryProvider != "" {
		candidates = d.preferOtherSameModelProviders(ctx, req.Model, req.Trace.RetryProvider, candidates)
	}
	req.Trace.selectCandidates(selectionSequence, candidates)
	if selectionReason == "available" {
		selectionReason = "unselectable"
	}

	if req.Trace == nil && req.Model == "" && (req.FanOut == nil || !req.FanOut.Enable) && req.Scenario == ScenarioHighQuality {
		if fanoutVoteEnabled() {
			if len(candidates) >= 2 {
				req.FanOut = &FanOutConfig{Enable: true, Strategy: "vote", Timeout: 8 * time.Second}
			}
		}
	}
	if req.Trace == nil && req.Model == "" && req.FanOut != nil && req.FanOut.Enable && len(candidates) >= 2 {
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
	for _, providerName := range candidates {
		d.mu.RLock()
		registered, exists := d.providers[providerName]
		d.mu.RUnlock()
		if !exists {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=not_in_registry", req.Scenario, providerName)
			continue
		}
		if !ProviderVisibleToTenant(registered.TenantID, reqTenantID) {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=tenant_mismatch", req.Scenario, providerName)
			continue
		}
		provider := providerWithLLMOverride(registered, override)
		provider.Model = strings.TrimSpace(provider.Model)
		fallback := overridden || (req.Model != "" && req.Model != provider.Model) || (req.Model == "" && providerName != activeRoute.Provider)
		if !overridden && !req.Trace.selectionPermits(selectionSequence, provider.Model, fallback) {
			continue
		}
		if !provider.Enabled {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=disabled", req.Scenario, providerName)
			continue
		}
		if req.Trace != nil && provider.KeyInvalid {
			continue
		}
		if provider.IsPlatformProvider() && !IsPlatformProxyConfigured() {
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=platform_not_configured",
				req.Scenario, providerName)
			continue
		}

		if activeRoute.MinQuality > 0 && provider.QualityScore < activeRoute.MinQuality && !provider.IsPlatformProvider() {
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

		if provider.ContextWindow > 0 {
			estimatedTokens := estimateRequestTokens(req)
			if estimatedTokens > provider.ContextWindow {
				logger.Warnf("[LLM] context_window_exceeded provider=%s model=%s tokens=%d/%d, auto skip to next fallback",
					provider.Name, provider.Model, estimatedTokens, provider.ContextWindow)
				continue
			}
		}

		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		provider = d.providerWithNextAccount(provider)
		provider.Accounts = nil
		provider.Model = strings.TrimSpace(provider.Model)
		fallback = overridden || (req.Model != "" && req.Model != provider.Model) || (req.Model == "" && providerName != activeRoute.Provider)
		if !overridden && !req.Trace.selectionPermits(selectionSequence, provider.Model, fallback) {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !d.allowRequest(providerName, provider.MaxRPM) {
			if !fallback && attempted == 0 {
				selectionReason = "rate_limit"
			}
			logger.Infof("[LLM] candidate skip scenario=%s provider=%q reason=rpm_limit max_rpm=%d",
				req.Scenario, providerName, provider.MaxRPM)
			continue
		}
		attempted++
		started := time.Now()
		attemptIndex := req.Trace.startAttempt(selectionSequence, provider, started, fallback, overridden)
		result, err := d.callProvider(ctx, provider, req, activeRoute)
		req.Trace.finishAttempt(attemptIndex, result, err)
		if err != nil {
			lastErr = err
			if !fallback {
				selectionReason = ModelDispatchFailure(err)
			}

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
			failEntry.FailureEvidence = DispatchFailureEvidence(err)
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

		result.IsFallback = fallback
		if !fallback && req.Model != "" {
			selectionReason = "available"
		}
		if d.testMode.Load() {
			return result, nil
		}

		AlertProviderSuccess(string(req.Scenario), providerName, traceID)

		if fo := GetGlobalFailover(); fo != nil {
			fo.RecordSuccess(providerName, int64(result.LatencyMs))
		}
		if req.CacheKey != "" && req.CacheTTL > 0 && d.scopedResponseCacheKey(ctx, cacheRequest) == responseCacheKey {
			d.setCacheWithBillingSource(ctx, req.CacheKey, req.CacheTTL, result.Content, provider.ProviderSource())
		}

		isFallback := result.IsFallback || (req.Model != "" && result.Model != req.Model)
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

	if attempted == 0 && req.Trace != nil {
		return nil, ErrModelUnavailable
	}
	if attempted == 0 {
		if fb := d.pickGatedFallback(ctx, activeRoute); fb != "" {
			d.mu.RLock()
			registeredFallback, exists := d.providers[fb]
			d.mu.RUnlock()
			if exists {
				provider := providerWithLLMOverride(registeredFallback, override)
				logger.Infof("[LLM] scenario=%s 路由候选全部不可用，兜底启用 provider=%s trace_id=%s", req.Scenario, fb, traceID)
				result, err := d.callProvider(ctx, provider, req, activeRoute)
				lastErr = err
				if err == nil {

					if fo := GetGlobalFailover(); fo != nil {
						fo.RecordSuccess(fb, int64(result.LatencyMs))
					}
					AlertProviderSuccess(string(req.Scenario), fb, traceID)
					if req.CacheKey != "" && req.CacheTTL > 0 && d.scopedResponseCacheKey(ctx, cacheRequest) == responseCacheKey {
						d.setCacheWithBillingSource(ctx, req.CacheKey, req.CacheTTL, result.Content, provider.ProviderSource())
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

func (f AlertHookFunc) OnProviderFailure(scenario, provider string, err error, traceID string) {
	if f.OnFailure != nil {
		f.OnFailure(scenario, provider, err, traceID)
	}
}

func (f AlertHookFunc) OnProviderSuccess(scenario, provider, traceID string) {
	if f.OnSuccess != nil {
		f.OnSuccess(scenario, provider, traceID)
	}
}

func (f AlertHookFunc) OnAllProvidersFailed(scenario string, err error, traceID string) {
	if f.OnAllFailed != nil {
		f.OnAllFailed(scenario, err, traceID)
	}
}

var (
	alertHookMu sync.RWMutex
	alertHook   AlertHook = NoopAlertHook{}
)

func (NoopAlertHook) OnProviderFailure(string, string, error, string) {}

func (NoopAlertHook) OnProviderSuccess(string, string, string) {}

func (NoopAlertHook) OnAllProvidersFailed(string, error, string) {}

func (h LoggingAlertHook) OnProviderFailure(scenario, provider string, err error, traceID string) {
	logger.Warnf("[LLM Alert] provider failure scenario=%s provider=%s trace_id=%s err=%v",
		scenario, provider, traceID, err)
	if h.OnFailure != nil {
		h.OnFailure(scenario, provider, traceID, err)
	}
}

func (h LoggingAlertHook) OnProviderSuccess(scenario, provider, traceID string) {
	logger.Infof("[LLM Alert] provider recovered scenario=%s provider=%s trace_id=%s",
		scenario, provider, traceID)
	if h.OnSuccess != nil {
		h.OnSuccess(scenario, provider, traceID)
	}
}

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

func (s *InMemoryAlertSink) OnProviderFailure(scenario, provider string, err error, traceID string) {
	s.record(AlertEvent{
		Time: time.Now(), Severity: "warn", Scenario: scenario,
		Provider: provider, TraceID: traceID, Message: err.Error(),
	})
}

func (s *InMemoryAlertSink) OnProviderSuccess(scenario, provider, traceID string) {
	s.record(AlertEvent{
		Time: time.Now(), Severity: "info", Scenario: scenario,
		Provider: provider, TraceID: traceID, Message: "recovered",
	})
}

func (s *InMemoryAlertSink) OnAllProvidersFailed(scenario string, err error, traceID string) {
	s.record(AlertEvent{
		Time: time.Now(), Severity: "error", Scenario: scenario,
		TraceID: traceID, Message: err.Error(),
	})
}

func (s *InMemoryAlertSink) Drain() []AlertEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AlertEvent, len(s.buffer))
	copy(out, s.buffer)
	s.buffer = s.buffer[:0]
	return out
}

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
	fillLegacyExecutionScenario(&req)
	strategy := "fastest"
	timeout := 5 * time.Second
	if req.FanOut.Strategy != "" {
		strategy = req.FanOut.Strategy
	}
	if req.FanOut.Timeout > 0 {
		timeout = req.FanOut.Timeout
	}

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
		return nil, fmt.Errorf("fan-out strategy %q 在名单内但未实现分派分支", strategy)
	}
}

var fanoutVoteEnabledGetter = func() bool { return false }

func fanoutVoteEnabled() bool { return fanoutVoteEnabledGetter() }

func SetFanoutVoteEnabledGetter(fn func() bool) {
	if fn != nil {
		fanoutVoteEnabledGetter = fn
	}
}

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

func ProviderVisibleToTenant(providerTenantID, requestTenantID uint) bool {
	if !tenant.IsMultiTenant() || requestTenantID == 0 {
		return true
	}
	if providerTenantID == 0 || providerTenantID == tenant.DefaultTenantID {
		return true
	}
	return providerTenantID == requestTenantID
}

func (p ProviderConfig) ProviderSource() string {
	if p.Source == "" {
		return LLMProviderSourceSelf
	}
	return p.Source
}

func (p ProviderConfig) IsPlatformProvider() bool {
	return p.ProviderSource() == LLMProviderSourcePlatform
}

func (p ProviderConfig) EffectiveInputCostPer1k() float64 {
	if p.CostPer1kInput > 0 {
		return p.CostPer1kInput
	}
	return p.CostPer1k
}

func (p ProviderConfig) EffectiveOutputCostPer1k() float64 {
	if p.CostPer1kOutput > 0 {
		return p.CostPer1kOutput
	}
	return p.CostPer1k
}

func (p ProviderConfig) HasSeparatePricing() bool {
	return p.CostPer1kInput > 0 && p.CostPer1kOutput > 0 &&
		p.EffectiveInputCostPer1k() != p.EffectiveOutputCostPer1k()
}

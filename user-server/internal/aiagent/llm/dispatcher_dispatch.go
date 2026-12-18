package llm

import (
	"context"

	"fmt"
	"strings"
	"unicode"

	"sort"

	"time"

	"encoding/json"
	"reflect"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/platform"
)

type DispatchRequest struct {
	Scenario         DispatchScenario `json:"scenario"`
	Model            string           `json:"model,omitempty"`
	Prompt           string           `json:"prompt"`
	SystemPrompt     string           `json:"system_prompt"`
	MaxTokens        int              `json:"max_tokens"`
	Temperature      float64          `json:"temperature"`
	TopP             float64          `json:"top_p"`
	FrequencyPenalty float64          `json:"frequency_penalty"`
	PresencePenalty  float64          `json:"presence_penalty"`
	JSONMode         bool             `json:"json_mode"`
	CacheKey         string           `json:"cache_key"`
	CacheTTL         int              `json:"cache_ttl"`
	ReturnLogprobs   bool             `json:"return_logprobs"`
	TopLogprobs      int              `json:"top_logprobs"`
	Tools            []ToolDefinition `json:"tools,omitempty"`
	ToolChoice       string           `json:"tool_choice,omitempty"`
	Messages         []ChatMessage    `json:"messages,omitempty"`
	CanaryKey        string           `json:"canary_key,omitempty"`
	InternalLang     string           `json:"internal_lang,omitempty"`
	TargetLang       string           `json:"target_lang,omitempty"`
	CrossLingual     bool             `json:"cross_lingual,omitempty"`
	GlossaryVersion  string           `json:"glossary_version,omitempty"`
	FanOut           *FanOutConfig    `json:"fanout,omitempty"`

	AgentID string `json:"agent_id,omitempty"`
	UserID  string `json:"user_id,omitempty"`

	ExecutionScenarioID   string              `json:"execution_scenario_id,omitempty"`
	LLMSessionRef         string              `json:"llm_session_ref,omitempty"`
	RequestIdempotencyKey string              `json:"request_idempotency_key,omitempty"`
	PromptPrefixHash      string              `json:"prompt_prefix_hash,omitempty"`
	StrictOutput          bool                `json:"strict_output,omitempty"`
	DisableThinking       bool                `json:"-"`
	Trace                 *ModelDispatchTrace `json:"-"`
}

type FanOutConfig struct {
	Enable   bool          `json:"enable"`
	Strategy string        `json:"strategy"`
	Timeout  time.Duration `json:"timeout"`
}

type DispatchResult struct {
	Provider             string     `json:"provider"`
	Model                string     `json:"model"`
	RequestedModel       string     `json:"requested_model,omitempty"`
	ModelFallbackReason  string     `json:"model_fallback_reason,omitempty"`
	ModelSelectionReason string     `json:"model_selection_reason,omitempty"`
	Content              string     `json:"content"`
	TotalTokens          int        `json:"total_tokens"`
	Cost                 float64    `json:"cost"`
	LatencyMs            int        `json:"latency_ms"`
	FromCache            bool       `json:"from_cache"`
	Logprobs             []float64  `json:"logprobs,omitempty"`
	TopTokenEntropy      float64    `json:"top_token_entropy,omitempty"`
	FinishReason         string     `json:"finish_reason,omitempty"`
	ToolCalls            []ToolCall `json:"tool_calls,omitempty"`
	Usage                TokenUsage `json:"usage,omitempty"`
	BaseURL              string     `json:"base_url,omitempty"`
	IsFallback           bool       `json:"is_fallback,omitempty"`
	TokenSource          string     `json:"token_source,omitempty"`
	Estimator            string     `json:"estimator,omitempty"`
	PromptCost           float64    `json:"prompt_cost,omitempty"`
	CompletionCost       float64    `json:"completion_cost,omitempty"`
}

type TokenUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	TotalTokens         int `json:"total_tokens"`
	CachedInputTokens   int `json:"cached_input_tokens,omitempty"`
	CacheCreationTokens int `json:"cache_creation_tokens,omitempty"`
}

func (d *Dispatcher) fallbackCandidates(route *ScenarioRoute) []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	type pe struct {
		name  string
		score float64
	}
	list := make([]pe, 0, len(d.providers))
	for name, p := range d.providers {
		if !p.Enabled {
			continue
		}
		if route != nil && route.MinQuality > 0 && p.QualityScore < route.MinQuality && !p.IsPlatformProvider() {
			continue
		}
		list = append(list, pe{name: name, score: p.QualityScore})
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].score > list[j].score })
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.name)
	}
	return out
}

func (d *Dispatcher) pickGatedFallback(ctx context.Context, route *ScenarioRoute) string {
	reqTenantID, _ := tenant.FromContext(ctx)
	for _, name := range d.fallbackCandidates(route) {
		d.mu.RLock()
		p, exists := d.providers[name]
		d.mu.RUnlock()
		if !exists || !p.Enabled {
			continue
		}
		if !ProviderVisibleToTenant(p.TenantID, reqTenantID) {
			continue
		}
		if p.IsPlatformProvider() && !IsPlatformProxyConfigured() {
			continue
		}
		if fo := GetGlobalFailover(); fo != nil && fo.IsCircuitOpen(name) {
			continue
		}
		if !d.allowRequest(name, p.MaxRPM) {
			continue
		}
		return name
	}
	return ""
}

func degradedReply(req DispatchRequest) *DispatchResult {

	tmpl := ""
	if fo := GetGlobalFailover(); fo != nil {
		tmpl = ResolveDegradedTemplate(req.Scenario, fo.Config().TemplateReply)
	} else {
		tmpl = TemplateReplyFor(req.Scenario)
	}
	promptTokens := estimateTokens(req.Prompt)
	completionTokens := estimateTokens(tmpl)
	return &DispatchResult{
		Provider:     "degraded",
		Model:        "template",
		Content:      tmpl,
		FinishReason: "degraded",
		Usage: TokenUsage{
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			TotalTokens:      promptTokens + completionTokens,
		},
	}
}

func (d *Dispatcher) callProvider(ctx context.Context, provider *ProviderConfig, req DispatchRequest, route *ScenarioRoute) (dispatchResult *DispatchResult, dispatchErr error) {
	defer func() { dispatchErr = RedactModelDispatchError(dispatchErr) }()
	provider = d.providerWithNextAccount(provider)

	if provider.KeyInvalid {
		return nil, fmt.Errorf("提供商 %s 的 API Key 无法解密（主密钥可能已轮换），请在「系统设置 → 模型提供商」重新保存密钥", provider.Name)
	}

	if provider.APIKey == "" {
		logger.Warnf("[LLM] WARN: provider %s APIKey empty (local model is fine; cloud will 401)", provider.Name)
	}

	if route != nil && route.MaxLatency > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(route.MaxLatency)*time.Millisecond)
		defer cancel()
	}
	if provider.RequestTimeoutSeconds > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(provider.RequestTimeoutSeconds)*time.Second)
		defer cancel()
	}

	routeMode, err := ResolveRouteMode(provider)
	if err != nil {
		return nil, err
	}

	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 2048
	}
	budget, err := NewContextBudget(*provider, maxTokens)
	if err != nil {
		return nil, err
	}
	maxTokens = budget.ClampOutput(maxTokens)
	temperature := req.Temperature
	if temperature <= 0 {
		temperature = 0.7
	}

	config := &LLMConfig{
		RouteMode:           routeMode,
		APIKey:              provider.APIKey,
		BaseURL:             provider.BaseURL,
		APIType:             provider.APIType,
		Model:               provider.Model,
		Temperature:         temperature,
		MaxTokens:           maxTokens,
		TopP:                req.TopP,
		FrequencyPenalty:    req.FrequencyPenalty,
		PresencePenalty:     req.PresencePenalty,
		MaxRetries:          3,
		RequestTimeout:      route.MaxLatency / 1000,
		SystemPrompt:        req.SystemPrompt,
		DisableThinking:     req.DisableThinking,
		Source:              provider.ProviderSource(),
		ProviderName:        provider.PlatformProxyProviderName(),
		Scenario:            string(req.Scenario),
		TraceID:             traceContextTraceID(ctx),
		AgentID:             req.AgentID,
		UserID:              req.UserID,
		AllowPrivateBaseURL: provider.AllowPrivateBaseURL,
		MaxRequestBytes:     provider.MaxRequestBytes,
	}
	if err := applyDispatchCallContext(config, req); err != nil {
		return nil, err
	}
	if err := applyProviderCapabilitiesToConfig(config, provider); err != nil {
		return nil, err
	}
	if err := applyDispatchCallContext(config, req); err != nil {
		return nil, err
	}
	if err := applyProviderCapabilitiesToConfig(config, provider); err != nil {
		return nil, err
	}
	if req.JSONMode {
		config.ResponseFormat = "json_object"
	}

	if req.ReturnLogprobs {
		config.Logprobs = true
		if req.TopLogprobs > 0 {
			config.TopLogprobs = req.TopLogprobs
		} else {
			config.TopLogprobs = 20
		}
	}

	config.Tools = req.Tools
	config.ToolChoice = req.ToolChoice
	config.Messages = req.Messages

	reactMode := IsReActMode(&req, provider.NoFC)
	logger.Infof("[Dispatcher] provider=%s NoFC=%v reactMode=%v tools=%d",
		provider.Name, provider.NoFC, reactMode, len(req.Tools))
	if reactMode {

		originalSystem := config.SystemPrompt
		config.SystemPrompt = d.getReActAdapter().WrapSystemPrompt(originalSystem, req.Tools)

		config.Tools = nil
		config.ToolChoice = ""

	}

	traceID := ""
	if c := tracing.CarrierFromContext(ctx); c != nil {
		traceID = c.TraceID
	}
	if traceID == "" {
		traceID = tracing.TraceIDFromContext(ctx)
	}
	spanID := generateSpanID()
	parentSpanID := ""

	start := time.Now()

	result, err := d.llmService.GenerateWithTools(ctx, config, req.Prompt)
	latency := int(time.Since(start).Milliseconds())
	if err == nil && req.StrictOutput && result != nil {
		var checked GenerateResult
		checked, err = CheckGenerateResult(*result)
		if err == nil && req.JSONMode {
			err = ValidateJSONOutput(extractJSON(checked.Content))
		}
		if err == nil {
			result = &checked
		}
	}

	llmStatus := "ok"
	llmErrMsg := ""
	if err != nil {
		llmStatus = "error"
		llmErrMsg = RedactModelDispatchError(err).Error()
	}
	finishReason := ""
	if result != nil {
		finishReason = result.FinishReason
	}
	tenantID, _ := tenant.FromContext(ctx)
	PublishLLMCall(
		tenantID, traceID, spanID, parentSpanID,
		provider.Name, provider.Model,
		int64(latency), llmStatus,
		map[string]any{
			"scenario":      string(req.Scenario),
			"latency_ms":    latency,
			"finish_reason": finishReason,
			"error":         llmErrMsg,
		},
	)

	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", provider.Name, err)
	}

	promptTokens := result.Usage.PromptTokens
	completionTokens := result.Usage.CompletionTokens
	totalTokens := result.Usage.TotalTokens

	if totalTokens <= 0 && (promptTokens > 0 || completionTokens > 0) {
		totalTokens = promptTokens + completionTokens
	}
	if promptTokens <= 0 && completionTokens <= 0 {
		promptTokens = estimateTokens(req.Prompt)
		completionTokens = estimateTokens(result.Content)
		totalTokens = promptTokens + completionTokens
	} else if totalTokens <= 0 {
		totalTokens = promptTokens + completionTokens
	}
	if totalTokens <= 0 {
		totalTokens = 1
	}
	cost, promptCost, completionCost := computeCost(*provider, promptTokens, completionTokens)
	var inputCostCents, outputCostCents int64
	if provider.IsPlatformProvider() {
		if resolver := PlatformPlanPriceResolver(); resolver != nil {
			inPrice, outPrice := resolver(provider.PlanCode)
			inputCostCents = PriceTokensCents(int64(promptTokens), inPrice)
			outputCostCents = PriceTokensCents(int64(completionTokens), outPrice)
		}
		promptCost = float64(inputCostCents) / 100
		completionCost = float64(outputCostCents) / 100
		cost = promptCost + completionCost
	}
	tokenSource := InferTokenSource(result.Usage.TotalTokens, result.Content)
	estimator := ClassifyEstimator(tokenSource)

	var usage TokenUsage
	if result.Usage.TotalTokens > 0 {
		usage = TokenUsage{
			PromptTokens:        result.Usage.PromptTokens,
			CompletionTokens:    result.Usage.CompletionTokens,
			TotalTokens:         result.Usage.TotalTokens,
			CachedInputTokens:   result.Usage.CachedInputTokens,
			CacheCreationTokens: result.Usage.CacheCreationTokens,
		}
	}
	dispatchResult = &DispatchResult{
		Provider:       provider.Name,
		Model:          provider.Model,
		Content:        result.Content,
		TotalTokens:    totalTokens,
		Cost:           cost,
		LatencyMs:      latency,
		FinishReason:   result.FinishReason,
		ToolCalls:      result.ToolCalls,
		Usage:          usage,
		BaseURL:        provider.BaseURL,
		TokenSource:    tokenSource,
		Estimator:      estimator,
		PromptCost:     promptCost,
		CompletionCost: completionCost,
	}

	if reactMode {
		dispatchResult = d.getReActAdapter().AdaptResult(dispatchResult)
	}

	if provider.IsPlatformProvider() && dispatchResult != nil {
		if sink := PlatformUsageSink(); sink != nil {
			tenantID, _ := tenant.FromContext(ctx)
			sink(PlatformUsageEvent{
				Provider:         provider.Name,
				Model:            provider.Model,
				PlanCode:         provider.PlanCode,
				Scenario:         string(req.Scenario),
				TraceID:          traceID,
				AgentID:          req.AgentID,
				UserID:           req.UserID,
				TenantCode:       platform.TenantCodeFromContext(ctx),
				TenantID:         tenantID,
				PromptTokens:     int64(promptTokens),
				CompletionTokens: int64(completionTokens),
				InputCostCents:   inputCostCents,
				OutputCostCents:  outputCostCents,
			})
		}
	}
	return dispatchResult, nil
}

func ensureJSONWordForJSONMode(req *DispatchRequest) {
	if req == nil {
		return
	}
	if strings.Contains(req.SystemPrompt, "json") || strings.Contains(req.Prompt, "json") {
		return
	}
	for _, m := range req.Messages {
		if strings.Contains(m.Content, "json") {
			return
		}
	}
	const instruction = "Return only a valid json object."
	if len(req.Messages) == 0 {
		req.Prompt += "\n\n" + instruction
		return
	}
	req.Messages = append(req.Messages, ChatMessage{Role: "system", Content: instruction})
}

func (d *Dispatcher) DispatchStructured(ctx context.Context, req DispatchRequest, schema any) (*DispatchResult, error) {
	req.JSONMode = true
	ensureJSONWordForJSONMode(&req)
	result, err := d.Dispatch(ctx, req)
	if err != nil {
		return result, err
	}

	jsonStr := extractJSONForSchema(result.Content, schema)
	if jsonStr == "" {
		req.Trace.markInvalidResponse(modelOutputFailure("json_not_found", "local_json_extractor", "structured_extract", nil))
		retryReq := req
		retryReq.CacheKey = ""
		retryReq.Messages = appendJSONRetryMessage(req.Messages, req.Prompt)
		retryResult, retryErr := d.Dispatch(ctx, retryReq)
		if retryResult != nil {
			result = retryResult
		}
		if retryErr != nil {
			return result, retryErr
		}
		jsonStr = extractJSONForSchema(result.Content, schema)
	}
	if jsonStr == "" {
		failure := modelOutputFailure("json_not_found", "local_json_extractor", "structured_extract", nil)
		req.Trace.markInvalidResponse(failure)
		return result, failure
	}
	if err := json.Unmarshal([]byte(jsonStr), schema); err != nil {
		category := "schema_decode_failed"
		if !json.Valid([]byte(jsonStr)) {
			category = "json_syntax_invalid"
		}
		failure := modelOutputFailure(category, "local_json_decoder", "structured_decode", err)
		req.Trace.markInvalidResponse(failure)
		return result, failure
	}
	result.Content = jsonStr
	return result, nil
}

const jsonRetryInstruction = "上一条回复不是合法 JSON。现在只输出目标 JSON 对象本身：不要解释文字、不要 markdown 代码块、不要前后缀。"

func appendJSONRetryMessage(msgs []ChatMessage, prompt string) []ChatMessage {
	if len(msgs) > 0 {
		out := make([]ChatMessage, 0, len(msgs)+1)
		out = append(out, msgs...)
		return append(out, ChatMessage{Role: "user", Content: jsonRetryInstruction})
	}
	if prompt == "" {
		return []ChatMessage{{Role: "user", Content: jsonRetryInstruction}}
	}
	return []ChatMessage{{Role: "user", Content: prompt + "\n\n" + jsonRetryInstruction}}
}

func estimateTokens(text string) int {
	if text == "" {
		return 0
	}
	cn := 0
	for _, r := range text {
		if r >= 0x4E00 && r <= 0x9FFF {
			cn++
		}
	}
	en := len(text) - cn*3
	if en < 0 {
		en = len(text)
	}
	return cn + en/4
}

func (d *Dispatcher) GetProviderList() []ProviderConfig {
	d.mu.RLock()
	defer d.mu.RUnlock()
	list := make([]ProviderConfig, 0, len(d.providers))
	for _, p := range d.providers {
		list = append(list, *p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list
}

func (d *Dispatcher) GetAllProviders() []ProviderConfig {
	return d.GetProviderList()
}

func (d *Dispatcher) GetAllRoutes() []ScenarioRoute {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]ScenarioRoute, 0, len(d.routes))
	for _, r := range d.routes {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Scenario < out[j].Scenario })
	return out
}

func (d *Dispatcher) CallProviderForTest(ctx context.Context, provider *ProviderConfig, req DispatchRequest, route *ScenarioRoute) (*DispatchResult, error) {

	fillLegacyExecutionScenario(&req)

	d.testMode.Store(true)
	defer d.testMode.Store(false)

	return d.callProvider(ctx, provider, req, route)
}

func (d *Dispatcher) DispatchMultiModel(ctx context.Context, req DispatchRequest, providers []string) ([]*DispatchResult, error) {
	results := make([]*DispatchResult, 0, len(providers))
	for _, name := range providers {
		d.mu.RLock()
		provider, ok := d.providers[name]
		d.mu.RUnlock()
		if !ok || !provider.Enabled {
			continue
		}
		if provider.APIKey == "" && !(provider.IsPlatformProvider() && IsPlatformProxyConfigured()) {
			continue
		}

		if fo := GetGlobalFailover(); fo != nil && fo.IsCircuitOpen(name) {
			logger.Debugf("[LLM] DispatchMultiModel provider=%s 集群熔断中，跳过", name)
			continue
		}
		result, err := d.callProvider(ctx, provider, req, &ScenarioRoute{MaxLatency: 120000})
		if err != nil {

			if fo := GetGlobalFailover(); fo != nil {
				fo.RecordFailure(name, err)
			}
			continue
		}

		if fo := GetGlobalFailover(); fo != nil {
			fo.RecordSuccess(name, int64(result.LatencyMs))
		}
		results = append(results, result)
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("all providers failed")
	}
	return results, nil
}

const DefaultVoteAgreementThreshold = 0.80

var voteAgreementThresholdProvider func() float64

func SetVoteAgreementThresholdProvider(fn func() float64) {
	voteAgreementThresholdProvider = fn
}

func VoteAgreementThreshold() float64 {
	if p := voteAgreementThresholdProvider; p != nil {
		if v := p(); v > 0 && v <= 1 {
			return v
		}
	}
	return DefaultVoteAgreementThreshold
}

func normalizeVoteText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		case unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func bigramJaccard(a, b string) float64 {
	if a == b {
		return 1
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) < 2 || len(rb) < 2 {
		if a == "" && b == "" {
			return 1
		}
		return 0
	}
	setA := make(map[string]struct{}, len(ra))
	for i := 0; i+1 < len(ra); i++ {
		setA[string(ra[i:i+2])] = struct{}{}
	}
	setB := make(map[string]struct{}, len(rb))
	inter := 0
	for i := 0; i+1 < len(rb); i++ {
		g := string(rb[i : i+2])
		setB[g] = struct{}{}
		if _, ok := setA[g]; ok {
			inter++
		}
	}
	union := len(setA) + len(setB) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func (d *Dispatcher) MultiModelVote(results []*DispatchResult) string {
	if len(results) == 0 {
		return ""
	}
	if len(results) == 1 {
		return results[0].Content
	}

	norms := make([]string, len(results))
	for i, r := range results {
		norms[i] = normalizeVoteText(r.Content)
	}
	quality := make([]float64, len(results))
	for i, r := range results {
		d.mu.RLock()
		p, ok := d.providers[r.Provider]
		d.mu.RUnlock()
		if ok {
			quality[i] = p.QualityScore
		}
	}

	support := make([]int, len(results))
	for i := range norms {
		for j := range norms {
			if i != j && bigramJaccard(norms[i], norms[j]) >= VoteAgreementThreshold() {
				support[i]++
			}
		}
	}

	majoritySize := len(results)/2 + 1
	bestIdx, bestQuality := -1, -1.0
	hasMajority := false
	for i := range results {
		if support[i]+1 >= majoritySize {
			hasMajority = true
			break
		}
	}
	if hasMajority {
		for i := range results {
			if support[i]+1 >= majoritySize && quality[i] > bestQuality {
				bestQuality = quality[i]
				bestIdx = i
			}
		}
		logger.Debugf("[LLM] MultiModelVote 多数派命中: %d/%d", support[bestIdx]+1, len(results))
	} else {

		for i := range results {
			if quality[i] > bestQuality {
				bestQuality = quality[i]
				bestIdx = i
			}
		}
		logger.Debugf("[LLM] MultiModelVote 无过半多数派，回退质量分最高: provider=%s", results[bestIdx].Provider)
	}
	return results[bestIdx].Content
}

func extractJSONForSchema(content string, schema any) string {
	wantArray := schema != nil && schemaIsArray(schema)
	obj := extractJSONObject(content)
	arr := extractJSONArray(content)
	if wantArray {
		if arr != "" {
			return arr
		}
		return obj
	}
	if obj != "" {
		return obj
	}
	return arr
}

func schemaIsArray(schema any) bool {
	t := reflect.TypeOf(schema)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil {
		return false
	}
	return t.Kind() == reflect.Slice || t.Kind() == reflect.Array
}

func extractJSONObject(content string) string { return extractBalanced(content, '{', '}') }

func extractJSONArray(content string) string { return extractBalanced(content, '[', ']') }

func extractBalanced(content string, openCh, closeCh byte) string {
	start := strings.IndexByte(content, openCh)
	if start < 0 {
		return ""
	}
	depth := 0
	inString, escape := false, false
	for i := start; i < len(content); i++ {
		c := content[i]
		if escape {
			escape = false
			continue
		}
		if c == '\\' {
			escape = true
			continue
		}
		if c == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch c {
		case openCh:
			depth++
		case closeCh:
			depth--
			if depth == 0 {
				return content[start : i+1]
			}
		}
	}
	return ""
}

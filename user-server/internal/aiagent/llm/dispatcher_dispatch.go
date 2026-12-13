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
	textutil "hivemtk-user/internal/pkg/utils/text"
	"hivemtk-user/internal/platform"
)

type DispatchRequest struct {
	Scenario        DispatchScenario `json:"scenario"`
	Prompt          string           `json:"prompt"`
	SystemPrompt    string           `json:"system_prompt"`
	MaxTokens       int              `json:"max_tokens"`
	Temperature     float64          `json:"temperature"`
	JSONMode        bool             `json:"json_mode"`
	CacheKey        string           `json:"cache_key"`
	CacheTTL        int              `json:"cache_ttl"`
	ReturnLogprobs  bool             `json:"return_logprobs"`
	TopLogprobs     int              `json:"top_logprobs"`
	Tools           []ToolDefinition `json:"tools,omitempty"`
	ToolChoice      string           `json:"tool_choice,omitempty"`
	Messages        []ChatMessage    `json:"messages,omitempty"`
	CanaryKey       string           `json:"canary_key,omitempty"`
	InternalLang    string           `json:"internal_lang,omitempty"`
	TargetLang      string           `json:"target_lang,omitempty"`
	CrossLingual    bool             `json:"cross_lingual,omitempty"`
	GlossaryVersion string           `json:"glossary_version,omitempty"`
	FanOut          *FanOutConfig    `json:"fanout,omitempty"`

	// AgentID / UserID 计量归因：平台垫资模型按它们在用量明细里归因到具体
	// 智能体 / 操作人（否则商户只能看到一笔总账，无法回答"谁用掉的"）。
	// 自带 Key 路径不读这两个字段，所以对存量调用点零影响。
	AgentID string `json:"agent_id,omitempty"`
	UserID  string `json:"user_id,omitempty"`

	// 会话与可重放上下文：执行场景隔离 native 状态，canonical key 只作续接/路由关联。
	ExecutionScenarioID   string `json:"execution_scenario_id,omitempty"`
	LLMSessionRef         string `json:"llm_session_ref,omitempty"`
	RequestIdempotencyKey string `json:"request_idempotency_key,omitempty"`
	PromptPrefixHash      string `json:"prompt_prefix_hash,omitempty"`
	// StrictOutput 为结构化/证据类调用启用 finish_reason 与 JSON 完整性门禁。
	StrictOutput    bool `json:"strict_output,omitempty"`
	DisableThinking bool `json:"-"`
}

type FanOutConfig struct {
	Enable   bool          `json:"enable"`
	Strategy string        `json:"strategy"`
	Timeout  time.Duration `json:"timeout"`
}

type DispatchResult struct {
	Provider        string     `json:"provider"`
	Model           string     `json:"model"`
	Content         string     `json:"content"`
	TotalTokens     int        `json:"total_tokens"`
	Cost            float64    `json:"cost"`
	LatencyMs       int        `json:"latency_ms"`
	FromCache       bool       `json:"from_cache"`
	Logprobs        []float64  `json:"logprobs,omitempty"`
	TopTokenEntropy float64    `json:"top_token_entropy,omitempty"`
	FinishReason    string     `json:"finish_reason,omitempty"`
	ToolCalls       []ToolCall `json:"tool_calls,omitempty"`
	Usage           TokenUsage `json:"usage,omitempty"`
	BaseURL         string     `json:"base_url,omitempty"`
	IsFallback      bool       `json:"is_fallback,omitempty"`
	TokenSource     string     `json:"token_source,omitempty"`
	Estimator       string     `json:"estimator,omitempty"`
	PromptCost      float64    `json:"prompt_cost,omitempty"`
	CompletionCost  float64    `json:"completion_cost,omitempty"`
}

type TokenUsage struct {
	PromptTokens        int `json:"prompt_tokens"`
	CompletionTokens    int `json:"completion_tokens"`
	TotalTokens         int `json:"total_tokens"`
	CachedInputTokens   int `json:"cached_input_tokens,omitempty"`
	CacheCreationTokens int `json:"cache_creation_tokens,omitempty"`
}

// fallbackCandidates 按 QualityScore 降序返回「启用且满足路由最低质量」的
// provider 名单。原实现只按 enabled/minQuality 选一个，绕过了熔断、限流、
// 平台未配置、租户归属四道闸门（F-S069-03），调用方必须继续过滤。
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
		if route != nil && route.MinQuality > 0 && p.QualityScore < route.MinQuality {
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

// pickGatedFallback 在 fallbackCandidates 之上继续过与主循环同一套闸门：
// 租户归属、平台代理是否配置、熔断、RPM 限流（F-S069-03）。全部不过则返回空，
// 由调用方走降级回复——绝不因为「没有主候选」就绕过保护去打一个不可用通道。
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

func (d *Dispatcher) callProvider(ctx context.Context, provider *ProviderConfig, req DispatchRequest, route *ScenarioRoute) (*DispatchResult, error) {

	if provider.KeyInvalid {
		// 密文解不开：直接给可执行文案，别让上游的 401 顶到用户脸上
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
	// provider 声明的单请求超时（协议/部署上限）优先于路由兜底：两者取更短者。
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
		RouteMode:   routeMode,
		APIKey:      provider.APIKey,
		BaseURL:     provider.BaseURL,
		APIType:     provider.APIType,
		Model:       provider.Model,
		Temperature: temperature,
		MaxTokens:   maxTokens,
		// 与同包 GetDefaultConfig 对齐取 3：取 1 时网关一次瞬时 5xx 就直接降级成
		// "抱歉，AI 服务暂时不可用"落到客户脸上（route 无 fallbacks 时无人接手）。
		MaxRetries:      3,
		RequestTimeout:  route.MaxLatency / 1000,
		SystemPrompt:    req.SystemPrompt,
		DisableThinking: req.DisableThinking,
		// 平台垫资 provider 的分流信息：Source 决定 LLMService 走代理还是直连，
		// ProviderName 决定代理侧寻址哪个真实 provider，其余是计量归因上下文。
		Source:       provider.ProviderSource(),
		ProviderName: provider.Name,
		Scenario:     string(req.Scenario),
		TraceID:      traceContextTraceID(ctx),
		AgentID:      req.AgentID,
		UserID:       req.UserID,
		// F-S090-02 / F-S069-03：平台自有 provider 才允许私网基址；租户
		// provider 的出站由 LLMService 的 GuardedTransport 拨号期复校。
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
		// 严格门禁的两件事分开做：
		//   1) 截断/被过滤/空输出一律失败（finish_reason 与空内容）；
		//   2) JSON 模式下要求「能抽出完整 JSON」，但**不要求原文就是纯 JSON**。
		//
		// 第 2 条为什么不能直接用 ValidateJSONOutput：模型最常见返回是
		// ```json 代码块或带一句解释的 JSON，原文不是合法 JSON 文档，
		// 但夹带的那段是完整的——DispatchStructured 会 extractJSON 并反序列化成功。
		// 在原文上做严格校验会把能用的结果一律判死（实测线上：markdown 包裹时
		// 线索判定全部失败、一条线索都产不出）。
		// 而「截断的半截 JSON」仍然必须在纯 Dispatch 路径上被发现（收件箱摘要
		// 走的就是这条），所以校验的是「可解析」而不是「逐字节合法」。
		var checked GenerateResult
		checked, err = CheckGenerateResult(*result)
		if err == nil && req.JSONMode {
			// extractJSON 只做括号配对，半截 JSON（`{"overview":`）也会返回非空；
			// 必须再走一次反序列化才算「可解析」，否则截断输出会被放行。
			if err = ValidateJSONOutput(extractJSON(checked.Content)); err != nil {
				err = fmt.Errorf("%w: JSON 解析失败", ErrLLMOutputInvalid)
			}
		}
		if err == nil {
			result = &checked
		}
	}

	llmStatus := "ok"
	llmErrMsg := ""
	if err != nil {
		llmStatus = "error"
		llmErrMsg = err.Error()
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

	// total_tokens 缺失时的分层处理。部分自建网关/中转只回 prompt+completion、不回 total，
	// 这时必须信任分列值（total = 分列之和）；全部缺失才按字符数估算兜底——
	// 否则会把厂商给的真实用量丢掉换成估算值，预付费场景下商户账单与厂商账单对不上。
	//
	// 1. total 有 → 直接用；2. total 无但分列有 → 信任分列；3. 全无 → 估算兜底。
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
		totalTokens = 1 // 兜底：绝不能是 0，否则下面除以它的地方会得到 NaN
	}
	// 计价：按输入/输出分别乘各自单价（computeCost），非「总价按比例劈两半」。
	// 这决定了 llm_routing_logs 里 prompt_cost / completion_cost 两列的口径。
	cost, promptCost, completionCost := computeCost(*provider, promptTokens, completionTokens)
	// 平台垫资 provider：计价唯一来源是平台套餐单价快照（sync 按 plan_code 落到
	// 本地镜像价列），整数运算 tokens*price/1000 与平台 PriceTokens 同式同截断。
	// 自带的 CostPer1k* 浮点字段对平台调用不再生效（那是第二定价源，且 float
	// 乘除与平台整数口径在边界值上会差一分）。取不到快照 → 0 分，如实降级。
	// 分 → 元用除 100：整数分除以 100 在 numeric(14,6) 上精确两位小数，
	// daily 聚合 SUM(cost)*100 往返无损。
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
	dispatchResult := &DispatchResult{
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

	// 平台垫资 provider：把本次用量回填给上层（落本地明细 + 更新余额镜像）。
	// 位置在成功之后（失败调用不计量）、react 适配之后（其不改变 token 数）。
	// 这里**不扣费** —— 扣费的权威在平台代理侧（转发时实时扣），本地再扣一次
	// 就是两本账，重试时会二次扣。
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
				// 写入时点的整数分快照原样下发（不再经 float 元 ×100 往返）：
				// sink 落 platform_llm_usage_records 三列与 routing_logs 同源同值。
				InputCostCents:  inputCostCents,
				OutputCostCents: outputCostCents,
			})
		}
	}
	return dispatchResult, nil
}

// ensureJSONWordForJSONMode 保证请求文本里出现小写 "json"。
// OpenAI 兼容网关（Pollinations 等）在 response_format=json_object 时会硬校验
// messages 必须包含字面量 "json"；中文提示常见写法是「JSON」大写，会被 400 拒绝。
// 只在缺失时补一句，不覆盖已有提示词。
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
	// 统一走 messages：部分 provider 适配层只序列化 Messages，SystemPrompt
	// 单独字段会被忽略（实测 mock 请求体只有用户消息），补在 SystemPrompt
	// 上无法保证到达上游。
	req.Messages = append(req.Messages, ChatMessage{Role: "system", Content: instruction})
}

// DispatchStructured 结构化输出
func (d *Dispatcher) DispatchStructured(ctx context.Context, req DispatchRequest, schema any) (*DispatchResult, error) {
	req.JSONMode = true
	ensureJSONWordForJSONMode(&req)
	result, err := d.Dispatch(ctx, req)
	if err != nil {
		return nil, err
	}

	// schema 是对象（绝大多数业务）时优先抽 `{...}`：模型常把
	// matched_keywords 之类的数组写在对象前面，按「最先出现的括号」
	// 抽取会把那半截数组当成整体返回（实测线上：
	// cannot unmarshal array into Go value of type LeadJudgement）。
	jsonStr := extractJSONForSchema(result.Content, schema)
	if jsonStr == "" {
		// response_format=json_object 只是入参约定，兼容网关可以整段忽略它回散文。
		// 兜底：把"只输出 JSON"补成最后一条消息再打一次，仍取不到才认失败。
		retryReq := req
		retryReq.CacheKey = "" // 重试不得复用首轮缓存，否则原样取回同一段散文
		retryReq.Messages = appendJSONRetryMessage(req.Messages, req.Prompt)
		if r2, err2 := d.Dispatch(ctx, retryReq); err2 == nil {
			if s2 := extractJSONForSchema(r2.Content, schema); s2 != "" {
				result, jsonStr = r2, s2
			}
		}
	}
	if jsonStr == "" {
		return result, fmt.Errorf("no JSON content in response: %s", textutil.Truncate(result.Content, 200))
	}
	if err := json.Unmarshal([]byte(jsonStr), schema); err != nil {
		return result, fmt.Errorf("parse JSON: %w", err)
	}
	result.Content = jsonStr
	return result, nil
}

// jsonRetryInstruction 追加在重试请求末尾的硬约束。
const jsonRetryInstruction = "上一条回复不是合法 JSON。现在只输出目标 JSON 对象本身：不要解释文字、不要 markdown 代码块、不要前后缀。"

// appendJSONRetryMessage 保留原对话、追加一条硬约束消息。
// 原请求走 Messages 时接在其后；只走 Prompt 时把约束拼进 Prompt（Messages 为空时才会用 Prompt）。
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

// GetProviderList 获取所有 provider
func (d *Dispatcher) GetProviderList() []ProviderConfig {
	d.mu.RLock()
	defer d.mu.RUnlock()
	list := make([]ProviderConfig, 0, len(d.providers))
	for _, p := range d.providers {
		list = append(list, *p)
	}
	return list
}

// GetAllProviders 获取所有 provider（GetProviderList 的语义别名）。
// 注意：GetProviderList / GetProvider / GetRoute / RemoveProvider 的实际定义
// 在 dispatcher_registry.go（保持向后兼容的返回签名）。
func (d *Dispatcher) GetAllProviders() []ProviderConfig {
	return d.GetProviderList()
}

// GetAllRoutes 获取所有路由（语义别名）
func (d *Dispatcher) GetAllRoutes() []ScenarioRoute {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]ScenarioRoute, 0, len(d.routes))
	for _, r := range d.routes {
		out = append(out, *r)
	}
	return out
}

// CallProviderForTest 调 provider 一次（用于管理后台测试 provider 连通性），不触发告警/熔断/统计：
// 不调 AlertProviderFailure/Success、不调 LogRoutingDecision、不更新 provider.AvgLatencyMs；
// 走 callProvider 同一逻辑（testMode 开关屏蔽副作用）。
func (d *Dispatcher) CallProviderForTest(ctx context.Context, provider *ProviderConfig, req DispatchRequest, route *ScenarioRoute) (*DispatchResult, error) {

	// 管理后台测试入口不经过 Dispatch 的场景预处理，这里补同一套 legacy 场景映射，
	// 否则 req.ExecutionScenarioID 为空会在 applyDispatchCallContext 被判「执行场景非法」，
	// 任何 provider 的「测试连通性」都必然失败。
	fillLegacyExecutionScenario(&req)

	d.testMode.Store(true)
	defer d.testMode.Store(false)

	return d.callProvider(ctx, provider, req, route)
}

// DispatchMultiModel 多模型投票（用于异议处理等高质量场景）
func (d *Dispatcher) DispatchMultiModel(ctx context.Context, req DispatchRequest, providers []string) ([]*DispatchResult, error) {
	results := make([]*DispatchResult, 0, len(providers))
	for _, name := range providers {
		d.mu.RLock()
		provider, ok := d.providers[name]
		d.mu.RUnlock()
		if !ok || !provider.Enabled {
			continue
		}
		// 平台垫资 provider 没有 APIKey（凭据只在平台侧），不能按空 Key 跳过；
		// 只要求平台代理可用。自带 Key provider 仍然必须有 Key。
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

// DefaultVoteAgreementThreshold 投票一致阈值的代码兜底；生效值走 VoteAgreementThreshold()。
const DefaultVoteAgreementThreshold = 0.80

var voteAgreementThresholdProvider func() float64

// SetVoteAgreementThresholdProvider 注入投票一致阈值；传 nil 视为不注入。
func SetVoteAgreementThresholdProvider(fn func() float64) {
	voteAgreementThresholdProvider = fn
}

// VoteAgreementThreshold 生效的投票一致阈值。区间 (0,1]：非正数会让任何一对答案都算一致
// （投票直接退化成随便选一个），大于 1 则永远选不出共识。越界一律回落兜底。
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

// MultiModelVote 多模型投票返回最一致答案：
// 1. 归一化后计算两两 bigram-Jaccard 相似度；
// 2. 支持数 = 与自身相似度 ≥阈值 的答案数（含自身）；
// 3. 存在严格过半多数派 → 返回该派系中 QualityScore 最高者的原文；
// 4. 无过半多数派 → 回退 QualityScore 最高者。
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

// extractJSONForSchema 按目标结构的形态挑选要抽取的片段。
//
// schema 是结构体/指针（对象）时只接受 `{...}`；只有目标是切片/数组时才取 `[...]`。
// 依据是「模型输出里数组常出现在对象之前」（matched_keywords、evidence 这类字段
// 会先写出来），按最先出现的括号抽取会把数组半截当成整体，反序列化必然报
// cannot unmarshal array into Go value of type ...。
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

// schemaIsArray 判断目标是否为切片/数组（含指向它们的指针）。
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

// extractJSONObject 抽取第一个完整的 `{...}`；没有返回空串。
func extractJSONObject(content string) string { return extractBalanced(content, '{', '}') }

// extractJSONArray 抽取第一个完整的 `[...]`；没有返回空串。
func extractJSONArray(content string) string { return extractBalanced(content, '[', ']') }

// extractBalanced 从首个 open 开始按括号配对截取，正确处理字符串与转义。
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

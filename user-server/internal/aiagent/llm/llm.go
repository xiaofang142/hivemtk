package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"hivemtk-user/internal/aiagent/providerpool"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/utils/logger"
)

type LLMConfig struct {
	APIKey           string
	BaseURL          string
	APIType          string
	Model            string
	MaxRetries       int
	RequestTimeout   int
	Temperature      float64
	MaxTokens        int
	TopP             float64
	FrequencyPenalty float64
	PresencePenalty  float64
	ResponseFormat   string
	DisableThinking  bool
	SystemPrompt     string
	Logprobs         bool
	TopLogprobs      int
	Tools            []ToolDefinition
	ToolChoice       string
	Messages         []ChatMessage

	Source       string
	ProviderName string
	Scenario     string
	AgentID      string
	UserID       string
	TraceID      string

	RouteMode               string
	ProviderContinuationRef string
	AllowPrivateBaseURL     bool
	MaxRequestBytes         int64

	ExecutionScenarioID   string
	LLMSessionRef         string
	RequestIdempotencyKey string
	PromptPrefixHash      string
}

type ToolDefinition struct {
	Type     string             `json:"type"`
	Function ToolFunctionSchema `json:"function"`
}

type ToolFunctionSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type LLMServiceInterface interface {
	Generate(ctx context.Context, config *LLMConfig, prompt string) (string, error)
	GenerateWithTools(ctx context.Context, config *LLMConfig, prompt string) (*GenerateResult, error)
	GenerateStructured(ctx context.Context, config *LLMConfig, prompt string, responseSchema any) (any, error)
	ValidateConfig(config *LLMConfig) error
	GetDefaultConfig() *LLMConfig
}

type LLMService struct {
	httpClient    *http.Client
	guardedClient *http.Client
}

const DefaultLLMHTTPTimeout = 180 * time.Second

var defaultHTTPTimeout = DefaultLLMHTTPTimeout

var defaultHTTPTimeoutProvider func() time.Duration

func SetDefaultHTTPTimeoutProvider(fn func() time.Duration) {
	defaultHTTPTimeoutProvider = fn
}

func DefaultHTTPTimeout() time.Duration {
	if p := defaultHTTPTimeoutProvider; p != nil {
		if d := p(); d > 0 {
			return d
		}
	}
	return defaultHTTPTimeout
}

func setDefaultHTTPTimeout(d time.Duration) {
	if d <= 0 {
		return
	}
	defaultHTTPTimeout = d
}

func NewLLMService() *LLMService {
	return &LLMService{
		httpClient: &http.Client{
			Timeout: DefaultHTTPTimeout(),
		},
		guardedClient: guardedLLMHTTPClient(),
	}
}

type chatRequest struct {
	Model            string           `json:"model"`
	Messages         []chatMessage    `json:"messages"`
	Temperature      float64          `json:"temperature,omitempty"`
	MaxTokens        int              `json:"max_tokens,omitempty"`
	TopP             float64          `json:"top_p,omitempty"`
	FrequencyPenalty float64          `json:"frequency_penalty,omitempty"`
	PresencePenalty  float64          `json:"presence_penalty,omitempty"`
	ResponseFormat   map[string]any   `json:"response_format,omitempty"`
	Thinking         map[string]any   `json:"thinking,omitempty"`
	Stream           bool             `json:"stream"`
	Tools            []map[string]any `json:"tools,omitempty"`
	ToolChoice       any              `json:"tool_choice,omitempty"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
}

type chatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function chatToolCallFunc `json:"function"`
}

type chatToolCallFunc struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatResponse struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index   int `json:"index"`
		Message struct {
			Role              string         `json:"role"`
			Content           string         `json:"content"`
			ReasoningContent  string         `json:"reasoning,omitempty"`
			ReasoningContent2 string         `json:"reasoning_content,omitempty"`
			ToolCalls         []chatToolCall `json:"tool_calls,omitempty"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		TotalTokens         int `json:"total_tokens"`
		CachedInputTokens   int `json:"cached_tokens"`
		CacheCreationTokens int `json:"cache_creation_input_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		InputTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error,omitempty"`
}

type GenerateResult struct {
	Content              string
	ToolCalls            []ToolCall
	FinishReason         string
	Usage                TokenUsage
	ProviderRequestID    string
	ProviderContinuation string
}

func (s *LLMService) Generate(ctx context.Context, config *LLMConfig, prompt string) (string, error) {
	result, err := s.GenerateWithTools(ctx, config, prompt)
	if err != nil {
		return "", err
	}
	return result.Content, nil
}

func sanitizeToolName(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	return b.String()
}

func (s *LLMService) GenerateWithTools(ctx context.Context, config *LLMConfig, prompt string) (*GenerateResult, error) {
	if err := s.ValidateConfig(config); err != nil {
		return nil, err
	}

	var messages []chatMessage
	if len(config.Messages) > 0 {
		messages = make([]chatMessage, 0, len(config.Messages))
		for _, m := range config.Messages {
			nm := m.Name
			if nm != "" {
				nm = sanitizeToolName(nm)
			}
			messages = append(messages, chatMessage{
				Role:       m.Role,
				Content:    m.Content,
				ToolCallID: m.ToolCallID,
				Name:       nm,
				ToolCalls:  toChatToolCalls(m.ToolCalls),
			})
		}
	} else {
		messages = []chatMessage{}
		if config.SystemPrompt != "" {
			messages = append(messages, chatMessage{Role: "system", Content: config.SystemPrompt})
		}
		messages = append(messages, chatMessage{Role: "user", Content: prompt})
	}

	reqBody := chatRequest{
		Model:            config.Model,
		Messages:         messages,
		Temperature:      config.Temperature,
		MaxTokens:        config.MaxTokens,
		TopP:             config.TopP,
		FrequencyPenalty: config.FrequencyPenalty,
		PresencePenalty:  config.PresencePenalty,
		Stream:           false,
	}
	if config.ResponseFormat == "json_object" {
		reqBody.ResponseFormat = map[string]any{"type": "json_object"}
	}
	if config.DisableThinking && supportsThinkingSwitch(config.Model, config.APIType) {
		reqBody.Thinking = map[string]any{"type": "disabled"}
	}

	toolNameMap := make(map[string]string)
	if len(config.Tools) > 0 {
		reqBody.Tools = make([]map[string]any, 0, len(config.Tools))
		for _, t := range config.Tools {
			fnType := t.Type
			if fnType == "" {
				fnType = "function"
			}
			safe := sanitizeToolName(t.Function.Name)
			toolNameMap[safe] = t.Function.Name
			logger.Infof("[LLM] tool: name=%s desc_len=%d params=%v",
				t.Function.Name, len(t.Function.Description), t.Function.Parameters != nil)
			reqBody.Tools = append(reqBody.Tools, map[string]any{
				"type": fnType,
				"function": map[string]any{
					"name":        safe,
					"description": t.Function.Description,
					"parameters":  t.Function.Parameters,
				},
			})
		}
		choice := config.ToolChoice
		if choice == "" {
			choice = "auto"
		}
		if choice == "auto" || choice == "none" || choice == "required" {
			reqBody.ToolChoice = choice
		} else if strings.HasPrefix(choice, "{") {
			var obj map[string]any
			if err := json.Unmarshal([]byte(choice), &obj); err == nil {
				if fn, ok := obj["function"].(map[string]any); ok {
					if nm, ok := fn["name"].(string); ok && nm != "" {
						fn["name"] = sanitizeToolName(nm)
					}
				}
				reqBody.ToolChoice = obj
			} else {
				reqBody.ToolChoice = "auto"
			}
		} else {
			reqBody.ToolChoice = "auto"
		}
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	logger.Infof("[LLM] request: model=%s tools=%d tool_choice=%v messages=%d body_len=%d config_tools=%d config_toolchoice=%q",
		config.Model, len(reqBody.Tools), reqBody.ToolChoice, len(messages), len(bodyBytes), len(config.Tools), config.ToolChoice)

	if debugDir := os.Getenv("LLM_DEBUG_DUMP_DIR"); debugDir != "" && len(reqBody.Tools) > 0 {
		if err := os.MkdirAll(debugDir, 0700); err == nil {
			_ = os.WriteFile(filepath.Join(debugDir, "llm_with_tools.json"), bodyBytes, 0600)
		}
	}

	resp, err := s.callProvider(ctx, config, bodyBytes)
	if err != nil {
		return nil, err
	}

	if len(resp.Choices) == 0 {
		return nil, fmt.Errorf("empty response from LLM: model=%s", config.Model)
	}

	choice := resp.Choices[0]
	content := choice.Message.Content
	if content == "" {
		if r := choice.Message.ReasoningContent + choice.Message.ReasoningContent2; r != "" {
			runes := []rune(r)
			head := runes
			if len(head) > 40 {
				head = head[:40]
			}
			logger.Warnf("[LLM] 模型只返回思考文本无正式内容，按空回复处理（不外发推理文本）model=%s reasoning_len=%d head=%q",
				config.Model, len(runes), string(head))
		}
	}
	cachedInput := resp.Usage.CachedInputTokens + resp.Usage.PromptTokensDetails.CachedTokens + resp.Usage.InputTokensDetails.CachedTokens
	result := &GenerateResult{
		Content:      content,
		FinishReason: choice.FinishReason,
		Usage: TokenUsage{
			PromptTokens:        resp.Usage.PromptTokens,
			CompletionTokens:    resp.Usage.CompletionTokens,
			TotalTokens:         resp.Usage.TotalTokens,
			CachedInputTokens:   cachedInput,
			CacheCreationTokens: resp.Usage.CacheCreationTokens,
		},
		ProviderRequestID:    resp.ID,
		ProviderContinuation: resp.ID,
	}
	if continuation := strings.TrimSpace(config.ProviderContinuationRef); continuation != "" {
		result.ProviderContinuation = continuation
	}
	if len(choice.Message.ToolCalls) > 0 {
		result.ToolCalls = make([]ToolCall, 0, len(choice.Message.ToolCalls))
		for _, tc := range choice.Message.ToolCalls {
			name := tc.Function.Name
			if orig, ok := toolNameMap[name]; ok {
				name = orig
			}
			result.ToolCalls = append(result.ToolCalls, ToolCall{
				ID:   tc.ID,
				Type: tc.Type,
				Function: ToolCallFunction{
					Name:      name,
					Arguments: tc.Function.Arguments,
				},
			})
		}
	}

	return result, nil
}

func toChatToolCalls(tcs []ToolCall) []chatToolCall {
	if len(tcs) == 0 {
		return nil
	}
	out := make([]chatToolCall, 0, len(tcs))
	for _, tc := range tcs {
		out = append(out, chatToolCall{
			ID:   tc.ID,
			Type: tc.Type,
			Function: chatToolCallFunc{
				Name:      sanitizeToolName(tc.Function.Name),
				Arguments: tc.Function.Arguments,
			},
		})
	}
	return out
}

func (s *LLMService) GenerateStructured(ctx context.Context, config *LLMConfig, prompt string, responseSchema any) (any, error) {
	schemaJSON, _ := json.Marshal(responseSchema)
	structuredPrompt := fmt.Sprintf("%s\n\n请严格按照以下 JSON Schema 输出响应（仅输出合法 JSON，不要其他说明文字）：\n%s", prompt, string(schemaJSON))

	cfg := *config
	if cfg.ResponseFormat != "json_object" {
		cfg.ResponseFormat = "json_object"
	}

	rawJSON, err := s.Generate(ctx, &cfg, structuredPrompt)
	if err != nil {
		return nil, err
	}

	rawJSON = extractJSON(rawJSON)
	if rawJSON == "" {
		return nil, fmt.Errorf("no JSON content in LLM response")
	}

	result := responseSchema
	if result == nil {
		var generic map[string]any
		if err := json.Unmarshal([]byte(rawJSON), &generic); err != nil {
			return nil, fmt.Errorf("parse JSON: %w", err)
		}
		return generic, nil
	}
	if err := json.Unmarshal([]byte(rawJSON), result); err != nil {
		return nil, fmt.Errorf("parse JSON to schema: %w", err)
	}
	return result, nil
}

func shouldUsePlatformProxy(config *LLMConfig) bool {
	return config != nil && (config.Source == LLMProviderSourcePlatform || strings.TrimSpace(config.RouteMode) == RouteModeProxy)
}

// supportsThinkingSwitch 判断模型是否接受 OpenAI 兼容的 thinking 开关。
//
// 只对 DeepSeek 系列开放：thinking 是厂商扩展字段，对不认识它的上游发出去
// 可能直接被拒（400 unknown field），所以不能按协议族（openai）一刀切。
//
// 早先这里写死 model == "deepseek-flash"，线上实际模型是 deepseek-v4.1-flash-1017
// 这类带版本与渠道前缀的名字，条件恒不成立 → 关思考静默失效 → 推理文本吃满
// 输出预算 → finish_reason=length → 结构化 JSON 永远拿不到。
func supportsThinkingSwitch(model, apiType string) bool {
	switch strings.ToLower(strings.TrimSpace(apiType)) {
	case "", "openai", "deepseek":
	default:
		return false
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(model)), "deepseek")
}

// isRejectedUnknownField 判断 4xx 是否因为请求体里有上游不认识的字段。
// 只看 400/422：这两种是"参数不合法"的语义；401/403 是鉴权、429 是限流，
// 都不能当成字段问题，否则会把鉴权失败误判成"去掉 thinking 就能过"。
func isRejectedUnknownField(status int, body []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return false
	}
	text := strings.ToLower(string(body))
	for _, marker := range []string{
		"unknown field", "unrecognized", "unexpected field", "invalid field",
		"extra fields not permitted", "not allowed", "unsupported parameter", "thinking",
	} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}

// withoutThinkingField 从已序列化的请求体里去掉 thinking 键，其余字段原样保留。
func withoutThinkingField(body []byte) []byte {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}
	if _, ok := payload["thinking"]; !ok {
		return body
	}
	delete(payload, "thinking")
	encoded, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return encoded
}

func chatCompletionsEndpoint(baseURL, apiType, model string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if apiType == "azure" {
		base = strings.TrimSuffix(base, "/v1")
		return fmt.Sprintf("%s/openai/deployments/%s/chat/completions?api-version=2024-02-01", base, model)
	}
	if apiType == "anthropic" {
		base = strings.TrimSuffix(base, "/v1")
		return base + "/v1/messages"
	}
	if strings.HasSuffix(base, "/v1") || strings.HasSuffix(base, "/v1beta/openai") {
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

func (s *LLMService) callProvider(ctx context.Context, config *LLMConfig, body []byte) (*chatResponse, error) {
	if shouldUsePlatformProxy(config) {
		return s.callPlatformProxy(ctx, config, body)
	}

	baseURL := config.BaseURL
	if baseURL == "" {
		switch config.APIType {
		case "azure":
			baseURL = "https://api.openai.azure.com"
		case "anthropic":
			baseURL = "https://api.anthropic.com"
		default:
			baseURL = "https://api.openai.com"
		}
	}
	if !config.AllowPrivateBaseURL {
		if err := ValidateProviderBaseURL(baseURL); err != nil {
			return nil, err
		}
	}
	if config.MaxRequestBytes > 0 && int64(len(body)) > config.MaxRequestBytes {
		return nil, fmt.Errorf("请求体 %d 字节超过 provider 声明的上限 %d", len(body), config.MaxRequestBytes)
	}
	client := s.httpClient
	if !config.AllowPrivateBaseURL && s.guardedClient != nil {
		client = s.guardedClient
	}
	endpoint := chatCompletionsEndpoint(baseURL, config.APIType, config.Model)

	maxRetries := config.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 1
	}

	var lastErr error
	thinkingAttempted := config.DisableThinking && supportsThinkingSwitch(config.Model, config.APIType)
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			backoff := time.Duration(1<<attempt) * time.Second
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff):
			}
		}

		req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/json")

		switch config.APIType {
		case "anthropic":
			req.Header.Set("x-api-key", config.APIKey)
			req.Header.Set("anthropic-version", "2023-06-01")
		case "azure":
			req.Header.Set("api-key", config.APIKey)
		default:
			req.Header.Set("Authorization", "Bearer "+config.APIKey)
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("HTTP request failed: %w", err)
			logger.Errorf("[LLM] request error (attempt %d/%d): %v", attempt+1, maxRetries, err)
			if isUnreachable(err) {
				return nil, lastErr
			}
			continue
		}

		respBody, err := readBoundedLLMBody(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("read response: %w", err)
			continue
		}

		if resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("server error: status=%d body=%s", resp.StatusCode, truncateLLMBody(respBody))
			logger.Errorf("[LLM] server error (attempt %d/%d): %s", attempt+1, maxRetries, truncateLLMBody(respBody))
			continue
		}

		if resp.StatusCode != http.StatusOK {

			if resp.StatusCode == http.StatusTooManyRequests {
				return nil, &RateLimitError{
					StatusCode: resp.StatusCode,
					RetryAfter: parseRetryAfterSeconds(resp.Header.Get("Retry-After")),
					Body:       truncateLLMBody(respBody),
				}
			}
			// thinking 是厂商扩展字段：上游若不认识它，会以 4xx 明确拒绝整个请求。
			// 这时去掉该字段重试一次，把"关思考失败"降级成"这次没关成"，
			// 而不是因一个可选优化就把整条业务请求判死。
			// 去字段重试单独占一次尝试（attempt--），否则 maxRetries=1 时没有第二次机会。
			if thinkingAttempted && isRejectedUnknownField(resp.StatusCode, respBody) {
				logger.Warnf("[LLM] 上游拒绝 thinking 字段（status=%d），去掉该字段重试 model=%s",
					resp.StatusCode, config.Model)
				body = withoutThinkingField(body)
				thinkingAttempted = false
				attempt--
				continue
			}
			return nil, fmt.Errorf("LLM API error: status=%d body=%s", resp.StatusCode, truncateLLMBody(respBody))
		}

		var chatResp chatResponse
		if err := json.Unmarshal(respBody, &chatResp); err != nil {
			return nil, fmt.Errorf("decode response: %w (body=%s)", err, truncateLLMBody(respBody))
		}

		if chatResp.Error != nil {
			return nil, fmt.Errorf("LLM API error: %s", truncateBody([]byte(chatResp.Error.Message), 500))
		}
		applyNormalizedProviderUsage(&chatResp, respBody, config)

		// 关闭思考后模型可能返回空内容（既不报错也不给正文，reasoning 也空）。
		// 原实现只在 API 报错时回退 thinking 开关，空内容被当作成功返回，
		// 上层解析不到 JSON，表现为 no JSON content in response（冒号后为空）。
		// 此时若还开着 DisableThinking，关掉它再试一次。
		if thinkingAttempted && llmResponseContentEmpty(&chatResp) {
			logger.Warnf("[llm] 关闭思考后返回空内容，回退为开启思考重试 model=%s attempt=%d", config.Model, attempt)
			thinkingAttempted = false
			config.DisableThinking = false
			body = withoutThinkingField(body)
			attempt--
			continue
		}

		return &chatResp, nil
	}

	return nil, fmt.Errorf("LLM request failed after %d attempts: %w", maxRetries, lastErr)
}

func applyNormalizedProviderUsage(resp *chatResponse, raw []byte, config *LLMConfig) {
	if resp == nil || len(raw) == 0 {
		return
	}
	parsed, err := ParseProviderResponse(raw)
	if err != nil {
		return
	}
	if parsed.Usage.PromptTokens > 0 || parsed.Usage.CompletionTokens > 0 || parsed.Usage.TotalTokens > 0 {
		resp.Usage.PromptTokens = parsed.Usage.PromptTokens
		resp.Usage.CompletionTokens = parsed.Usage.CompletionTokens
		resp.Usage.TotalTokens = parsed.Usage.TotalTokens
	}
	if parsed.Usage.CachedInputTokens > 0 {
		resp.Usage.CachedInputTokens = parsed.Usage.CachedInputTokens
	}
	if parsed.Usage.CacheCreationTokens > 0 {
		resp.Usage.CacheCreationTokens = parsed.Usage.CacheCreationTokens
	}
	if parsed.RequestID != "" {
		resp.ID = parsed.RequestID
	}
	if config != nil && parsed.ContinuationRef != "" {
		config.ProviderContinuationRef = parsed.ContinuationRef
	}
}

func (s *LLMService) ValidateConfig(config *LLMConfig) error {
	if config == nil {
		return fmt.Errorf("config is required")
	}
	if config.APIKey == "" {
		logger.Warnf("[llm] WARN: APIKey empty for base_url=%s (local model is fine; cloud will 401)", config.BaseURL)
	}
	if config.Model == "" {
		return fmt.Errorf("model is required")
	}

	if config.MaxRetries <= 0 {
		config.MaxRetries = 1
	}
	if config.RequestTimeout <= 0 {
		config.RequestTimeout = 60
	}
	if config.Temperature < 0 || config.Temperature > 2 {
		return fmt.Errorf("temperature must be between 0 and 2")
	}
	if config.MaxTokens <= 0 {
		config.MaxTokens = 2048
	}
	return nil
}

func (s *LLMService) GetDefaultConfig() *LLMConfig {
	inf := config.GetAppConfig().Inference.LLM
	baseURL := inf.BaseURL
	model := inf.Model
	apiKey := inf.APIKey
	apiType := "openai"

	if o := GetGlobalLLMOverride(); o != nil && o.Enabled {
		accounts := o.NormalizeAccounts()
		if len(accounts) > 0 {
			limiter := providerpool.NewGlobalLimiter()
			pool := providerpool.New(accounts, limiter, "llm")
			if acc, _, err := pool.Acquire(context.Background()); err == nil {
				baseURL = strings.TrimSpace(acc.BaseURL)
				model = strings.TrimSpace(acc.Model)
				apiKey = acc.APIKey
				if p := strings.ToLower(strings.TrimSpace(acc.APIType)); p != "" {
					apiType = p
				}
				logger.Infof("[llm] 使用全局手动配置(账号池) base_url=%s model=%s api_type=%s", baseURL, model, apiType)
			}
		}
	}

	if baseURL == "" {
		baseURL = config.DefaultLLMBaseURLDev
	}
	if model == "" {
		model = config.DefaultLLMModel()
	}
	return &LLMConfig{
		Model:            model,
		APIType:          apiType,
		BaseURL:          baseURL,
		APIKey:           apiKey,
		MaxRetries:       3,
		RequestTimeout:   60,
		Temperature:      0.7,
		MaxTokens:        2048,
		TopP:             0.9,
		FrequencyPenalty: 0,
		PresencePenalty:  0,
		ResponseFormat:   "json_object",
	}
}

func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	startObj := strings.Index(s, "{")
	startArr := strings.Index(s, "[")

	var start int
	if startObj == -1 && startArr == -1 {
		return ""
	}
	if startObj == -1 {
		start = startArr
	} else if startArr == -1 {
		start = startObj
	} else if startObj < startArr {
		start = startObj
	} else {
		start = startArr
	}

	openCount := 0
	openCh := byte(s[start])
	var closeCh byte
	if openCh == '{' {
		closeCh = '}'
	} else {
		closeCh = ']'
	}

	inString := false
	escape := false
	for i := start; i < len(s); i++ {
		c := s[i]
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
		if c == openCh {
			openCount++
		} else if c == closeCh {
			openCount--
			if openCount == 0 {
				return s[start : i+1]
			}
		}
	}
	return s[start:]
}

// llmResponseContentEmpty 判断响应是否没有任何可用正文。
func llmResponseContentEmpty(resp *chatResponse) bool {
	if resp == nil || len(resp.Choices) == 0 {
		return true
	}
	msg := resp.Choices[0].Message
	return strings.TrimSpace(msg.Content) == "" && strings.TrimSpace(msg.ReasoningContent) == ""
}

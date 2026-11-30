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

// LLMConfig LLM配置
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
	SystemPrompt     string
	Logprobs         bool
	TopLogprobs      int
	Tools            []ToolDefinition
	ToolChoice       string
	Messages         []ChatMessage

	// Source provider 来源："" / "self" = 商户自带 Key（直连厂商）；
	// "platform" = 平台垫资（**不直连**，改走平台代理）。
	//
	// 为什么在这里分而不是在 dispatcher 分：真正发 HTTP 的是 LLMService.callProvider，
	// 分在 dispatcher 就得把整条报文的构造逻辑复制一份到代理路径上，两份很快会漂移。
	Source string
	// ProviderName provider 标识。代理路径用它寻址平台侧的真实 provider
	ProviderName string
	// Scenario / AgentID / UserID / TraceIDID 计量归因上下文，代理路径会带上
	Scenario string
	AgentID  string
	UserID   string
	TraceID  string

	// RouteMode 由 ResolveRouteMode 按 provider 能力解析：direct 直连厂商，
	// proxy 瞬时经平台代理；Source=platform 无论本字段如何都强制 proxy。
	RouteMode string

	// ProviderContinuationRef 是 provider adapter 从真实响应归一出的续接引用；
	// 默认 store=false 时只用于本地关联，不向厂商声明原生会话。
	ProviderContinuationRef string

	// ExecutionScenarioID 隔离执行链；DispatchScenario 仅路由/计费。
	ExecutionScenarioID   string
	LLMSessionRef         string
	RequestIdempotencyKey string
	PromptPrefixHash      string

	// AllowPrivateBaseURL 允许私网/环回基址（平台自有 provider 专用）。
	// 租户经管理接口创建的 provider 永远为 false——那条路径必须过
	// ValidateProviderBaseURL + 拨号期 GuardedTransport（F-S090-02）。
	AllowPrivateBaseURL bool
	// MaxRequestBytes 请求体上限（provider 声明的协议上限，0=不额外限制；
	// 响应体另有全局 32MB 封顶，见 maxLLMResponseBytes）。
	MaxRequestBytes int64
}

// ToolDefinition OpenAI 兼容的工具定义
type ToolDefinition struct {
	Type     string             `json:"type"`
	Function ToolFunctionSchema `json:"function"`
}

// ToolFunctionSchema 工具函数 schema
type ToolFunctionSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// ChatMessage 通用对话消息（支持 user/assistant/tool/system 角色）
type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}

// ToolCall OpenAI 兼容的工具调用结构
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction 工具调用 function 部分
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// LLMServiceInterface LLM服务接口
type LLMServiceInterface interface {
	Generate(ctx context.Context, config *LLMConfig, prompt string) (string, error)
	GenerateWithTools(ctx context.Context, config *LLMConfig, prompt string) (*GenerateResult, error)
	GenerateStructured(ctx context.Context, config *LLMConfig, prompt string, responseSchema any) (any, error)
	ValidateConfig(config *LLMConfig) error
	GetDefaultConfig() *LLMConfig
}

// LLMService LLM服务实现
// 支持 OpenAI 兼容协议（OpenAI/Azure OpenAI/DeepSeek/通义千问/Moonshot 等）
type LLMService struct {
	httpClient *http.Client
	// guardedClient 直连租户 provider 的出站客户端（禁止私网/重定向/代理）。
	// 平台自有 provider（AllowPrivateBaseURL=true）仍走 httpClient。
	guardedClient *http.Client
}

// DefaultLLMHTTPTimeout LLM 客户端 HTTP 请求默认超时的代码兜底。
const DefaultLLMHTTPTimeout = 180 * time.Second

var defaultHTTPTimeout = DefaultLLMHTTPTimeout

var defaultHTTPTimeoutProvider func() time.Duration

// SetDefaultHTTPTimeoutProvider 注入 LLM 客户端 HTTP 默认超时；传 nil 视为不注入。
// 与下面的包级变量并存：变量供历史调用点与测试直接改，provider 供参数中心注入；
// DefaultHTTPTimeout() 会优先走 provider。
func SetDefaultHTTPTimeoutProvider(fn func() time.Duration) {
	defaultHTTPTimeoutProvider = fn
}

// DefaultHTTPTimeout 生效的 LLM 客户端 HTTP 请求超时。非正值一律回落兜底——
// 0 表示不超时，一个卡住的上游会把 worker 永久占住。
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

// NewLLMService 创建新的LLM服务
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

// GenerateResult LLM 调用结果（智能体支持）
//
// 字段含义：
//   - Content：文本内容（finish_reason=stop/length 时为最终回复；
//     finish_reason=tool_calls 时可能为空或仅是 LLM 的中间说明）
//   - ToolCalls：LLM 决定调用的工具列表（finish_reason=tool_calls 时非空）
//   - FinishReason：stop / length / tool_calls / content_filter
//   - Usage：token 用量统计
type GenerateResult struct {
	Content              string
	ToolCalls            []ToolCall
	FinishReason         string
	Usage                TokenUsage
	ProviderRequestID    string
	ProviderContinuation string
}

// Generate 生成文本回复（向后兼容）。
//
// 注意：当 config.Tools 非空时，LLM 可能返回 tool_calls 而非文本内容；
// 此时本方法只返回 content（可能为空字符串）。需要获取 tool_calls 的调用方
// 请使用 GenerateWithTools。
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
		// 绝不回退取 reasoning/reasoning_content：那是模型思考过程，不是给客户看的回复。
		// 回退会导致推理文本经 polish 后原样投递给真实客户。保持为空，由上游空回复兜底处理。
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

// GenerateStructured 生成结构化回复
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

// shouldUsePlatformProxy 决定单笔调用是否走平台代理：
// Source=platform 无本地 Key 时强制代理；显式 RouteMode=proxy 是部署主动放行。
func shouldUsePlatformProxy(config *LLMConfig) bool {
	return config != nil && (config.Source == LLMProviderSourcePlatform || strings.TrimSpace(config.RouteMode) == RouteModeProxy)
}

// chatCompletionsEndpoint 按 provider 协议与 base_url 形态解析聊天补全端点。
// OpenAI 兼容 base_url 可能已带 /v1 或 /v1beta/openai，不能重复拼 /v1。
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
	// 平台垫资 provider：不直连厂商，改走平台代理（Key 只在平台侧，扣费在平台侧）。
	// 这一层是整条链路的唯一分叉点，见 llm_platform_proxy.go 的文件头。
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
	// F-S090-02：配置期已经校验过租户 provider 的 base_url，这里再复校一次
	// （数据库存量行、config 装配行、参数中心全局覆盖都可能绕过创建校验）。
	// 平台自有 provider（AllowPrivateBaseURL）豁免——本地推理/内网网关是合法形态。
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
			// Azure OpenAI 用 api-key 头，Bearer 会被 401（F-S069-04）。
			req.Header.Set("api-key", config.APIKey)
		default:
			req.Header.Set("Authorization", "Bearer "+config.APIKey)
		}

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("HTTP request failed: %w", err)
			logger.Errorf("[LLM] request error (attempt %d/%d): %v", attempt+1, maxRetries, err)
			if isUnreachable(err) {
				// 端口没人监听/域名解析不出来，退避到下一次也不会自愈 ⇒ 立刻返回
				return nil, lastErr
			}
			continue
		}

		// F-S090-02：响应体封顶；错误文本只带截断后的 body，避免把内网页面/
		// 元数据文档原样回给调用方。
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
			return nil, fmt.Errorf("LLM API error: status=%d body=%s", resp.StatusCode, truncateLLMBody(respBody))
		}

		var chatResp chatResponse
		if err := json.Unmarshal(respBody, &chatResp); err != nil {
			return nil, fmt.Errorf("decode response: %w (body=%s)", err, truncateLLMBody(respBody))
		}

		if chatResp.Error != nil {
			// 上游 error.message 同样是不可信文本（可能回显请求体/内网信息），截断。
			return nil, fmt.Errorf("LLM API error: %s", truncateBody([]byte(chatResp.Error.Message), 500))
		}
		applyNormalizedProviderUsage(&chatResp, respBody, config)

		return &chatResp, nil
	}

	return nil, fmt.Errorf("LLM request failed after %d attempts: %w", maxRetries, lastErr)
}

// applyNormalizedProviderUsage 用统一 provider adapter 解析真实响应里的
// cached/create tokens、request ID 与 continuation ref；不替换 chatResp 的正文与工具调用，
// 避免把 OpenAI 兼容结构误改成 provider 特有结构。解析失败不影响原有兼容路径。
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

// ValidateConfig 验证配置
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

// GetDefaultConfig 获取默认配置（本地优先）
//
// 优先级：config.yaml inference.llm > 参数中心 llm.global_override（DB 驱动，
// SaaS 多租户在线改）> 内置本地默认（127.0.0.1:8207）。
// 默认即本地 mtk-llm（llama.cpp，OpenAI 兼容）；用户配置线上 base_url+api_key 即切线上。
// LLM API 连接信息禁止走环境变量：env 层已移除（2026-11-12 SaaS 兼容改造）。
func (s *LLMService) GetDefaultConfig() *LLMConfig {
	inf := config.GetAppConfig().Inference.LLM
	baseURL := inf.BaseURL
	model := inf.Model
	apiKey := inf.APIKey
	apiType := "openai"

	// 全局 LLM 手动配置（参数中心 llm.global_override）：优先级在 config.yaml 之后、
	// 内置默认之前。enabled=true 且 base_url 非空才生效——只想关掉线上指向时
	// 保持 enabled=false，走原有回落链。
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
		// SenseNova deepseek-flash 在思考模式下不支持 frequency_penalty/presence_penalty，
		// 且 DeepSeek 官方已标记为 deprecated；默认置 0 以 omitempty 不发送，提升兼容性。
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

package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"

	"hivemtk-user/internal/pkg/tracing"
	"hivemtk-user/internal/platform"
)

const (
	LLMProviderSourceSelf     = "self"
	LLMProviderSourcePlatform = "platform"
)

var platformProxyCaller = func() *platform.LLMProxyClient {
	return platform.NewLLMProxyClient()
}

func SetPlatformProxyCallerForTest(fn func() *platform.LLMProxyClient) {
	if fn == nil {
		platformProxyCaller = func() *platform.LLMProxyClient { return platform.NewLLMProxyClient() }
		return
	}
	platformProxyCaller = fn
}

func IsPlatformProxyConfigured() bool {
	return platformProxyCaller().Available()
}

func CallPlatformInference(ctx context.Context, kind, provider string, body []byte) (*platform.LLMProxyResponse, error) {
	client := platformProxyCaller()
	if !client.Available() {
		return nil, fmt.Errorf("平台推理服务未配置（PLATFORM_API_URL / PLATFORM_MERCHANT_KEY 缺失）")
	}
	meta := platform.LLMCallMeta{
		Scenario:   kind,
		TraceID:    tracing.TraceIDFromContext(ctx),
		TenantCode: platform.TenantCodeFromContext(ctx),
	}
	return client.Inference(ctx, kind, provider, body, meta)
}

func platformProxyContextVersion() string {
	if platformProxyContextV2Enabled() {
		return platform.LLMProxyContractVersion
	}
	return ""
}

func platformProxyContextV2Enabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LLM_PROXY_CONTEXT_V2_ENABLED"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func (s *LLMService) callPlatformProxy(ctx context.Context, config *LLMConfig, body []byte) (*chatResponse, error) {
	client := platformProxyCaller()
	if !client.Available() {
		return nil, fmt.Errorf("平台模型未配置（PLATFORM_API_URL / PLATFORM_MERCHANT_KEY 缺失）：" +
			"请在系统设置中配置平台地址后重试")
	}
	meta := platform.LLMCallMeta{
		Scenario:            config.Scenario,
		TraceID:             config.TraceID,
		AgentID:             config.AgentID,
		UserID:              config.UserID,
		ContractVersion:     platformProxyContextVersion(),
		OpaqueSessionKey:    config.LLMSessionRef,
		ExecutionScenarioID: config.ExecutionScenarioID,
		IdempotencyKey:      config.RequestIdempotencyKey,
		TenantCode:          platform.TenantCodeFromContext(ctx),
	}
	resp, err := client.ChatCompletions(ctx, config.ProviderName, body, meta)
	if err != nil {
		return nil, fmt.Errorf("调用平台模型失败: %w", err)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		parsed, parseErr := parseChatResponse(resp.Body)
		if parseErr != nil {
			return nil, parseErr
		}
		if resp.CachedInputTokens > 0 {
			parsed.Usage.CachedInputTokens = int(resp.CachedInputTokens)
		}
		if resp.CacheCreationTokens > 0 {
			parsed.Usage.CacheCreationTokens = int(resp.CacheCreationTokens)
		}
		if resp.OutcomeUnknown {
			return nil, fmt.Errorf("平台代理返回未确定结果（outcome_unknown），请用同一幂等键对账")
		}
		applyNormalizedProviderUsage(parsed, resp.Body, config)
		return parsed, nil

	case http.StatusPaymentRequired:
		return nil, ErrInsufficientLLMBalance

	case http.StatusServiceUnavailable:
		return nil, fmt.Errorf("平台模型未启用: %s", truncateForError(resp.Body))

	case http.StatusUnauthorized:
		return nil, fmt.Errorf("平台鉴权失败（商户密钥无效）: %s", truncateForError(resp.Body))

	default:
		return nil, fmt.Errorf("平台代理返回 status=%d: %s", resp.StatusCode, truncateForError(resp.Body))
	}
}

func parseChatResponse(body []byte) (*chatResponse, error) {
	var out chatResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("解析平台模型响应失败: %w", err)
	}
	return &out, nil
}

func truncateForError(body []byte) string {
	const max = 300
	s := string(body)
	if len(s) > max {
		return s[:max] + "…(truncated)"
	}
	return s
}

var ErrInsufficientLLMBalance = errors.New("平台模型余额不足，请购买 LLM 套餐后重试")

func IsBalanceInsufficient(err error) bool { return errors.Is(err, ErrInsufficientLLMBalance) }

func traceContextTraceID(ctx context.Context) string {
	if c := tracing.CarrierFromContext(ctx); c != nil && c.TraceID != "" {
		return c.TraceID
	}
	return tracing.TraceIDFromContext(ctx)
}

type PlatformUsageEvent struct {
	Provider         string
	Model            string
	PlanCode         string
	Scenario         string
	TraceID          string
	AgentID          string
	UserID           string
	TenantCode       string
	TenantID         uint
	PromptTokens     int64
	CompletionTokens int64
	InputCostCents   int64
	OutputCostCents  int64
}

var platformUsageSink func(PlatformUsageEvent)

func SetPlatformUsageSink(fn func(PlatformUsageEvent)) { platformUsageSink = fn }

func PlatformUsageSink() func(PlatformUsageEvent) { return platformUsageSink }

var platformPlanPriceResolver func(planCode string) (inputPer1kCents, outputPer1kCents int64)

func SetPlatformPlanPriceResolver(fn func(planCode string) (inputPer1kCents, outputPer1kCents int64)) {
	platformPlanPriceResolver = fn
}

func PlatformPlanPriceResolver() func(planCode string) (inputPer1kCents, outputPer1kCents int64) {
	return platformPlanPriceResolver
}

func PriceTokensCents(tokens, pricePer1kCents int64) int64 {
	if tokens <= 0 || pricePer1kCents <= 0 {
		return 0
	}
	return tokens * pricePer1kCents / 1000
}

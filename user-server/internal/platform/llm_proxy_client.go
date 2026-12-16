package platform

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/utils/logger"
)

type LLMProxyResponse struct {
	StatusCode          int
	Body                []byte
	ContentType         string
	PromptTokens        int64
	CompletionTokens    int64
	RequestID           string
	Provider            string
	CachedInputTokens   int64
	CacheCreationTokens int64
	OutcomeUnknown      bool
}

const llmProxySignDomain = "llm-proxy-v1"

const llmProxySignDomainV2 = "llm-proxy-v2"

func LLMProxySignature(secret, method, requestURI, timestamp, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	payload := llmProxySignDomain + "\n" + method + "\n" + requestURI + "\n" + timestamp + "\n" + nonce + "\n" +
		hex.EncodeToString(sum[:])
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func LLMProxySignatureKeyV2(secret, merchantKey, method, requestURI, timestamp, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	payload := llmProxySignDomainV2 + "\n" + merchantKey + "\n" + method + "\n" + requestURI + "\n" +
		timestamp + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func newLLMProxyNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

var llmProxyUnsignedWarn sync.Once

type LLMProxyClient struct {
	baseURL string
	key     string
	client  *http.Client
}

func NewLLMProxyClient() *LLMProxyClient {
	return &LLMProxyClient{
		baseURL: strings.TrimRight(platformURLForLLM(), "/"),
		key:     merchantKeyForLLM(),
		client:  &http.Client{Timeout: 120 * time.Second},
	}
}

var SetLLMProxyClientForTest = func(baseURL, key string, c *http.Client) *LLMProxyClient {
	return &LLMProxyClient{baseURL: strings.TrimRight(baseURL, "/"), key: key, client: c}
}

func platformURLForLLM() string {
	if v := strings.TrimSpace(os.Getenv("PLATFORM_API_URL")); v != "" {
		return v
	}
	return config.PlatformURL()
}

func merchantKeyForLLM() string {
	if v := strings.TrimSpace(os.Getenv("PLATFORM_MERCHANT_KEY")); v != "" {
		return v
	}
	if GetMerchantKey() != "" {
		return GetMerchantKey()
	}
	return "local-dev-merchant"
}

func signLLMProxyRequest(req *http.Request, merchantKey string, body []byte) error {
	secret := GetMerchantSecret()
	if secret == "" {
		llmProxyUnsignedWarn.Do(func() {
			logger.Warn("平台 LLM 代理请求**未签名**：本机没有商户 api_secret" +
				"（.merchant_api_secret / MERCHANT_API_SECRET / PlatformCfg.Secret 全空）。" +
				"平台开启验签后将一律 401，请先完成商户注册或配置密钥")
		})
		return nil
	}
	if strings.TrimSpace(merchantKey) == "" {
		return fmt.Errorf("缺少商户密钥（PLATFORM_MERCHANT_KEY / 商户注册状态），无法生成 v2 签名")
	}
	nonce, err := newLLMProxyNonce()
	if err != nil {
		return fmt.Errorf("生成请求 nonce 失败: %w", err)
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	uri := req.URL.RequestURI()
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set(merchantSignVersionHeader, merchantSignVersionV2)
	if req.Header.Get(llmProxyContractHeader) != "" {
		contextHeaders := map[string]string{}
		for _, name := range llmProxyContextSignedHeaders {
			if value := req.Header.Get(name); value != "" {
				contextHeaders[name] = value
			}
		}
		req.Header.Set("X-Signature", LLMProxySignatureContextKeyV2(secret, merchantKey, req.Method, uri,
			ts, nonce, body, contextHeaders))
		return nil
	}
	req.Header.Set("X-Signature", LLMProxySignatureKeyV2(secret, merchantKey, req.Method, uri, ts, nonce, body))
	return nil
}

func (c *LLMProxyClient) Available() bool {
	return c.baseURL != "" && c.key != ""
}

func (c *LLMProxyClient) ChatCompletions(ctx context.Context, provider string, body []byte, meta LLMCallMeta) (*LLMProxyResponse, error) {
	if !c.Available() {
		return nil, fmt.Errorf("平台未配置（PLATFORM_API_URL / PLATFORM_MERCHANT_KEY 缺失），无法调用平台模型")
	}
	if provider == "" {
		return nil, fmt.Errorf("provider 不能为空")
	}
	q := []string{"provider=" + urlQueryEscape(provider)}
	if meta.Scenario != "" {
		q = append(q, "scenario="+urlQueryEscape(meta.Scenario))
	}
	if meta.TraceID != "" {
		q = append(q, "trace_id="+urlQueryEscape(meta.TraceID))
	}
	if meta.AgentID != "" {
		q = append(q, "agent_id="+urlQueryEscape(meta.AgentID))
	}
	if meta.UserID != "" {
		q = append(q, "user_id="+urlQueryEscape(meta.UserID))
	}
	if meta.TenantCode != "" {
		q = append(q, "tenant_code="+urlQueryEscape(meta.TenantCode))
	}
	target := c.baseURL + "/llm-api/v1/chat/completions?" + strings.Join(q, "&")

	req, err := newPlatformRequest(ctx, http.MethodPost, target, body)
	if err != nil {
		return nil, fmt.Errorf("构造平台代理请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("X-Merchant-Key", c.key)
	if meta.TraceID != "" {
		req.Header.Set("X-Trace-Id", meta.TraceID)
	}
	for name, value := range buildLLMProxyContextHeaders(meta) {
		req.Header.Set(name, value)
	}
	if err := signLLMProxyRequest(req, c.key, body); err != nil {
		return nil, err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用平台代理失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("读取平台代理响应失败: %w", err)
	}
	noteContractVerdict("/llm-api/v1/", resp.StatusCode, raw)

	out := &LLMProxyResponse{
		StatusCode:  resp.StatusCode,
		Body:        raw,
		ContentType: resp.Header.Get("Content-Type"),
		RequestID:   resp.Header.Get("X-Llm-Usage-Request-Id"),
		Provider:    resp.Header.Get("X-Llm-Provider"),
	}
	out.PromptTokens = parseIntHeader(resp.Header.Get("X-Llm-Usage-Prompt-Tokens"))
	out.CompletionTokens = parseIntHeader(resp.Header.Get("X-Llm-Usage-Completion-Tokens"))
	out.CachedInputTokens, out.CacheCreationTokens = parseLLMProxyCachedUsage(resp.Header)
	out.OutcomeUnknown = isLLMProxyOutcomeUnknown(resp)
	return out, nil
}

func (c *LLMProxyClient) Inference(ctx context.Context, kind, provider string, body []byte, metas ...LLMCallMeta) (*LLMProxyResponse, error) {
	if !c.Available() {
		return nil, fmt.Errorf("平台未配置（PLATFORM_API_URL / PLATFORM_MERCHANT_KEY 缺失），无法调用平台推理服务")
	}
	if kind != "embeddings" && kind != "rerank" {
		return nil, fmt.Errorf("不支持的推理代理类型: %s", kind)
	}
	if provider == "" {
		return nil, fmt.Errorf("provider 不能为空")
	}
	var meta LLMCallMeta
	if len(metas) > 0 {
		meta = metas[0]
	}
	q := []string{"provider=" + urlQueryEscape(provider)}
	if meta.Scenario != "" {
		q = append(q, "scenario="+urlQueryEscape(meta.Scenario))
	}
	if meta.TraceID != "" {
		q = append(q, "trace_id="+urlQueryEscape(meta.TraceID))
	}
	if meta.AgentID != "" {
		q = append(q, "agent_id="+urlQueryEscape(meta.AgentID))
	}
	if meta.UserID != "" {
		q = append(q, "user_id="+urlQueryEscape(meta.UserID))
	}
	if meta.TenantCode != "" {
		q = append(q, "tenant_code="+urlQueryEscape(meta.TenantCode))
	}
	target := c.baseURL + "/llm-api/v1/" + kind + "?" + strings.Join(q, "&")

	req, err := newPlatformRequest(ctx, http.MethodPost, target, body)
	if err != nil {
		return nil, fmt.Errorf("构造平台代理请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("X-Merchant-Key", c.key)
	if meta.TraceID != "" {
		req.Header.Set("X-Trace-Id", meta.TraceID)
	}
	for name, value := range buildLLMProxyContextHeaders(meta) {
		req.Header.Set(name, value)
	}
	if err := signLLMProxyRequest(req, c.key, body); err != nil {
		return nil, err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("调用平台代理失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("读取平台代理响应失败: %w", err)
	}
	noteContractVerdict("/llm-api/v1/", resp.StatusCode, raw)

	out := &LLMProxyResponse{
		StatusCode:  resp.StatusCode,
		Body:        raw,
		ContentType: resp.Header.Get("Content-Type"),
		RequestID:   resp.Header.Get("X-Llm-Usage-Request-Id"),
		Provider:    resp.Header.Get("X-Llm-Provider"),
	}
	out.PromptTokens = parseIntHeader(resp.Header.Get("X-Llm-Usage-Prompt-Tokens"))
	out.CompletionTokens = parseIntHeader(resp.Header.Get("X-Llm-Usage-Completion-Tokens"))
	out.CachedInputTokens, out.CacheCreationTokens = parseLLMProxyCachedUsage(resp.Header)
	out.OutcomeUnknown = isLLMProxyOutcomeUnknown(resp)
	return out, nil
}

type LLMCallMeta struct {
	Scenario            string
	TraceID             string
	AgentID             string
	UserID              string
	TenantCode          string
	ContractVersion     string
	OpaqueSessionKey    string
	ExecutionScenarioID string
	IdempotencyKey      string
}

func parseIntHeader(v string) int64 {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_', r == '.', r == '~':
			b.WriteRune(r)
		default:
			b.WriteString(fmt.Sprintf("%%%02X", r))
		}
	}
	return b.String()
}

func ParseChatCompletionUsage(body []byte) (promptTokens, completionTokens int64) {
	var out struct {
		Usage struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
			TotalTokens      int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &out); err == nil {
		in, comp := out.Usage.PromptTokens, out.Usage.CompletionTokens
		if in <= 0 && comp <= 0 && out.Usage.TotalTokens > 0 {
			in = out.Usage.TotalTokens / 2
			comp = out.Usage.TotalTokens - in
		}
		if in > 0 || comp > 0 {
			return in, comp
		}
	}
	return 0, 0
}

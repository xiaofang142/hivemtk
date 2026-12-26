package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/aiagent/providerpool"
	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
)

// EmbeddingConfig Embedding 配置
//
// 默认部署形态：Embedding 对接本地推理服务，
// 跑真实 BGE 模型（bge-m3，1024 维），不允许静默降级到哈希伪向量。
// 提供商由参数中心 embedding.global_override / per-KB 配置驱动（含云端档）。
//
//   - 正常路径：POST {BaseURL}/v1/embeddings（OpenAI 兼容，bge-m3，dim=1024）；
//     显式设置 protocol=tei 时改为 POST {BaseURL}/embed（TEI 原生，请求 {inputs}）
//   - 强约束：BaseURL 默认 http://mtk-embedding:8208/v1（docker 网络）或 http://127.0.0.1:8208/v1（宿主机）
//   - 离线/单测：需显式设置 EMBEDDING_ALLOW_FALLBACK=true 才允许 hash 降级
type EmbeddingConfig struct {
	APIKey    string
	BaseURL   string
	APIType   string
	Protocol  string
	Model     string
	Dimension int
	// RequestDimensions 是 OpenAI 兼容 embeddings 请求体的 dimensions 字段。
	// 0 表示不发送（兼容原生 1024 维模型）；非 0 必须与 Dimension 一致并仍受
	// pgvector vector(1024) 硬约束（目前只接受 1024，用于 Gemini 等默认高维模型）。
	RequestDimensions int
	RequestTimeout    int
	MaxRetries        int
	AllowFallback     bool
	// TenantControlled 标记该配置来自租户可写口（rag_products.emb_base_url）。
	// 为 true 且未显式 AllowPrivateBaseURL 时，调用前用
	// ValidateEmbeddingBaseURL 复校并走 urlguard.GuardedTransport（禁代理/禁重定向/
	// 拨号期复校/响应体封顶）——F-S069-02 残留。
	TenantControlled bool
	// AllowPrivateBaseURL 平台运营方显式放行私网/环回基址（本地推理栈、内网网关）。
	// 只应由平台装配设置；租户写口恒为 false。
	AllowPrivateBaseURL bool
	Source              string
	ProviderName        string
	providerPool        *providerpool.Pool[EmbeddingProviderAccount]
}

// EmbeddingServiceInterface Embedding 服务接口
type EmbeddingServiceInterface interface {
	Embed(ctx context.Context, cfg *EmbeddingConfig, texts []string) ([][]float32, error)
	EmbedOne(ctx context.Context, cfg *EmbeddingConfig, text string) ([]float32, error)
	DefaultConfig() *EmbeddingConfig
}

// EmbeddingService 真实 Embedding 服务
//
// 默认对接本地推理服务（http://mtk-embedding:8208/v1 docker / http://127.0.0.1:8208/v1 宿主机）；
// 调用 /v1/embeddings（OpenAI 兼容协议，底层跑真实 bge-m3 模型）。
//
// 强约束：
//  1. Embedding 与 LLM 是两条独立链路（LLM 走 API ≠ Embedding 走 API），
//     Embedding 提供商由参数中心 embedding.global_override / per-KB 配置驱动。
//  2. 当 EMBEDDING_ALLOW_FALLBACK=false（默认）时，
//     若本地 embedding 不可达直接返回错误，禁止静默使用哈希伪向量。
//  3. 当 EMBEDDING_ALLOW_FALLBACK=true 时（仅单测），
//     允许降级到 hash 实现并打 ERROR 日志。
type EmbeddingService struct {
	httpClient         *http.Client
	fallback           EmbeddingServiceInterface
	defaultConfig      *EmbeddingConfig
	accountLimiterOnce sync.Once
	accountLimiter     providerpool.Limiter
}

var sharedEmbeddingTransport = &http.Transport{
	// Proxy: http.ProxyFromEnvironment —— 2026-11-12：云端 embedding（如 Jina）经系统代理出网；
	// 不加则 Go 进程内直连 api.jina.ai 超时（本机无直连路由），而 http.Client 默认不读系统代理。
	Proxy:               http.ProxyFromEnvironment,
	MaxIdleConns:        200,
	MaxIdleConnsPerHost: 50,
	IdleConnTimeout:     90 * time.Second,
	TLSHandshakeTimeout: 10 * time.Second,
}

type EmbeddingLane int

const (
	// EmbeddingLaneOnline 在线检索车道（默认）：API 调用方零改动即走本车道。
	EmbeddingLaneOnline EmbeddingLane = iota
	// EmbeddingLaneBatch 批量入库车道：知识库批量向量化走本车道，为在线检索让路
	// （batch 容量恒为 1，同一时刻至多一个批量任务在飞；online 至少保留 1 个槽位）。
	EmbeddingLaneBatch
)

type embeddingLanes struct {
	online chan struct{}
	batch  chan struct{}
}

func newEmbeddingLanesFrom(n int) *embeddingLanes {
	if n < 1 {
		n = 1
	}
	online := n - 1
	if online < 1 {
		online = 1
	}
	return &embeddingLanes{
		online: make(chan struct{}, online),
		batch:  make(chan struct{}, 1),
	}
}

func newEmbeddingLanes() *embeddingLanes {
	// EMBEDDING_CONCURRENCY env 已移除（SaaS 兼容：API 连接信息禁止走 env）；
	// 并发度是性能旋钮而非 API 配置，且包级初始化只跑一次、无法热更，
	// 固定单 lane（小内存部署形态一致）。
	return newEmbeddingLanesFrom(1)
}

func (l *embeddingLanes) laneChannel(lane EmbeddingLane) chan struct{} {
	if l == nil {
		return nil
	}
	if lane == EmbeddingLaneBatch {
		return l.batch
	}
	return l.online
}

var embeddingLanesSem = newEmbeddingLanes()

func acquireEmbeddingSlot(ctx context.Context, ch chan struct{}) error {
	if ch == nil {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case ch <- struct{}{}:
		return nil
	}
}

func releaseEmbeddingSlot(ch chan struct{}) {
	if ch != nil {
		<-ch
	}
}

// NewEmbeddingService 构造真实 Embedding 服务
func NewEmbeddingService() *EmbeddingService {
	return &EmbeddingService{
		httpClient: &http.Client{Transport: sharedEmbeddingTransport, Timeout: 60 * time.Second},
		fallback:   &HashEmbeddingService{defaultDim: 1024},
	}
}

// NewEmbeddingServiceWithConfig 构造带 per 知识库配置的 Embedding 服务
// （DefaultConfig 直接返回 cfg，使检索/入库走指定云端 text-embedding 端点）
func NewEmbeddingServiceWithConfig(cfg *EmbeddingConfig) *EmbeddingService {
	return &EmbeddingService{
		httpClient:    &http.Client{Transport: sharedEmbeddingTransport, Timeout: 60 * time.Second},
		fallback:      &HashEmbeddingService{defaultDim: 1024},
		defaultConfig: cfg,
	}
}

// DefaultConfig 读取配置得到默认配置（配置文件为准，其次参数中心全局覆盖，最后内置默认）
//
// 优先级：
//  1. 每知识库覆盖（rag_products 的 EmbeddingProviderConfig，调用侧覆盖）
//  2. 参数中心 embedding.global_override（DB 驱动，管理端在线改，SaaS 多租户）
//  3. config.yaml 的 embedding 段（为准）：
//     - 宿主机：http://127.0.0.1:8208/v1（llama.cpp / MLX，端口 8208）
//  4. 内置默认：http://127.0.0.1:8208/v1（仅当配置文件未指定时生效）
//
// 注意：必须以配置文件为准，否则被错误的服务名带偏
// （宿主机无法解析容器服务名，导致 embedding 不可达并静默降级哈希伪向量）。
// EMBEDDING_* 环境变量层已移除（2026-11-12 SaaS 兼容改造：API 连接信息禁止走 env）。
func (s *EmbeddingService) DefaultConfig() *EmbeddingConfig {
	if s.defaultConfig != nil {
		return s.defaultConfig
	}
	fileCfg := config.GetAppConfig().Inference.Embedding
	baseURL := fileCfg.BaseURL
	model := fileCfg.Model
	dim := fileCfg.Dimension
	requestDimensions := 0
	allowFallback := fileCfg.AllowFallback
	apiKey := fileCfg.APIKey
	protocol := strings.ToLower(strings.TrimSpace(fileCfg.Protocol))
	var pool *providerpool.Pool[EmbeddingProviderAccount]
	source := ""
	providerName := ""
	overrideActive := false

	globalOverride := GetGlobalEmbeddingOverride()
	overridePresent := globalOverride != nil
	if o := globalOverride; o != nil && o.Enabled {
		overrideActive = true
		if strings.EqualFold(strings.TrimSpace(o.Source), "platform") && strings.TrimSpace(o.ProviderName) != "" {
			source = "platform"
			providerName = strings.TrimSpace(o.ProviderName)
			model = strings.TrimSpace(o.Model)
			baseURL = ""
			apiKey = ""
			if p := strings.ToLower(strings.TrimSpace(o.Protocol)); p != "" {
				protocol = p
			}
			requestDimensions = o.Dimensions
			allowFallback = false
		} else if accounts := o.NormalizeAccounts(); len(accounts) > 0 {
			s.accountLimiterOnce.Do(func() {
				s.accountLimiter = providerpool.NewGlobalLimiter()
			})
			pool = providerpool.New(accounts, s.accountLimiter, "embedding")
			acc := accounts[0]
			baseURL = strings.TrimSpace(acc.BaseURL)
			model = strings.TrimSpace(acc.Model)
			apiKey = acc.APIKey
			requestDimensions = acc.Dimensions
			if p := strings.ToLower(strings.TrimSpace(acc.Protocol)); p != "" {
				protocol = p
			}
			allowFallback = false
		}
	}

	if !overrideActive && !overridePresent && IsPlatformProxyConfigured() {
		if info, ok := FirstPlatformInferenceProvider(PlatformCatalogCapabilityEmbedding); ok {
			source = "platform"
			providerName = strings.TrimSpace(info.ProviderName)
			model = strings.TrimSpace(info.Model)
			baseURL = ""
			apiKey = ""
			requestDimensions = 0
			allowFallback = false
			protocol = ""
			if p := strings.ToLower(strings.TrimSpace(info.Protocol)); p != "" {
				protocol = p
			}
			logger.Infof("[embedding] 使用平台下发 embedding 配置 provider=%s model=%s protocol=%s", providerName, model, protocol)
		}
	}

	if baseURL == "" && source == "" {
		baseURL = config.DefaultEmbeddingBaseURLDocker
	}
	if model == "" {
		model = config.DefaultEmbeddingModel()
	}
	if dim <= 0 {
		switch model {
		case "text-embedding-3-large":
			dim = 3072
		case "text-embedding-ada-002", "text-embedding-3-small":
			dim = 1536
		default:
			dim = 1024
		}
	}
	if dim != 1024 {
		logger.Warnf("[embedding] WARN: configured dimension=%d != 1024, force reset to 1024 (pgvector vector(1024) compatible)", dim)
		dim = 1024
	}

	return &EmbeddingConfig{
		APIKey:            apiKey,
		BaseURL:           baseURL,
		APIType:           "openai",
		Protocol:          protocol,
		Model:             model,
		Dimension:         dim,
		RequestDimensions: requestDimensions,
		RequestTimeout:    60,
		MaxRetries:        5,
		AllowFallback:     allowFallback,
		// 平台自有默认（config.yaml / 参数中心 / 内置本地栈）：本地 127.0.0.1:8208
		// 与 mtk-embedding:8208 是合法部署形态，显式放行私网。
		// 租户 per-KB 覆盖走 NewEmbeddingServiceWithConfig + TenantControlled，不经过这里。
		AllowPrivateBaseURL: true,
		Source:              source,
		ProviderName:        providerName,
		providerPool:        pool,
	}
}

var embeddingMaxBatchGetter = func() int { return 64 }

func embeddingMaxBatch() int { return embeddingMaxBatchGetter() }

// SetEmbeddingMaxBatchGetter 装配层注入 DB 驱动的 embedding_max_batch 读取器
func SetEmbeddingMaxBatchGetter(fn func() int) {
	embeddingMaxBatchGetter = fn
}

// Embed 批量向量化（在线车道，API 兼容：现有调用方默认 online，零改动）。
func (s *EmbeddingService) Embed(ctx context.Context, cfg *EmbeddingConfig, texts []string) ([][]float32, error) {
	return s.EmbedWithLane(ctx, cfg, texts, EmbeddingLaneOnline)
}

// EmbedWithSource 带来源标记的向量化：返回本批向量来源（"tei"/"hash"）。
// 批内同源：AllowFallback=true 整批走 fallback；false 整批走 provider（失败即返错，无批内静默降级）。
// 仅新调用方使用；旧 Embed 语义不变。
func (s *EmbeddingService) EmbedWithSource(ctx context.Context, cfg *EmbeddingConfig, texts []string) ([][]float32, string, error) {
	if len(texts) == 0 {
		return [][]float32{}, EmbedSourceTEI, nil
	}
	if cfg != nil && cfg.AllowFallback {
		vecs, err := s.EmbedWithLane(ctx, cfg, texts, EmbeddingLaneOnline)
		return vecs, EmbedSourceHash, err
	}
	vecs, err := s.EmbedWithLane(ctx, cfg, texts, EmbeddingLaneOnline)
	return vecs, EmbedSourceTEI, err
}

// 向量来源常量
const (
	EmbedSourceTEI  = "tei"
	EmbedSourceHash = "hash"
)

// EmbedWithLane 按指定车道向量化（批量入库传 EmbeddingLaneBatch 为在线检索让路）。
func (s *EmbeddingService) EmbedWithLane(ctx context.Context, cfg *EmbeddingConfig, texts []string, lane EmbeddingLane) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	if s.defaultConfig == nil {
		if tenantSvc := s.tenantOverrideService(ctx); tenantSvc != nil {
			return tenantSvc.EmbedWithLane(ctx, nil, texts, lane)
		}
	}
	if cfg == nil {
		cfg = s.DefaultConfig()
	}

	if !cfg.AllowFallback {
		if len(texts) <= embeddingMaxBatch() {
			return s.callProviderWithRetry(ctx, cfg, texts, lane)
		}
		return s.embedInBatches(ctx, cfg, texts, lane)
	}

	logger.Errorf("[Embedding] ERROR: EMBEDDING_ALLOW_FALLBACK=true,降级为本地哈希向量(仅供离线/单测,严禁生产环境使用)")
	return s.fallback.Embed(ctx, cfg, texts)
}

func (s *EmbeddingService) tenantOverrideService(ctx context.Context) *EmbeddingService {
	if ctx == nil {
		return nil
	}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 {
		return nil
	}
	tenantSvc, ok := TenantEmbeddingService(ctx, tenantID)
	if !ok {
		return nil
	}
	return tenantSvc
}

func (s *EmbeddingService) embedInBatches(ctx context.Context, cfg *EmbeddingConfig, texts []string, lane EmbeddingLane) ([][]float32, error) {
	total := len(texts)
	result := make([][]float32, total)
	for i := 0; i < total; i += embeddingMaxBatch() {
		end := i + embeddingMaxBatch()
		if end > total {
			end = total
		}
		batch := texts[i:end]
		vectors, err := s.callProviderWithRetry(ctx, cfg, batch, lane)
		if err != nil {
			return nil, fmt.Errorf("embedding 分片 %d-%d 失败: %w", i, end-1, err)
		}
		copy(result[i:end], vectors)
	}
	logger.Infof("[Embedding] 大批量分片完成: %d 条文本, 分 %d 批", total, (total+embeddingMaxBatch()-1)/embeddingMaxBatch())
	return result, nil
}

func (s *EmbeddingService) callProviderWithRetry(ctx context.Context, cfg *EmbeddingConfig, texts []string, lane EmbeddingLane) ([][]float32, error) {
	maxRetries := cfg.MaxRetries
	if maxRetries <= 0 {
		maxRetries = 3
	}
	slotCh := embeddingLanesSem.laneChannel(lane)
	candidates := s.baseURLCandidates(cfg.BaseURL)
	if cfg.providerPool != nil {
		for _, account := range cfg.providerPool.Accounts() {
			if strings.TrimSpace(account.Model) != strings.TrimSpace(cfg.Model) {
				return nil, errors.New("embedding 账号池必须使用同一模型，以保持向量缓存与存储身份一致")
			}
		}
		candidates = []string{cfg.BaseURL}
	}
	var lastErr error
	for ci, baseURL := range candidates {
		attemptCfg := *cfg
		attemptCfg.BaseURL = baseURL
		for attempt := 0; attempt < maxRetries; attempt++ {
			if attempt > 0 {
				if isRateLimited(lastErr) {
					backoff := min(time.Duration(2<<uint(attempt))*time.Second, 30*time.Second)
					logger.Warnf("[Embedding] 限流/过载，退避 %.0fs 后重试 (baseURL=%s attempt %d/%d): %v", backoff.Seconds(), baseURL, attempt+1, maxRetries, lastErr)
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(backoff):
					}
				} else {
					backoff := min(time.Duration(1<<uint(attempt))*time.Second, 30*time.Second)
					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-time.After(backoff):
					}
				}
			}
			if err := acquireEmbeddingSlot(ctx, slotCh); err != nil {
				return nil, err
			}
			vectors, err := s.callProviderWithAccount(ctx, &attemptCfg, texts)
			releaseEmbeddingSlot(slotCh)
			if err == nil {
				return vectors, nil
			}
			lastErr = err
			// 出站策略拒绝是配置问题，退避重试与换候选都不会自愈：立即失败。
			if errors.Is(err, ErrEmbeddingBaseURLBlocked) {
				return nil, err
			}
			// 超时/取消不是可退避重试的瞬时故障：本轮 AI 已经有总超时，
			// 再等同一端点 N 次只会把检索拖满总预算（实测 60s×3，AI 直接失败）。
			// 立即改试候选 BaseURL；没有候选就快速失败，让检索降级关键词。
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				if ci < len(candidates)-1 {
					logger.Warnf("[Embedding] %s 请求超时，立即改试候选 BaseURL: %v", baseURL, err)
					break
				}
				return nil, fmt.Errorf("embedding 调用超时（%s），已快速失败: %w", cfg.BaseURL, err)
			}
			// "连不上"和"连上了但失败"是两类故障：前者（端口无人监听/域名不存在）在
			// 一次请求的生命周期内不会自愈，退避重试只会把一次检索拖成 30s；
			// 后者（5xx/超时/限流）才值得退避。
			if isUnreachable(err) {
				if ci < len(candidates)-1 {
					logger.Warnf("[Embedding] %s 拒绝连接，立即改试候选 BaseURL: %v", baseURL, err)
					break
				}
				return nil, fmt.Errorf("本地 embedding 服务不可达（%s），端口拒绝连接故未重试: %w", cfg.BaseURL, err)
			}
			if ci < len(candidates)-1 && isConnError(err) {
				logger.Warnf("[Embedding] %s 不可达，回退候选 BaseURL: %v", baseURL, err)
				break
			}
			logger.Errorf("[Embedding] 本地 embedding 服务调用失败 (baseURL=%s attempt %d/%d): %v", baseURL, attempt+1, maxRetries, err)
		}
	}
	return nil, fmt.Errorf("本地 embedding 服务不可达（%s），已重试 %d 次: %w。请检查 embedding 容器是否启动或设置正确的 EMBEDDING_BASE_URL: %v",
		cfg.BaseURL, maxRetries, lastErr, lastErr)
}

func (s *EmbeddingService) baseURLCandidates(raw string) []string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return []string{raw}
	}
	if strings.HasPrefix(u.Host, "mtk-embedding") || strings.HasPrefix(u.Host, "tei-embedding") {
		alt := *u
		alt.Host = "localhost" + strings.TrimPrefix(u.Host, "mtk-embedding")
		alt.Host = strings.TrimPrefix(alt.Host, "tei-embedding")
		return []string{raw, alt.String()}
	}
	return []string{raw}
}

func isConnError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return isUnreachable(err) ||
		strings.Contains(msg, "dial tcp") ||
		strings.Contains(msg, "i/o timeout")
}

// isUnreachable 判定"端点根本不存在"（端口无人监听 / 域名解析不出来）。
// 与 i/o timeout 分开：后者说明对端在但慢，同一请求内退避重试有意义。
func isUnreachable(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "no such host") ||
		strings.Contains(msg, "connection refused") ||
		// Windows: "No connection could be made because the target machine actively refused it."
		strings.Contains(msg, "actively refused")
}

func isRateLimited(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "no permits available") ||
		strings.Contains(msg, "Model is overloaded") ||
		strings.Contains(msg, "429") ||
		strings.Contains(msg, "Too Many Requests")
}

// EmbedOne 单条向量化
func (s *EmbeddingService) EmbedOne(ctx context.Context, cfg *EmbeddingConfig, text string) ([]float32, error) {
	if cfg == nil {
		cfg = s.DefaultConfig()
	}
	if cfg != nil {
		queryCfg := *cfg
		if queryCfg.RequestTimeout <= 0 || queryCfg.RequestTimeout > 10 {
			queryCfg.RequestTimeout = 10
		}
		queryCfg.MaxRetries = 1
		cfg = &queryCfg
	}
	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	vectors, err := s.Embed(ctx, cfg, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vectors) == 0 {
		return nil, fmt.Errorf("embedding 返回空")
	}
	return vectors[0], nil
}

type embeddingRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions int      `json:"dimensions,omitempty"`
}

type embeddingResponse struct {
	Object string `json:"object"`
	Data   []struct {
		Object    string    `json:"object"`
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Model string `json:"model"`
	Usage struct {
		PromptTokens int `json:"prompt_tokens"`
		TotalTokens  int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error,omitempty"`
}

// embeddingTEIProtocol 标识 TEI 原生 embedding 协议
// （POST {base}/embed，请求 {inputs}，响应 [[float,...],...]）。
const embeddingTEIProtocol = "tei"

// isTeiEmbeddingProtocol 判断是否走 TEI 原生 embedding 协议
func isTeiEmbeddingProtocol(protocol string) bool {
	return strings.ToLower(strings.TrimSpace(protocol)) == embeddingTEIProtocol
}

// teiEmbeddingRequest TEI 原生 embedding 请求体
type teiEmbeddingRequest struct {
	Inputs []string `json:"inputs"`
}

// resolveEmbeddingEndpoint 依协议解析最终 POST 端点：
//   - OpenAI 兼容（默认）：{base}/v1/embeddings（base 已带 /v1 时不再重复补齐）
//   - TEI 原生：{base}/embed（base 已带 /embed 时原样）
func resolveEmbeddingEndpoint(baseURL string, tei bool) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if tei {
		if strings.HasSuffix(base, "/embed") {
			return base
		}
		return base + "/embed"
	}
	if !strings.HasSuffix(base, "/v1") && !strings.HasSuffix(base, "/v1beta/openai") {
		base += "/v1"
	}
	return base + "/embeddings"
}

func (s *EmbeddingService) callProvider(ctx context.Context, cfg *EmbeddingConfig, texts []string) ([][]float32, error) {
	baseURL := strings.TrimRight(cfg.BaseURL, "/")
	if baseURL == "" && cfg.Source != "platform" {
		return nil, fmt.Errorf("EMBEDDING_BASE_URL 未配置")
	}

	tei := isTeiEmbeddingProtocol(cfg.Protocol)
	endpoint := resolveEmbeddingEndpoint(baseURL, tei)
	timeout := time.Duration(cfg.RequestTimeout) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var reqBody any = embeddingRequest{
		Model:      cfg.Model,
		Input:      texts,
		Dimensions: cfg.RequestDimensions,
	}
	if tei {
		reqBody = teiEmbeddingRequest{Inputs: texts}
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	var statusCode int
	var respBody []byte
	if cfg.Source == "platform" {
		proxyResp, proxyErr := CallPlatformInference(ctx, "embeddings", cfg.ProviderName, body)
		if proxyErr != nil {
			return nil, fmt.Errorf("HTTP request failed: %w", proxyErr)
		}
		statusCode = proxyResp.StatusCode
		respBody = proxyResp.Body
	} else {
		req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if strings.TrimSpace(cfg.APIKey) != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
		}

		// F-S069-02 残留：租户 per-KB emb_base_url 在配置期已校验，这里对存量库行
		// 再复校一次；拨号仍由 GuardedTransport 兜底（DNS rebinding/重定向）。
		client := s.httpClient
		if embeddingEgressGuardRequired(cfg) {
			if err := ValidateEmbeddingBaseURL(cfg.BaseURL); err != nil {
				return nil, err
			}
			client = guardedEmbeddingHTTPClient
		}
		if client == nil {
			return nil, fmt.Errorf("embedding HTTP client 未装配")
		}

		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("HTTP request failed: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()

		// 响应体封顶（8MB）：上游可能是被 SSRF 打到的内网服务，无界 ReadAll 等于
		// 把进程内存交给对端。
		var readErr error
		respBody, readErr = readBoundedBody(resp.Body, maxEmbeddingResponseBytes)
		if readErr != nil {
			return nil, fmt.Errorf("read response: %w", readErr)
		}
		statusCode = resp.StatusCode
	}

	// 错误文本只带截断后的 body：不得把内网页面/元数据文档原样回给调用方。
	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		return nil, fmt.Errorf("embedding 鉴权失败 status=%d body=%s", statusCode, truncateLLMBody(respBody))
	}
	if statusCode >= 500 {
		return nil, fmt.Errorf("embedding 服务端错误 status=%d body=%s", statusCode, truncateLLMBody(respBody))
	}
	if statusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding API error status=%d body=%s", statusCode, truncateLLMBody(respBody))
	}

	if tei {
		var vectors [][]float32
		if err := json.Unmarshal(respBody, &vectors); err != nil {
			return nil, fmt.Errorf("decode TEI response: %w (body=%s)", err, truncateLLMBody(respBody))
		}
		if len(vectors) != len(texts) {
			return nil, fmt.Errorf("embedding 返回数量不匹配: expect %d, got %d", len(texts), len(vectors))
		}
		dim := cfg.Dimension
		if dim <= 0 {
			dim = 1024
		}
		for i, v := range vectors {
			if len(v) != dim {
				return nil, fmt.Errorf("embedding 维度不匹配: 第 %d 条 expect %d, got %d", i, dim, len(v))
			}
		}
		return vectors, nil
	}

	var er embeddingResponse
	if err := json.Unmarshal(respBody, &er); err != nil {
		return nil, fmt.Errorf("decode response: %w (body=%s)", err, truncateLLMBody(respBody))
	}
	if er.Error != nil {
		// 上游 error.message 也是不可信文本（可能回显请求体/内网信息），同样截断。
		return nil, fmt.Errorf("embedding API error: %s", truncateBody([]byte(er.Error.Message), 500))
	}
	if len(er.Data) != len(texts) {
		return nil, fmt.Errorf("embedding 返回数量不匹配: expect %d, got %d", len(texts), len(er.Data))
	}

	vectors := make([][]float32, len(texts))
	for _, d := range er.Data {
		if d.Index < 0 || d.Index >= len(texts) {
			return nil, fmt.Errorf("embedding 返回 index 越界: %d", d.Index)
		}
		vectors[d.Index] = d.Embedding
	}
	return vectors, nil
}

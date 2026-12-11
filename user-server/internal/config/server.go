package config

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"

	"golang.org/x/net/http/httpproxy"
	"gopkg.in/yaml.v3"
)

var envVarWithDefaultRe = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)(?::([^}]*))?\}`)

func expandEnvWithDefault(s string) string {
	return envVarWithDefaultRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := envVarWithDefaultRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		name := sub[1]
		def := ""
		if len(sub) >= 3 {
			def = sub[2]
		}
		if v, ok := os.LookupEnv(name); ok {
			return v
		}
		return def
	})
}

// DBType 数据库类型（本系统统一使用 PostgreSQL）
type DBType string

const (
	DBTypePostgres DBType = "postgres"
)

// VectorDBType 向量数据库类型
type VectorDBType string

const (
	VectorDBTypePGVector VectorDBType = "pgvector"
)

type platformAPIYAML struct {
	PlatformAPI struct {
		BaseURL string `yaml:"api_url"`
	} `yaml:"platform_api"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	Type     DBType         `yaml:"type"`
	Postgres PostgresConfig `yaml:"postgres"`
	Pool     PoolConfig     `yaml:"pool"`
}

// PoolConfig 数据库连接池配置
type PoolConfig struct {
	MaxIdleConns    int `yaml:"max_idle_conns"`
	MaxOpenConns    int `yaml:"max_open_conns"`
	ConnMaxIdleTime int `yaml:"conn_max_idle_time"`
	ConnMaxLifetime int `yaml:"conn_max_lifetime"`
}

// DefaultPoolConfig 默认连接池配置
//
// 面向 2000 万/日（主动 1000 万 + 被动 1000 万）单节点工作站。
// AI 生成已与接入 worker 解耦，DB 连接仅在短暂的读写期间占用、不跨越数秒级 LLM 推理，
// 因此可将连接池放大以吸收峰值并发；同时设 ConnMaxLifetime 回收长生命周期连接避免陈旧连接。
var DefaultPoolConfig = PoolConfig{
	MaxIdleConns:    50,
	MaxOpenConns:    200,
	ConnMaxIdleTime: 300,
	ConnMaxLifetime: 3600,
}

const (
	defaultLLMBaseURL       = DefaultLLMBaseURLDev
	defaultEmbeddingBaseURL = DefaultEmbeddingBaseURLDev
	defaultRerankBaseURL    = DefaultRerankBaseURLDev
	defaultEmbeddingDim     = 1024

	// 三个模型名必须与 .env-example 的 *_SERVED_NAME 同源（推理栈用它作 llama-server --alias），
	// 由 TestDefaultModelsMatchEnvExample 把关；换档只改 .env-example 会让本回落指向未下载的模型。
	defaultLLMModelLocal       = "Qwen2.5-3B-Instruct"
	defaultEmbeddingModelLocal = "bge-m3"
	defaultRerankModelLocal    = "bge-reranker-v2-m3"
)

const (
	defaultLLMModel       = defaultLLMModelLocal
	defaultEmbeddingModel = defaultEmbeddingModelLocal
	defaultRerankModel    = defaultRerankModelLocal
)

// DefaultInferenceConfig 返回本地推理栈默认配置（私域部署基线）
//
// 用于 config.yaml 缺失时的回落，确保消费方拿到的 InferenceConfig 永远非零值。
// 消费方（dispatcher 等）可从该默认配置取得模型名/URL，无需各自兜底硬编码。
func DefaultInferenceConfig() InferenceConfig {
	return InferenceConfig{
		Profile: "dev",
		Embedding: InferenceEmbeddingConfig{
			Mode:      InferenceModeRemote,
			BaseURL:   "https://embed.websitetool.cn/v1",
			Model:     "bge-large-zh-v1.5",
			Dimension: defaultEmbeddingDim,
		},
		Rerank: InferenceRerankConfig{
			Mode:    InferenceModeRemote,
			BaseURL: "https://rerank.websitetool.cn/v1",
			Model:   defaultRerankModel,
			Enabled: true,
		},
		LLM: InferenceLLMConfig{
			Mode:           InferenceModeLocal,
			BaseURL:        defaultLLMBaseURL,
			Model:          defaultLLMModel,
			Temperature:    0.7,
			MaxTokens:      1024,
			TimeoutSeconds: 720,
			MaxRetries:     1,
		},
		// Tier 缺省为 false（禁止云端降级，合规基线）；显式写出便于 grep 审计。
		Tier: InferenceTierConfig{FallbackToCloudLLM: false},
	}
}

// DefaultLLMModel dev 档默认 LLM 模型名（外部包引用入口）
func DefaultLLMModel() string { return defaultLLMModelLocal }

// DefaultEmbeddingModel dev 档默认 Embedding 模型名（外部包引用入口）
func DefaultEmbeddingModel() string { return defaultEmbeddingModelLocal }

// DefaultRerankModel dev 档默认 Rerank 模型名（外部包引用入口）
func DefaultRerankModel() string { return defaultRerankModelLocal }

// PostgresConfig PostgreSQL 配置
type PostgresConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	DBName   string `yaml:"dbname"`
	SSLMode  string `yaml:"sslmode"`
	Timezone string `yaml:"timezone"`
}

// VectorDatabaseConfig 向量数据库配置
type VectorDatabaseConfig struct {
	Type     VectorDBType   `yaml:"type"`
	PGVector PGVectorConfig `yaml:"pgvector"`
}

// InferenceMode 推理能力来源模式
type InferenceMode string

const (
	InferenceModeLocal  InferenceMode = "local"
	InferenceModeRemote InferenceMode = "remote"
)

// InferenceConfig 本地推理栈（embedding / rerank / llm）统一配置
//
// 设计要点（详见 docs/architecture/HOST_INFERENCE_PLAN.md）：
//   - 三个能力统一暴露为 OpenAI 兼容 HTTP（/v1/embeddings、/v1/rerank、/v1/chat/completions）。
//   - 默认走本地（mode: local）；用户只需在 base_url+api_key 填线上地址即切到线上（mode 自动 remote）。
//   - profile=dev 选最轻量模型；profile=prod 选效果/硬件平衡；但 embedding 维度必须 1024。
//   - 三级回落：配置文件 inference.* > 环境变量 > 内置本地默认。
type InferenceConfig struct {
	Profile   string                   `yaml:"profile" json:"profile"`
	Embedding InferenceEmbeddingConfig `yaml:"embedding" json:"embedding"`
	Rerank    InferenceRerankConfig    `yaml:"rerank" json:"rerank"`
	LLM       InferenceLLMConfig       `yaml:"llm" json:"llm"`
	Tier      InferenceTierConfig      `yaml:"tier" json:"tier"`
	Reply     InferenceReplyConfig     `yaml:"reply" json:"reply"`
}

// InferenceReplyConfig 自动回复的上下文窗口配置。
//
// 与「回复阈值」严格区分：阈值决定什么时候回（攒够几条才回），
// 这里决定回的时候带多少历史（最多带多少条）。两者混用会让小会话永远等不到回复。
type InferenceReplyConfig struct {
	// HistoryMessages 回复时最多携带的历史消息条数（客户消息 + 自己的回复）。
	// 0 或负数回落到 defaultReplyHistoryMessages（100）。
	HistoryMessages int `yaml:"history_messages" json:"history_messages"`
}

// defaultReplyHistoryMessages 是回复上下文条数的兜底值。
const defaultReplyHistoryMessages = 100

// ReplyHistoryMessages 返回生效的回复上下文条数。
func (c InferenceReplyConfig) ReplyHistoryMessages() int {
	if c.HistoryMessages <= 0 {
		return defaultReplyHistoryMessages
	}
	return c.HistoryMessages
}

// InferenceTierConfig 推理降级档配置（C2）。
//
// 默认 false：本地 LLM 不可达时不自动回退云端（合规基线——云端 LLM 出域必须显式开启）。
// 开启后，启动期档位选择器（internal/app/inference_tier.go）才会在本地 LLM 不可达时
// 选择 cloud_llm_local_embedding 档；Embedding 无论档位都保持本地，数据不出域。
type InferenceTierConfig struct {
	// FallbackToCloudLLM 本地 LLM 不可达时是否允许回退云端 LLM。
	FallbackToCloudLLM bool `yaml:"fallback_to_cloud_llm" json:"fallback_to_cloud_llm"`
}

// InferenceEmbeddingConfig 文本向量配置
//
// 私域部署基线：Embedding 默认走本地服务（宿主机 127.0.0.1:8208 / docker mtk-embedding:8208），
// 严禁静默走公网 LLM 厂商 API，也严禁静默降级到哈希伪向量。
//   - base_url: OpenAI 兼容 /v1/embeddings 地址
//   - model:    向量模型名；维度必须与 pgvector vector(N) 一致（硬性 1024）
//   - dimension:向量维度（默认 1024，与 bge-m3 一致）
//   - allow_fallback: 是否允许哈希伪向量降级（默认 false，仅单测显式开启）
type InferenceEmbeddingConfig struct {
	Mode      InferenceMode `yaml:"mode" json:"mode"`
	BaseURL   string        `yaml:"base_url" json:"base_url"`
	Model     string        `yaml:"model" json:"model"`
	Dimension int           `yaml:"dimension" json:"dimension"`
	APIKey    string        `yaml:"api_key" json:"api_key"`
	// Protocol embedding 协议：空或 "openai" = {base}/v1/embeddings；
	// "tei" = TEI 原生 {base}/embed（请求 {inputs}，响应 [[float]]）。
	Protocol      string `yaml:"protocol" json:"protocol"`
	AllowFallback bool   `yaml:"allow_fallback" json:"allow_fallback"`
}

// InferenceRerankConfig 重排配置
//
// 私域部署基线：Rerank 与 Embedding 同走本地推理服务（宿主机 127.0.0.1:8209 / docker mtk-rerank:8209），
// 使用跨编码器，数据不出域。
type InferenceRerankConfig struct {
	Mode    InferenceMode `yaml:"mode" json:"mode"`
	BaseURL string        `yaml:"base_url" json:"base_url"`
	Model   string        `yaml:"model" json:"model"`
	Enabled bool          `yaml:"enabled" json:"enabled"`
	APIKey  string        `yaml:"api_key" json:"api_key"`
	// Protocol 重排协议：空或 "openai" = OpenAI 兼容 /v1/rerank（现状）；
	// "dashscope" = DashScope 原生 text-rerank 端点
	// （POST {base_url}/api/v1/services/rerank/text-rerank/text-rerank，base_url 即完整端点路径）；
	// "tei" = TEI 原生协议（POST {base_url}/rerank，请求 query/texts，响应 [{index,score}]）。
	Protocol string `yaml:"protocol" json:"protocol"`
}

// InferenceLLMConfig 大语言模型配置
//
// 默认走本地 mtk-llm（llama.cpp，OpenAI 兼容 /v1/chat/completions）。
// 若 mode=remote 或 base_url 指向线上 OpenAI 兼容服务且 api_key 非空，则自动走线上。
// CloudProviders 为可选的云端 fallback（deepseek/qwen/gpt-4o 等），仅在配置 api_key 后启用。
// NoFC: 标记该 LLM 是否支持 OpenAI Function Calling；本地 Qwen2.5-3B-Instruct 不支持，
// 启用 ReAct 适配器（thought/action 文本协议）走工具调用；用户在 config.yaml
// 设置 inference.llm.no_fc=false 可显式关闭（如果模型已升级支持 FC）。
// InferenceProviderCapabilities 描述单个 provider/model/protocol 的上下文、输出、缓存和会话能力。
// 能力必须按实际部署的 region 配置；未知字段保持零值，由 dispatcher 采用保守默认。
type InferenceProviderCapabilities struct {
	ContextWindow          int      `yaml:"context_window" json:"context_window"`
	MaxInputTokens         int      `yaml:"max_input_tokens" json:"max_input_tokens"`
	ProtocolInputLimit     int      `yaml:"protocol_input_limit" json:"protocol_input_limit"`
	MaxOutputTokens        int      `yaml:"max_output_tokens" json:"max_output_tokens"`
	ReasoningReserveTokens int      `yaml:"reasoning_reserve_tokens" json:"reasoning_reserve_tokens"`
	OutputSemantics        string   `yaml:"output_semantics" json:"output_semantics"`
	CacheMode              string   `yaml:"cache_mode" json:"cache_mode"`
	CacheMinTokens         int      `yaml:"cache_min_tokens" json:"cache_min_tokens"`
	CacheTTLSeconds        int      `yaml:"cache_ttl_seconds" json:"cache_ttl_seconds"`
	SessionMode            string   `yaml:"session_mode" json:"session_mode"`
	NativeSessionAllowed   bool     `yaml:"native_session_allowed" json:"native_session_allowed"`
	StoreMode              string   `yaml:"store_mode" json:"store_mode"`
	AllowedRegions         []string `yaml:"allowed_regions" json:"allowed_regions"`
	SupportsIdempotencyKey bool     `yaml:"supports_idempotency_key" json:"supports_idempotency_key"`
	MaxRequestBytes        int64    `yaml:"max_request_bytes" json:"max_request_bytes"`
	RequestTimeoutSeconds  int      `yaml:"request_timeout_seconds" json:"request_timeout_seconds"`
	RouteMode              string   `yaml:"route_mode" json:"route_mode"`
	ReliabilityTier        string   `yaml:"reliability_tier" json:"reliability_tier"`
	Protocol               string   `yaml:"protocol" json:"protocol"`
}

type InferenceLLMConfig struct {
	Mode            InferenceMode                  `yaml:"mode" json:"mode"`
	BaseURL         string                         `yaml:"base_url" json:"base_url"`
	Model           string                         `yaml:"model" json:"model"`
	APIKey          string                         `yaml:"api_key" json:"api_key"`
	Temperature     float64                        `yaml:"temperature" json:"temperature"`
	MaxTokens       int                            `yaml:"max_tokens" json:"max_tokens"`
	TimeoutSeconds  int                            `yaml:"timeout_seconds" json:"timeout_seconds"`
	MaxRetries      int                            `yaml:"max_retries" json:"max_retries"`
	NoFC            *bool                          `yaml:"no_fc" json:"no_fc"`
	PrimaryProvider string                         `yaml:"primary_provider" json:"primary_provider"`
	CloudProviders  []InferenceCloudProviderConfig `yaml:"cloud_providers" json:"cloud_providers"`
	Capabilities    InferenceProviderCapabilities  `yaml:"capabilities" json:"capabilities"`
}

// InferenceCloudProviderConfig 可选的云端 fallback 厂商（OpenAI 兼容）
//
// 仅当用户显式配置 api_key 并 enabled=true 时，dispatcher 才将其注册为可选 fallback。
type InferenceCloudProviderConfig struct {
	Name         string                        `yaml:"name" json:"name"`
	APIKey       string                        `yaml:"api_key" json:"api_key"`
	BaseURL      string                        `yaml:"base_url" json:"base_url"`
	APIType      string                        `yaml:"api_type" json:"api_type"`
	Model        string                        `yaml:"model" json:"model"`
	Enabled      bool                          `yaml:"enabled" json:"enabled"`
	Capabilities InferenceProviderCapabilities `yaml:"capabilities" json:"capabilities"`
}

// PGVectorConfig pgvector 配置
type PGVectorConfig struct {
	Table     string `yaml:"table"`
	Dimension int    `yaml:"dimension"`
}

// AppConfig 应用配置
type AppConfig struct {
	Database       DatabaseConfig       `yaml:"database"`
	VectorDatabase VectorDatabaseConfig `yaml:"vector_database"`
	Inference      InferenceConfig      `yaml:"inference"`
	Logging        logger.LoggingConfig `yaml:"logging"`
	External       ExternalConfig       `yaml:"external"`
	Proxy          ProxyConfig          `yaml:"proxy"`
	SSO            SSOConfig            `yaml:"sso"`
	Security       SecurityConfig       `yaml:"security"`
}

// SecurityConfig 安全配置
//
// 用于存储安全相关密钥和策略配置，如 visitor token HMAC 密钥。
type SecurityConfig struct {
	// VisitorTokenSecret 访客 token HMAC 密钥
	// 用于生成和验证 visitor_token，防止 IDOR 越权访问
	// 建议使用 32+ 字符随机字符串，通过环境变量覆盖
	VisitorTokenSecret string `yaml:"visitor_token_secret" json:"visitor_token_secret"`
}

// ProxyConfig HTTP 代理配置
//
// 用途：在中国等需要代理才能访问外部 API（如 Telegram API）的环境中使用。
// 未配置时（enabled=false 或地址为空），HTTP 请求直连不走代理。
//
// 配置方式：
//  1. config.yaml proxy 段
//  2. 环境变量 HTTP_PROXY / HTTPS_PROXY / NO_PROXY（Go 标准库自动识别）
//
// 示例 (config.yaml)：
//
//	proxy:
//	  enabled: true
//	  http_proxy: "http://127.0.0.1:7890"
//	  https_proxy: "http://127.0.0.1:7890"
//	  no_proxy: "localhost,127.0.0.1,10.0.0.0/8"
type ProxyConfig struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	HTTPProxy  string `yaml:"http_proxy" json:"http_proxy"`
	HTTPSProxy string `yaml:"https_proxy" json:"https_proxy"`
	NoProxy    string `yaml:"no_proxy" json:"no_proxy"`
}

const (
	proxyIdleConnTimeout     = 90 * time.Second
	proxyMaxIdleConns        = 100
	proxyMaxIdleConnsPerHost = 10
)

var (
	proxyTransportMu  sync.Mutex
	proxyTransportKey string
	proxyTransport    *http.Transport
)

// GetProxyTransport 返回配置了代理的 http.Transport
//
// 代理优先级（自高到低）：
//  1. config.yaml proxy 段（enabled=true + 地址非空）
//  2. 环境变量 HTTP_PROXY / HTTPS_PROXY / NO_PROXY（Go 标准库 ProxyFromEnvironment）
//  3. 直连（无代理）
//
// 返回值可直接赋给 http.Client.Transport。
//
// 返回的是按当前配置复用的单例，不是每次新建：零值 Transport 的 IdleConnTimeout=0
// 意味着空闲连接永不过期，而本函数被 tgbot 的每次出站动作（发消息、注册/删除回调）
// 反复调用，每新建一个就带走一组连接和它钉住的一对 readLoop/writeLoop goroutine。
// 配置变了键就变，于是下一次调用拿到带新代理决策的实例，不会读到过期选择。
func GetProxyTransport() *http.Transport {
	cfg := GetAppConfig().Proxy
	configured := cfg.Enabled && (cfg.HTTPProxy != "" || cfg.HTTPSProxy != "")
	envProxy := os.Getenv("HTTP_PROXY") != "" || os.Getenv("HTTPS_PROXY") != "" ||
		os.Getenv("http_proxy") != "" || os.Getenv("https_proxy") != ""

	branch := "direct"
	switch {
	case configured:
		branch = "config:" + cfg.HTTPProxy + "|" + cfg.HTTPSProxy + "|" + cfg.NoProxy
	case envProxy:
		branch = "env"
	}

	proxyTransportMu.Lock()
	defer proxyTransportMu.Unlock()
	if proxyTransport != nil && proxyTransportKey == branch {
		return proxyTransport
	}
	// 配置换了键就换实例：旧实例的空闲连接必须显式关掉。只丢引用的话，
	// 那些 keep-alive 连接会继续钉着一对 readLoop/writeLoop goroutine 直到
	// GC/超时；本函数被 tgbot 每次出站动作调用，代理切换频繁时会累积。
	if proxyTransport != nil {
		proxyTransport.CloseIdleConnections()
	}

	t := &http.Transport{
		IdleConnTimeout:     proxyIdleConnTimeout,
		MaxIdleConns:        proxyMaxIdleConns,
		MaxIdleConnsPerHost: proxyMaxIdleConnsPerHost,
	}
	switch {
	case configured:
		t.Proxy = newConfiguredProxyFunc(cfg)
	case envProxy:
		t.Proxy = http.ProxyFromEnvironment
	}

	proxyTransportKey = branch
	proxyTransport = t
	return t
}

// newConfiguredProxyFunc 把 config.yaml proxy 段翻译成 http.Transport.Proxy。
//
// 必须走 httpproxy 而不是「有 http_proxy 就返回它」：no_proxy 是代理配置的
// 一部分，忽略它会把 localhost / 内网 / 平台与推理端点也送进外部代理，
// 既造成内网不可达，也把内部地址暴露给代理。httpproxy 同时处理
// localhost/回环默认绕过、域名后缀、CIDR（10.0.0.0/8）与端口限定。
func newConfiguredProxyFunc(cfg ProxyConfig) func(*http.Request) (*url.URL, error) {
	proxyFunc := (&httpproxy.Config{
		HTTPProxy:  cfg.HTTPProxy,
		HTTPSProxy: cfg.HTTPSProxy,
		NoProxy:    cfg.NoProxy,
	}).ProxyFunc()
	return func(req *http.Request) (*url.URL, error) {
		return proxyFunc(req.URL)
	}
}

// ExternalConfig 外部可达地址配置
//
// 用途：用户端 user-server 通常部署在内网/反代后面（frp / 反向代理层 / 云函数），
// 业务侧无法通过「请求 Host 头」直接推断 Telegram / 飞书 / 钉钉等回调所需的公网 URL。
// 显式声明 public_base_url 后，系统在注册被动渠道 webhook 时优先使用该地址，
// 避免因「localhost:8080」导致 Telegram 无法向本系统投递更新。
//
// 覆盖优先级（自高到低，与 GetPublicBaseURLFor 的实现一致）：
//  1. 参数中心 urls.public_base_url（按 ctx 解析租户覆盖；平台默认未配 = 空）
//  2. 环境变量 PUBLIC_BASE_URL（部署期直接覆盖）
//  3. config.yaml external.public_base_url 字段（旧文件兼容兜底）
//  4. 以上皆空时返回空串，调用方回退到 X-Forwarded-Proto / X-Forwarded-Host
//     头或请求自身 Host（仅适合公网直连调试）
type ExternalConfig struct {
	PublicBaseURL string `yaml:"public_base_url" json:"public_base_url"`
}

// publicBaseURLProvider 是 urls.public_base_url 参数中心取值口。
// 默认返回空串 = 未装配，GetPublicBaseURLFor() 继续回落 env / config.yaml / 空串。
//
// 做成 provider 而不是在这里调 config_param service：config 不能反向依赖 service
// （service 层 import 了 config，反向会成环），装配点在 internal/app/url_params_wiring.go。
var publicBaseURLProvider = func(ctx context.Context) string { return "" }

// SetPublicBaseURLProvider 注入 urls.public_base_url 参数中心取值口。传 nil 是空操作而不是复位。
func SetPublicBaseURLProvider(fn func(ctx context.Context) string) {
	if fn != nil {
		publicBaseURLProvider = fn
	}
}

// GetPublicBaseURLFor 解析公网基座 URL（用于自动推导渠道 webhook 回调地址）
//
// 解析顺序（SaaS 配置面改造 B18，2026-11-17 翻转：多租户下「参数中心」必须压过
// 全局 env/yaml——env 是进程单值，排在前面会让某个租户在参数中心配的回调基址
// 被部署 env 静默顶掉）：
//  1. 参数中心 urls.public_base_url（按 ctx 解析租户覆盖，未绑定租户读平台默认；
//     平台默认未配 = 空）
//  2. 环境变量 PUBLIC_BASE_URL（部署级兜底，参数中心没配时沿用既有部署行为）
//  3. config.yaml external.public_base_url（与 env 同源的遗留兜底，仅旧文件兼容）
//  4. 返回空字符串 → 调用方回退到 X-Forwarded-* 头 / 请求 Host
//
// 返回值已去除尾部斜杠，scheme 强制 https（若用户误填 http+端口 自动升级，避免 Telegram 拒收）。
func GetPublicBaseURLFor(ctx context.Context) string {
	if v := strings.TrimSpace(publicBaseURLProvider(ctx)); v != "" {
		return NormalizePublicBaseURL(v)
	}
	if v := strings.TrimSpace(os.Getenv("PUBLIC_BASE_URL")); v != "" {
		return NormalizePublicBaseURL(v)
	}
	if cfg := GetAppConfig().External.PublicBaseURL; cfg != "" {
		return NormalizePublicBaseURL(cfg)
	}
	return ""
}

// GetPublicBaseURL 无 ctx 形态：平台级调用（无租户归属）等价于未绑定租户读取。
func GetPublicBaseURL() string { return GetPublicBaseURLFor(context.Background()) }

// NormalizePublicBaseURL 规范化公网基座 URL。
//
// 行为矩阵（“带端口”指 scheme 之后出现冒号，含 IPv6 字面量：
// `http://[::1]:8080` 同样算带端口）：
//
//	输入                          输出                        说明
//	"" / "   "                    ""                          空值不补 scheme
//	example.com                   https://example.com          缺 scheme ⇒ 公网默认 https
//	example.com:8443              https://example.com:8443     缺 scheme 且带端口
//	http://example.com:8443       https://example.com:8443     http+端口 ⇒ 强制升级
//	http://example.com            http://example.com           保留（dev 无反代的既有用法）
//	https://example.com/path      https://example.com/path     已 https 原样保留
//	https://example.com/          https://example.com          去尾部斜杠
//
// 已知取舍：升级规则**不看主机是否回环/内网**。`http://127.0.0.1:8080` 与
// `http://192.168.1.10:8204` 也会被升级为 https——因为它们正是 Telegram/飞书
// 注册 webhook 时会拒收的形态，而部署方真正需要的是把公网入口换成 https
// 反代/隧道，而不是把内网地址原样注册出去。局域网纯 HTTP 调试请直接使用
// polling 模式或自备 https 反代；这里不做“内网放行 http”的分支，避免同一个
// 输入在不同部署上产生两种回调地址（不可预期的注册结果比不能注册更难排查）。
//
// 暴露为公开函数，便于 controller / bootstrap 单测直接覆盖。
func NormalizePublicBaseURL(raw string) string {
	v := strings.TrimSpace(raw)
	v = strings.TrimRight(v, "/")
	if v == "" {
		return ""
	}
	idx := strings.Index(v, "://")
	if idx == -1 {
		return "https://" + v
	}
	scheme := strings.ToLower(v[:idx])
	rest := v[idx+3:]
	if scheme == "http" && strings.Contains(rest, ":") {
		return "https://" + rest
	}
	return v[:idx+3] + rest
}

// GetLoggingConfig 返回统一日志配置；缺省段时回落到日志包默认配置。
func GetLoggingConfig() logger.LoggingConfig {
	return GetAppConfig().Logging
}

func GetServerBaseURL() string {
	// 路径解析与 loadAppConfigOnce 共用同一条搜索链（CF-05）：此前这里裸读
	// "config.yaml" 单路径，与主装载的多路搜索口径分裂。逐次重读+展开的语义
	// 不动（env_expand_test.go 钉住：同一进程内改 env 立即生效），只统一找文件的方式。
	for _, p := range configSearchPaths() {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var cfg platformAPIYAML
		// config.yaml 里写的是 `${PLATFORM_API_URL:http://127.0.0.1:8205}`；
		// 不先展开就直接 Unmarshal，拿到的是字面占位符，会被拼进跟踪/退订链接。
		if yaml.Unmarshal([]byte(expandEnvWithDefault(string(data))), &cfg) == nil && cfg.PlatformAPI.BaseURL != "" {
			return cfg.PlatformAPI.BaseURL
		}
	}
	if v := os.Getenv("SERVER_API_BASE"); v != "" {
		return v
	}
	return DefaultPlatformBaseURL
}

// GetAppConfig 获取应用配置
// 本系统仅使用 PostgreSQL，缺少 config.yaml 时使用 Docker 网络默认配置，
// 由 merchant_init 流程在部署阶段确保 config.yaml 已生成。
//
// 实现说明：
//   - 未注入时按需懒加载并**缓存**：首次读取 config.yaml 并展开 ${VAR:default}，
//     之后返回同一份副本。此前每次调用都重新读文件 + 解析 + 打一条 Info 日志，
//     而 GetProxyTransport 等热路径会在每次出站动作调用它（Telegram 每条消息
//     一次），既浪费 IO 又刷日志。
//   - 测试场景可通过 SetAppConfig 注入自定义配置（用 nil 重置；重置同时丢弃
//     懒加载缓存，下一次调用重新读文件）。
func GetAppConfig() AppConfig {
	appConfigMu.RLock()
	if appConfig != nil {
		cfg := *appConfig
		appConfigMu.RUnlock()
		return cfg
	}
	if loadedAppConfig != nil {
		cfg := *loadedAppConfig
		appConfigMu.RUnlock()
		return cfg
	}
	appConfigMu.RUnlock()

	appConfigMu.Lock()
	defer appConfigMu.Unlock()
	if appConfig != nil {
		return *appConfig
	}
	if loadedAppConfig == nil {
		cfg := loadAppConfigOnce()
		loadedAppConfig = &cfg
	}
	return *loadedAppConfig
}

// SetAppConfig 注入应用配置（测试场景专用）
//
// 生产代码请勿调用——它会把注入值一直保留到下一次 SetAppConfig(nil)。
// nil 同时清空懒加载缓存，使下一次 GetAppConfig 重新读取 config.yaml。
// 仅用于单测替换配置，验证 GetPublicBaseURL 等函数对配置的读取行为。
func SetAppConfig(cfg *AppConfig) {
	appConfigMu.Lock()
	defer appConfigMu.Unlock()
	appConfig = cfg
	if cfg == nil {
		loadedAppConfig = nil
	}
}

// ReloadAppConfig 丢弃懒加载缓存，下一次 GetAppConfig 重新读取 config.yaml/env。
//
// 启动早期（logger 初始化）就会第一次取 AppConfig，而 /run/secrets 的密钥文件
// 通常在更晚的 secrets.LoadFiles 才注入环境变量。缓存化之后，那些
// ${VISITOR_TOKEN_SECRET} 之类的占位符会永远停在注入前的空值。
// 装配层在 secrets 注入完成后必须调用本函数一次。
func ReloadAppConfig() {
	appConfigMu.Lock()
	loadedAppConfig = nil
	appConfigMu.Unlock()
}

var (
	appConfigMu     sync.RWMutex
	appConfig       *AppConfig
	loadedAppConfig *AppConfig
)

// configSearchPaths 返回 config.yaml 的搜索链（CF-05，2026-11-12 §3.17 配置审计批）。
//
// CONFIG_PATH 环境变量显式设置时插到链头（未设置时链与历史逐字节一致，行为零变更）；
// 其余为：CWD → 父目录 → user-server 子目录（兼容从仓库根/从子目录启动两种姿势）→
// 可执行文件目录及其父目录（兼容编译产物单文件部署）。
// GetServerBaseURL 与 loadAppConfigOnce 共用本链，两处口径不再分裂。
func configSearchPaths() []string {
	paths := make([]string, 0, 6)
	if p := os.Getenv("CONFIG_PATH"); p != "" {
		paths = append(paths, p)
	}
	paths = append(paths, "config.yaml", "../config.yaml", "user-server/config.yaml")
	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		paths = append(paths,
			filepath.Join(exeDir, "config.yaml"),
			filepath.Join(exeDir, "..", "config.yaml"),
		)
	}
	return paths
}

// Validate 校验 config.yaml 的结构性契约并执行密钥卫生检查。
//
// 调用点：loadAppConfig（每次从磁盘加载后）。返回值语义：
//   - nil：通过
//   - error：描述到具体字段（不输出密钥值）；调用方记录错误后仍保留解析结果，
//     因为 GetAppConfig 的既有契约是返回值而不是 (值, error)。
//
// 校验范围（F-S001-09/F-S001-07）：
//   - database.postgres 必填字段与端口范围 1..65535、sslmode 枚举
//   - 连接池参数不得为负
//   - inference.{embedding,rerank,llm}.mode 只允许 local/remote（空=未配置）
//   - embedding.dimension 与 vector_database.pgvector.dimension 必须一致且非负
//   - LLM 温度/令牌/超时/重试不得为负
//   - 部署密钥字段（DB password、各 api_key）必须来自运行时注入而不是 YAML：
//     开发环境只告警，非开发环境返回错误（fail-closed）
func (c *AppConfig) Validate() error {
	if err := c.validateDatabase(); err != nil {
		return err
	}
	if err := c.validateInference(); err != nil {
		return err
	}
	return c.validateNoPlaintextSecrets()
}

func (c *AppConfig) validateDatabase() error {
	if c.Database.Type != "" && c.Database.Type != DBTypePostgres {
		return fmt.Errorf("database.type=%q 非法：本系统仅支持 postgres", c.Database.Type)
	}
	pg := c.Database.Postgres
	if strings.TrimSpace(pg.Host) == "" {
		return fmt.Errorf("database.postgres.host 不能为空（缺少 database.postgres 段或 host 未配置）")
	}
	if pg.Port < 1 || pg.Port > 65535 {
		return fmt.Errorf("database.postgres.port=%d 超出合法范围 1..65535（端口 0 通常意味着缺少 database.postgres 段）", pg.Port)
	}
	if strings.TrimSpace(pg.User) == "" {
		return fmt.Errorf("database.postgres.user 不能为空")
	}
	if strings.TrimSpace(pg.DBName) == "" {
		return fmt.Errorf("database.postgres.dbname 不能为空")
	}
	// 空 sslmode 交给驱动默认值；显式值必须是 libpq 认识的枚举。
	if ssl := strings.ToLower(strings.TrimSpace(pg.SSLMode)); ssl != "" {
		switch ssl {
		case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		default:
			return fmt.Errorf("database.postgres.sslmode=%q 非法（允许 disable/allow/prefer/require/verify-ca/verify-full）", pg.SSLMode)
		}
	}
	pool := c.Database.Pool
	for _, kv := range []struct {
		name string
		v    int
	}{
		{"max_idle_conns", pool.MaxIdleConns},
		{"max_open_conns", pool.MaxOpenConns},
		{"conn_max_idle_time", pool.ConnMaxIdleTime},
		{"conn_max_lifetime", pool.ConnMaxLifetime},
	} {
		if kv.v < 0 {
			return fmt.Errorf("database.pool.%s=%d 不能为负", kv.name, kv.v)
		}
	}
	return nil
}

func (c *AppConfig) validateInference() error {
	for _, section := range []struct {
		name string
		mode InferenceMode
	}{
		{"inference.embedding", c.Inference.Embedding.Mode},
		{"inference.rerank", c.Inference.Rerank.Mode},
		{"inference.llm", c.Inference.LLM.Mode},
	} {
		switch section.mode {
		case "", InferenceModeLocal, InferenceModeRemote:
		default:
			return fmt.Errorf("%s.mode=%q 非法（只允许 local/remote）", section.name, section.mode)
		}
	}

	embDim := c.Inference.Embedding.Dimension
	pgDim := c.VectorDatabase.PGVector.Dimension
	if embDim < 0 {
		return fmt.Errorf("inference.embedding.dimension=%d 不能为负", embDim)
	}
	if pgDim < 0 {
		return fmt.Errorf("vector_database.pgvector.dimension=%d 不能为负", pgDim)
	}
	// mode 显式配置时维度必须为正：消费方按该值建向量表/请求，0 会让整条链路错位。
	if c.Inference.Embedding.Mode != "" && embDim <= 0 {
		return fmt.Errorf("inference.embedding.dimension 必须为正数（mode=%s 已启用）", c.Inference.Embedding.Mode)
	}
	if embDim > 0 && pgDim > 0 && embDim != pgDim {
		return fmt.Errorf("inference.embedding.dimension=%d 与 vector_database.pgvector.dimension=%d 不一致："+
			"二者必须指向同一个向量维度", embDim, pgDim)
	}

	llm := c.Inference.LLM
	if llm.Temperature < 0 || llm.Temperature > 2 {
		return fmt.Errorf("inference.llm.temperature=%v 超出合法范围 [0,2]", llm.Temperature)
	}
	for _, kv := range []struct {
		name string
		v    int
	}{
		{"max_tokens", llm.MaxTokens},
		{"timeout_seconds", llm.TimeoutSeconds},
		{"max_retries", llm.MaxRetries},
	} {
		if kv.v < 0 {
			return fmt.Errorf("inference.llm.%s=%d 不能为负", kv.name, kv.v)
		}
	}
	return nil
}

// plaintextSecretFields 列出 config.yaml 中“应由运行时注入而不是落盘”的字段路径。
// 只返回字段名，绝不返回值：错误日志/指标会被采集，密钥不能出现在任何格式化输出里。
func (c *AppConfig) plaintextSecretFields() []string {
	var fields []string
	if strings.TrimSpace(c.Database.Postgres.Password) != "" {
		fields = append(fields, "database.postgres.password")
	}
	if strings.TrimSpace(c.Inference.Embedding.APIKey) != "" {
		fields = append(fields, "inference.embedding.api_key")
	}
	if strings.TrimSpace(c.Inference.Rerank.APIKey) != "" {
		fields = append(fields, "inference.rerank.api_key")
	}
	if strings.TrimSpace(c.Inference.LLM.APIKey) != "" {
		fields = append(fields, "inference.llm.api_key")
	}
	for i, p := range c.Inference.LLM.CloudProviders {
		if strings.TrimSpace(p.APIKey) != "" {
			fields = append(fields, fmt.Sprintf("inference.llm.cloud_providers[%d].api_key", i))
		}
	}
	return fields
}

// validateNoPlaintextSecrets 执行合规基线 §7.2 的密钥卫生检查。
//
// 判定基于“加载后的值是否非空”，因此 `${API_KEY:}` 这类在 YAML 里写法安全、
// 但展开后非空的字段同样会命中——提示文案因此要求把 YAML 字段留空、值只走
// 环境变量/密钥文件。开发环境放行（只告警）是为了不打断本地联调；非开发
// 环境返回错误，由加载器记录为启动期错误。
func (c *AppConfig) validateNoPlaintextSecrets() error {
	fields := c.plaintextSecretFields()
	if len(fields) == 0 {
		return nil
	}
	list := strings.Join(fields, ", ")
	if IsDevelopmentEnv() {
		logger.Warnf("[config] config.yaml 含明文密钥字段 %s（开发环境放行，生产环境会校验失败）；"+
			"请把值移到环境变量/密钥文件并把 YAML 字段留空；本告警不输出字段值", list)
		return nil
	}
	return fmt.Errorf("config.yaml 含明文密钥字段 %s：合规基线要求密钥只来自环境变量/密钥文件/参数中心，"+
		"请清空这些 YAML 字段并改用运行时注入（错误信息不输出字段值）；确为开发环境请显式设置 APP_ENV=development", list)
}

// defaultAppConfig 是 config.yaml 缺失时的回落配置（既有口径：不挡启动）。
func defaultAppConfig() AppConfig {
	var config AppConfig
	config.Database.Type = DBTypePostgres
	config.Database.Postgres.Host = "postgres-user"
	config.Database.Postgres.Port = DefaultDBPortDocker
	config.Database.Postgres.User = "admin"
	config.Database.Postgres.Password = os.Getenv("POSTGRES_PASSWORD")
	config.Database.Postgres.DBName = "user_db"
	config.Database.Postgres.SSLMode = "disable"
	config.VectorDatabase.Type = VectorDBTypePGVector
	config.VectorDatabase.PGVector.Table = "knowledge_embeddings"
	config.VectorDatabase.PGVector.Dimension = 1024
	config.Inference = DefaultInferenceConfig()
	return config
}

func loadAppConfigOnce() AppConfig {
	cfg, err := loadAppConfig()
	if err != nil {
		logger.Errorf("[config] config.yaml 加载/校验失败：%v"+
			"（已保留解析结果继续；生产环境请先修复配置再重启）", err)
	}
	return cfg
}

// loadAppConfig 读取并校验 config.yaml。
//
// 与 GetAppConfig 的分工：本函数把失败变成 error，GetAppConfig 的公开契约仍是
// 返回值（既有调用方不感知错误），由 loadAppConfigOnce 记录 Error 日志。
func loadAppConfig() (AppConfig, error) {
	var config AppConfig

	configPaths := configSearchPaths()

	var data []byte
	var err error
	loadedFrom := ""
	for _, p := range configPaths {
		data, err = os.ReadFile(p)
		if err == nil {
			loadedFrom = p
			logger.Infof("[config] 从 %s 加载 config.yaml", p)
			break
		}
	}
	if err != nil {
		// 沉默失败家族（CF-05）：config.yaml 缺失曾静默回落全默认值，部署方从
		// 非预期工作目录启动时拿到的是 Docker 网络默认档，症状是"我的配置没生效"
		// 却没有任何日志线索。这里响亮一行把尝试过的路径和 CWD 都说清——
		// 默认值回落本身保留（config.yaml 缺失不挡启动是既有口径），只补可观测性。
		logger.Warnf("[config] 搜索链内未找到 config.yaml（尝试过 %v，CWD=%s），已回落内置默认配置——"+
			"若这不是预期，请用 CONFIG_PATH 指向配置文件或从正确目录启动", configPaths, func() string {
			wd, e := os.Getwd()
			if e != nil {
				return "<unknown>"
			}
			return wd
		}())
		return defaultAppConfig(), nil
	}

	if err := yaml.Unmarshal([]byte(expandEnvWithDefault(string(data))), &config); err != nil {
		// 不再 panic：返回 error 让加载器带着文件路径记录 Error（与 F-S001-09 的
		// fail-fast 口径一致，同时不改变 GetAppConfig 的返回值契约）。
		return config, fmt.Errorf("解析 %s 失败: %w", loadedFrom, err)
	}

	config.Database.Type = DBTypePostgres
	if err := config.Validate(); err != nil {
		return config, err
	}
	return config, nil
}

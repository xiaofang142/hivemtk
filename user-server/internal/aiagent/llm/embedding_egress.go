// embedding_egress.go Embedding 出站基址防线（F-S069-02 残留 / T-P0-0013）。
//
// 威胁面：per-KB 的 `rag_products.emb_base_url` 由租户 admin / KB 所有人可写，
// 随后服务端以该地址发起 POST /embeddings，并把上游状态码与响应体（截断后）
// 回给调用方——与 provider base_url 同一条认证后 SSRF，只是走 embedding 车道。
//
// 分层与 provider_egress.go 同口径：
//   - 配置期：KB 写口用 urlguard.ValidateEgressHTTPURL 把坏地址挡在落库前。
//   - 运行期：租户配置（EmbeddingConfig.TenantControlled）再用同一校验复校一遍，
//     并用 urlguard.GuardedTransport 拨号（DNS rebinding 后仍生效）、不跟随
//     重定向、不读环境代理、响应体封顶、错误文本截断。
//
// 平台自有配置（config.yaml / 参数中心 embedding.global_override / 内置本地栈）
// 不经过本防线：本地 127.0.0.1:8208、mtk-embedding:8208 是合法部署形态，且
// 云端 embedding 在部分环境依赖系统代理（sharedEmbeddingTransport）。
package llm

import (
	"fmt"
	"net/http"
	"time"

	"hivemtk-user/internal/pkg/urlguard"
)

// ErrEmbeddingBaseURLBlocked embedding base_url 未通过出站策略。
var ErrEmbeddingBaseURLBlocked = errEmbeddingBaseURLBlocked{}

type errEmbeddingBaseURLBlocked struct{}

func (errEmbeddingBaseURLBlocked) Error() string {
	return "embedding base_url 未通过出站安全校验"
}

// maxEmbeddingResponseBytes embedding 响应体上限（8MB）。
// 64 条 × 1024 维 float 的 JSON 约 0.8MB，8MB 给高维/大 batch 留足余量；
// 超过即报错，不把进程内存交给上游。
const maxEmbeddingResponseBytes int64 = 8 << 20

// ValidateEmbeddingBaseURL 租户可写 embedding 基址校验（配置期/运行期共用）。
//
// 允许 http（自建/内网云的 OpenAI 兼容端点常见），但主机必须是公网地址：
// 环回/RFC1918/链路本地/元数据/CGNAT/0.0.0.0 一律拒绝（urlguard.CheckIP 是唯一事实源）。
func ValidateEmbeddingBaseURL(raw string) error {
	if err := urlguard.ValidateEgressHTTPURL(raw); err != nil {
		return fmt.Errorf("%w: %v", ErrEmbeddingBaseURLBlocked, err)
	}
	return nil
}

// embeddingEgressGuardRequired 判断该配置是否必须走租户出站防线。
//
// 只认显式 TenantControlled：平台装配/本地栈/单测注入的 EmbeddingConfig
// （包括历史调用点传 httptest 回环地址）保持既有行为，不因默认零值收窄。
// AllowPrivateBaseURL 是平台运营方的显式放行位，置 true 时连租户标记也豁免
// （用于运维手工迁移的平台内网网关）。
func embeddingEgressGuardRequired(cfg *EmbeddingConfig) bool {
	return cfg != nil && cfg.TenantControlled && !cfg.AllowPrivateBaseURL
}

// sharedGuardedEmbeddingTransport 租户 embedding 出站 Transport。
//
// urlguard.GuardedTransport 在 DialContext.Control 里逐 IP 复校（重定向/DNS
// rebinding 之后仍生效），刻意不设 Proxy：环境代理会把拨号目标换掉，让复校
// 只看得到代理地址。需要代理的云端 embedding 属平台配置（走 sharedEmbeddingTransport）。
var sharedGuardedEmbeddingTransport = func() *http.Transport {
	tr := urlguard.GuardedTransport()
	tr.MaxIdleConns = 100
	tr.MaxIdleConnsPerHost = 20
	tr.IdleConnTimeout = 90 * time.Second
	tr.TLSHandshakeTimeout = 10 * time.Second
	return tr
}()

// guardedEmbeddingHTTPClient 租户 embedding 出站客户端：不跟随重定向
// （3xx 原样返回，避免跳转目标绕过校验、Authorization 被带过去）。
var guardedEmbeddingHTTPClient = &http.Client{
	Transport: sharedGuardedEmbeddingTransport,
	Timeout:   60 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

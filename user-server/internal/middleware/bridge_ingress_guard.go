package middleware

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/repository"
)

// identifyCodeHeader / identifyCodeQuery 是消息入口统一的识别码携带形状。
const (
	identifyCodeHeader = "X-Channel-Identify-Code"
	identifyCodeQuery  = "identify_code"
)

// channelIdentifyCodeCandidates 取当前有效账号识别码集合。
//
// 唯一来源是 channel_accounts.identify_code（一账号一码）；
// 渠道级码表 channel_identify_codes 已废弃，不再并入候选集。
// 凭证闸门运行在租户解析之前，仓储内部显式切系统作用域。
func channelIdentifyCodeCandidates() []string {
	repo := repository.NewChannelAccountRepository()
	codes, err := repo.ValidIdentifyCodes(context.Background())
	if err != nil {
		return nil
	}
	return codes
}

// bridgeCredentialCandidates 是 MCP 入口回落链路使用的凭证候选源（历史 seam 名）。
// 切换后它的真实来源就是渠道识别码表，不再读旧 Bridge token KV。
var bridgeCredentialCandidates = channelIdentifyCodeCandidates

// extractIdentifyCode 按固定优先级取识别码：Header → Query → Body。
//
// Header 优先：它是唯一不会进 access log / Referer / 浏览器历史的位置。
// Query 次之：兼容把码拼在 URL 上的旧客户端（会被日志留痕，故不推荐）。
// Body 最后：SageX Android 客户端历史版本把 identify_code 放在 JSON body 里，
// 且存量装机量不可控——不支持它等于把整批老 App 挡在 401 外面。
//
// 读 body 需要把字节重新挂回 Request.Body，否则后续 ShouldBindJSON 读到 EOF
// （一次性消费）。这是 gateway 控制器当初踩过的同一个坑。
func extractIdentifyCode(c *gin.Context) string {
	if v := c.GetHeader(identifyCodeHeader); v != "" {
		return strings.TrimSpace(v)
	}
	if v := c.Query(identifyCodeQuery); v != "" {
		if dec, err := url.QueryUnescape(v); err == nil {
			return strings.TrimSpace(dec)
		}
		return strings.TrimSpace(v)
	}
	// Body 兜底：只在 Content-Type 是 JSON 且 body 尚未被消费时尝试。
	if c.Request == nil || c.Request.Body == nil {
		return ""
	}
	if ct := c.GetHeader("Content-Type"); !strings.Contains(strings.ToLower(ct), "json") {
		return ""
	}
	originalBody := c.Request.Body
	raw, err := io.ReadAll(io.LimitReader(originalBody, identifyCodeBodyScanLimit+1))
	// 无论成功、超限还是读取出错，都保留已读前缀、剩余流及原始 Close。
	c.Request.Body = &struct {
		io.Reader
		io.Closer
	}{Reader: io.MultiReader(bytes.NewReader(raw), originalBody), Closer: originalBody}
	if err != nil {
		return ""
	}
	if len(raw) == 0 || len(raw) > identifyCodeBodyScanLimit {
		return ""
	}
	var probe struct {
		IdentifyCode string `json:"identify_code"`
	}
	if jerr := json.Unmarshal(raw, &probe); jerr != nil {
		return ""
	}
	return strings.TrimSpace(probe.IdentifyCode)
}

// identifyCodeBodyScanLimit 扫 body 找识别码时最多读这么多字节。
// JSON 字段可位于任意位置，需要容纳完整的合法网关报文（上限 4MiB）。
const identifyCodeBodyScanLimit = 4 << 20

func BridgeIngressGuard() gin.HandlerFunc {
	return bridgeIngressGuard(channelIdentifyCodeCandidates)
}

func bridgeIngressGuard(candidatesForRequest func() []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		// G-07：off 是单机内网的历史逃生阀，多租户下无论候选码是否为空都拒绝，
		// 避免配置漂移后悄悄退化成无鉴权入口。
		if tenant.IsMultiTenant() && strings.EqualFold(os.Getenv("BRIDGE_INGEST_AUTH"), "off") {
			response.Error(c, 503, "多租户模式禁止 BRIDGE_INGEST_AUTH=off：请使用账号识别码鉴权")
			c.Abort()
			return
		}
		candidates := candidatesForRequest()
		if len(candidates) == 0 {
			// fail-closed：识别码未生成时默认拒绝。历史部署可显式 BRIDGE_INGEST_AUTH=off
			// 恢复旧的"无鉴权放行"行为（仅限可信内网单机）。
			// G-07：多租户（TENANT_MODE=on）下这条逃生阀会让任意调用方绕过账号识别码闸，
			// 仅凭 tenant_code 把消息写进别的租户——必须硬禁，不能靠运维自觉。
			authOff := strings.EqualFold(os.Getenv("BRIDGE_INGEST_AUTH"), "off")
			if !authOff {
				response.Error(c, 503, "桥接通道未配置账号识别码（请在账号识别码页重置，或显式 BRIDGE_INGEST_AUTH=off 以接受无鉴权模式）")
				c.Abort()
				return
			}
			if tenant.IsMultiTenant() {
				response.Error(c, 503, "多租户模式禁止 BRIDGE_INGEST_AUTH=off：请先生成账号识别码")
				c.Abort()
				return
			}
			c.Next()
			return
		}

		got := extractIdentifyCode(c)
		if got == "" {
			response.Error(c, 401, "缺少 "+identifyCodeHeader)
			c.Abort()
			return
		}

		ok := false
		for _, want := range candidates {
			if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
				ok = true
				break
			}
		}
		if !ok {
			response.Error(c, 401, "账号识别码无效")
			c.Abort()
			return
		}

		// 下游租户解析继续使用已验证的凭据，再从 URL 剥离 query。
		c.Request.Header.Set(identifyCodeHeader, got)
		// 只减少下游 URL 的暴露；已抵达的反代访问日志不受此处控制。
		if c.Query(identifyCodeQuery) != "" {
			q := c.Request.URL.Query()
			q.Del(identifyCodeQuery)
			c.Request.URL.RawQuery = q.Encode()
		}
		c.Next()
	}
}

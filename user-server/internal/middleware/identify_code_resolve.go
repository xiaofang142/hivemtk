package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/tenant"
)

var (
	ErrChannelDisplayConfigMissing   = errors.New("账号未关联有效展示配置")
	ErrChannelDisplayConfigAmbiguous = errors.New("账号关联的展示配置不唯一")
)

// ChannelAccountView 识别码解析出的渠道账号视图（middleware 自有，不从 service 取类型）。
//
// 与 ChatChannelView 的区别：这是**账号级**身份（channel_accounts），
// 不是一个只按渠道聚合的视图。访客链、webhook 链、bridge 链最终都落在这里。
type ChannelAccountView struct {
	AccountID      uint
	ChannelID      uint
	ChatChannelID  string
	GroupCode      string
	ChannelCode    string
	ChannelName    string
	IdentifyCode   string
	TenantID       uint
	Active         bool
	AllowedOrigins []string
}

// IdentifyCodeResolver 识别码 → 渠道账号 的窄接口。
//
// 装配层（router）用 service.ChannelAccountResolver 适配。做成接口而非直接 import service，
// 是因为 service 已 import middleware，反向依赖会成环。
//
// 唯一实现必须是「识别码全局唯一 → 单一账号 → 状态 fail-closed」，
// 不允许在这里引入 AppKey / channel_id / 表主键 等第二套识别逻辑。
type IdentifyCodeResolver interface {
	ResolveChannelAccountByIdentifyCode(ctx context.Context, code string) (*ChannelAccountView, error)
}

// identifyCodeResolverVar 由装配层注入（router 启动时 SetIdentifyCodeResolver）。
var identifyCodeResolverVar IdentifyCodeResolver

// SetIdentifyCodeResolver 装配识别码解析器（进程启动一次）。
func SetIdentifyCodeResolver(r IdentifyCodeResolver) {
	identifyCodeResolverVar = r
}

// IdentifyCodeResolve 访客链（web_embed）的账号识别中间件。
//
// 取代过去的 AppKeyResolve：账号识别只认**渠道识别码**
// （channel_accounts.identify_code），与 Bridge / SageX / Webhook 三条链路
// 走同一个身份来源，不再保留 AppKey、channel_id、表主键等第二套逻辑。
//
// 识别码来源（固定优先级，命中即用，不合并猜测）：
//  1. X-Channel-Identify-Code 请求头
//  2. ?identify_code= query
//  3. 路径参数 :identify_code
//  4. 请求体 identify_code / channel_ref 字段
//
// 解析失败一律 401 fail-closed。**不回落 default 渠道**——回落会把
// 「配置漏了」伪装成「用了别人的渠道」，比直接报错危险。
//
// 域名白名单仍然生效且只标记不拦：识别码证明「哪个租户的哪个账号」，
// 白名单证明「哪个站点在用它」，两个不同维度，不能互相替代。
func IdentifyCodeResolve() gin.HandlerFunc {
	return func(c *gin.Context) {
		code := identifyCodeFromRequest(c)
		if code == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "缺少渠道识别码（X-Channel-Identify-Code 或 ?identify_code=）",
			})
			c.Abort()
			return
		}

		if identifyCodeResolverVar == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"code":    503,
				"message": "识别码解析器未装配",
			})
			c.Abort()
			return
		}

		acc, err := identifyCodeResolverVar.ResolveChannelAccountByIdentifyCode(c.Request.Context(), code)
		if err != nil || acc == nil {
			status, message := http.StatusUnauthorized, "渠道识别码无效"
			if errors.Is(err, ErrChannelDisplayConfigMissing) {
				status, message = http.StatusForbidden, "账号未关联有效展示配置"
			} else if errors.Is(err, ErrChannelDisplayConfigAmbiguous) {
				status, message = http.StatusConflict, "账号关联的展示配置不唯一"
			}
			c.JSON(status, gin.H{"code": status, "message": message})
			c.Abort()
			return
		}
		if !acc.Active {
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": "渠道已被禁用",
			})
			c.Abort()
			return
		}

		// 身份注入。下游实际消费的是 chat_channel_id（渠道 UUID，用于读展示配置）
		// 与 identify_code（用于审计/日志）；账号 ID 由 service 侧通过
		// chat_channels.linked_account_id 推导，避免中间件与服务各存一份。
		//
		// 曾经还写过 channel_account / channel_account_id，但全仓零读取——
		// 只写不读的键会让人误以为有消费方，徒增困惑，故不写。
		if strings.TrimSpace(acc.ChatChannelID) == "" {
			c.JSON(http.StatusForbidden, gin.H{"code": 403, "message": "账号未关联有效展示配置"})
			c.Abort()
			return
		}
		c.Set("chat_channel_id", acc.ChatChannelID)
		c.Set("identify_code", code)
		if acc.GroupCode != "" {
			c.Set("group_code", acc.GroupCode)
		}
		if acc.TenantID != 0 {
			c.Request = c.Request.WithContext(tenant.WithTenantID(c.Request.Context(), acc.TenantID))
		}

		if origin := c.GetHeader("Origin"); origin != "" {
			allowed := false
			for _, o := range acc.AllowedOrigins {
				if o == "*" || strings.EqualFold(o, origin) {
					allowed = true
					break
				}
			}
			if !allowed && len(acc.AllowedOrigins) > 0 {
				c.Header("X-Origin-Not-Allowed", origin)
			}
		}

		c.Next()
	}
}

// identifyCodeFromRequest 按固定优先级取识别码。
func identifyCodeFromRequest(c *gin.Context) string {
	if v := strings.TrimSpace(c.GetHeader("X-Channel-Identify-Code")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.Query("identify_code")); v != "" {
		return v
	}
	if v := strings.TrimSpace(c.Param("identify_code")); v != "" {
		return v
	}
	return extractBodyIdentifyCode(c)
}

// extractBodyIdentifyCode 从 JSON 请求体取识别码，取完把 body 写回，
// 否则下游 controller 的 ShouldBindJSON 会读到空 body。
//
// 认两个键：identify_code（显式）与 channel_ref（embed-sdk 历史字段名，
// 现在承载的是识别码而不是 AppKey）。
func extractBodyIdentifyCode(c *gin.Context) string {
	if c.Request == nil || c.Request.Body == nil {
		return ""
	}
	if ct := c.GetHeader("Content-Type"); !strings.Contains(ct, "application/json") {
		return ""
	}
	if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
		return ""
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return ""
	}
	// 无论解析成败都要写回，否则下游拿不到原始 body
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	var probe struct {
		IdentifyCode string `json:"identify_code"`
		ChannelRef   string `json:"channel_ref"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return ""
	}
	if v := strings.TrimSpace(probe.IdentifyCode); v != "" {
		return v
	}
	return strings.TrimSpace(probe.ChannelRef)
}

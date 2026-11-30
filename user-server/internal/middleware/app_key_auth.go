package middleware

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// GetChatChannelID 取当前请求解析出的渠道 ID。
//
// 正常路径由 IdentifyCodeResolve 写入 ctx（识别码证明的渠道账号）。
// 不再从这里读请求头/query，也**不再回落 "default"**——回落会让「配置漏了」
// 伪装成「用了默认渠道」，比直接返回空让调用方 fail-closed 更危险。
//
// 两种类型都接受：IdentifyCodeResolve 写的是 uint（channel_accounts.channel_id），
// 历史上别处可能写 string。只认 string 曾让访客链拿到空串（类型断言静默失败）。
func GetChatChannelID(c *gin.Context) string {
	v, ok := c.Get("chat_channel_id")
	if !ok {
		return ""
	}
	switch id := v.(type) {
	case string:
		return id
	case uint:
		return strconv.FormatUint(uint64(id), 10)
	case uint64:
		return strconv.FormatUint(id, 10)
	case int:
		if id == 0 {
			return ""
		}
		return strconv.Itoa(id)
	}
	return ""
}

// ingressAPIKeyEnv 是入口密钥的环境变量名。读取处与 503 文案**共用这一个符号**：
// 此前文案印的是 INGRESS_SECRET、代码读的是 INGRESS_API_KEY，运维照提示配置后仍然 503。
const ingressAPIKeyEnv = "INGRESS_API_KEY"

// IngressSecretAuth 强制校验 X-Ingress-Secret Header 的中间件
// 用于保护内部消息入口（如 /api/chat/ingress），防匿名消息注入 AI 管道
// 密钥来源：环境变量 INGRESS_API_KEY —— 未配置时**一律拒绝**（503），不存在"开发环境默认放行"
func IngressSecretAuth() gin.HandlerFunc {
	secret := strings.TrimSpace(os.Getenv(ingressAPIKeyEnv))
	return func(c *gin.Context) {
		if IsTestMode && testModeGate() {
			c.Next()
			return
		}
		// fail-closed：secret 未配置时拒绝，防止受保护端点退化为无鉴权
		if secret == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"code":    503,
				"message": "入口密钥未配置（" + ingressAPIKeyEnv + "），已拒绝访问",
			})
			c.Abort()
			return
		}
		provided := strings.TrimSpace(c.GetHeader("X-Ingress-Secret"))
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(secret)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "无效的入口凭证",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

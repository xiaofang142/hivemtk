package controller

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// 短信公开 webhook 的自证口径（F-S032-01 / F-S032-02）。
//
// 旧实现两个公开入口都没有真正的验签：
//   - /api/sms/delivery/webhook 完全匿名，任何公网客户端都能按 messageId（或
//     ?tenant_code=）改写送达状态、写黑名单事件、触发携号转网外呼；
//   - /api/sms/webhook/inbound 只在 EMAIL_WEBHOOK_SECRET 恰好配置时才校验一个
//     共享口令，且租户由匿名调用方的 tenant_code 决定。
//
// 现在统一为 HMAC-SHA256：
//
//	signature = hex(HMAC_SHA256(secret, tenant_code + "\n" + raw_body))
//
// 租户短码进签名是有意的 —— 否则一份合法报文只要换一个 ?tenant_code= 就能
// 重放到另一个租户，这正是 F-S032-02 的跨租户写入路径。头名沿用仓库既有
// 约定 X-Webhook-Signature，容忍 `sha256=<hex>` 前缀。
const (
	// smsDeliveryWebhookSecretEnv 运营商回执 webhook 的 HMAC 密钥。
	smsDeliveryWebhookSecretEnv = "SMS_DELIVERY_WEBHOOK_SECRET"
	// smsInboundWebhookSecretEnv 上行短信（退订）webhook 的 HMAC 密钥。
	smsInboundWebhookSecretEnv = "SMS_INBOUND_WEBHOOK_SECRET"

	smsWebhookSignatureHeader = "X-Webhook-Signature"

	// legacyEmailWebhookSecretEnv 旧接线的共享口令。刻意不复用 email_open_tracker.go
	// 的内部常量：两个 series 独立演进，这里只需要一个稳定的 env 名。
	legacyEmailWebhookSecretEnv = "EMAIL_WEBHOOK_SECRET"
)

var smsWebhookMissingSecretWarnOnce sync.Once

// smsWebhookTenantHint 调用方显式声明的租户短码（query 优先，其次 X-Tenant-Code）。
//
// 取值顺序与 publicWebhookTenantCtx / resolvePublicTenantCtx 一致；不做
// SITE_TENANT_CODE 兜底 —— 签名必须覆盖调用方自己写进请求的那份租户归属，
// 服务端配置的站点兜底不能替调用方签名。
func smsWebhookTenantHint(ctx *gin.Context) string {
	if v := strings.TrimSpace(ctx.Query("tenant_code")); v != "" {
		return v
	}
	return strings.TrimSpace(ctx.GetHeader("X-Tenant-Code"))
}

// smsWebhookSignaturePayload 签名串：租户短码 + '\n' + 原始请求体。
func smsWebhookSignaturePayload(tenantCode string, body []byte) []byte {
	out := make([]byte, 0, len(tenantCode)+1+len(body))
	out = append(out, tenantCode...)
	out = append(out, '\n')
	return append(out, body...)
}

// smsWebhookSignature 计算 hex(HMAC-SHA256(secret, tenantCode+"\n"+body))。
func smsWebhookSignature(secret, tenantCode string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(smsWebhookSignaturePayload(tenantCode, body))
	return hex.EncodeToString(mac.Sum(nil))
}

// verifySMSWebhookSignature 常量时间校验签名。
//
// 容忍 `sha256=<hex>` 前缀（GitHub/Stripe 同款）与 hex 大小写；格式错误直接
// 判失败，不回显期望签名。空密钥一律判失败（调用方必须先做"是否配置"判定）。
func verifySMSWebhookSignature(secret, tenantCode string, body []byte, signature string) bool {
	if secret == "" {
		return false
	}
	got := strings.TrimSpace(signature)
	if len(got) > 7 && strings.EqualFold(got[:7], "sha256=") {
		got = got[7:]
	}
	provided, err := hex.DecodeString(strings.ToLower(got))
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	expected, err := hex.DecodeString(smsWebhookSignature(secret, tenantCode, body))
	if err != nil {
		return false
	}
	return hmac.Equal(provided, expected)
}

// readSMSWebhookBody 读满请求体并原样放回，供后续 ShouldBindJSON 使用。
func readSMSWebhookBody(ctx *gin.Context) ([]byte, error) {
	raw, err := io.ReadAll(ctx.Request.Body)
	if err != nil {
		return nil, err
	}
	ctx.Request.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, nil
}

// guardSMSWebhookSignature 校验 HMAC 签名。
//
// 未配置密钥：
//   - allowDevFallback 且显式开发环境（APP_ENV/HIVEMTK_ENV=development 等）：
//     放行，便于本地联调；生产环境即使漏配也只允许失败；
//   - 其余一律 503 fail-closed（本侧没配好，不是调用方凭据错）。
//
// 已配置密钥：缺签名/签名错一律 401，且校验通过前不产生任何写操作。
func guardSMSWebhookSignature(ctx *gin.Context, secretEnv string, allowDevFallback bool) bool {
	raw, err := readSMSWebhookBody(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "读取请求体失败")
		return false
	}
	secret := strings.TrimSpace(os.Getenv(secretEnv))
	if secret == "" {
		if allowDevFallback && config.IsDevelopmentEnv() {
			smsWebhookMissingSecretWarnOnce.Do(func() {
				logger.Warnf("[sms-webhook] %s 未配置：显式开发环境放行未签名请求（生产环境将 503）", secretEnv)
			})
			return true
		}
		response.Error(ctx, http.StatusServiceUnavailable,
			"webhook 未配置共享密钥（"+secretEnv+"），已拒绝")
		return false
	}
	if !verifySMSWebhookSignature(secret, smsWebhookTenantHint(ctx), raw, ctx.GetHeader(smsWebhookSignatureHeader)) {
		ctx.String(http.StatusUnauthorized, "invalid webhook signature")
		return false
	}
	return true
}

// smsInboundAuthMode 上行短信 webhook 的通过方式。
type smsInboundAuthMode int

const (
	// smsInboundAuthSigned 专用密钥 + HMAC 签名；租户短码在签名覆盖范围内。
	smsInboundAuthSigned smsInboundAuthMode = iota
	// smsInboundAuthLegacySharedSecret 旧接线：EMAIL_WEBHOOK_SECRET + X-Webhook-Secret。
	//
	// 仅单租户模式可用：共享口令无法把租户绑进请求，多租户下继续接受它就等于
	// 让持有口令的一方替任意租户写退订名单。该模式不消费任何调用方租户线索，
	// 一律绑定默认租户。
	smsInboundAuthLegacySharedSecret
)

// guardInboundSMSWebhook 上行短信 webhook 的鉴权入口。
//
// 优先级：
//  1. SMS_INBOUND_WEBHOOK_SECRET 已配置 ⇒ 必须 HMAC 签名（推荐，支持多租户）；
//  2. 否则 EMAIL_WEBHOOK_SECRET 已配置且为单租户 ⇒ 接受旧 X-Webhook-Secret
//     （fail-closed：口令必须配置，未配置不再匿名放行）；
//  3. 都没有 ⇒ 503。
func guardInboundSMSWebhook(ctx *gin.Context) (smsInboundAuthMode, bool) {
	if strings.TrimSpace(os.Getenv(smsInboundWebhookSecretEnv)) != "" {
		if !guardSMSWebhookSignature(ctx, smsInboundWebhookSecretEnv, false) {
			return smsInboundAuthSigned, false
		}
		return smsInboundAuthSigned, true
	}

	legacySecret := strings.TrimSpace(os.Getenv(legacyEmailWebhookSecretEnv))
	if legacySecret != "" && !tenant.IsMultiTenant() {
		got := ctx.GetHeader("X-Webhook-Secret")
		if subtle.ConstantTimeCompare([]byte(got), []byte(legacySecret)) != 1 {
			ctx.String(http.StatusUnauthorized, "invalid webhook secret")
			return smsInboundAuthLegacySharedSecret, false
		}
		smsWebhookMissingSecretWarnOnce.Do(func() {
			logger.Warnf("[sms-webhook] %s 未配置，暂用 %s + X-Webhook-Secret（仅单租户）；"+
				"多租户部署必须配置专用 HMAC 密钥", smsInboundWebhookSecretEnv, emailWebhookSecretEnv)
		})
		return smsInboundAuthLegacySharedSecret, true
	}

	response.Error(ctx, http.StatusServiceUnavailable,
		"webhook 未配置共享密钥（"+smsInboundWebhookSecretEnv+"），已拒绝")
	return smsInboundAuthSigned, false
}

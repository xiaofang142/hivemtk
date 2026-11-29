package controller

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strconv"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/pkg/utils/response"
	emailsvc "hivemtk-user/internal/service/email"

	"github.com/gin-gonic/gin"
)

// EmailOpenTrackerController 邮件打开率追踪控制器
type EmailOpenTrackerController struct {
	svc *emailsvc.EmailOpenTrackerService
}

// NewEmailOpenTrackerController 创建控制器
func NewEmailOpenTrackerController(svc *emailsvc.EmailOpenTrackerService) *EmailOpenTrackerController {
	return &EmailOpenTrackerController{svc: svc}
}

// emailWebhookSecretEnv 邮件/短信 webhook 的共享密钥（X-Webhook-Secret）。
const emailWebhookSecretEnv = "EMAIL_WEBHOOK_SECRET"

// webhookSecretCheck 共享密钥校验结果。
//
// 区分「没配」与「配了但对不上」是为了让调用方给出不同状态码：前者是本侧配置
// 缺陷（503），后者是调用方凭据错误（401）。
type webhookSecretCheck int

const (
	webhookSecretOK webhookSecretCheck = iota
	webhookSecretUnset
	webhookSecretMismatch
)

// checkWebhookSharedSecret 校验 X-Webhook-Secret。
//
// 2026-11-29 审计 F-S029-01：旧实现在 EMAIL_WEBHOOK_SECRET 未配置时直接放行，
// 而这两个公开 webhook 会写入打开/退订/退订黑名单（DNC）数据 —— 默认部署即
// 等于匿名可写。现在改为 fail-closed：未配置时只有显式开发环境
// （config.IsDevelopmentEnv：APP_ENV/HIVEMTK_ENV=development 等）才放行，
// 其余一律拒绝；已配置时用常量时间比较，避免逐字节探测密钥。
func checkWebhookSharedSecret(ctx *gin.Context) webhookSecretCheck {
	want := os.Getenv(emailWebhookSecretEnv)
	if want == "" {
		if config.IsDevelopmentEnv() {
			return webhookSecretOK
		}
		return webhookSecretUnset
	}
	got := ctx.GetHeader("X-Webhook-Secret")
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
		return webhookSecretOK
	}
	return webhookSecretMismatch
}

// guardWebhookSharedSecret 校验共享密钥，未通过时写出 503/401 并返回 false。
func guardWebhookSharedSecret(ctx *gin.Context) bool {
	switch checkWebhookSharedSecret(ctx) {
	case webhookSecretUnset:
		response.Error(ctx, http.StatusServiceUnavailable, "webhook 未配置共享密钥，已拒绝")
		return false
	case webhookSecretMismatch:
		ctx.String(http.StatusUnauthorized, "invalid webhook secret")
		return false
	}
	return true
}

// @Summary      邮件打开追踪服务未初始化
// @Tags      email-open-tracker
// @Router    /api/email/track/webhook/postmark [post]
func (c *EmailOpenTrackerController) PostmarkWebhook(ctx *gin.Context) {
	if !guardWebhookSharedSecret(ctx) {
		return
	}
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "邮件打开追踪服务未初始化")
		return
	}
	var evt emailsvc.PostmarkOpenEvent
	if err := ctx.ShouldBindJSON(&evt); err != nil {
		response.Error(ctx, http.StatusBadRequest, "参数错误："+err.Error())
		return
	}
	requestCtx, err := publicWebhookTenantCtx(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "租户标识无效："+err.Error())
		return
	}
	if err := c.svc.RecordPostmarkEvent(requestCtx, &evt); err != nil {
		response.ErrorFromDB(ctx, err, "记录事件失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"recorded": true, "type": evt.RecordType}, "ok")
}

// @Summary      邮件打开追踪服务未初始化
// @Tags      email-open-tracker
// @Router    /api/email/track/webhook/sendcloud [post]
// SendCloudWebhook POST /api/email/track/webhook/sendcloud
func (c *EmailOpenTrackerController) SendCloudWebhook(ctx *gin.Context) {
	if !guardWebhookSharedSecret(ctx) {
		return
	}
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "邮件打开追踪服务未初始化")
		return
	}
	var evt emailsvc.SendCloudOpenEvent
	if err := ctx.ShouldBindJSON(&evt); err != nil {
		response.Error(ctx, http.StatusBadRequest, "参数错误："+err.Error())
		return
	}
	requestCtx, err := publicWebhookTenantCtx(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "租户标识无效："+err.Error())
		return
	}
	if err := c.svc.RecordSendCloudEvent(requestCtx, &evt); err != nil {
		response.ErrorFromDB(ctx, err, "记录事件失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"recorded": true, "event": evt.Event}, "ok")
}

// @Summary      邮件打开追踪服务未初始化
// @Tags      email-open-tracker
// @Router    /api/email/track/open-metrics [get]
// GetOpenMetrics GET /api/email/track/open-metrics?job_id=xxx&total_sent=100
func (c *EmailOpenTrackerController) GetOpenMetrics(ctx *gin.Context) {
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "邮件打开追踪服务未初始化")
		return
	}
	jobID := ctx.Query("job_id")
	if jobID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 job_id 参数")
		return
	}
	totalSent, _ := strconv.ParseInt(ctx.DefaultQuery("total_sent", "0"), 10, 64)
	m, err := c.svc.GetOpenRateMetrics(ctx.Request.Context(), jobID, totalSent)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询打开率失败，请稍后重试")
		return
	}
	response.Success(ctx, m, "ok")
}

// RegisterRoutes 注册路由
//
// 公开路由：webhook（SMTP 推送，无 JWT）；打开像素由 EmailTrackingController
// 在 /api/email/track/open/:token 统一提供，本控制器不再重复注册 pixel 路由。
// 鉴权路由：打开率指标（后台管理）
func (c *EmailOpenTrackerController) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup) {
	if public != nil {
		public.POST("/email/track/webhook/postmark", c.PostmarkWebhook)
		public.POST("/email/track/webhook/sendcloud", c.SendCloudWebhook)
	}
	if authed != nil {
		authed.GET("/email/track/open-metrics", c.GetOpenMetrics)
	}
}

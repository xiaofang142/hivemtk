package controller

import (
	"encoding/csv"
	"net/http"
	"strconv"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	smssvc "hivemtk-user/internal/service/sms"

	"github.com/gin-gonic/gin"
)

// SmsUnsubscribeController 短信退订控制器
//
// 路由：
//   - POST /api/sms/webhook/inbound          上行短信 webhook（运营商推送用户回复）
//   - GET  /api/sms/unsubscribe/list         分页查询退订名单
//   - POST /api/sms/unsubscribe/manual-add   手动添加退订号码
//   - DELETE /api/sms/unsubscribe/:phone     删除退订号码（重新订阅）
//   - GET  /api/sms/unsubscribe/export       导出退订名单（CSV）
type SmsUnsubscribeController struct {
	svc *smssvc.SmsUnsubscribeService
}

// NewSmsUnsubscribeController 创建短信退订控制器
func NewSmsUnsubscribeController(svc *smssvc.SmsUnsubscribeService) *SmsUnsubscribeController {
	return &SmsUnsubscribeController{svc: svc}
}

// InboundSmsWebhookRequest 上行短信 webhook 请求体
//
// 兼容主流运营商 webhook 格式（阿里云/腾讯云/华为云）
type InboundSmsWebhookRequest struct {
	Phone      string `json:"phone" binding:"required"`
	Content    string `json:"content" binding:"required"`
	MessageID  string `json:"messageId"`
	SignName   string `json:"signName"`
	SendTime   string `json:"sendTime"`
	DestCode   string `json:"destCode"`
	SequenceId string `json:"sequenceId"`
}

// @Summary      上行短信已接收，未命中退订关键词
// @Tags      sms-unsubscribe
// @Router    /api/sms/webhook/inbound [post]
// InboundSmsWebhook POST /api/sms/webhook/inbound
//
// 处理运营商推送的上行短信（用户回复）
// 自动识别退订关键词并加入退订名单
func (c *SmsUnsubscribeController) InboundSmsWebhook(ctx *gin.Context) {
	// F-S032-02：公开上行短信入口必须有可验证的密钥，且租户归属要落在签名
	// 覆盖范围内。旧实现「EMAIL_WEBHOOK_SECRET 未配置就匿名放行 + 租户取
	// 调用方的 tenant_code」等于让任何人替任意租户写退订名单。
	authMode, ok := guardInboundSMSWebhook(ctx)
	if !ok {
		return
	}
	if c.svc == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "短信退订服务未初始化")
		return
	}

	var req InboundSmsWebhookRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "参数错误："+err.Error())
		return
	}
	// 上行短信只有手机号，无法反查唯一租户（同一号码可属于多个租户）：
	// on 模式必须由 webhook 地址上的 tenant_code 显式声明归属，缺失即拒绝。
	// 已签名模式下该短码同时是签名串的一部分，改了短码签名即失效；
	// 旧共享口令模式不消费调用方的任何租户线索，一律绑定默认租户。
	tenantCode := ""
	if authMode == smsInboundAuthSigned {
		tenantCode = smsWebhookTenantHint(ctx)
		if tenant.IsMultiTenant() && tenantCode == "" {
			response.Error(ctx, http.StatusBadRequest, "多租户模式下必须显式提供 tenant_code")
			return
		}
	}
	requestCtx, err := resolvePublicTenantCtx(ctx, tenantCode)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无法确定租户："+err.Error())
		return
	}

	matched, err := c.svc.ProcessUnsubscribeReply(requestCtx, req.Phone, req.Content, req.MessageID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "处理上行短信失败，请稍后重试")
		return
	}

	if matched == "" {
		response.Success(ctx, gin.H{
			"phone":        req.Phone,
			"content":      req.Content,
			"unsubscribed": false,
			"keyword":      "",
		}, "上行短信已接收，未命中退订关键词")
		return
	}

	response.Success(ctx, gin.H{
		"phone":        req.Phone,
		"content":      req.Content,
		"unsubscribed": true,
		"keyword":      matched,
	}, "已识别退订关键词并加入退订名单")
}

// SmsManualAddRequest 手动添加退订号码请求体
type SmsManualAddRequest struct {
	Phone  string `json:"phone" binding:"required"`
	Reason string `json:"reason"`
}

// @Summary POST /api/sms/unsubscribe/manual-add
// @Tags      sms-unsubscribe
// @Router    /api/sms/unsubscribe/manual-add [post]
// ManualAdd POST /api/sms/unsubscribe/manual-add
//
// 后台手动添加退订号码（合规要求：用户电话/邮件申请退订时使用）
func (c *SmsUnsubscribeController) ManualAdd(ctx *gin.Context) {
	var req SmsManualAddRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "参数错误："+err.Error())
		return
	}

	if err := c.svc.UnsubscribePhone(ctx.Request.Context(), req.Phone, req.Reason, "", "manual"); err != nil {
		response.ErrorFromDB(ctx, err, "添加退订号码失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{"phone": req.Phone, "status": "unsubscribed"}, "添加成功")
}

// @Summary      删除短信退订号码（重新订阅时用）
// @Tags      sms-unsubscribe
// @Router    /api/sms/unsubscribe/{phone} [delete]
// DeleteByPhone DELETE /api/sms/unsubscribe/:phone
//
// 删除退订号码（用户重新订阅时使用）
func (c *SmsUnsubscribeController) DeleteByPhone(ctx *gin.Context) {
	phone := ctx.Param("phone")
	if phone == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 phone 参数")
		return
	}

	if err := c.svc.ResubscribePhone(ctx.Request.Context(), phone); err != nil {
		response.ErrorFromDB(ctx, err, "删除退订号码失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{"phone": phone, "status": "resubscribed"}, "删除成功")
}

// @Summary GET /api/sms/unsubscribe/list
// @Tags      sms-unsubscribe
// @Router    /api/sms/unsubscribe/list [get]
// ListUnsubscribes GET /api/sms/unsubscribe/list
func (c *SmsUnsubscribeController) ListUnsubscribes(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	keyword := ctx.Query("keyword")

	records, total, err := c.svc.ListUnsubscribes(ctx.Request.Context(), page, limit, keyword)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询退订名单失败，请稍后重试")
		return
	}

	response.SuccessWithPage(ctx, records, int64(page), int64(limit), total)
}

// @Summary GET /api/sms/unsubscribe/export
// @Tags      sms-unsubscribe
// @Router    /api/sms/unsubscribe/export [get]
// ExportUnsubscribes GET /api/sms/unsubscribe/export
//
// 导出退订名单 CSV
func (c *SmsUnsubscribeController) ExportUnsubscribes(ctx *gin.Context) {
	records, err := c.svc.ListAllUnsubscribes(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "导出退订名单失败，请稍后重试")
		return
	}

	ctx.Header("Content-Type", "text/csv; charset=utf-8")
	ctx.Header("Content-Disposition", "attachment; filename=sms_unsubscribes.csv")

	_, _ = ctx.Writer.Write([]byte{0xEF, 0xBB, 0xBF})

	w := csv.NewWriter(ctx.Writer)
	_ = w.Write([]string{"phone", "reason", "unsubscribed_at", "source_message_id", "keyword_matched"})
	for _, r := range records {
		_ = w.Write([]string{
			sanitizeCSVField(r.Phone),
			sanitizeCSVField(r.Reason),
			sanitizeCSVField(r.UnsubscribedAt.Format("2006-01-02 15:04:05")),
			sanitizeCSVField(r.SourceMessageID),
			sanitizeCSVField(r.KeywordMatched),
		})
	}
	w.Flush()
}

// sanitizeCSVField 中和电子表格公式注入（F-S032-03）。
//
// encoding/csv 只负责引号/分隔符转义，不会阻止以 = + - @ 制表符或回车开头的
// 单元格被 Excel/WPS 当公式执行。Phone 来自匿名上行 webhook、Reason 来自
// 手动添加请求体，导出前必须加单引号前缀让表格软件按文本处理。
func sanitizeCSVField(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	default:
		return v
	}
}

// RegisterRoutes 注册路由
//
// 公开路由：上行短信 webhook（运营商推送，无 JWT，建议运维层加 IP 白名单 / 签名校验）
// 鉴权路由：名单管理 / 导出（后台管理）
func (c *SmsUnsubscribeController) RegisterRoutes(public *gin.RouterGroup, authed *gin.RouterGroup) {
	if public != nil {
		public.POST("/sms/webhook/inbound", c.InboundSmsWebhook)
	}
	if authed != nil {
		authed.GET("/sms/unsubscribe/list", c.ListUnsubscribes)
		authed.POST("/sms/unsubscribe/manual-add", c.ManualAdd)
		authed.DELETE("/sms/unsubscribe/:phone", c.DeleteByPhone)
		authed.GET("/sms/unsubscribe/export", c.ExportUnsubscribes)
	}
}

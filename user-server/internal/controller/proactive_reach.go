package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// reachFail 区分「外发门/冷却/配额/合规拒绝」与未知故障：
// 前者是调用方需要读到原因的业务拒绝，必须用 4xx（403/429）+ 业务码表达；
// 后者按 ErrorFromDB 统一掩码并落服务端日志。
//
// 为什么不能沿用 500：冷却/配额/未授权/合规拒绝都是预期业务结果，调用方应
// 停止重试或补授权，而 500 会让前端/自动化重试一条不可重试的外发（短信/邮件
// 按条计费），同时把业务拒绝污染进错误率告警，真正的服务故障反而被淹没。
func reachFail(ctx *gin.Context, err error, fallbackMsg string) {
	switch {
	case errors.Is(err, service.ErrReachApprovalDenied),
		errors.Is(err, service.ErrSendPermissionDenied),
		errors.Is(err, service.ErrSendComplianceDenied),
		errors.Is(err, service.ErrReachComplianceDenied),
		errors.Is(err, service.ErrDoNotContact):
		response.Error(ctx, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrReachCooldown),
		errors.Is(err, service.ErrReachRateLimited),
		errors.Is(err, service.ErrSendQuotaDenied):
		response.Error(ctx, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrNoChannelIdentity),
		errors.Is(err, service.ErrNoActiveAccount):
		response.Error(ctx, http.StatusBadRequest, err.Error())
	default:
		response.ErrorFromDB(ctx, err, fallbackMsg)
	}
}

// quickSendChannels QuickSend 允许显式指定的渠道集合，与
// service.ProactiveReachService.pickChannel 的分派分支同集。
var quickSendChannels = map[string]bool{
	"sms": true, "email": true, "telegram": true, "whatsapp": true,
	"wecom": true, "wechat": true, "feishu": true, "dingtalk": true,
	"douyin": true, "tiktok": true, "kuaishou": true, "xiaohongshu": true,
	"xianyu": true, "jd": true, "bilibili": true, "weibo": true,
	"personal_wx": true, "pdd": true,
}

// ProactiveReachController 主动触达控制器（按 OneID 智能选渠道）
type ProactiveReachController struct {
	svc *service.ProactiveReachService
}

// NewProactiveReachController 创建主动触达控制器
func NewProactiveReachController(svc *service.ProactiveReachService) *ProactiveReachController {
	return &ProactiveReachController{svc: svc}
}

// @Summary 主动发送消息
// @Tags      proactive-reach
// @Router    /api/reach/proactive/send [post]
// ProactiveSend 主动发送消息
// POST /api/reach/proactive/send
func (c *ProactiveReachController) ProactiveSend(ctx *gin.Context) {
	var req service.ProactiveReachRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	resp, err := c.svc.ReachByCustomer(ctx.Request.Context(), &req)
	if err != nil {
		reachFail(ctx, err, "发送失败，请稍后重试")
		return
	}

	response.Success(ctx, resp, "触达成功")
}

// @Summary      主动触达快速发送（指定渠道+接收方）
// @Tags      proactive-reach
// @Router    /api/reach/proactive/quick [post]
// QuickSend 快速发送（指定渠道 + 接收方）
// POST /api/reach/proactive/quick
func (c *ProactiveReachController) QuickSend(ctx *gin.Context) {
	var req struct {
		Channel   string `json:"channel" binding:"required"`
		AccountID string `json:"account_id,omitempty"`
		Phone     string `json:"phone,omitempty"`
		Email     string `json:"email,omitempty"`
		UserID    string `json:"user_id,omitempty"`
		Content   string `json:"content" binding:"required"`
		Subject   string `json:"subject,omitempty"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	// 契约是「指定渠道 + 接收方」：channel 必须真的决定选路，否则请求
	// channel=email 却走短信（或反之）会变成"发送成功但发错渠道"。
	channel := strings.ToLower(strings.TrimSpace(req.Channel))
	if !quickSendChannels[channel] {
		response.Error(ctx, http.StatusBadRequest, fmt.Sprintf("不支持的渠道: %s", req.Channel))
		return
	}
	// 直发手机号/邮箱的两个分支在 service 内固定走 sms/email，无法被
	// PreferredChannels 覆盖；显式指出冲突比静默换渠道好。
	if req.Phone != "" && channel != "sms" {
		response.Error(ctx, http.StatusBadRequest, fmt.Sprintf("渠道 %s 不能发送到手机号；phone 仅支持 channel=sms", channel))
		return
	}
	if req.Email != "" && channel != "email" {
		response.Error(ctx, http.StatusBadRequest, fmt.Sprintf("渠道 %s 不能发送到邮箱；email 仅支持 channel=email", channel))
		return
	}
	if req.Phone == "" && req.Email == "" && strings.TrimSpace(req.UserID) == "" && strings.TrimSpace(req.AccountID) == "" {
		response.Error(ctx, http.StatusBadRequest, "接收方不能为空：请提供 phone/email/user_id")
		return
	}

	v2req := &service.ProactiveReachRequest{
		Phone:             req.Phone,
		Email:             req.Email,
		Content:           req.Content,
		Subject:           req.Subject,
		AccountID:         req.AccountID,
		PreferredChannels: []string{channel},
	}

	if req.UserID != "" {
		v2req.OneID = req.UserID
	}

	resp, err := c.svc.ReachByCustomer(ctx.Request.Context(), v2req)
	if err != nil {
		reachFail(ctx, err, "发送失败，请稍后重试")
		return
	}

	response.Success(ctx, resp, "发送成功")
}

// @Summary 从客户 ID 发起触达（v2 智能选渠道）
// @Tags      proactive-reach
// @Router    /api/reach/proactive/customer/{customer_id} [post]
// ProactiveSendFromCustomer 从客户 ID 发起触达（v2 智能选渠道）
// POST /api/reach/proactive/customer/:customer_id
func (c *ProactiveReachController) ProactiveSendFromCustomer(ctx *gin.Context) {
	customerID := ctx.Param("customer_id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "customer_id 不能为空")
		return
	}

	var body struct {
		Content           string   `json:"content" binding:"required"`
		Subject           string   `json:"subject,omitempty"`
		PreferredChannels []string `json:"preferred_channels,omitempty"`
		DryRun            bool     `json:"dry_run,omitempty"`
	}
	if err := ctx.ShouldBindJSON(&body); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	req := &service.ProactiveReachRequest{
		CustomerID:        customerID,
		Content:           body.Content,
		Subject:           body.Subject,
		PreferredChannels: body.PreferredChannels,
		DryRun:            body.DryRun,
	}
	resp, err := c.svc.ReachByCustomer(ctx.Request.Context(), req)
	if err != nil {
		reachFail(ctx, err, "触达失败，请稍后重试")
		return
	}
	response.Success(ctx, resp, "触达成功")
}

// @Summary      列出客户的可用触达渠道（按 OneID 完整身份）
// @Tags      proactive-reach
// @Router    /api/reach/proactive/customer/{customer_id}/channels [get]
// ListChannels 列出客户的可用渠道（v2 - 按 OneID 完整身份）
// GET /api/reach/proactive/customer/:customer_id/channels
func (c *ProactiveReachController) ListChannels(ctx *gin.Context) {
	customerID := ctx.Param("customer_id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "customer_id 不能为空")
		return
	}

	cust, err := c.svc.LoadCustomer(ctx.Request.Context(), customerID, "")
	if err != nil || cust == nil {
		response.Error(ctx, http.StatusNotFound, "客户不存在")
		return
	}

	// 预览口径必须与外发闸门同源：外发认「反规范化列 + customer_channels 绑定表」的并集
	// （见 service.CustomerIdentity），这里若只认反规范化列，就会对同一个客户给出
	// 「可用渠道=空、外发却说该渠道不可用」这种自相矛盾的画面。
	avail, err := c.svc.ListChannelAvailability(ctx.Request.Context(), cust)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, "查询渠道身份失败")
		return
	}
	channels := make([]map[string]any, 0, len(avail))
	for _, a := range avail {
		channels = append(channels, map[string]any{
			"channel":      a.Channel,
			"identity":     a.Identity,
			"has_identity": a.Identity != "",
		})
	}
	response.Success(ctx, gin.H{
		"customer_id": customerID,
		"one_id":      cust.UnifiedID,
		"name":        cust.Name,
		"channels":    channels,
		"total":       len(channels),
	}, "查询成功")
}

// @Summary 验证触达条件（兼容性保留）
// @Tags      proactive-reach
// @Router    /api/reach/proactive/validate [post]
// ValidateReach 验证触达条件（兼容性保留）
// POST /api/reach/proactive/validate
func (c *ProactiveReachController) ValidateReach(ctx *gin.Context) {
	var req service.ProactiveReachRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}
	req.DryRun = true
	resp, err := c.svc.ReachByCustomer(ctx.Request.Context(), &req)
	if err != nil {
		reachFail(ctx, err, "验证失败，请稍后重试")
		return
	}
	response.Success(ctx, resp, "验证完成")
}

// @Summary 批量触达（兼容性保留）
// @Tags      proactive-reach
// @Router    /api/reach/proactive/batch [post]
// BatchProactiveSend 批量触达（兼容性保留）
// POST /api/reach/proactive/batch
func (c *ProactiveReachController) BatchProactiveSend(ctx *gin.Context) {
	var req struct {
		Targets  []service.ProactiveReachRequest `json:"targets" binding:"required"`
		Template string                          `json:"template,omitempty"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	results := make([]map[string]any, 0, len(req.Targets))
	successCount := 0
	failCount := 0

	for i, target := range req.Targets {
		if req.Template != "" && target.Content == "" {
			target.Content = req.Template
		}
		resp, err := c.svc.ReachByCustomer(ctx.Request.Context(), &target)
		result := map[string]any{"index": i}
		if err != nil {
			result["status"] = "failed"
			result["error"] = err.Error()
			failCount++
		} else {
			result["status"] = "success"
			result["data"] = resp
			successCount++
		}
		results = append(results, result)
	}

	response.Success(ctx, gin.H{
		"total":         len(req.Targets),
		"success_count": successCount,
		"fail_count":    failCount,
		"results":       results,
	}, "批量触达完成")
}

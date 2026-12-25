package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type AdapterAccountController struct {
	svc service.AdapterAccountService
}

func NewAdapterAccountController(svc service.AdapterAccountService) *AdapterAccountController {
	if svc == nil {
		svc = service.NewAdapterAccountService()
	}
	return &AdapterAccountController{svc: svc}
}

func (c *AdapterAccountController) RegisterRoutes(router *gin.RouterGroup) {
	g := router.Group("/adapter-accounts")
	{
		g.GET("", c.List)
		g.POST("", c.Create)
		g.GET("/:group_code/:id", c.Get)
		g.PUT("/:group_code/:id", c.Update)
		g.DELETE("/:group_code/:id", c.Delete)
		g.PUT("/:group_code/:id/status", c.SetStatus)
		g.GET("/:group_code/:id/status", c.Status)
		g.POST("/:group_code/:id/test-send", c.TestSend)
		g.POST("/:group_code/:id/refresh-token", c.RefreshToken)
		g.POST("/:group_code/:id/register-webhook", c.RegisterWebhook)
	}
}

func respondAdapterAccountError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrAdapterAccountInvalid):
		response.Error(ctx, http.StatusBadRequest, "平台应用配置无效，请检查必填项与字段格式")
	case errors.Is(err, service.ErrAdapterAccountUnsupportedGroup):
		response.Error(ctx, http.StatusBadRequest, "不支持的平台应用分组")
	case errors.Is(err, service.ErrAdapterAccountUnsupportedAction):
		response.Error(ctx, http.StatusBadRequest, "该平台应用分组不支持此操作")
	case errors.Is(err, service.ErrAdapterAccountNotFound):
		response.Error(ctx, http.StatusNotFound, "平台应用账号不存在")
	case errors.Is(err, service.ErrAdapterAccountConflict):
		response.Error(ctx, http.StatusConflict, "该平台应用账号已配置")
	case errors.Is(err, service.ErrAdapterAccountVerification):
		response.Error(ctx, http.StatusBadRequest, "无法验证平台应用账号，请核对凭据")
	case errors.Is(err, service.ErrAdapterAccountForbidden):
		response.Error(ctx, http.StatusForbidden, "当前租户无法使用该平台应用分组")
	case errors.Is(err, service.ErrAdapterAccountActionFailed):
		response.Error(ctx, http.StatusBadRequest, "平台应用操作失败，请检查平台配置后重试")
	default:
		if service.AsChannelError(err) != nil {
			response.ErrorWithCode(ctx, utils.ErrorCodeUpstreamFailure, http.StatusBadGateway, "上游平台请求失败，请检查平台应用凭据与配置")
			return
		}
		response.ErrorFromDB(ctx, err, fallback)
	}
}

func adapterAccountPathParams(ctx *gin.Context) (string, uint, bool) {
	groupCode := strings.TrimSpace(ctx.Param("group_code"))
	if groupCode == "" {
		response.Error(ctx, http.StatusBadRequest, "无效的平台应用分组")
		return "", 0, false
	}
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return "", 0, false
	}
	return groupCode, uint(id), true
}

func adapterAccountPageQuery(ctx *gin.Context) (int, int) {
	page := 1
	pageSize := 50
	if value, err := strconv.Atoi(ctx.Query("page")); err == nil && value > 0 {
		page = value
	}
	if value, err := strconv.Atoi(ctx.Query("page_size")); err == nil && value > 0 {
		pageSize = value
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}

// @Summary 平台应用账号列表
// @Tags adapter-account
// @Router /api/adapter-accounts [get]
func (c *AdapterAccountController) List(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	page, pageSize := adapterAccountPageQuery(ctx)
	query := service.AdapterAccountListQuery{
		GroupCode: ctx.Query("group_code"),
		Keyword:   ctx.Query("keyword"),
		Page:      page,
		PageSize:  pageSize,
	}
	if raw := strings.TrimSpace(ctx.Query("status")); raw != "" {
		if status, err := strconv.Atoi(raw); err == nil {
			query.Status = &status
		} else {
			response.Error(ctx, http.StatusBadRequest, "无效的状态筛选")
			return
		}
	}
	rows, total, err := c.svc.List(ctx.Request.Context(), tid, query)
	if err != nil {
		respondAdapterAccountError(ctx, err, "查询平台应用账号失败")
		return
	}
	response.SuccessWithPage(ctx, rows, int64(page), int64(pageSize), total)
}

// @Summary 创建平台应用账号
// @Tags adapter-account
// @Router /api/adapter-accounts [post]
func (c *AdapterAccountController) Create(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var req service.AdapterAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.svc.Create(ctx.Request.Context(), tid, currentStaffUserID(ctx), req.GroupCode, req)
	if err != nil {
		respondAdapterAccountError(ctx, err, "创建平台应用账号失败")
		return
	}
	response.Success(ctx, row, "创建成功")
}

// @Summary 平台应用账号详情
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id} [get]
func (c *AdapterAccountController) Get(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	row, err := c.svc.Get(ctx.Request.Context(), tid, groupCode, id)
	if err != nil {
		respondAdapterAccountError(ctx, err, "查询平台应用账号失败")
		return
	}
	response.Success(ctx, row, "查询成功")
}

// @Summary 更新平台应用账号
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id} [put]
func (c *AdapterAccountController) Update(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	var req service.AdapterAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.svc.Update(ctx.Request.Context(), tid, groupCode, id, req)
	if err != nil {
		respondAdapterAccountError(ctx, err, "更新平台应用账号失败")
		return
	}
	response.Success(ctx, row, "更新成功")
}

// @Summary 删除平台应用账号
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id} [delete]
func (c *AdapterAccountController) Delete(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	if err := c.svc.Delete(ctx.Request.Context(), tid, groupCode, id); err != nil {
		respondAdapterAccountError(ctx, err, "删除平台应用账号失败")
		return
	}
	response.Success(ctx, nil, "删除成功")
}

type adapterAccountStatusRequest struct {
	Status *int `json:"status"`
}

// @Summary 启停平台应用账号
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id}/status [put]
func (c *AdapterAccountController) SetStatus(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	var req adapterAccountStatusRequest
	if err := ctx.ShouldBindJSON(&req); err != nil || req.Status == nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	row, err := c.svc.SetStatus(ctx.Request.Context(), tid, groupCode, id, *req.Status)
	if err != nil {
		respondAdapterAccountError(ctx, err, "更新平台应用状态失败")
		return
	}
	response.Success(ctx, row, "更新成功")
}

// @Summary 查询平台应用账号状态
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id}/status [get]
func (c *AdapterAccountController) Status(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	row, err := c.svc.Get(ctx.Request.Context(), tid, groupCode, id)
	if err != nil {
		respondAdapterAccountError(ctx, err, "查询平台应用账号状态失败")
		return
	}
	response.Success(ctx, row, "查询成功")
}

// @Summary 测试发送平台应用消息
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id}/test-send [post]
func (c *AdapterAccountController) TestSend(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	var input service.AdapterTestSendInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if err := c.svc.TestSend(ctx.Request.Context(), tid, groupCode, id, input); err != nil {
		respondAdapterAccountError(ctx, err, "测试发送失败")
		return
	}
	response.Success(ctx, nil, "发送成功")
}

// @Summary 刷新平台应用令牌
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id}/refresh-token [post]
func (c *AdapterAccountController) RefreshToken(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	row, err := c.svc.RefreshToken(ctx.Request.Context(), tid, groupCode, id)
	if err != nil {
		respondAdapterAccountError(ctx, err, "刷新平台应用令牌失败")
		return
	}
	response.Success(ctx, row, "刷新成功")
}

type adapterRegisterWebhookRequest struct {
	WebhookURL string `json:"webhook_url"`
}

// @Summary 注册 Telegram Webhook
// @Tags adapter-account
// @Router /api/adapter-accounts/{group_code}/{id}/register-webhook [post]
func (c *AdapterAccountController) RegisterWebhook(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groupCode, id, ok := adapterAccountPathParams(ctx)
	if !ok {
		return
	}
	var req adapterRegisterWebhookRequest
	_ = ctx.ShouldBindJSON(&req)
	fallback := ""
	if strings.EqualFold(strings.TrimSpace(groupCode), "telegram") && strings.TrimSpace(req.WebhookURL) == "" {
		fallback = deriveTelegramWebhookURL(ctx, id)
	}
	row, err := c.svc.RegisterWebhook(ctx.Request.Context(), tid, groupCode, id, req.WebhookURL, fallback)
	if err != nil {
		respondAdapterAccountError(ctx, err, "注册 Webhook 失败")
		return
	}
	response.Success(ctx, row, "Webhook 注册成功")
}

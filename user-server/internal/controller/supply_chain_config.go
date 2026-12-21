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

type SupplyChainConfigController struct {
	service service.SupplyChainConfigService
}

func NewSupplyChainConfigController(configService service.SupplyChainConfigService) *SupplyChainConfigController {
	return &SupplyChainConfigController{service: configService}
}

func (controller *SupplyChainConfigController) ListAgents(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	agents, err := controller.service.ListAgents(ctx.Request.Context(), tenantID, utils.GetUID(ctx))
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, agents, "获取成功")
}

func (controller *SupplyChainConfigController) CreateAgent(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request service.SupplyChainAgentCreateRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	agent, err := controller.service.CreateAgent(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, agent, "创建成功")
}

func (controller *SupplyChainConfigController) UpdateAgent(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request service.SupplyChainAgentUpdateRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	agent, err := controller.service.UpdateAgent(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, agent, "更新成功")
}

func (controller *SupplyChainConfigController) DeleteAgent(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	agentID, err := strconv.ParseUint(strings.TrimSpace(ctx.Param("agent_id")), 10, 64)
	if err != nil || agentID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的智能体标识")
		return
	}
	var request service.SupplyChainAgentDeleteRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	request.AgentID = agentID
	if err := controller.service.DeleteAgent(ctx.Request.Context(), utils.GetUID(ctx), request); err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, nil, "删除成功")
}

func (controller *SupplyChainConfigController) ListBindings(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	bindings, err := controller.service.ListBindings(ctx.Request.Context(), tenantID, utils.GetUID(ctx))
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, bindings, "获取成功")
}

func (controller *SupplyChainConfigController) UpdateBinding(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request service.SupplyChainBindingUpdateRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	binding, err := controller.service.UpdateBinding(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, binding, "更新成功")
}

func (controller *SupplyChainConfigController) SaveAccountBinding(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request service.SupplyChainAccountBindingSaveRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	binding, err := controller.service.SaveAccountBinding(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, binding, "保存成功")
}

func (controller *SupplyChainConfigController) PreviewBinding(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	preview, err := controller.service.PreviewBinding(ctx.Request.Context(), tenantID, utils.GetUID(ctx), ctx.Query("channel_account_id"))
	if err != nil {
		respondSupplyChainConfigError(ctx, err)
		return
	}
	response.Success(ctx, preview, "获取成功")
}

func respondSupplyChainConfigError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainConfigAdminForbidden):
		response.Error(ctx, http.StatusForbidden, "无权操作供应链配置")
	case errors.Is(err, service.ErrSupplyChainConfigUnavailable):
		response.Error(ctx, http.StatusUnauthorized, "缺少供应链配置上下文")
	case errors.Is(err, service.ErrSupplyChainConfigInvalid):
		response.Error(ctx, http.StatusBadRequest, "无效的供应链配置")
	case errors.Is(err, service.ErrSupplyChainConfigModelUnavailable):
		response.Error(ctx, http.StatusServiceUnavailable, "供应链模型配置暂不可用")
	case errors.Is(err, service.ErrSupplyChainConfigVersionConflict):
		response.Error(ctx, http.StatusConflict, "供应链配置版本冲突")
	case errors.Is(err, service.ErrSupplyChainConfigNotFound):
		response.Error(ctx, http.StatusNotFound, "供应链配置对象不存在")
	default:
		response.Error(ctx, http.StatusInternalServerError, "供应链配置操作失败")
	}
}

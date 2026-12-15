package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type AgentModelStatusController struct {
	service *service.AgentModelStatusService
}

func NewAgentModelStatusController(statusService *service.AgentModelStatusService) *AgentModelStatusController {
	return &AgentModelStatusController{service: statusService}
}

func (c *AgentModelStatusController) Status(ctx *gin.Context) {
	accountID, err := strconv.ParseUint(ctx.Param("account_id"), 10, 32)
	if err != nil || accountID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}
	agentID, err := strconv.ParseUint(ctx.Query("agent_id"), 10, 32)
	if err != nil || agentID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的智能体 ID")
		return
	}
	status, err := c.service.Status(ctx.Request.Context(), service.AgentModelStatusQuery{
		AccountID: uint(accountID), AgentID: uint(agentID), Module: ctx.Query("module"),
		UserID: getUserIDFromContext(ctx), Role: utils.GetRole(ctx),
	})
	if err != nil {
		if errors.Is(err, service.ErrAgentModelStatusDenied) {
			response.Error(ctx, http.StatusNotFound, "账号或智能体不存在")
			return
		}
		response.Error(ctx, http.StatusServiceUnavailable, "模型诊断暂不可用")
		return
	}
	response.Success(ctx, status, "ok")
}

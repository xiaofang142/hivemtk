package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type AgentQualityPolicyController struct {
	service *service.AgentQualityPolicyService
}

func NewAgentQualityPolicyController(policyService *service.AgentQualityPolicyService) *AgentQualityPolicyController {
	return &AgentQualityPolicyController{service: policyService}
}

func (c *AgentQualityPolicyController) Get(ctx *gin.Context) {
	accountID, ok := parseAgentQualityAccountID(ctx)
	if !ok {
		return
	}
	module := strings.TrimSpace(ctx.Query("module"))
	if !validAgentQualityModule(module) {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	policy, err := c.service.Get(ctx.Request.Context(), getUserIDFromContext(ctx), accountID, module)
	if err != nil {
		writeAgentQualityPolicyError(ctx, err)
		return
	}
	response.Success(ctx, policy, "ok")
}

func (c *AgentQualityPolicyController) Update(ctx *gin.Context) {
	accountID, ok := parseAgentQualityAccountID(ctx)
	if !ok {
		return
	}
	var request service.AgentQualityPolicyChange
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	request.Module = strings.TrimSpace(request.Module)
	if !validAgentQualityModule(request.Module) {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	policy, err := c.service.Update(ctx.Request.Context(), getUserIDFromContext(ctx), accountID, request)
	if err != nil {
		writeAgentQualityPolicyError(ctx, err)
		return
	}
	response.Success(ctx, policy, "ok")
}

func parseAgentQualityAccountID(ctx *gin.Context) (uint, bool) {
	accountID, err := strconv.ParseUint(ctx.Param("account_id"), 10, 32)
	if err != nil || accountID == 0 {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return 0, false
	}
	return uint(accountID), true
}

func validAgentQualityModule(module string) bool {
	return module == "reply" || module == "lead" || module == "profile"
}

func writeAgentQualityPolicyError(ctx *gin.Context, err error) {
	var blocked *service.AgentQualityPolicyBlockedError
	switch {
	case errors.Is(err, service.ErrAgentQualityForbidden):
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
	case errors.Is(err, service.ErrAgentQualityConflict):
		response.Error(ctx, http.StatusConflict, response.ErrBusinessError)
	case errors.As(err, &blocked):
		response.Error(ctx, http.StatusConflict, blocked.UserMessage())
	case errors.Is(err, service.ErrAgentQualityNotReady):
		response.Error(ctx, http.StatusConflict, service.AgentQualityNotReadyMessage)
	case errors.Is(err, service.ErrAgentQualityInvalid):
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
	default:
		response.ErrorFromDB(ctx, err, "获取或更新质量策略失败")
	}
}

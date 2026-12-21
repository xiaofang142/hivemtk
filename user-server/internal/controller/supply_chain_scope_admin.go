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

type SupplyChainScopeAdminController struct {
	service service.SupplyChainScopeAdminService
}

func NewSupplyChainScopeAdminController(scopeService service.SupplyChainScopeAdminService) *SupplyChainScopeAdminController {
	return &SupplyChainScopeAdminController{service: scopeService}
}

func (controller *SupplyChainScopeAdminController) Grant(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request service.SupplyChainScopeGrantRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	grant, err := controller.service.Grant(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainScopeError(ctx, err)
		return
	}
	response.Success(ctx, grant, "授权成功")
}

func (controller *SupplyChainScopeAdminController) Revoke(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request struct {
		Reason  string `json:"reason"`
		Version uint   `json:"version"`
	}
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	grant, err := controller.service.Revoke(ctx.Request.Context(), utils.GetUID(ctx), tenantID, ctx.Param("id"), request.Reason, request.Version)
	if err != nil {
		respondSupplyChainScopeError(ctx, err)
		return
	}
	response.Success(ctx, grant, "撤销成功")
}

func (controller *SupplyChainScopeAdminController) List(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var agentID uint64
	if rawAgentID := strings.TrimSpace(ctx.Query("agent_id")); rawAgentID != "" {
		parsed, err := strconv.ParseUint(rawAgentID, 10, 64)
		if err != nil || parsed == 0 {
			response.Error(ctx, http.StatusBadRequest, "无效的授权参数")
			return
		}
		agentID = parsed
	}
	grants, err := controller.service.List(ctx.Request.Context(), utils.GetUID(ctx), tenantID, agentID)
	if err != nil {
		respondSupplyChainScopeError(ctx, err)
		return
	}
	response.SuccessWithList(ctx, grants, int64(len(grants)))
}

func respondSupplyChainScopeError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainMatchTenantScopeMismatch), errors.Is(err, service.ErrSupplyChainMatchSystemScopeForbidden), errors.Is(err, service.ErrSupplyChainScopeAdminForbidden):
		response.Error(ctx, http.StatusForbidden, "无权操作该租户的匹配范围")
	case errors.Is(err, service.ErrSupplyChainMatchTenantContextMissing), errors.Is(err, service.ErrSupplyChainMatchActorRequired):
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户或租户上下文")
	case errors.Is(err, service.ErrSupplyChainMatchAccountsRequired), errors.Is(err, service.ErrSupplyChainMatchAccountInvalid), errors.Is(err, service.ErrSupplyChainScopeReasonRequired), errors.Is(err, service.ErrSupplyChainScopeGroupRequired), errors.Is(err, service.ErrSupplyChainScopeAgentRequired), errors.Is(err, service.ErrSupplyChainScopeAgentInvalid), errors.Is(err, service.ErrSupplyChainScopeAccountBindingInvalid), errors.Is(err, service.ErrSupplyChainScopeExpiryInvalid), errors.Is(err, service.ErrSupplyChainScopeVersionInvalid):
		response.Error(ctx, http.StatusBadRequest, "无效的授权参数")
	case errors.Is(err, service.ErrSupplyChainScopeNotFound), errors.Is(err, service.ErrSupplyChainScopeAgentNotFound):
		response.Error(ctx, http.StatusNotFound, "授权记录不存在")
	case errors.Is(err, service.ErrSupplyChainScopeVersionConflict):
		response.Error(ctx, http.StatusConflict, "授权版本已变更，请刷新后重试")
	default:
		response.Error(ctx, http.StatusInternalServerError, "授权操作失败")
	}
}

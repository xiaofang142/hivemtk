package controller

import (
	"errors"
	"net/http"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainAccountGroupController struct {
	service service.SupplyChainAccountGroupService
}

func NewSupplyChainAccountGroupController(groupService service.SupplyChainAccountGroupService) *SupplyChainAccountGroupController {
	return &SupplyChainAccountGroupController{service: groupService}
}

func (controller *SupplyChainAccountGroupController) ReplaceMembers(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request service.SupplyChainAccountGroupReplaceRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	group, err := controller.service.Replace(ctx.Request.Context(), utils.GetUID(ctx), request)
	if err != nil {
		respondSupplyChainAccountGroupError(ctx, err)
		return
	}
	response.Success(ctx, group, "通知组成员已更新")
}

func (controller *SupplyChainAccountGroupController) List(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	groups, err := controller.service.List(ctx.Request.Context(), utils.GetUID(ctx), tenantID)
	if err != nil {
		respondSupplyChainAccountGroupError(ctx, err)
		return
	}
	response.Success(ctx, groups, "获取成功")
}

func respondSupplyChainAccountGroupError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainMatchTenantScopeMismatch), errors.Is(err, service.ErrSupplyChainMatchSystemScopeForbidden), errors.Is(err, service.ErrSupplyChainAccountGroupAdminForbidden):
		response.Error(ctx, http.StatusForbidden, "无权管理该租户的通知组")
	case errors.Is(err, service.ErrSupplyChainMatchTenantContextMissing), errors.Is(err, service.ErrSupplyChainMatchActorRequired):
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户或租户上下文")
	case errors.Is(err, service.ErrSupplyChainAccountGroupEmployeeInvalid), errors.Is(err, service.ErrSupplyChainAccountGroupIdentityInvalid), errors.Is(err, service.ErrSupplyChainAccountGroupReasonRequired):
		response.Error(ctx, http.StatusBadRequest, "无效的通知组成员参数")
	case errors.Is(err, service.ErrSupplyChainAccountGroupConflict), errors.Is(err, service.ErrSupplyChainAccountGroupVersionConflict):
		response.Error(ctx, http.StatusConflict, "通知组版本已变更，请刷新后重试")
	case errors.Is(err, service.ErrSupplyChainAccountGroupNotFound):
		response.Error(ctx, http.StatusNotFound, "账号或员工不存在")
	default:
		response.Error(ctx, http.StatusInternalServerError, "通知组成员更新失败")
	}
}

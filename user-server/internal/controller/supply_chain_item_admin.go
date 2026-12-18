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

type SupplyChainItemAdminController struct {
	service service.SupplyChainItemAdminService
}

func NewSupplyChainItemAdminController(itemAdminService service.SupplyChainItemAdminService) *SupplyChainItemAdminController {
	return &SupplyChainItemAdminController{service: itemAdminService}
}

func (controller *SupplyChainItemAdminController) CreateManual(ctx *gin.Context) {
	tenantID, actorUserID, ok := supplyChainItemAdminRequestIdentity(ctx)
	if !ok {
		return
	}
	if controller == nil || controller.service == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链条目操作失败")
		return
	}
	var request service.SupplyChainManualItemRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	item, err := controller.service.CreateManualItem(ctx.Request.Context(), actorUserID, request)
	if err != nil {
		respondSupplyChainItemAdminError(ctx, err)
		return
	}
	response.Success(ctx, item, "创建成功")
}

func (controller *SupplyChainItemAdminController) AppendRevision(ctx *gin.Context) {
	tenantID, actorUserID, ok := supplyChainItemAdminRequestIdentity(ctx)
	if !ok {
		return
	}
	if controller == nil || controller.service == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链条目操作失败")
		return
	}
	var request service.SupplyChainManualItemRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	expectedVersion, err := parseSupplyChainItemExpectedVersion(ctx, request.ExpectedVersion)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的条目版本")
		return
	}
	request.ExpectedVersion = expectedVersion
	if request.ExpectedVersion == 0 {
		response.Error(ctx, http.StatusBadRequest, "缺少条目版本")
		return
	}
	item, err := controller.service.AppendManualItemRevision(ctx.Request.Context(), actorUserID, ctx.Param("item_id"), request)
	if err != nil {
		respondSupplyChainItemAdminError(ctx, err)
		return
	}
	response.Success(ctx, item, "修订成功")
}

func (controller *SupplyChainItemAdminController) TransitionStatus(ctx *gin.Context) {
	tenantID, actorUserID, ok := supplyChainItemAdminRequestIdentity(ctx)
	if !ok {
		return
	}
	if controller == nil || controller.service == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链条目操作失败")
		return
	}
	var request service.SupplyChainItemStatusRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	expectedVersion, err := parseSupplyChainItemExpectedVersion(ctx, request.ExpectedVersion)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的条目版本")
		return
	}
	request.ExpectedVersion = expectedVersion
	if request.ExpectedVersion == 0 {
		response.Error(ctx, http.StatusBadRequest, "缺少条目版本")
		return
	}
	item, err := controller.service.TransitionItemStatus(ctx.Request.Context(), actorUserID, ctx.Param("item_id"), request)
	if err != nil {
		respondSupplyChainItemAdminError(ctx, err)
		return
	}
	response.Success(ctx, item, "状态更新成功")
}

func parseSupplyChainItemExpectedVersion(ctx *gin.Context, bodyVersion uint) (uint, error) {
	headerVersion := uint(0)
	raw := strings.TrimSpace(ctx.GetHeader("If-Match"))
	if raw != "" {
		raw = strings.TrimSpace(strings.TrimPrefix(raw, "W/"))
		raw = strings.Trim(raw, `"`)
		parsed, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
		if err != nil || parsed == 0 {
			return 0, service.ErrSupplyChainItemAdminInvalid
		}
		headerVersion = uint(parsed)
	}
	if headerVersion > 0 && bodyVersion > 0 && headerVersion != bodyVersion {
		return 0, service.ErrSupplyChainItemAdminInvalid
	}
	if bodyVersion > 0 {
		return bodyVersion, nil
	}
	return headerVersion, nil
}

func supplyChainItemAdminRequestIdentity(ctx *gin.Context) (uint, uint, bool) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return 0, 0, false
	}
	actorUserID := utils.GetUID(ctx)
	if actorUserID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户")
		return 0, 0, false
	}
	return tenantID, actorUserID, true
}

func respondSupplyChainItemAdminError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainItemAdminUnauthorized):
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户或租户上下文")
	case errors.Is(err, service.ErrSupplyChainItemAdminForbidden):
		response.Error(ctx, http.StatusForbidden, "无权操作该供应链条目")
	case errors.Is(err, service.ErrSupplyChainItemAdminInvalid):
		response.Error(ctx, http.StatusBadRequest, "无效的供应链条目参数")
	case errors.Is(err, service.ErrSupplyChainItemAdminNotFound):
		response.Error(ctx, http.StatusNotFound, "供应链条目不存在")
	case errors.Is(err, service.ErrSupplyChainItemAdminConflict):
		response.Error(ctx, http.StatusConflict, "供应链条目版本或状态冲突，请刷新后重试")
	default:
		response.Error(ctx, http.StatusInternalServerError, "供应链条目操作失败")
	}
}

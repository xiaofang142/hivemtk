package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainOutboxReconciliationService interface {
	ManuallyResolveUnknown(context.Context, service.SupplyChainOutboxManualResolutionRequest) (*model.SupplyChainOutboxDelivery, *model.SupplyChainOutboxDeliveryHistory, error)
}

type SupplyChainOutboxReconciliationController struct {
	service SupplyChainOutboxReconciliationService
}

func NewSupplyChainOutboxReconciliationController(reconciliationService SupplyChainOutboxReconciliationService) *SupplyChainOutboxReconciliationController {
	return &SupplyChainOutboxReconciliationController{service: reconciliationService}
}

type supplyChainOutboxReconciliationRequest struct {
	NextStatus            string `json:"next_status"`
	Reason                string `json:"reason"`
	VerificationReference string `json:"verification_reference"`
}

type supplyChainOutboxReconciliationResponse struct {
	DeliveryID            uint64 `json:"delivery_id"`
	Status                string `json:"status"`
	Outcome               string `json:"outcome"`
	ActorUserID           uint   `json:"actor_user_id"`
	Reason                string `json:"reason"`
	VerificationReference string `json:"verification_reference"`
}

func (controller *SupplyChainOutboxReconciliationController) Reconcile(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	actorUserID := utils.GetUID(ctx)
	if actorUserID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "缺少供应链核验身份")
		return
	}
	deliveryIDText := strings.TrimSpace(ctx.Param("delivery_id"))
	deliveryID, err := strconv.ParseUint(deliveryIDText, 10, 64)
	if err != nil || deliveryID == 0 || strconv.FormatUint(deliveryID, 10) != deliveryIDText {
		response.Error(ctx, http.StatusBadRequest, "无效的投递记录 ID")
		return
	}
	if controller == nil || controller.service == nil {
		response.Error(ctx, http.StatusServiceUnavailable, "供应链人工核验服务不可用")
		return
	}
	var body supplyChainOutboxReconciliationRequest
	if err := ctx.ShouldBindJSON(&body); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的核验请求")
		return
	}
	delivery, history, err := controller.service.ManuallyResolveUnknown(ctx.Request.Context(), service.SupplyChainOutboxManualResolutionRequest{
		TenantID: tenantID, DeliveryID: deliveryID, ActorUserID: actorUserID,
		NextStatus: body.NextStatus, Reason: body.Reason, VerificationReference: body.VerificationReference,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSupplyChainManualResolutionInvalid):
			response.Error(ctx, http.StatusBadRequest, "核验状态、理由或凭据无效")
		case errors.Is(err, service.ErrSupplyChainManualResolutionForbidden):
			response.Error(ctx, http.StatusForbidden, "仅租户管理员可核验投递结果")
		case errors.Is(err, service.ErrSupplyChainManualResolutionNotFound):
			response.Error(ctx, http.StatusNotFound, "投递记录不可用")
		case errors.Is(err, service.ErrSupplyChainManualResolutionConflict):
			response.Error(ctx, http.StatusConflict, "投递记录状态已变化或已核验")
		case errors.Is(err, service.ErrSupplyChainManualResolutionUnavailable):
			response.Error(ctx, http.StatusServiceUnavailable, "供应链人工核验服务不可用")
		default:
			response.Error(ctx, http.StatusInternalServerError, "供应链投递核验失败")
		}
		return
	}
	if delivery == nil || history == nil {
		response.Error(ctx, http.StatusConflict, "投递记录状态已变化或已核验")
		return
	}
	response.Success(ctx, supplyChainOutboxReconciliationResponse{
		DeliveryID: delivery.ID, Status: delivery.Status, Outcome: history.Outcome,
		ActorUserID: history.ActorUserID, Reason: history.Reason, VerificationReference: history.VerificationReference,
	}, "投递结果已人工核验")
}

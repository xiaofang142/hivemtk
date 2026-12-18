package controller

import (
	"errors"
	"net/http"
	"strings"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainEmployeeActionController struct {
	service service.SupplyChainEmployeeActionService
}

func NewSupplyChainEmployeeActionController(actionService service.SupplyChainEmployeeActionService) *SupplyChainEmployeeActionController {
	return &SupplyChainEmployeeActionController{service: actionService}
}

type supplyChainEmployeeActionRequest struct {
	Action      string `json:"action"`
	CustomerID  string `json:"customer_id"`
	EvidenceID  string `json:"evidence_id"`
	BeforeState string `json:"before_state"`
	AfterState  string `json:"after_state"`
	Reason      string `json:"reason"`
}

func (controller *SupplyChainEmployeeActionController) Record(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request supplyChainEmployeeActionRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	notificationID := strings.TrimSpace(ctx.Param("notification_id"))
	action, err := controller.service.RecordSupplyChainEmployeeAction(ctx.Request.Context(), service.SupplyChainEmployeeActionRequest{
		TenantID: tenantID, NotificationID: notificationID, ActorUserID: utils.GetUID(ctx),
		Action: request.Action, CustomerID: request.CustomerID, EvidenceID: request.EvidenceID,
		BeforeState: request.BeforeState, AfterState: request.AfterState, Reason: request.Reason,
	})
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) {
			status = http.StatusUnauthorized
		} else if errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
			status = http.StatusBadRequest
		}
		response.Error(ctx, status, "员工动作处理失败")
		return
	}
	response.Success(ctx, action, "员工动作已记录")
}

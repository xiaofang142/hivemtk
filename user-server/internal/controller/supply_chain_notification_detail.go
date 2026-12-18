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

type SupplyChainNotificationDetailController struct {
	service service.SupplyChainNotificationDetailService
}

func NewSupplyChainNotificationDetailController(detailService service.SupplyChainNotificationDetailService) *SupplyChainNotificationDetailController {
	return &SupplyChainNotificationDetailController{service: detailService}
}

type supplyChainNotificationDetailResponse struct {
	TenantID    uint                                       `json:"tenant_id"`
	EventID     string                                     `json:"event_id"`
	RecipientID string                                     `json:"recipient_id"`
	Kind        string                                     `json:"kind"`
	Task        string                                     `json:"task,omitempty"`
	Buyer       *supplyChainNotificationDetailSideResponse `json:"buyer,omitempty"`
	Seller      *supplyChainNotificationDetailSideResponse `json:"seller,omitempty"`
}

type supplyChainNotificationDetailSideResponse struct {
	CustomerID    string                                        `json:"customer_id"`
	CustomerName  string                                        `json:"customer_name"`
	Channel       string                                        `json:"channel"`
	AccountID     string                                        `json:"account_id"`
	AccountName   string                                        `json:"account_name"`
	Role          string                                        `json:"role"`
	ItemID        string                                        `json:"item_id"`
	ItemName      string                                        `json:"item_name"`
	Specification string                                        `json:"specification"`
	Price         string                                        `json:"price"`
	TimeLocation  string                                        `json:"time_location,omitempty"`
	Sources       []supplyChainNotificationDetailSourceResponse `json:"sources"`
}

type supplyChainNotificationDetailSourceResponse struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	Excerpt   string `json:"excerpt"`
}

func (controller *SupplyChainNotificationDetailController) Read(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	notificationID := strings.TrimSpace(ctx.Param("notification_id"))
	recipientParam := strings.TrimSpace(ctx.Param("recipient_id"))
	recipientID, err := strconv.ParseUint(recipientParam, 10, 64)
	if notificationID == "" || err != nil || recipientID == 0 || strconv.FormatUint(recipientID, 10) != recipientParam {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if controller == nil || controller.service == nil {
		response.Error(ctx, http.StatusUnauthorized, "缺少供应链通知上下文")
		return
	}
	view, err := controller.service.ReadSupplyChainNotificationDetail(ctx.Request.Context(), service.SupplyChainNotificationDetailRequest{
		TenantID: tenantID, ViewerUserID: utils.GetUID(ctx), NotificationID: notificationID, RecipientID: recipientID,
	})
	if err != nil {
		switch {
		case errors.Is(err, service.ErrSupplyChainNotificationDetailForbidden):
			response.Error(ctx, http.StatusNotFound, "供应链通知不可用")
		case errors.Is(err, service.ErrSupplyChainNotificationDetailUnavailable):
			response.Error(ctx, http.StatusUnauthorized, "缺少供应链通知上下文")
		default:
			response.Error(ctx, http.StatusInternalServerError, "供应链通知读取失败")
		}
		return
	}
	if view == nil {
		response.Error(ctx, http.StatusNotFound, "供应链通知不可用")
		return
	}
	response.Success(ctx, supplyChainNotificationDetailResponseFromView(view), "获取成功")
}

func supplyChainNotificationDetailResponseFromView(view *service.SupplyChainNotificationView) supplyChainNotificationDetailResponse {
	result := supplyChainNotificationDetailResponse{
		TenantID: view.TenantID, EventID: view.EventID, RecipientID: view.RecipientID,
		Kind: view.Kind, Task: view.Task,
	}
	if view.Buyer != nil {
		side := supplyChainNotificationDetailSideResponseFromSummary(view.Buyer)
		result.Buyer = &side
	}
	if view.Seller != nil {
		side := supplyChainNotificationDetailSideResponseFromSummary(view.Seller)
		result.Seller = &side
	}
	return result
}

func supplyChainNotificationDetailSideResponseFromSummary(summary *service.SupplyChainNotificationSideSummary) supplyChainNotificationDetailSideResponse {
	sources := make([]supplyChainNotificationDetailSourceResponse, 0, len(summary.Sources))
	for _, source := range summary.Sources {
		sources = append(sources, supplyChainNotificationDetailSourceResponse{
			SessionID: source.SessionID, MessageID: source.MessageID, Excerpt: source.Excerpt,
		})
	}
	return supplyChainNotificationDetailSideResponse{
		CustomerID: summary.CustomerID, CustomerName: summary.CustomerName, Channel: summary.Channel,
		AccountID: summary.AccountID, AccountName: summary.AccountName, Role: summary.Role,
		ItemID: summary.ItemID, ItemName: summary.ItemName, Specification: summary.Specification,
		Price: summary.Price, TimeLocation: summary.TimeLocation, Sources: sources,
	}
}

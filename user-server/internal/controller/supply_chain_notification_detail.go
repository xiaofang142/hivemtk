package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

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
	TenantID          uint                                            `json:"tenant_id"`
	EventID           string                                          `json:"event_id"`
	RecipientID       string                                          `json:"recipient_id"`
	Kind              string                                          `json:"kind"`
	Task              string                                          `json:"task,omitempty"`
	EventStatus       string                                          `json:"event_status,omitempty"`
	EventViewLevel    string                                          `json:"event_view_level,omitempty"`
	TemplateVersion   uint32                                          `json:"template_version,omitempty"`
	GroupVersion      uint64                                          `json:"group_version,omitempty"`
	PairID            string                                          `json:"pair_id,omitempty"`
	PairStatus        string                                          `json:"pair_status,omitempty"`
	FitClass          string                                          `json:"fit_class,omitempty"`
	QualificationJSON string                                          `json:"qualification_json,omitempty"`
	PriceReason       string                                          `json:"price_reason,omitempty"`
	MatchScopeID      string                                          `json:"match_scope_id,omitempty"`
	MatchScopeVersion uint64                                          `json:"match_scope_version,omitempty"`
	MatchExists       *bool                                           `json:"match_exists,omitempty"`
	MatchCount        *uint64                                         `json:"match_count,omitempty"`
	Buyer             *supplyChainNotificationDetailSideResponse      `json:"buyer,omitempty"`
	Seller            *supplyChainNotificationDetailSideResponse      `json:"seller,omitempty"`
	EmployeeState     string                                          `json:"employee_state,omitempty"`
	NotificationRead  *bool                                           `json:"notification_read,omitempty"`
	EmployeeTimeline  []supplyChainNotificationEmployeeActionResponse `json:"timeline,omitempty"`
}

type supplyChainNotificationEmployeeActionResponse struct {
	ID          string    `json:"id"`
	Action      string    `json:"action"`
	BeforeState string    `json:"before_state"`
	AfterState  string    `json:"after_state"`
	Reason      string    `json:"reason,omitempty"`
	OccurredAt  time.Time `json:"occurred_at"`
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
	ItemStatus    string                                        `json:"item_status"`
	Historical    bool                                          `json:"historical"`
	Sources       []supplyChainNotificationDetailSourceResponse `json:"sources"`
}

type supplyChainNotificationDetailSourceResponse struct {
	EvidenceID      string    `json:"evidence_id,omitempty"`
	AccountID       string    `json:"account_id"`
	SourceType      string    `json:"source_type,omitempty"`
	SessionID       string    `json:"session_id"`
	MessageID       string    `json:"message_id"`
	ExternalEventID string    `json:"external_event_id,omitempty"`
	AuthorID        string    `json:"author_id"`
	AuthorName      string    `json:"author_name,omitempty"`
	OccurredAt      time.Time `json:"occurred_at,omitempty"`
	ContentHash     string    `json:"content_hash,omitempty"`
	SupportedField  string    `json:"supported_field,omitempty"`
	Excerpt         string    `json:"excerpt"`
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
		EventStatus: view.EventStatus, EventViewLevel: view.EventViewLevel,
		TemplateVersion: view.TemplateVersion, GroupVersion: view.GroupVersion,
		PairID: view.PairID, PairStatus: view.PairStatus, FitClass: view.FitClass,
		QualificationJSON: view.QualificationJSON, PriceReason: view.PriceReason,
		MatchScopeID: view.MatchScopeID, MatchScopeVersion: view.MatchScopeVersion,
		MatchExists: view.MatchExists, MatchCount: view.MatchCount,
	}
	if view.Buyer != nil {
		side := supplyChainNotificationDetailSideResponseFromSummary(view.Buyer)
		result.Buyer = &side
	}
	if view.Seller != nil {
		side := supplyChainNotificationDetailSideResponseFromSummary(view.Seller)
		result.Seller = &side
	}
	if view.Kind == service.SupplyChainNotificationFullView {
		result.EmployeeState = view.EmployeeState
		notificationRead := view.NotificationRead
		result.NotificationRead = &notificationRead
		for _, action := range view.EmployeeTimeline {
			result.EmployeeTimeline = append(result.EmployeeTimeline, supplyChainNotificationEmployeeActionResponse{
				ID: action.ID, Action: action.Action, BeforeState: action.BeforeState,
				AfterState: action.AfterState, Reason: action.Reason, OccurredAt: action.OccurredAt,
			})
		}
	}
	return result
}

func supplyChainNotificationDetailSideResponseFromSummary(summary *service.SupplyChainNotificationSideSummary) supplyChainNotificationDetailSideResponse {
	sources := make([]supplyChainNotificationDetailSourceResponse, 0, len(summary.Sources))
	for _, source := range summary.Sources {
		sources = append(sources, supplyChainNotificationDetailSourceResponse{
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID, ExternalEventID: source.ExternalEventID,
			AuthorID: source.AuthorID, AuthorName: source.AuthorName, OccurredAt: source.OccurredAt, ContentHash: source.ContentHash,
			SupportedField: source.SupportedField, Excerpt: source.Excerpt,
		})
	}
	return supplyChainNotificationDetailSideResponse{
		CustomerID: summary.CustomerID, CustomerName: summary.CustomerName, Channel: summary.Channel,
		AccountID: summary.AccountID, AccountName: summary.AccountName, Role: summary.Role,
		ItemID: summary.ItemID, ItemName: summary.ItemName, Specification: summary.Specification,
		Price: summary.Price, TimeLocation: summary.TimeLocation,
		ItemStatus: summary.ItemStatus, Historical: summary.Historical, Sources: sources,
	}
}

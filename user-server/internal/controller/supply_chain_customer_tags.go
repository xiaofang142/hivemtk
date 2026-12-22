package controller

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainCustomerTagsViewRequest struct {
	CustomerID        string
	IncludeHistorical bool
}

type SupplyChainCustomerTagsExecutor interface {
	QuerySupplyChainCustomerTags(context.Context, uint, uint, SupplyChainCustomerTagsViewRequest) (*service.SupplyChainCustomerTags, error)
}

type SupplyChainCustomerTagsController struct {
	executor SupplyChainCustomerTagsExecutor
}

func NewSupplyChainCustomerTagsController(executor SupplyChainCustomerTagsExecutor) *SupplyChainCustomerTagsController {
	return &SupplyChainCustomerTagsController{executor: executor}
}

func (controller *SupplyChainCustomerTagsController) CustomerTags(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	if tenant.IsSystemScope(ctx.Request.Context()) {
		respondSupplyChainQueryError(ctx, service.ErrSupplyChainQueryScopeInvalid)
		return
	}
	userID := utils.GetUID(ctx)
	if userID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户")
		return
	}
	customerID := strings.TrimSpace(ctx.Query("customer_id"))
	if customerID == "" {
		respondSupplyChainQueryError(ctx, service.ErrSupplyChainQueryInputInvalid)
		return
	}
	includeHistorical := false
	if raw := strings.TrimSpace(ctx.Query("include_historical")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			respondSupplyChainQueryError(ctx, service.ErrSupplyChainQueryInputInvalid)
			return
		}
		includeHistorical = parsed
	}
	if controller == nil || controller.executor == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链查询不可用")
		return
	}
	result, err := controller.executor.QuerySupplyChainCustomerTags(ctx.Request.Context(), tenantID, userID, SupplyChainCustomerTagsViewRequest{
		CustomerID: customerID, IncludeHistorical: includeHistorical,
	})
	if err != nil {
		respondSupplyChainQueryError(ctx, err)
		return
	}
	if result == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链查询失败")
		return
	}
	response.Success(ctx, newSupplyChainCustomerTagsResponse(result), "查询成功")
}

type supplyChainCustomerTagsResponse struct {
	CustomerID string                           `json:"customer_id"`
	Items      []supplyChainCustomerTagResponse `json:"items"`
	Total      int                              `json:"total"`
}

type supplyChainCustomerTagResponse struct {
	Tag               string `json:"tag"`
	Category          string `json:"category,omitempty"`
	ItemID            string `json:"item_id"`
	ItemRevision      uint   `json:"item_revision"`
	Role              string `json:"role"`
	EvidenceID        string `json:"evidence_id"`
	SourceType        string `json:"source_type,omitempty"`
	SourceAccountID   string `json:"source_account_id,omitempty"`
	SourceAccountName string `json:"source_account_name,omitempty"`
	SessionID         string `json:"session_id,omitempty"`
	MessageID         string `json:"message_id,omitempty"`
	AuthorID          string `json:"author_id,omitempty"`
	AuthorName        string `json:"author_name,omitempty"`
	SupportedField    string `json:"supported_field,omitempty"`
	OccurredAt        string `json:"occurred_at,omitempty"`
	Excerpt           string `json:"excerpt"`
}

func newSupplyChainCustomerTagsResponse(result *service.SupplyChainCustomerTags) supplyChainCustomerTagsResponse {
	items := make([]supplyChainCustomerTagResponse, 0, len(result.Items))
	for _, item := range result.Items {
		items = append(items, supplyChainCustomerTagResponse{
			Tag: item.Tag, Category: item.Category, ItemID: item.ItemID, ItemRevision: item.ItemRevision,
			Role: item.Role, EvidenceID: item.EvidenceID, SourceType: item.SourceType,
			SourceAccountID: item.SourceAccountID, SourceAccountName: item.SourceAccountName,
			SessionID: item.SessionID, MessageID: item.MessageID,
			AuthorID: item.AuthorID, AuthorName: item.AuthorName,
			SupportedField: item.SupportedField, OccurredAt: item.OccurredAt, Excerpt: item.Excerpt,
		})
	}
	return supplyChainCustomerTagsResponse{CustomerID: result.CustomerID, Items: items, Total: result.Total}
}

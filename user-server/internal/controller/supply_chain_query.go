package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainQueryViewRequest struct {
	Surface           string
	Role              string
	Status            string
	AccountID         string
	CustomerID        string
	ItemID            string
	SessionID         string
	MessageID         string
	IncludeHistorical bool
	Pagination        service.SupplyChainQueryPagination
}

type SupplyChainQueryExecutor interface {
	QuerySupplyChainView(context.Context, uint, uint, SupplyChainQueryViewRequest) (*service.SupplyChainQueryProjection, error)
}

type SupplyChainQueryController struct {
	executor SupplyChainQueryExecutor
}

func NewSupplyChainQueryController(executor SupplyChainQueryExecutor) *SupplyChainQueryController {
	return &SupplyChainQueryController{executor: executor}
}

func (controller *SupplyChainQueryController) Search(ctx *gin.Context) {
	controller.query(ctx, service.SupplyChainQuerySurfaceSearch)
}

func (controller *SupplyChainQueryController) Customer360(ctx *gin.Context) {
	controller.query(ctx, service.SupplyChainQuerySurfaceCustomer360)
}

func (controller *SupplyChainQueryController) Chat(ctx *gin.Context) {
	controller.query(ctx, service.SupplyChainQuerySurfaceChat)
}

func (controller *SupplyChainQueryController) Items(ctx *gin.Context) {
	controller.query(ctx, service.SupplyChainQuerySurfaceSearch)
}

func (controller *SupplyChainQueryController) query(ctx *gin.Context, surface string) {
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
	request, err := parseSupplyChainQueryViewRequest(ctx, surface)
	if err != nil {
		respondSupplyChainQueryError(ctx, err)
		return
	}
	if controller == nil || controller.executor == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链查询不可用")
		return
	}
	projection, err := controller.executor.QuerySupplyChainView(ctx.Request.Context(), tenantID, userID, request)
	if err != nil {
		respondSupplyChainQueryError(ctx, err)
		return
	}
	if projection == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链查询失败")
		return
	}
	response.Success(ctx, newSupplyChainQueryProjectionResponse(projection), "查询成功")
}

func parseSupplyChainQueryViewRequest(ctx *gin.Context, surface string) (SupplyChainQueryViewRequest, error) {
	page, err := parseSupplyChainQueryPageInt(ctx, "page", 1, 0)
	if err != nil {
		return SupplyChainQueryViewRequest{}, err
	}
	pageSize, err := parseSupplyChainQueryPageInt(ctx, "page_size", 20, 100)
	if err != nil {
		return SupplyChainQueryViewRequest{}, err
	}
	buyerPage, err := parseSupplyChainQueryPageInt(ctx, "buyer_page", page, 0)
	if err != nil {
		return SupplyChainQueryViewRequest{}, err
	}
	buyerPageSize, err := parseSupplyChainQueryPageInt(ctx, "buyer_page_size", pageSize, 100)
	if err != nil {
		return SupplyChainQueryViewRequest{}, err
	}
	sellerPage, err := parseSupplyChainQueryPageInt(ctx, "seller_page", page, 0)
	if err != nil {
		return SupplyChainQueryViewRequest{}, err
	}
	sellerPageSize, err := parseSupplyChainQueryPageInt(ctx, "seller_page_size", pageSize, 100)
	if err != nil {
		return SupplyChainQueryViewRequest{}, err
	}
	includeHistorical := false
	if raw := strings.TrimSpace(ctx.Query("include_historical")); raw != "" {
		parsed, parseErr := strconv.ParseBool(raw)
		if parseErr != nil {
			return SupplyChainQueryViewRequest{}, service.ErrSupplyChainQueryInputInvalid
		}
		includeHistorical = parsed
	}
	role := strings.TrimSpace(ctx.Query("role"))
	if role != "" && role != service.SupplyChainQueryRoleBuyer && role != service.SupplyChainQueryRoleSeller {
		return SupplyChainQueryViewRequest{}, service.ErrSupplyChainQueryInputInvalid
	}
	status := strings.TrimSpace(ctx.Query("status"))
	if status != "" && !validSupplyChainQueryViewStatus(status) {
		return SupplyChainQueryViewRequest{}, service.ErrSupplyChainQueryInputInvalid
	}
	sessionID := strings.TrimSpace(ctx.Query("session_id"))
	messageID := strings.TrimSpace(ctx.Query("message_id"))
	if (sessionID == "") != (messageID == "") {
		return SupplyChainQueryViewRequest{}, service.ErrSupplyChainQueryInputInvalid
	}
	return SupplyChainQueryViewRequest{
		Surface: surface, Role: role, Status: status,
		AccountID:  strings.TrimSpace(ctx.Query("account_id")),
		CustomerID: strings.TrimSpace(ctx.Query("customer_id")),
		ItemID:     strings.TrimSpace(ctx.Query("item_id")),
		SessionID:  sessionID, MessageID: messageID,
		IncludeHistorical: includeHistorical,
		Pagination: service.SupplyChainQueryPagination{
			BuyerPage: buyerPage, BuyerPageSize: buyerPageSize,
			SellerPage: sellerPage, SellerPageSize: sellerPageSize,
		},
	}, nil
}

func parseSupplyChainQueryPageInt(ctx *gin.Context, key string, fallback int, maximum int) (int, error) {
	raw := strings.TrimSpace(ctx.Query(key))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value <= 0 || (maximum > 0 && value > maximum) {
		return 0, service.ErrSupplyChainQueryInputInvalid
	}
	return value, nil
}

func validSupplyChainQueryViewStatus(status string) bool {
	switch status {
	case "review_required", "active", "paused", "fulfilled", "withdrawn", "expired", "archived":
		return true
	default:
		return false
	}
}

func respondSupplyChainQueryError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainQueryScopeInvalid), errors.Is(err, service.ErrSupplyChainQueryProofInvalid):
		response.Error(ctx, http.StatusForbidden, "无权查询供应链数据")
	case errors.Is(err, service.ErrSupplyChainQueryInputInvalid):
		response.Error(ctx, http.StatusBadRequest, "无效的供应链查询参数")
	default:
		response.Error(ctx, http.StatusInternalServerError, "供应链查询失败")
	}
}

type supplyChainQueryProjectionResponse struct {
	TenantID   uint                         `json:"tenant_id"`
	Surface    string                       `json:"surface"`
	Status     string                       `json:"status"`
	TaskStatus string                       `json:"task_status"`
	Coverage   string                       `json:"coverage"`
	Truncated  bool                         `json:"truncated"`
	Buyer      supplyChainQueryPageResponse `json:"buyer"`
	Seller     supplyChainQueryPageResponse `json:"seller"`
}

type supplyChainQueryPageResponse struct {
	Role           string                         `json:"role"`
	Page           int                            `json:"page"`
	PageSize       int                            `json:"page_size"`
	TotalItems     int                            `json:"total_items"`
	TotalCustomers int                            `json:"total_customers"`
	HasMore        bool                           `json:"has_more"`
	Items          []supplyChainQueryItemResponse `json:"items"`
}

type supplyChainQueryItemResponse struct {
	ItemID            string                             `json:"item_id"`
	CustomerID        string                             `json:"customer_id"`
	CustomerName      string                             `json:"customer_name"`
	Role              string                             `json:"role"`
	SourceAccountID   string                             `json:"source_account_id"`
	Title             string                             `json:"title"`
	Specification     string                             `json:"specification"`
	Price             string                             `json:"price"`
	SourceRestricted  bool                               `json:"source_restricted"`
	Historical        bool                               `json:"historical"`
	Evidence          []supplyChainQueryEvidenceResponse `json:"evidence"`
	Matches           []supplyChainQueryMatchResponse    `json:"matches"`
	VisibleMatchCount int                                `json:"visible_match_count"`
}

type supplyChainQueryCounterpartResponse struct {
	ItemID           string                             `json:"item_id"`
	CustomerID       string                             `json:"customer_id"`
	CustomerName     string                             `json:"customer_name"`
	Role             string                             `json:"role"`
	SourceAccountID  string                             `json:"source_account_id"`
	Title            string                             `json:"title"`
	Specification    string                             `json:"specification"`
	Price            string                             `json:"price"`
	SourceRestricted bool                               `json:"source_restricted"`
	Evidence         []supplyChainQueryEvidenceResponse `json:"evidence"`
}

type supplyChainQueryMatchResponse struct {
	PairID      string                              `json:"pair_id"`
	Counterpart supplyChainQueryCounterpartResponse `json:"counterpart"`
}

type supplyChainQueryEvidenceResponse struct {
	EvidenceID      string `json:"evidence_id"`
	SourceType      string `json:"source_type,omitempty"`
	SourceAccountID string `json:"source_account_id"`
	SessionID       string `json:"session_id"`
	MessageID       string `json:"message_id"`
	AuthorID        string `json:"author_id"`
	Excerpt         string `json:"excerpt"`
}

func newSupplyChainQueryProjectionResponse(projection *service.SupplyChainQueryProjection) supplyChainQueryProjectionResponse {
	return supplyChainQueryProjectionResponse{
		TenantID: projection.TenantID, Surface: projection.Surface,
		Status: projection.Status, TaskStatus: projection.TaskStatus,
		Coverage: projection.Coverage, Truncated: projection.Truncated,
		Buyer:  newSupplyChainQueryPageResponse(projection.Buyer),
		Seller: newSupplyChainQueryPageResponse(projection.Seller),
	}
}

func newSupplyChainQueryPageResponse(page service.SupplyChainQueryListPage) supplyChainQueryPageResponse {
	items := make([]supplyChainQueryItemResponse, 0, len(page.Items))
	for _, item := range page.Items {
		matches := make([]supplyChainQueryMatchResponse, 0, len(item.Matches))
		for _, match := range item.Matches {
			matches = append(matches, supplyChainQueryMatchResponse{
				PairID:      match.PairID,
				Counterpart: newSupplyChainQueryCounterpartResponse(match.Counterpart),
			})
		}
		items = append(items, supplyChainQueryItemResponse{
			ItemID: item.ItemID, CustomerID: item.CustomerID, CustomerName: item.CustomerName,
			Role: item.Role, SourceAccountID: item.SourceAccountID, Title: item.Title,
			Specification: item.Specification, Price: item.Price,
			SourceRestricted: item.SourceRestricted, Historical: item.Historical,
			Evidence: newSupplyChainQueryEvidenceResponse(item.Evidence), Matches: matches,
			VisibleMatchCount: item.VisibleMatchCount,
		})
	}
	return supplyChainQueryPageResponse{
		Role: page.Role, Page: page.Page, PageSize: page.PageSize,
		TotalItems: page.TotalItems, TotalCustomers: page.TotalCustomers,
		HasMore: page.HasMore, Items: items,
	}
}

func newSupplyChainQueryCounterpartResponse(side service.SupplyChainQueryProjectedSide) supplyChainQueryCounterpartResponse {
	return supplyChainQueryCounterpartResponse{
		ItemID: side.ItemID, CustomerID: side.CustomerID, CustomerName: side.CustomerName,
		Role: side.Role, SourceAccountID: side.SourceAccountID, Title: side.Title,
		Specification: side.Specification, Price: side.Price, SourceRestricted: side.SourceRestricted,
		Evidence: newSupplyChainQueryEvidenceResponse(side.Evidence),
	}
}

func newSupplyChainQueryEvidenceResponse(evidence []service.SupplyChainQueryProjectedEvidence) []supplyChainQueryEvidenceResponse {
	items := make([]supplyChainQueryEvidenceResponse, 0, len(evidence))
	for _, entry := range evidence {
		items = append(items, supplyChainQueryEvidenceResponse{
			EvidenceID: entry.EvidenceID, SourceType: entry.SourceType,
			SourceAccountID: entry.SourceAccountID, SessionID: entry.SessionID,
			MessageID: entry.MessageID, AuthorID: entry.AuthorID, Excerpt: entry.Excerpt,
		})
	}
	return items
}

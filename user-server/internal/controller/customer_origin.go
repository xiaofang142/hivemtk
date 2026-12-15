package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type CustomerOriginController struct {
	service *service.CustomerOriginRepairService
}

func NewCustomerOriginController() *CustomerOriginController {
	return &CustomerOriginController{service: service.NewCustomerOriginRepairService()}
}

func NewCustomerOriginControllerWithService(svc *service.CustomerOriginRepairService) *CustomerOriginController {
	return &CustomerOriginController{service: svc}
}

type customerOriginExecuteRequest struct {
	CustomerID string `json:"customer_id"`
	Cursor     string `json:"cursor"`
	Limit      int    `json:"limit"`
	RequestID  string `json:"request_id"`
}

type customerOriginRollbackRequest struct {
	BatchID string `json:"batch_id"`
	Reason  string `json:"reason"`
}

func customerOriginScope(ctx *gin.Context) (service.CustomerDataScope, bool) {
	if !isAdmin(ctx) {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return service.CustomerDataScope{}, false
	}
	if _, ok := channelTenantID(ctx); !ok {
		return service.CustomerDataScope{}, false
	}
	userID := getUserIDFromContext(ctx)
	if userID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "未找到用户信息")
		return service.CustomerDataScope{}, false
	}
	return service.CustomerDataScope{
		UserID: userID, OperatorName: strings.TrimSpace(ctx.GetString("username")), AllAccounts: true,
	}, true
}

func replyCustomerOriginError(ctx *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrCRMCustomerForbidden):
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
	case errors.Is(err, service.ErrCustomerOriginInvalidQuery):
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
	case errors.Is(err, service.ErrCustomerOriginBatchNotFound):
		response.Error(ctx, http.StatusNotFound, "客户来源修复批次不存在")
	default:
		response.ErrorFromDB(ctx, err, fallback)
	}
}

func (c *CustomerOriginController) Preview(ctx *gin.Context) {
	scope, ok := customerOriginScope(ctx)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "50"))
	report, err := c.service.Preview(ctx.Request.Context(), scope, service.CustomerOriginRepairQuery{
		CustomerID: strings.TrimSpace(ctx.Query("customer_id")),
		Cursor:     strings.TrimSpace(ctx.Query("cursor")),
		Limit:      limit,
	})
	if err != nil {
		replyCustomerOriginError(ctx, err, "预演客户来源修复失败")
		return
	}
	response.Success(ctx, report, "ok")
}

func (c *CustomerOriginController) Execute(ctx *gin.Context) {
	scope, ok := customerOriginScope(ctx)
	if !ok {
		return
	}
	var request customerOriginExecuteRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	report, err := c.service.Execute(ctx.Request.Context(), scope, service.CustomerOriginRepairQuery{
		CustomerID: strings.TrimSpace(request.CustomerID),
		Cursor:     strings.TrimSpace(request.Cursor),
		Limit:      request.Limit,
		RequestID:  strings.TrimSpace(request.RequestID),
	})
	if err != nil {
		replyCustomerOriginError(ctx, err, "执行客户来源修复失败")
		return
	}
	response.Success(ctx, report, "执行成功")
}

func (c *CustomerOriginController) Rollback(ctx *gin.Context) {
	scope, ok := customerOriginScope(ctx)
	if !ok {
		return
	}
	var request customerOriginRollbackRequest
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	report, err := c.service.Rollback(ctx.Request.Context(), scope, strings.TrimSpace(request.BatchID), strings.TrimSpace(request.Reason))
	if err != nil {
		replyCustomerOriginError(ctx, err, "撤销客户来源修复失败")
		return
	}
	response.Success(ctx, report, "撤销成功")
}

func (c *CustomerOriginController) ListBatches(ctx *gin.Context) {
	scope, ok := customerOriginScope(ctx)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	rows, err := c.service.ListBatches(ctx.Request.Context(), scope, limit)
	if err != nil {
		replyCustomerOriginError(ctx, err, "查询客户来源修复批次失败")
		return
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *CustomerOriginController) GetBatch(ctx *gin.Context) {
	scope, ok := customerOriginScope(ctx)
	if !ok {
		return
	}
	detail, err := c.service.GetBatch(ctx.Request.Context(), scope, strings.TrimSpace(ctx.Param("id")))
	if err != nil {
		replyCustomerOriginError(ctx, err, "查询客户来源修复批次详情失败")
		return
	}
	response.Success(ctx, detail, "ok")
}

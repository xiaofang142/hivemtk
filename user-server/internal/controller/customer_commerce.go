package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func customerCommerceScope(ctx *gin.Context, permissions customerRecordPermissionResolver) (service.CustomerDataScope, bool) {
	userID := getUserIDFromContext(ctx)
	if userID == 0 || permissions == nil {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return service.CustomerDataScope{}, false
	}
	scope, err := permissions.Resolve(ctx.Request.Context(), userID)
	if err != nil {
		replyCustomer360Error(ctx, err, response.ErrPermissionDenied)
		return scope, false
	}
	return scope, true
}

func replyCustomerOrders(ctx *gin.Context, permissions customerRecordPermissionResolver, customerID string) {
	if strings.TrimSpace(customerID) == "" {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope, ok := customerCommerceScope(ctx, permissions)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(ctx.Query("page"))
	size, _ := strconv.Atoi(ctx.DefaultQuery("page_size", ctx.DefaultQuery("limit", "20")))
	orders, err := service.CustomerOrders(ctx.Request.Context(), scope, customerID, page, size)
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户订单失败")
		return
	}
	response.Success(ctx, gin.H{
		"list": orders.List, "orders": orders.List, "count": len(orders.List), "total": orders.Total,
		"page": orders.Page, "page_size": orders.PageSize, "pending_count": orders.PendingCount, "reason": orders.Reason,
	}, "ok")
}

func (c *Customer360Controller) GetCustomerOpportunities(ctx *gin.Context) {
	customerID := strings.TrimSpace(ctx.Query("customer_id"))
	unmatched := ctx.Query("unmatched") == "true"
	if (customerID == "") != unmatched {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	scope, ok := customerCommerceScope(ctx, c.permission)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(ctx.Query("page"))
	size, _ := strconv.Atoi(ctx.Query("page_size"))
	rows, err := service.CustomerOpportunities(ctx.Request.Context(), scope, customerID, unmatched, page, size)
	if err != nil {
		replyCustomer360Error(ctx, err, response.ErrBusinessError)
		return
	}
	response.Success(ctx, rows, "ok")
}

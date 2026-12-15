package controller

import (
	"errors"
	"net/http"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type customerTagResponse struct {
	UserID  string   `json:"user_id"`
	AllTags []string `json:"all_tags,omitempty"`
	service.CRMCustomerTags
}

func (c *Customer360Controller) customerTagScope(ctx *gin.Context) (service.CustomerDataScope, bool) {
	uid := getUserIDFromContext(ctx)
	if uid == 0 {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return service.CustomerDataScope{}, false
	}
	permissions := c.permission
	if permissions == nil {
		permissions = service.NewCustomerPermissionService()
	}
	scope, err := permissions.Resolve(ctx.Request.Context(), uid)
	if err != nil {
		replyCustomer360Error(ctx, err, "获取标签权限失败")
		return service.CustomerDataScope{}, false
	}
	scope.UserID, scope.OperatorName = uid, ctx.GetString("username")
	return scope, true
}

func (c *Customer360Controller) changeCustomerTags(ctx *gin.Context, userID, action string, names []string, success string) {
	scope, ok := c.customerTagScope(ctx)
	if !ok {
		return
	}
	view, err := c.customer360Service.ChangeCustomerTags(ctx.Request.Context(), scope, userID, action, strings.TrimSpace(ctx.Query("source")), names)
	if errors.Is(err, service.ErrUserTagInvalid) {
		response.Error(ctx, http.StatusBadRequest, response.ErrInvalidParams)
		return
	}
	if err != nil {
		replyCustomer360Error(ctx, err, "保存标签失败")
		return
	}
	result := customerTagResponse{UserID: userID, AllTags: view.Tags, CRMCustomerTags: view}
	result.Tags = view.ManualTags
	response.Success(ctx, result, success)
}

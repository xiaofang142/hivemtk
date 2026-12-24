package controller

import (
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type BusinessAccountAuthController struct {
	svc *service.BusinessAccountAuthService
}

func NewBusinessAccountAuthController() *BusinessAccountAuthController {
	return &BusinessAccountAuthController{svc: service.NewBusinessAccountAuthService()}
}

func (ctrl *BusinessAccountAuthController) RegisterRoutes(r *gin.RouterGroup) {
	g := r.Group("/business-account-auths")
	{
		g.POST("", ctrl.Upsert)
		g.GET("", ctrl.List)
		g.DELETE("/:id", ctrl.Delete)
	}
}

func recordGrantAction(c *gin.Context, action, resource, resourceID string, success bool, summary string) {
	scope := service.CustomerDataScope{UserID: getUserIDFromContext(c), OperatorName: c.GetString("username"), AllAccounts: true}
	service.RecordCRMAction(c.Request.Context(), scope, action, resource, resourceID, success, summary)
}

func (ctrl *BusinessAccountAuthController) Upsert(c *gin.Context) {
	var req struct {
		ID        int64  `json:"id"`
		UserID    uint   `json:"user_id" binding:"required"`
		GroupCode string `json:"group_code"`
		Channel   string `json:"channel"`
		AccountID string `json:"account_id" binding:"required"`
		Scope     string `json:"scope" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误")
		return
	}
	grantGroup := req.GroupCode
	if grantGroup == "" {
		grantGroup = req.Channel
	}
	grant := model.BusinessAccountAuthorization{ID: req.ID, UserID: req.UserID, GroupCode: grantGroup, AccountID: req.AccountID, Scope: req.Scope}
	ctx := service.WithOperator(c.Request.Context(), service.Operator{UserID: getUserIDFromContext(c), Username: c.GetString("username")})
	err := ctrl.svc.Upsert(ctx, &grant)
	recordGrantAction(c, "upsert", "business_account_authorization", strconv.FormatInt(grant.ID, 10), err == nil, fmt.Sprintf("employee=%d", req.UserID))
	if err != nil {
		accountAuthorizationError(c, err, "保存授权失败")
		return
	}
	response.Success(c, grant, "保存成功")
}

func (ctrl *BusinessAccountAuthController) List(c *gin.Context) {
	var userID uint64
	if raw, provided := c.GetQuery("user_id"); provided {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id == 0 {
			response.Error(c, http.StatusBadRequest, response.ErrInvalidIDFormat)
			return
		}
		userID = id
	}
	if c.Query("include_channel") == "true" {
		matrix, err := ctrl.svc.ListGrants(c.Request.Context(), uint(userID))
		if err != nil {
			accountAuthorizationError(c, err, "获取授权列表失败")
			return
		}
		response.Success(c, matrix, "ok")
		return
	}
	var (
		items []model.BusinessAccountAuthorization
		err   error
	)
	if userID > 0 {
		items, err = ctrl.svc.ListByUser(c.Request.Context(), uint(userID))
	} else {
		items, err = ctrl.svc.ListByTenant(c.Request.Context())
	}
	if err != nil {
		response.ErrorFromDB(c, err, "获取授权列表失败")
		return
	}
	response.SuccessWithList(c, items, int64(len(items)))
}

func (ctrl *BusinessAccountAuthController) Delete(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, "id 无效")
		return
	}
	err = ctrl.svc.Delete(c.Request.Context(), id)
	recordGrantAction(c, "delete", "business_account_authorization", strconv.FormatInt(id, 10), err == nil, "撤销业务账号授权")
	if err != nil {
		response.ErrorFromDB(c, err, "删除授权失败")
		return
	}
	response.Success(c, gin.H{"id": id}, "删除成功")
}

package controller

import (
	"context"
	"errors"
	"net/http"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type SupplyChainNotificationTemplateController struct {
	service service.SupplyChainNotificationTemplateService
}

func NewSupplyChainNotificationTemplateController(templateService service.SupplyChainNotificationTemplateService) *SupplyChainNotificationTemplateController {
	return &SupplyChainNotificationTemplateController{service: templateService}
}

type supplyChainNotificationTemplateCreateBody struct {
	TenantID          uint                                            `json:"tenant_id"`
	TemplateKey       string                                          `json:"template_key"`
	Version           uint32                                          `json:"version"`
	Title             string                                          `json:"title"`
	Body              string                                          `json:"body"`
	Variables         []service.SupplyChainNotificationVariableSchema `json:"variables"`
	SensitivityPolicy string                                          `json:"sensitivity_policy"`
	RenderMode        string                                          `json:"render_mode"`
	Reason            string                                          `json:"reason"`
}

type supplyChainNotificationTemplateActionBody struct {
	TenantID    uint   `json:"tenant_id"`
	TemplateKey string `json:"template_key"`
	Version     uint   `json:"version"`
	Reason      string `json:"reason"`
}

type supplyChainNotificationTemplatePreviewBody struct {
	TenantID       uint                                        `json:"tenant_id"`
	TemplateKey    string                                      `json:"template_key"`
	Version        uint                                        `json:"version"`
	NotificationID string                                      `json:"notification_id"`
	EventID        string                                      `json:"event_id"`
	Fields         []service.SupplyChainNotificationFieldValue `json:"fields"`
}

func (controller *SupplyChainNotificationTemplateController) List(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	revisions, err := controller.service.List(ctx.Request.Context(), tenantID, utils.GetUID(ctx), ctx.Query("template_key"))
	if err != nil {
		respondSupplyChainNotificationTemplateError(ctx, err)
		return
	}
	response.Success(ctx, revisions, "查询成功")
}

func (controller *SupplyChainNotificationTemplateController) Create(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request supplyChainNotificationTemplateCreateBody
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	revision, err := controller.service.Create(ctx.Request.Context(), utils.GetUID(ctx), service.SupplyChainNotificationTemplateCreateRequest{
		TenantID: request.TenantID, TemplateKey: request.TemplateKey, Version: request.Version,
		Title: request.Title, Body: request.Body, Variables: request.Variables,
		SensitivityPolicy: request.SensitivityPolicy, RenderMode: request.RenderMode, Reason: request.Reason,
	})
	if err != nil {
		respondSupplyChainNotificationTemplateError(ctx, err)
		return
	}
	response.Success(ctx, revision, "创建成功")
}

func (controller *SupplyChainNotificationTemplateController) Publish(ctx *gin.Context) {
	controller.handleAction(ctx, controller.service.Publish)
}

func (controller *SupplyChainNotificationTemplateController) Rollback(ctx *gin.Context) {
	controller.handleAction(ctx, controller.service.Rollback)
}

func (controller *SupplyChainNotificationTemplateController) handleAction(ctx *gin.Context, action func(context.Context, uint, uint, string, uint, string) (*model.SupplyChainNotificationTemplateRelease, error)) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request supplyChainNotificationTemplateActionBody
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	release, err := action(ctx.Request.Context(), request.TenantID, utils.GetUID(ctx), request.TemplateKey, request.Version, request.Reason)
	if err != nil {
		respondSupplyChainNotificationTemplateError(ctx, err)
		return
	}
	response.Success(ctx, release, "操作成功")
}

func (controller *SupplyChainNotificationTemplateController) Disable(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request supplyChainNotificationTemplateActionBody
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	release, err := controller.service.Disable(ctx.Request.Context(), request.TenantID, utils.GetUID(ctx), request.TemplateKey, request.Reason)
	if err != nil {
		respondSupplyChainNotificationTemplateError(ctx, err)
		return
	}
	response.Success(ctx, release, "操作成功")
}

func (controller *SupplyChainNotificationTemplateController) Preview(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	var request supplyChainNotificationTemplatePreviewBody
	if err := ctx.ShouldBindJSON(&request); err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
		return
	}
	if request.TenantID == 0 {
		request.TenantID = tenantID
	}
	rendered, err := controller.service.Preview(ctx.Request.Context(), request.TenantID, utils.GetUID(ctx), request.TemplateKey, request.Version,
		service.SupplyChainNotificationSafeViewModel{TenantID: request.TenantID, NotificationID: request.NotificationID, EventID: request.EventID, Fields: request.Fields})
	if err != nil {
		respondSupplyChainNotificationTemplateError(ctx, err)
		return
	}
	response.Success(ctx, rendered, "渲染成功")
}

func respondSupplyChainNotificationTemplateError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainNotificationTemplateUnauthorized):
		response.Error(ctx, http.StatusUnauthorized, "未授权")
	case errors.Is(err, service.ErrSupplyChainNotificationTemplateForbidden):
		response.Error(ctx, http.StatusForbidden, "无权限")
	case errors.Is(err, service.ErrSupplyChainNotificationTemplateInvalidRequest),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateStorageInvalid),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateInvalidSchema),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateInvalidVersion),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateInvalidSnapshot),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateSensitiveVariableForbidden),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateUnknownChannel),
		errors.Is(err, service.ErrSupplyChainNotificationVariableMissing),
		errors.Is(err, service.ErrSupplyChainNotificationVariableUnauthorized),
		errors.Is(err, service.ErrSupplyChainNotificationVariableTypeMismatch),
		errors.Is(err, service.ErrSupplyChainNotificationVariableTooLong),
		errors.Is(err, service.ErrSupplyChainNotificationLinkInvalid),
		errors.Is(err, service.ErrSupplyChainNotificationBodyTooLong),
		errors.Is(err, service.ErrSupplyChainNotificationTokenForbidden),
		errors.Is(err, service.ErrSupplyChainNotificationViewModelInvalid):
		response.Error(ctx, http.StatusBadRequest, "无效的请求参数")
	case errors.Is(err, service.ErrSupplyChainNotificationTemplateDuplicateVersion),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateStorageConflict),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateDisabled),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateNotPublished):
		response.Error(ctx, http.StatusConflict, "版本已存在或模板未启用")
	case errors.Is(err, service.ErrSupplyChainNotificationTemplateUnknownVersion),
		errors.Is(err, service.ErrSupplyChainNotificationTemplateStorageNotFound):
		response.Error(ctx, http.StatusNotFound, "模板不存在")
	case errors.Is(err, service.ErrSupplyChainNotificationTemplateStorageUnavailable):
		response.Error(ctx, http.StatusServiceUnavailable, "服务暂不可用")
	default:
		response.Error(ctx, http.StatusInternalServerError, "服务异常")
	}
}

package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type EmployeeNotifyController struct {
	svc *service.EmployeeNotifyService
}

func NewEmployeeNotifyController() *EmployeeNotifyController {
	return NewEmployeeNotifyControllerWithService(service.NewEmployeeNotifyService())
}

func NewEmployeeNotifyControllerWithService(svc *service.EmployeeNotifyService) *EmployeeNotifyController {
	return &EmployeeNotifyController{svc: svc}
}

func writeEmployeeNotifyError(c *gin.Context, err error) {
	if err == nil {
		return
	}
	if errors.Is(err, service.ErrUserNotFound) {
		response.NotFound(c, "用户不存在")
		return
	}
	if errors.Is(err, service.ErrInvalidInput) {
		response.Error(c, http.StatusBadRequest, serviceErrorMessage(err))
		return
	}
	response.ErrorFromDB(c, err, "操作失败，请稍后重试")
}

func (c *EmployeeNotifyController) GetSelfSettings(ctx *gin.Context) {
	uid, ok := extractActorID(ctx)
	if !ok {
		return
	}
	settings, err := c.svc.GetSelfSettings(ctx.Request.Context(), uid)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, settings, "获取通知设置成功")
}

func (c *EmployeeNotifyController) UpdateSelfSettings(ctx *gin.Context) {
	uid, ok := extractActorID(ctx)
	if !ok {
		return
	}
	var req service.UpdateEmployeeNotifySettingsRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	settings, err := c.svc.UpdateSelfSettings(ctx.Request.Context(), uid, &req)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, settings, "保存通知设置成功")
}

func (c *EmployeeNotifyController) ListOverview(ctx *gin.Context) {
	items, err := c.svc.ListOverview(ctx.Request.Context())
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, items, "获取员工通知设置成功")
}

func (c *EmployeeNotifyController) GetUserSettings(ctx *gin.Context) {
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	settings, err := c.svc.GetUserSettings(ctx.Request.Context(), id)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, settings, "获取员工通知设置成功")
}

func (c *EmployeeNotifyController) UpdateUserSettings(ctx *gin.Context) {
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}
	id, ok := parseSysUserIDParam(ctx, "id")
	if !ok {
		return
	}
	var req service.UpdateEmployeeNotifySettingsRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	settings, err := c.svc.UpdateUserSettings(ctx.Request.Context(), actorID, id, &req)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, settings, "保存员工通知设置成功")
}

func (c *EmployeeNotifyController) GetTenantSettings(ctx *gin.Context) {
	settings, err := c.svc.GetTenantSettings(ctx.Request.Context())
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, settings, "获取通知发送设置成功")
}

func (c *EmployeeNotifyController) UpdateTenantSettings(ctx *gin.Context) {
	actorID, ok := extractActorID(ctx)
	if !ok {
		return
	}
	var req service.UpdateTenantNotifySettingsRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	settings, err := c.svc.UpdateTenantSettings(ctx.Request.Context(), actorID, &req)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, settings, "保存通知发送设置成功")
}

func (c *EmployeeNotifyController) GetSelfIdentityOptions(ctx *gin.Context) {
	uid, ok := extractActorID(ctx)
	if !ok {
		return
	}
	options, err := c.svc.GetSelfIdentityOptions(ctx.Request.Context(), uid)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, options, "获取通知身份选项成功")
}

func (c *EmployeeNotifyController) GetIdentityOptions(ctx *gin.Context) {
	bindings, err := parseNotifySenderBindingQuery(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "通知发送绑定参数无效")
		return
	}
	options, err := c.svc.GetIdentityOptionsWithSenders(ctx.Request.Context(), bindings)
	if err != nil {
		writeEmployeeNotifyError(ctx, err)
		return
	}
	response.Success(ctx, options, "获取通知身份选项成功")
}

func parseNotifySenderBindingQuery(ctx *gin.Context) (map[string]uint, error) {
	bindings := map[string]uint{}
	if raw := strings.TrimSpace(ctx.Query("sender_bindings")); raw != "" {
		if err := json.Unmarshal([]byte(raw), &bindings); err != nil {
			return nil, fmt.Errorf("sender_bindings 参数无效")
		}
	}
	legacyParams := []struct {
		param string
		code  string
	}{
		{param: "wecom_sender_id", code: "wecom"},
		{param: "feishu_sender_id", code: "feishu"},
		{param: "telegram_sender_id", code: "telegram"},
	}
	for _, legacy := range legacyParams {
		if strings.TrimSpace(ctx.Query(legacy.param)) == "" {
			continue
		}
		value, err := parseOptionalQueryUint(ctx, legacy.param)
		if err != nil {
			return nil, fmt.Errorf("%s 参数无效", legacy.param)
		}
		if value > 0 {
			bindings[legacy.code] = value
		}
	}
	return bindings, nil
}

func parseOptionalQueryUint(ctx *gin.Context, name string) (uint, error) {
	raw := ctx.Query(name)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseUint(raw, 10, strconv.IntSize)
	if err != nil {
		return 0, err
	}
	return uint(value), nil
}

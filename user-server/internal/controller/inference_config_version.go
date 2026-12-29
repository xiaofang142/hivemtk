package controller

import (
	"errors"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"net/http"

	"github.com/gin-gonic/gin"
)

func tenantInferenceSnapshot[T any](ctx *gin.Context, group string, parse func(string) (*T, error)) (*T, string, bool) {
	raw, version, err := service.GlobalConfigParam().TenantInferenceSnapshot(ctx.Request.Context(), group)
	if err != nil {
		response.ErrorFromDB(ctx, err, "读取模型配置失败，请稍后重试")
		return nil, "", false
	}
	config, err := parse(raw)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, "读取模型配置失败，请检查配置格式")
		return nil, "", false
	}
	return config, version, true
}

func inferenceWriteError(ctx *gin.Context, err error) {
	if errors.Is(err, service.ErrTenantConfigParamVersionConflict) {
		response.Error(ctx, http.StatusConflict, "模型配置已变化，请重新读取后再保存")
		return
	}
	response.ErrorFromDB(ctx, err, "保存失败，请稍后重试")
}

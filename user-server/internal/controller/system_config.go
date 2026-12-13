package controller

import (
	"bytes"
	"encoding/json"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
)

// SystemConfigController 系统配置控制器
type SystemConfigController struct {
	svc *service.SystemConfigService
}

// NewSystemConfigController 创建系统配置控制器实例
func NewSystemConfigController() *SystemConfigController {
	return &SystemConfigController{svc: service.NewSystemConfigService()}
}

// @Summary      获取系统配置
// @Tags      system-config
// @Router    /api/system/config [get]
// GetConfig 获取系统配置
func (c *SystemConfigController) GetConfig(ctx *gin.Context) {
	config, err := c.svc.GetConfig(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, config, "success")
}

// @Summary      保存系统配置
// @Tags      system-config
// @Router    /api/system/config [post]
func (c *SystemConfigController) SaveConfig(ctx *gin.Context) {
	raw, err := ctx.GetRawData()
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "读取配置请求失败")
		return
	}
	ctx.Request.Body = io.NopCloser(bytes.NewReader(raw))
	var req *model.SystemConfig
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	if req == nil || isEmptySystemConfigRequest(req) {
		response.Error(ctx, http.StatusBadRequest, "请求体不能为空：至少提供一个配置字段（如 site_name）")
		return
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		response.Error(ctx, http.StatusBadRequest, "配置格式错误")
		return
	}
	req, err = c.svc.FillUnsetFromExisting(ctx.Request.Context(), req, keys)
	if err != nil {
		response.ErrorFromDB(ctx, err, "读取原配置失败，请稍后重试")
		return
	}
	config, err := c.svc.SaveConfig(ctx.Request.Context(), req)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, config, "success")
}

// isEmptySystemConfigRequest 判断请求是否未携带任何业务字段。
// 防御空 body {} 把站点配置（site_name 等）整体清空。
func isEmptySystemConfigRequest(cfg *model.SystemConfig) bool {
	return cfg.Name == "" && cfg.WebsiteURL == "" && cfg.LogoURL == "" &&
		cfg.ThemeColor == "" && cfg.SEOKeywords == "" && cfg.SEODescription == "" &&
		cfg.ServicePhone == "" && cfg.ServiceEmail == "" &&
		cfg.ICPRecord == "" && cfg.PoliceRecord == "" &&
		!cfg.EnableRegister && !cfg.EnableEmailMarketing && !cfg.EnableRAG &&
		!cfg.MaintenanceMode && cfg.MaxUsers == 0 && cfg.MaxUploadSizeMB == 0
}

package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// SageXUploadController 管理 SageX 安装绑定（installation）。

type SageXUploadController struct {
	svc *service.SageXUploadService
}

func NewSageXUploadController(svc *service.SageXUploadService) *SageXUploadController {
	return &SageXUploadController{svc: svc}
}

func (c *SageXUploadController) RegisterAdminRoutes(auth *gin.RouterGroup) {
	g := auth.Group("/sagex/installations")
	g.POST("", c.CreateInstallation)
	g.GET("", c.ListInstallations)
	g.GET("/:id", c.GetInstallation)
	g.PUT("/:id", c.UpdateInstallation)
}

type sagexInstallationRequest struct {
	Name           string `json:"name"`
	InstallationID string `json:"installation_id"`
	AccountID      string `json:"account_id"`
	Token          string `json:"token"`
	Status         *int   `json:"status"`
}

func (c *SageXUploadController) CreateInstallation(ctx *gin.Context) {
	var req sagexInstallationRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数无效")
		return
	}
	inst := &model.SageXInstallation{
		Name:           strings.TrimSpace(req.Name),
		InstallationID: strings.TrimSpace(req.InstallationID),
		AccountID:      strings.TrimSpace(req.AccountID),
		Token:          strings.TrimSpace(req.Token),
		Status:         1,
	}
	if req.Status != nil {
		inst.Status = *req.Status
	}
	if err := c.svc.CreateInstallation(ctx.Request.Context(), inst); err != nil {
		response.ErrorFromDB(ctx, err, "创建 SageX 安装绑定失败")
		return
	}
	// Token 的 model JSON tag 是 "-"，不会随 inst 序列化；创建时单独返回一次，
	// 否则调用方留空时服务端生成的 token 将永久不可读。
	response.Success(ctx, gin.H{"installation": inst, "token": inst.Token}, "ok")
}

func (c *SageXUploadController) ListInstallations(ctx *gin.Context) {
	// minimal: return empty list for now if repo doesn't have List; implement simple query via DB in service later
	// For now, provide Get by installation_id query
	installationID := strings.TrimSpace(ctx.Query("installation_id"))
	if installationID != "" {
		inst, err := c.svc.GetInstallationByInstallationID(ctx.Request.Context(), installationID)
		if err != nil {
			response.ErrorFromDB(ctx, err, "查询 SageX 安装绑定失败")
			return
		}
		if inst == nil {
			response.Success(ctx, []any{}, "ok")
			return
		}
		response.Success(ctx, []*model.SageXInstallation{inst}, "ok")
		return
	}
	response.Success(ctx, []any{}, "ok")
}

func (c *SageXUploadController) GetInstallation(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "ID 无效")
		return
	}
	inst, err := c.svc.GetInstallationByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询 SageX 安装绑定失败")
		return
	}
	if inst == nil {
		response.NotFound(ctx, "SageX 安装绑定不存在")
		return
	}
	response.Success(ctx, inst, "ok")
}

func (c *SageXUploadController) UpdateInstallation(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "ID 无效")
		return
	}
	existing, err := c.svc.GetInstallationByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询 SageX 安装绑定失败")
		return
	}
	if existing == nil {
		response.NotFound(ctx, "SageX 安装绑定不存在")
		return
	}
	var req sagexInstallationRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数无效")
		return
	}
	if req.Name != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	if req.InstallationID != "" {
		existing.InstallationID = strings.TrimSpace(req.InstallationID)
	}
	if req.AccountID != "" {
		existing.AccountID = strings.TrimSpace(req.AccountID)
	}
	if req.Token != "" {
		existing.Token = strings.TrimSpace(req.Token)
	}
	if req.Status != nil {
		existing.Status = *req.Status
	}
	if err := c.svc.UpdateInstallation(ctx.Request.Context(), existing); err != nil {
		response.ErrorFromDB(ctx, err, "更新 SageX 安装绑定失败")
		return
	}
	response.Success(ctx, existing, "ok")
}

package controller

import (
	"net/http"
	"strconv"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// PlatformAccountController 平台账号控制器
type PlatformAccountController struct {
	accountService *service.PlatformAccountService
}

// NewPlatformAccountController 创建平台账号控制器实例
func NewPlatformAccountController() *PlatformAccountController {
	return &PlatformAccountController{
		accountService: service.NewPlatformAccountService(),
	}
}

// GetAccounts 获取平台账号列表
func (c *PlatformAccountController) GetAccounts(ctx *gin.Context) {
	filter := service.PlatformAccountFilter{
		GroupCode: ctx.Query("platform"),
		Account:   ctx.Query("account"),
	}
	if st := ctx.Query("status"); st != "" {
		if n, err := strconv.Atoi(st); err == nil {
			filter.Status = &n
		}
	}
	accounts, err := c.accountService.GetAccountsFiltered(ctx.Request.Context(), filter)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, accounts, "获取成功")
}

// GetAccountByID 获取平台账号详情
func (c *PlatformAccountController) GetAccountByID(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号ID")
		return
	}

	account, err := c.accountService.GetAccountByID(ctx.Request.Context(), uint(id))
	if HandleDBError(ctx, err, "获取平台账号") {
		return
	}

	response.Success(ctx, account, "获取成功")
}

// CreateAccount 创建平台账号
func (c *PlatformAccountController) CreateAccount(ctx *gin.Context) {
	var req service.CreatePlatformAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	account, err := c.accountService.CreateAccount(ctx.Request.Context(), &req)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	response.Success(ctx, account, "创建成功")
}

// UpdateAccount 更新平台账号
func (c *PlatformAccountController) UpdateAccount(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号ID")
		return
	}

	var req service.UpdatePlatformAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	account, err := c.accountService.UpdateAccount(ctx.Request.Context(), uint(id), &req)
	if HandleDBError(ctx, err, "更新平台账号") {
		return
	}

	response.Success(ctx, account, "更新成功")
}

// DeleteAccount 删除平台账号
func (c *PlatformAccountController) DeleteAccount(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号ID")
		return
	}

	if HandleDBError(ctx, c.accountService.DeleteAccount(ctx.Request.Context(), uint(id)), "删除平台账号") {
		return
	}

	response.Success(ctx, nil, "删除成功")
}

// LoginAccount 登录平台账号
func (c *PlatformAccountController) LoginAccount(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号ID")
		return
	}

	var req service.PlatformLoginRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	account, err := c.accountService.Login(ctx.Request.Context(), uint(id), &req)
	if HandleServiceError(ctx, err) {
		return
	}

	response.Success(ctx, account, "登录成功")
}

// CheckLoginStatus 检查登录状态
func (c *PlatformAccountController) CheckLoginStatus(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号ID")
		return
	}

	status, err := c.accountService.CheckLoginStatus(ctx.Request.Context(), uint(id))
	if HandleServiceError(ctx, err) {
		return
	}

	response.Success(ctx, gin.H{"is_logged_in": status}, "检查成功")
}

// GetSupportedPlatforms 获取支持的平台静态清单
func (c *PlatformAccountController) GetSupportedPlatforms(ctx *gin.Context) {
	platforms := []model.Platform{
		model.PlatformDouyin,
		model.PlatformKuaishou,
		model.PlatformXiaohongshu,
		model.PlatformXianyu,
		model.PlatformTiktok,
	}

	result := make([]map[string]string, 0, len(platforms))
	platformNames := map[string]string{
		"douyin":      "抖音",
		"kuaishou":    "快手",
		"xiaohongshu": "小红书",
		"xianyu":      "闲鱼",
		"tiktok":      "TikTok",
	}

	for _, p := range platforms {
		result = append(result, map[string]string{
			"code": string(p),
			"name": platformNames[string(p)],
		})
	}

	response.Success(ctx, result, "获取成功")
}

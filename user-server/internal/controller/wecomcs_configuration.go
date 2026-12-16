package controller

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

type WeComCSAccountController struct {
	accounts *service.WeComCSAccountService
}

func NewWeComCSAccountController(accounts *service.WeComCSAccountService) *WeComCSAccountController {
	return &WeComCSAccountController{accounts: accounts}
}

func respondWeComCSAccount(ctx *gin.Context, result any, err error) {
	switch {
	case err == nil:
		response.Success(ctx, result, "ok")
	case errors.Is(err, service.ErrWeComCSConfiguration):
		response.Error(ctx, http.StatusBadRequest, "请检查微信客服账号、凭据和回调配置")
	case errors.Is(err, service.ErrWeComCSVerification):
		logger.Errorf("[WeComCS] account verification failed: %v", err)
		response.Error(ctx, http.StatusBadRequest, "无法验证微信客服账号，请核对微信客服企业 ID、Secret 和客服账号 ID")
	case errors.Is(err, service.ErrWeComCSDuplicate):
		response.Error(ctx, http.StatusConflict, "该企业的微信客服账号已配置")
	case errors.Is(err, service.ErrWeComCSNotFound):
		response.Error(ctx, http.StatusNotFound, "微信客服账号不存在")
	case errors.Is(err, service.ErrWeComCSIdentity), errors.Is(err, service.ErrWeComCSUnavailable):
		response.Error(ctx, http.StatusForbidden, "当前租户无法使用微信客服渠道")
	default:
		response.Error(ctx, http.StatusInternalServerError, "微信客服账号操作失败")
	}
}

func bindWeComCSConfiguration(ctx *gin.Context, input any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(ctx.Writer, ctx.Request.Body, 8192))
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil || decoder.Decode(new(any)) != io.EOF {
		respondWeComCSAccount(ctx, nil, service.ErrWeComCSConfiguration)
		return false
	}
	return true
}

func (c *WeComCSAccountController) List(ctx *gin.Context) {
	accounts, err := c.accounts.List(ctx.Request.Context())
	respondWeComCSAccount(ctx, accounts, err)
}

func (c *WeComCSAccountController) Create(ctx *gin.Context) {
	var input service.WeComCSAccountInput
	if !bindWeComCSConfiguration(ctx, &input) {
		return
	}
	account, err := c.accounts.Create(ctx.Request.Context(), ctx.GetUint("user_id"), input)
	respondWeComCSAccount(ctx, account, err)
}

func (c *WeComCSAccountController) Update(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "微信客服账号 ID 无效")
		return
	}
	var input service.WeComCSAccountUpdate
	if !bindWeComCSConfiguration(ctx, &input) {
		return
	}
	account, err := c.accounts.Update(ctx.Request.Context(), uint(id), input)
	respondWeComCSAccount(ctx, account, err)
}

func (c *WeComCSAccountController) Delete(ctx *gin.Context) {
	id, err := strconv.ParseUint(ctx.Param("id"), 10, strconv.IntSize)
	if err != nil || id == 0 {
		response.Error(ctx, http.StatusBadRequest, "微信客服账号 ID 无效")
		return
	}
	if err = c.accounts.Delete(ctx.Request.Context(), uint(id)); err != nil {
		respondWeComCSAccount(ctx, nil, err)
		return
	}
	if tenantID := tenantForLink(ctx); tenantID != 0 {
		unlinkPlatformAccountOnDelete(ctx.Request.Context(), tenantID, "wecomcs", uint(id))
	}
	response.Success(ctx, nil, "删除成功")
}

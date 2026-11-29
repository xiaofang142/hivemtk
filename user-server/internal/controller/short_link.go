package controller

import (
	"errors"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/utils/response"
	cardsvc "hivemtk-user/internal/service/cards"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ShortLinkController 短链控制器
type ShortLinkController struct {
	shortLinkService cardsvc.ShortLinkService
}

// NewShortLinkController 创建短链控制器实例
func NewShortLinkController(shortLinkService cardsvc.ShortLinkService) *ShortLinkController {
	return &ShortLinkController{
		shortLinkService: shortLinkService,
	}
}

// Create godoc
// @Summary      创建短链
// @Description  生成短码并指向长链，支持 UTM 参数自动追加
// @Tags         Short Link
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        body  body  dto.CreateShortLinkRequest  true  "创建短链请求"
// @Success      200   {object}  response.Response  "成功"
// @Router       /api/shortlink/create [post]
func (c *ShortLinkController) Create(ctx *gin.Context) {
	var req dto.CreateShortLinkRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	resp, err := c.shortLinkService.Create(ctx.Request.Context(), &req)
	if HandleServiceError(ctx, err) {
		return
	}

	response.Success(ctx, resp, "创建成功")
}

// Update godoc
// @Summary      更新短链
// @Description  修改短链指向、过期时间
// @Tags         Short Link
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id    path  int                          true  "短链 ID"
// @Param        body  body  dto.UpdateShortLinkRequest   true  "更新参数"
// @Success      200   {object}  response.Response  "成功"
// @Router       /api/shortlink/update [put]
func (c *ShortLinkController) Update(ctx *gin.Context) {
	var req dto.UpdateShortLinkRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	// 生产路由是 PUT /shortlink/update（id 在 JSON body，不在 path）；历史测试用
	// /shortlinks/:id。两种都要能用：path 有 id 时校验与 body 一致，没有就用 body.id。
	if idStr := ctx.Param("id"); idStr != "" {
		idFromURI, err := strconv.ParseUint(idStr, 10, 32)
		if err != nil {
			response.Error(ctx, http.StatusBadRequest, "无效的ID格式")
			return
		}
		if req.ID != uint(idFromURI) {
			response.Error(ctx, http.StatusBadRequest, "ID不一致: JSON中的ID与URI参数中的ID不匹配")
			return
		}
	}

	resp, err := c.shortLinkService.Update(ctx.Request.Context(), &req)
	if HandleDBError(ctx, err, "更新短链") {
		return
	}

	response.Success(ctx, resp, "更新成功")
}

// @Summary      删除短链接
// @Tags      short-link
// @Router    /api/shortlink/delete/{id} [delete]
// Delete 删除短链
func (c *ShortLinkController) Delete(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的ID")
		return
	}

	err = c.shortLinkService.Delete(ctx.Request.Context(), uint(id))
	if HandleDBError(ctx, err, "删除短链") {
		return
	}

	response.Success(ctx, nil, "删除成功")
}

// @Summary      按 ID 查询短链接详情
// @Tags      short-link
// @Router    /api/short-link/{id} [get]
// GetByID 根据ID获取短链
func (c *ShortLinkController) GetByID(ctx *gin.Context) {
	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的ID")
		return
	}

	resp, err := c.shortLinkService.GetByID(ctx.Request.Context(), uint(id))
	if HandleDBError(ctx, err, "获取短链") {
		return
	}

	response.Success(ctx, resp, "获取成功")
}

// @Summary      查询短链接列表
// @Tags      short-link
// @Router    /api/short-link/list [get]
// GetList 获取短链列表
func (c *ShortLinkController) GetList(ctx *gin.Context) {
	var req dto.ListShortLinkRequest
	if err := ctx.ShouldBindQuery(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	resp, err := c.shortLinkService.GetList(ctx.Request.Context(), &req)
	if HandleServiceError(ctx, err) {
		return
	}

	response.Success(ctx, resp, "获取成功")
}

// @Summary 访问短链
// @Tags      short-link
// @Router    /api/shortlink/access [post]
// AccessShortLink 访问短链
func (c *ShortLinkController) AccessShortLink(ctx *gin.Context) {
	var req dto.AccessShortLinkRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	// 公开入口：客户端自报的 ip/user_agent 可伪造，既污染访问流水也会让
	// 「短码+IP」防爆破计数被轮换字段绕过。一律以本次连接为准。
	req.IP = ctx.ClientIP()
	req.UserAgent = ctx.GetHeader("User-Agent")

	resp, err := c.shortLinkService.AccessShortLink(ctx.Request.Context(), &req)
	if err != nil {
		var rateLimit *cardsvc.ShortLinkRateLimitError
		if errors.As(err, &rateLimit) {
			retryAfter := int(rateLimit.RetryAfter.Seconds())
			if retryAfter < 1 {
				retryAfter = 1
			}
			ctx.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		response.Error(ctx, accessErrorStatus(err), err.Error())
		return
	}

	response.Success(ctx, resp, "访问成功")
}

func accessErrorStatus(err error) int {
	var rateLimit *cardsvc.ShortLinkRateLimitError
	if errors.As(err, &rateLimit) {
		return http.StatusTooManyRequests
	}
	switch {
	case errors.Is(err, cardsvc.ErrShortLinkPasswordRequired),
		errors.Is(err, cardsvc.ErrShortLinkPasswordWrong):
		return http.StatusUnauthorized
	case errors.Is(err, cardsvc.ErrShortLinkInactive):
		return http.StatusForbidden
	case errors.Is(err, cardsvc.ErrShortLinkNotFound):
		return http.StatusNotFound
	}

	// 兼容仍以字符串返回的历史错误，按关键字兜底。
	msg := err.Error()
	switch {
	case strings.Contains(msg, "密码"):
		return http.StatusUnauthorized
	case strings.Contains(msg, "过期") || strings.Contains(msg, "禁用"):
		return http.StatusForbidden
	case strings.Contains(msg, "不存在") || strings.Contains(msg, "not found"):
		return http.StatusNotFound
	default:
		return http.StatusBadRequest
	}
}

// GenerateShortCode 生成短码
func (c *ShortLinkController) GenerateShortCode(ctx *gin.Context) {
	var req dto.GenerateShortCodeRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}

	resp, err := c.shortLinkService.GenerateShortCode(ctx.Request.Context(), &req)
	if HandleServiceError(ctx, err) {
		return
	}

	response.Success(ctx, resp, "生成成功")
}

package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type ChannelIdentifyCodeController struct {
	svc service.ChannelIdentifyService
}

func NewChannelIdentifyCodeController(svc service.ChannelIdentifyService) *ChannelIdentifyCodeController {
	return &ChannelIdentifyCodeController{svc: svc}
}

// @Summary 识别码列表
// @Tags identify-code
// @Router /api/identify-codes [get]
func (c *ChannelIdentifyCodeController) List(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	rows, err := c.svc.List(ctx.Request.Context(), tid)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询识别码失败")
		return
	}
	if !currentUserIsAdmin(ctx) && len(rows) > 0 {
		visible := service.MemberIdentifyCodeChannels(ctx.Request.Context(), tid)
		filtered := rows[:0]
		for _, row := range rows {
			if visible[row.ChannelID] {
				filtered = append(filtered, row)
			}
		}
		rows = filtered
	}
	response.SuccessWithList(ctx, rows, int64(len(rows)))
}

func (c *ChannelIdentifyCodeController) RotateForAccount(ctx *gin.Context) {
	tid, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	channelID, err := strconv.ParseUint(ctx.Param("channel_id"), 10, 32)
	if err != nil || channelID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的渠道 ID")
		return
	}
	var accountID uint64
	if v := strings.TrimSpace(ctx.Query("account_id")); v != "" {
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil || n == 0 {
			response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
			return
		}
		accountID = n
	} else {
		var body struct {
			AccountID uint `json:"account_id"`
		}
		if berr := ctx.ShouldBindJSON(&body); berr == nil && body.AccountID > 0 {
			accountID = uint64(body.AccountID)
		}
	}
	if accountID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}
	row, err := c.svc.RotateForUser(ctx.Request.Context(), tid, uint(channelID), uint(accountID), currentUserIsAdmin(ctx))
	if err != nil {
		if errors.Is(err, service.ErrWeComRotationForbidden) {
			response.Error(ctx, http.StatusForbidden, "仅管理员可重置企业微信应用或微信客服识别码")
			return
		}
		if errors.Is(err, service.ErrIdentifyAccountRequired) {
			response.Error(ctx, http.StatusBadRequest, "账号与渠道不匹配")
			return
		}
		response.ErrorFromDB(ctx, err, "生成识别码失败")
		return
	}
	response.Success(ctx, row, "生成成功")
}

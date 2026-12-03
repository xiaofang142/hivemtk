package controller

import (
	"errors"
	"net/http"
	"strconv"

	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

func (c *InboxIngressController) ListDelayedOutboundUnknown(ctx *gin.Context) {
	limit, limitErr := strconv.Atoi(ctx.DefaultQuery("limit", "50"))
	offset, offsetErr := strconv.Atoi(ctx.DefaultQuery("offset", "0"))
	if limitErr != nil || offsetErr != nil || limit < 1 || offset < 0 {
		response.Error(ctx, http.StatusBadRequest, "分页参数错误")
		return
	}
	result, err := c.svc.ListDelayedOutboundUnknown(ctx.Request.Context(), limit, offset)
	if err != nil {
		response.ErrorFromDB(ctx, err, "查询延迟出站待核对记录失败")
		return
	}
	response.Success(ctx, result, "查询成功")
}

func (c *InboxIngressController) ReconcileDelayedOutboundUnknown(ctx *gin.Context) {
	var request struct {
		ID       uint   `json:"id" binding:"required"`
		Target   string `json:"target" binding:"required"`
		Evidence string `json:"evidence" binding:"required"`
	}
	if ctx.ShouldBindJSON(&request) != nil {
		response.Error(ctx, http.StatusBadRequest, "记录编号、核销结果及凭证编号必填")
		return
	}
	affected, err := c.svc.ReconcileDelayedOutboundUnknown(ctx.Request.Context(), request.ID, request.Target,
		request.Evidence, ctx.GetUint("user_id"), ctx.GetString("username"))
	if errors.Is(err, utils.ErrInvalidInput) {
		response.Error(ctx, http.StatusBadRequest, "核销结果应为 pending、sent 或 superseded，凭证编号不得为空或超过 512 字")
		return
	}
	if err != nil {
		response.ErrorFromDB(ctx, err, "核销延迟出站结果失败")
		return
	}
	response.Success(ctx, gin.H{"affected": affected}, "核销请求已处理")
}

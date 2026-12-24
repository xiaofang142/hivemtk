package controller

import (
	"errors"
	"net/http"
	"strconv"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type ReplyGroupGrantController struct {
	svc service.ReplyAuthorizationService
}

type replyGroupGrantInput struct {
	GroupCode       string            `json:"group_code"`
	Platform        string            `json:"platform"`
	GroupID         string            `json:"group_id" binding:"required"`
	GroupName       string            `json:"group_name"`
	AgentID         uint              `json:"agent_id" binding:"required"`
	Topics          model.JSONStrings `json:"topics" binding:"required"`
	HelpExpressions model.JSONStrings `json:"help_expressions" binding:"required"`
	Exclusions      model.JSONStrings `json:"exclusions"`
}

func NewReplyGroupGrantController(svc service.ReplyAuthorizationService) *ReplyGroupGrantController {
	return &ReplyGroupGrantController{svc: svc}
}

func (c *ReplyGroupGrantController) List(ctx *gin.Context) {
	accountID, ok := replyGrantAccountID(ctx)
	if !ok {
		return
	}
	grants, err := c.svc.ListGroupGrants(ctx.Request.Context(), accountID)
	if err != nil {
		if errors.Is(err, service.ErrReplyGrantInvalid) {
			response.Error(ctx, http.StatusBadRequest, "渠道账号未开启群聊客服授权")
			return
		}
		response.ErrorFromDB(ctx, err, "查询客服群授权失败")
		return
	}
	response.SuccessWithList(ctx, grants, int64(len(grants)))
}

func (c *ReplyGroupGrantController) Create(ctx *gin.Context) {
	accountID, ok := replyGrantAccountID(ctx)
	if !ok {
		return
	}
	var input replyGroupGrantInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	grantGroup := input.GroupCode
	if grantGroup == "" {
		grantGroup = input.Platform
	}
	grant := &model.ReplyGroupGrant{
		AccountID: accountID, GroupCode: grantGroup, GroupID: input.GroupID, GroupName: input.GroupName,
		AgentID: input.AgentID, Topics: input.Topics, HelpExpressions: input.HelpExpressions, Exclusions: input.Exclusions,
	}
	if err := c.svc.SaveGroupGrant(ctx.Request.Context(), grant); err != nil {
		if errors.Is(err, service.ErrReplyGrantInvalid) {
			response.Error(ctx, http.StatusBadRequest, "客服群授权与当前账号绑定不匹配")
			return
		}
		response.ErrorFromDB(ctx, err, "保存客服群授权失败")
		return
	}
	response.Success(ctx, grant, "保存成功")
}

func (c *ReplyGroupGrantController) Revoke(ctx *gin.Context) {
	accountID, ok := replyGrantAccountID(ctx)
	if !ok {
		return
	}
	grantID, err := strconv.ParseUint(ctx.Param("grant_id"), 10, 32)
	if err != nil || grantID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的客服群授权 ID")
		return
	}
	if err := c.svc.RevokeGroupGrant(ctx.Request.Context(), accountID, uint(grantID)); err != nil {
		if errors.Is(err, service.ErrReplyGrantNotFound) {
			response.Error(ctx, http.StatusNotFound, "客服群授权不存在")
			return
		}
		if errors.Is(err, service.ErrReplyGrantInvalid) {
			response.Error(ctx, http.StatusBadRequest, "渠道账号未开启群聊客服授权")
			return
		}
		response.ErrorFromDB(ctx, err, "撤销客服群授权失败")
		return
	}
	response.Success(ctx, nil, "撤销成功")
}

func replyGrantAccountID(ctx *gin.Context) (uint, bool) {
	if _, ok := channelTenantID(ctx); !ok {
		return 0, false
	}
	accountID, err := strconv.ParseUint(ctx.Param("id"), 10, 32)
	if err != nil || accountID == 0 {
		response.Error(ctx, http.StatusBadRequest, "无效的渠道账号 ID")
		return 0, false
	}
	return uint(accountID), true
}

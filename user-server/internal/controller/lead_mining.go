package controller

import (
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type LeadMiningController struct{}

func NewLeadMiningController() *LeadMiningController {
	return &LeadMiningController{}
}

// leadMiningAccountScope 解析当前用户的来源账号数据范围。
//
// 返回的 accounts 语义严格区分两件事：
//   - all=true：管理员/全量数据作用域，accounts 为 nil，service 按"不过滤"处理；
//   - all=false：受限用户，accounts **恒非 nil**（空集合 = 无任何可见账号），
//     service/repository 对空集合返回空结果或拒绝，绝不回退成全量。
//
// 解析失败时返回错误由调用方拒绝请求（fail closed）。以前这里把 error 丢掉再
// 继续查询——一旦某条路径把 nil 当成"全量"，一次 DB 抖动就变成全租户数据泄露。
func leadMiningAccountScope(ctx *gin.Context) (accounts []string, all bool, err error) {
	// 与 /api/manage/leads、CRM、客户 360 共用 CustomerPermissionService：
	// 业务账号授权 + Phase2 channel_account_authorizations 同时生效。
	// 此前只读 BusinessScopeService，Phase2 授权对线索挖掘不可见，形成两套权限源。
	scope, err := service.NewLeadScopedListService().ResolveScope(ctx.Request.Context(), getUserIDFromContext(ctx))
	if err != nil {
		return nil, false, err
	}
	if scope.AllAccounts {
		return nil, true, nil
	}
	ids := append([]string(nil), scope.AccountIDs...)
	if ids == nil {
		ids = []string{}
	}
	return ids, false, nil
}

// writeLeadScopeError 权限解析失败一律 fail closed（503，不返回任何数据）。
func writeLeadScopeError(ctx *gin.Context) {
	response.Error(ctx, http.StatusServiceUnavailable, "无法解析数据权限，已拒绝访问")
}

// @Summary      获取线索挖掘运行状态
// @Tags      lead-mining
// @Router    /api/lead-mining/status [get]
func (c *LeadMiningController) GetStatus(ctx *gin.Context) {
	status := service.GetStatus()
	response.Success(ctx, status, "success")
}

// GetJudgements 返回线索发掘判定记录（最小只读，LM-PR5）。
func (c *LeadMiningController) GetJudgements(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	platform := ctx.Query("group_code")
	accountID := ctx.Query("account_id")
	leadRole := ctx.Query("lead_role")
	var matched *bool
	if v := ctx.Query("matched"); v != "" {
		b := v == "1" || v == "true"
		matched = &b
	}
	accounts, _, err := leadMiningAccountScope(ctx)
	if err != nil {
		writeLeadScopeError(ctx)
		return
	}
	items, total, err := service.ListLeadMiningJudgementsScoped(ctx.Request.Context(), accounts, page, limit, platform, accountID, leadRole, matched)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取判定记录失败")
		return
	}
	response.Success(ctx, gin.H{"list": items, "total": total, "page": page, "limit": limit}, "ok")
}

// GetClueStats 返回线索发掘统计（角色/状态/渠道/会话类型，LM-PR5）。
func (c *LeadMiningController) GetClueStats(ctx *gin.Context) {
	accounts, _, err := leadMiningAccountScope(ctx)
	if err != nil {
		writeLeadScopeError(ctx)
		return
	}
	stats, err := service.NewClueServiceDefault(nil).GetLeadMiningStatsScoped(ctx.Request.Context(), accounts)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取线索统计失败")
		return
	}
	response.Success(ctx, stats, "ok")
}

// GetJudgementDetail 返回判定记录回放详情（LM-PR6）。
func (c *LeadMiningController) GetJudgementDetail(ctx *gin.Context) {
	judgementID := strings.TrimSpace(ctx.Param("judgement_id"))
	accounts, _, err := leadMiningAccountScope(ctx)
	if err != nil {
		writeLeadScopeError(ctx)
		return
	}
	rec, err := service.GetLeadMiningJudgementDetailScoped(ctx.Request.Context(), judgementID, accounts)
	if err != nil {
		if service.IsRecordNotFound(err) {
			response.Error(ctx, 404, "判定记录不存在")
			return
		}
		if service.IsLeadScopeDenied(err) {
			response.Error(ctx, http.StatusForbidden, "无权访问该判定记录")
			return
		}
		response.ErrorFromDB(ctx, err, "获取判定详情失败")
		return
	}
	response.Success(ctx, rec, "ok")
}

// SubmitJudgementFeedback 标记判定误报/有效（LM-PR6）。
func (c *LeadMiningController) SubmitJudgementFeedback(ctx *gin.Context) {
	judgementID := strings.TrimSpace(ctx.Param("judgement_id"))
	var req struct {
		FeedbackStatus string `json:"feedback_status"`
		FeedbackReason string `json:"feedback_reason"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, 400, "请求参数错误")
		return
	}
	by := ""
	if v, ok := ctx.Get("user_id"); ok {
		by = strings.TrimSpace(strings.ReplaceAll(strings.TrimSpace(toString(v)), " ", ""))
	}
	if by == "" {
		if v, ok := ctx.Get("username"); ok {
			by = toString(v)
		}
	}
	if err := service.SubmitLeadMiningJudgementFeedback(ctx.Request.Context(), judgementID, req.FeedbackStatus, req.FeedbackReason, by); err != nil {
		if service.IsRecordNotFound(err) {
			response.Error(ctx, 404, "判定记录不存在")
			return
		}
		response.Error(ctx, 400, err.Error())
		return
	}
	response.Success(ctx, gin.H{"judgement_id": judgementID, "feedback_status": req.FeedbackStatus}, "ok")
}

// GetQualityStats 返回线索发掘质量看板（LM-PR6/LM-13：按员工可见账号收口）。
func (c *LeadMiningController) GetQualityStats(ctx *gin.Context) {
	days, _ := strconv.Atoi(ctx.DefaultQuery("days", "7"))
	accounts, _, err := leadMiningAccountScope(ctx)
	if err != nil {
		writeLeadScopeError(ctx)
		return
	}
	stats, err := service.GetLeadMiningQualityStatsScoped(ctx.Request.Context(), accounts, days)
	if err != nil {
		if service.IsLeadScopeDenied(err) {
			response.Error(ctx, http.StatusForbidden, "无权查看该数据范围")
			return
		}
		response.ErrorFromDB(ctx, err, "获取质量看板失败")
		return
	}
	response.Success(ctx, stats, "ok")
}

func toString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case uint:
		return strconv.FormatUint(uint64(t), 10)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case uint64:
		return strconv.FormatUint(t, 10)
	case float64:
		return strconv.FormatInt(int64(t), 10)
	default:
		return ""
	}
}

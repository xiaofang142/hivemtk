package controller

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
)

// LeadController US2 线索管理端统一入口（/api/manage/leads/*）。
// 仅解析入参、调 Service、组响应；不碰 DB、不 import repository/gorm。
//
// 发掘规则（关键词/语义词/规则描述）不在此控制器暴露：它们由「线索发现智能体」
// （LeadMiningAgentController）承载，一份配置只有一个可写入口。
type LeadController struct {
	evidence      *service.LeadEvidenceService
	scoped        *service.LeadScopedListService
	archive       *service.LeadClueArchiveService
	routes        *service.LeadMiningNotifyRouteService
	senderOptions service.LeadNotifySenderOptionsService
}

func NewLeadController(
	evidence *service.LeadEvidenceService,
	scoped *service.LeadScopedListService,
	archive *service.LeadClueArchiveService,
	routes *service.LeadMiningNotifyRouteService,
) *LeadController {
	return &LeadController{evidence: evidence, scoped: scoped, archive: archive, routes: routes}
}

func (c *LeadController) SetNotifySenderOptionsService(senderOptions service.LeadNotifySenderOptionsService) {
	c.senderOptions = senderOptions
}

func (c *LeadController) ListNotifySenders(ctx *gin.Context) {
	options, err := c.senderOptions.List(ctx.Request.Context(), ctx.Query("channel"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取发送应用失败")
		return
	}
	response.Success(ctx, options, "ok")
}

func (c *LeadController) ListNotifyRoutes(ctx *gin.Context) {
	views, err := c.routes.ListWithReadiness(ctx.Request.Context(), ctx.Query("channel"), ctx.Query("account_id"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取通知路由失败")
		return
	}
	if views == nil {
		views = []service.NotifyRouteView{}
	}
	response.Success(ctx, views, "ok")
}

func (c *LeadController) CreateNotifyRoute(ctx *gin.Context) {
	var m model.LeadMiningNotifyRoute
	if err := ctx.ShouldBindJSON(&m); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if tid, ok := tenant.FromContext(ctx.Request.Context()); ok {
		m.TenantID = tid
	}
	if err := c.routes.Create(ctx.Request.Context(), &m); err != nil {
		response.ErrorFromDB(ctx, err, "创建通知路由失败")
		return
	}
	response.Success(ctx, m, "ok")
}

func (c *LeadController) DeleteNotifyRoute(ctx *gin.Context) {
	if err := c.routes.Delete(ctx.Request.Context(), ctx.Param("route_id")); err != nil {
		response.ErrorFromDB(ctx, err, "删除通知路由失败")
		return
	}
	response.Success(ctx, gin.H{"route_id": ctx.Param("route_id")}, "ok")
}

func (c *LeadController) ListScopedMessages(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	var matched *bool
	if v := ctx.Query("matched"); v != "" {
		b := v == "1" || v == "true"
		matched = &b
	}
	items, total, err := c.scoped.ListMessages(ctx.Request.Context(), getUserIDFromContext(ctx), page, limit,
		ctx.Query("group_code"), ctx.Query("lead_role"), matched)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取权限内消息失败")
		return
	}
	response.Success(ctx, gin.H{"list": items, "total": total}, "ok")
}

func (c *LeadController) ListScopedCustomers(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	items, total, err := c.scoped.ListCustomers(ctx.Request.Context(), getUserIDFromContext(ctx), page, limit, ctx.Query("keyword"))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取权限内客户失败")
		return
	}
	response.Success(ctx, gin.H{"list": items, "total": total}, "ok")
}

func (c *LeadController) GetJudgementHits(ctx *gin.Context) {
	judgementID := strings.TrimSpace(ctx.Param("judgement_id"))
	if judgementID == "" {
		response.Error(ctx, http.StatusBadRequest, "judgement_id 不能为空")
		return
	}
	scope, err := c.scoped.ResolveScope(ctx.Request.Context(), getUserIDFromContext(ctx))
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取数据权限失败")
		return
	}
	hits, err := c.evidence.HitsScoped(ctx.Request.Context(), judgementID, scope)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取判定证据失败")
		return
	}
	response.Success(ctx, hits, "ok")
}

type leadArchiveRequest struct {
	ClueID          string               `json:"clue_id"`
	MessageID       string               `json:"message_id"`
	JudgementID     string               `json:"judgement_id"`
	SourceChannel   string               `json:"source_channel"`
	SourceAccountID string               `json:"source_account_id"`
	CustomerID      string               `json:"customer_id"`
	Identifiers     identity.Identifiers `json:"identifiers"`
	Name            string               `json:"name"`
	Industry        string               `json:"industry"`
	OwnerUserID     uint                 `json:"owner_user_id"`
	UserInfo        map[string]any       `json:"user_info"`
	SourceHitIDs    []string             `json:"source_hit_ids"`
	Role            string               `json:"role"`
	Summary         string               `json:"summary"`
	EvidenceJSON    string               `json:"evidence_json"`
}

func (c *LeadController) Archive(ctx *gin.Context) {
	var req leadArchiveRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误")
		return
	}
	if strings.TrimSpace(req.ClueID) == "" {
		response.Error(ctx, http.StatusBadRequest, "clue_id 不能为空")
		return
	}
	result, err := c.archive.Archive(ctx.Request.Context(), service.LeadClueArchiveInput{
		ClueID: req.ClueID, MessageID: req.MessageID, JudgementID: req.JudgementID,
		SourceChannel: req.SourceChannel, SourceAccountID: req.SourceAccountID,
		CustomerID: req.CustomerID, Identifiers: req.Identifiers,
		Name: req.Name, Industry: req.Industry, OwnerUserID: req.OwnerUserID,
		UserInfo: model.JSONPayload(req.UserInfo), SourceHitIDs: model.JSONStrings(req.SourceHitIDs),
		Role: req.Role, Summary: req.Summary, EvidenceJSON: req.EvidenceJSON,
	})
	if err != nil {
		response.ErrorFromDB(ctx, err, "归档线索失败")
		return
	}
	response.Success(ctx, result, "ok")
}

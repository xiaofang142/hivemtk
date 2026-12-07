package controller

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// DialogueMemoryController 对话记忆控制器
type DialogueMemoryController struct {
	svc *service.DialogueMemoryService
	// sessionSvc 只用于按 session_id 复核可见性：记忆是会话的派生物，
	// 会话行的行级隔离口径（SessionScope）必须同样套在记忆读写上（S028-04）。
	sessionSvc *service.CustomerSessionService
}

// NewDialogueMemoryController 创建对话记忆控制器
func NewDialogueMemoryController(svc *service.DialogueMemoryService) *DialogueMemoryController {
	return &DialogueMemoryController{
		svc:        svc,
		sessionSvc: service.NewCustomerSessionService(),
	}
}

// ensureSessionScoped 校验 session_id 指向的会话对当前请求者可见。
//
// 口径与相邻的 /api/customer-sessions/:id/* 完全一致（service.SessionScope：
// 非超管只看 agent_id=自己或未分配池）。可见返回 true；否则已写好 403/404 响应。
func (c *DialogueMemoryController) ensureSessionScoped(ctx *gin.Context, sessionID string) bool {
	if _, err := c.sessionSvc.GetSessionByIDStringScoped(ctx.Request.Context(), sessionID, sessionScopeFromCtx(ctx)); err != nil {
		writeSessionScopedError(ctx, err, "会话不存在")
		return false
	}
	return true
}

// AppendMessageRequest 追加消息
type AppendMessageRequest struct {
	SessionID  string `json:"session_id" binding:"required"`
	CustomerID string `json:"customer_id"`
	Role       string `json:"role" binding:"required"`
	Content    string `json:"content" binding:"required"`
}

// @Summary 追加消息
// @Tags      dialogue-memory
// @Router    /api/memory/messages [post]
// AppendMessage 追加消息
func (c *DialogueMemoryController) AppendMessage(ctx *gin.Context) {
	var req AppendMessageRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id、role、content 均为必填，customer_id 可选")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
	// customer_id 会写进记忆行并按客户聚合查询：指到别人名下同样要把数据写歪。
	if strings.TrimSpace(req.CustomerID) != "" && !requireCustomerRowScope(ctx, req.CustomerID) {
		return
	}
	err := c.svc.AppendMessage(ctx.Request.Context(), req.SessionID, req.CustomerID, dto.Message{
		Role:      req.Role,
		Content:   req.Content,
		Timestamp: time.Now(),
	})
	if err != nil {
		replyMemoryError(ctx, err, "追加消息失败")
		return
	}
	response.Success(ctx, nil, "追加成功")
}

// @Summary      查询会话短期记忆
// @Tags      dialogue-memory
// @Router    /api/memory/short [get]
// ShortTerm 短期记忆
func (c *DialogueMemoryController) ShortTerm(ctx *gin.Context) {
	sessionID := strings.TrimSpace(ctx.Query("session_id"))
	if sessionID == "" {
		response.Error(ctx, http.StatusBadRequest, "session_id 必填")
		return
	}
	if !c.ensureSessionScoped(ctx, sessionID) {
		return
	}
	msgs, err := c.svc.GetShortTermMemory(ctx.Request.Context(), sessionID)
	if err != nil {
		replyMemoryError(ctx, err, "查询短期记忆失败")
		return
	}
	response.Success(ctx, msgs, "查询成功")
}

// @Summary      查询客户长期记忆
// @Tags      dialogue-memory
// @Router    /api/memory/long [get]
// LongTerm 长期记忆
func (c *DialogueMemoryController) LongTerm(ctx *gin.Context) {
	sessionID := strings.TrimSpace(ctx.Query("session_id"))
	if sessionID == "" {
		response.Error(ctx, http.StatusBadRequest, "session_id 必填")
		return
	}
	if !c.ensureSessionScoped(ctx, sessionID) {
		return
	}
	mem, err := c.svc.GetLongTermMemory(ctx.Request.Context(), sessionID)
	if err != nil {
		replyMemoryError(ctx, err, "查询长期记忆失败")
		return
	}
	response.Success(ctx, mem, "查询成功")
}

// UpdateKeyFactsRequest 更新事实
type UpdateKeyFactsRequest struct {
	SessionID string            `json:"session_id" binding:"required"`
	Facts     map[string]string `json:"facts" binding:"required"`
}

// @Summary      更新客户关键事实
// @Tags      dialogue-memory
// @Router    /api/memory/facts [post]
// UpdateKeyFacts 更新关键事实
func (c *DialogueMemoryController) UpdateKeyFacts(ctx *gin.Context) {
	var req UpdateKeyFactsRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id 与 facts（字符串字典）均为必填")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
	err := c.svc.UpdateKeyFacts(ctx.Request.Context(), req.SessionID, req.Facts)
	if err != nil {
		replyMemoryError(ctx, err, "更新关键事实失败")
		return
	}
	response.Success(ctx, nil, "更新成功")
}

// RecordObjectionRequest 记录异议
type RecordObjectionRequest struct {
	SessionID     string `json:"session_id" binding:"required"`
	ObjectionType string `json:"objection_type" binding:"required"`
	Content       string `json:"content" binding:"required"`
}

// @Summary 记录异议
// @Tags      dialogue-memory
// @Router    /api/memory/objections [post]
// RecordObjection 记录异议
func (c *DialogueMemoryController) RecordObjection(ctx *gin.Context) {
	var req RecordObjectionRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id、objection_type、content 均为必填")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
	err := c.svc.RecordObjection(ctx.Request.Context(), req.SessionID, req.ObjectionType, req.Content)
	if err != nil {
		replyMemoryError(ctx, err, "记录异议失败")
		return
	}
	response.Success(ctx, nil, "记录成功")
}

// UpdatePurchaseIntentRequest 购买意向
type UpdatePurchaseIntentRequest struct {
	SessionID string `json:"session_id" binding:"required"`
	Level     string `json:"level" binding:"required"`
}

// @Summary      更新客户购买意向
// @Tags      dialogue-memory
// @Router    /api/memory/purchase-intent [post]
// UpdatePurchaseIntent 更新购买意向
func (c *DialogueMemoryController) UpdatePurchaseIntent(ctx *gin.Context) {
	var req UpdatePurchaseIntentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id 与 level 均为必填")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
	err := c.svc.UpdatePurchaseIntent(ctx.Request.Context(), req.SessionID, req.Level)
	if err != nil {
		replyMemoryError(ctx, err, "更新购买意向失败")
		return
	}
	response.Success(ctx, nil, "更新成功")
}

// RecordIntentRequest 意图轨迹
type RecordIntentRequest struct {
	SessionID  string `json:"session_id" binding:"required"`
	IntentType string `json:"intent_type" binding:"required"`
}

// @Summary 记录意图
// @Tags      dialogue-memory
// @Router    /api/memory/intent-trail [post]
// RecordIntent 记录意图
func (c *DialogueMemoryController) RecordIntent(ctx *gin.Context) {
	var req RecordIntentRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id 与 intent_type 均为必填")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
	err := c.svc.RecordIntent(ctx.Request.Context(), req.SessionID, req.IntentType)
	if err != nil {
		replyMemoryError(ctx, err, "记录意图失败")
		return
	}
	response.Success(ctx, nil, "记录成功")
}

// RecordSOPRequest 记录SOP
type RecordSOPRequest struct {
	SessionID string `json:"session_id" binding:"required"`
	SOPName   string `json:"sop_name" binding:"required"`
}

// @Summary 记录 SOP
// @Tags      dialogue-memory
// @Router    /api/memory/sop-history [post]
// RecordSOP 记录 SOP
func (c *DialogueMemoryController) RecordSOP(ctx *gin.Context) {
	var req RecordSOPRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id 与 sop_name 均为必填")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
	err := c.svc.RecordSOP(ctx.Request.Context(), req.SessionID, req.SOPName)
	if err != nil {
		replyMemoryError(ctx, err, "记录 SOP 失败")
		return
	}
	response.Success(ctx, nil, "记录成功")
}

// @Summary      构建对话记忆上下文
// @Tags      dialogue-memory
// @Router    /api/memory/context [get]
// BuildContext 上下文
func (c *DialogueMemoryController) BuildContext(ctx *gin.Context) {
	sessionID := ctx.Query("session_id")
	customerID := ctx.Query("customer_id")
	// session_id 有值时会话行是权威（记忆按会话键存放）；只有 customer_id 时
	// 按客户行级隔离判定。两者都空时行为不变（取不到任何记忆）。
	if sessionID != "" {
		if !c.ensureSessionScoped(ctx, sessionID) {
			return
		}
	} else if customerID != "" {
		if !requireCustomerRowScope(ctx, customerID) {
			return
		}
	}
	s, err := c.svc.BuildContext(ctx.Request.Context(), sessionID, customerID)
	if err != nil {
		replyMemoryError(ctx, err, "构建记忆上下文失败")
		return
	}
	response.Success(ctx, gin.H{"context": s}, "查询成功")
}

// @Summary      客户会话列表
// @Tags      dialogue-memory
// @Router    /api/memory/list [get]
// Stats 客户会话列表
func (c *DialogueMemoryController) Stats(ctx *gin.Context) {
	customerID := strings.TrimSpace(ctx.Query("customer_id"))
	// 记忆按客户聚合，customer_id 必须落在调用者可见的行范围内（超管除外）。
	if customerID != "" && !requireCustomerRowScope(ctx, customerID) {
		return
	}
	pageSize := memoryPageSize(ctx)
	page := memoryPage(ctx)
	mems, total, err := c.svc.ListByCustomerIDPaged(ctx.Request.Context(), customerID, page, pageSize)
	if err != nil {
		replyMemoryError(ctx, err, "获取记忆列表失败")
		return
	}
	// 分页器画在页面上就必须真的分页：此前恒回 page=1、只带 limit 不带 offset，
	// 翻到第 2 页拿到的还是第 1 页数据。
	response.SuccessWithPage(ctx, mems, int64(page), int64(pageSize), total)
}

// replyMemoryError 对话记忆统一错误出口：not found → 404，其余交 HandleDBError。
// 原先 10 个 handler 都把 err.Error() 当 fallback 直出，会把仓储/驱动原文暴露给前端。
func replyMemoryError(ctx *gin.Context, err error, fallback string) {
	if err == nil {
		return
	}
	if errhttp.IsNotFoundError(err) {
		response.NotFound(ctx, fallback)
		return
	}
	errhttp.HandleDBError(ctx, err, fallback)
}

// memoryPage 归一化页码：缺省 1，非法值回落 1。
func memoryPage(ctx *gin.Context) int {
	raw := strings.TrimSpace(ctx.Query("page"))
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// memoryPageSize 归一化分页条数：缺省 20，上限 100。
func memoryPageSize(ctx *gin.Context) int {
	raw := strings.TrimSpace(ctx.Query("page_size"))
	if raw == "" {
		raw = strings.TrimSpace(ctx.Query("limit"))
	}
	size, _ := strconv.Atoi(raw)
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	return size
}

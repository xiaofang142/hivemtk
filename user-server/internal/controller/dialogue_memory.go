package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type DialogueMemoryController struct {
	svc        *service.DialogueMemoryService
	sessionSvc *service.CustomerSessionService
}

func NewDialogueMemoryController(svc *service.DialogueMemoryService) *DialogueMemoryController {
	return &DialogueMemoryController{
		svc:        svc,
		sessionSvc: service.NewCustomerSessionService(),
	}
}

func dialogueMemoryScope(ctx *gin.Context) (service.SessionScope, bool) {
	scope := sessionScopeFromCtx(ctx)
	request := ctx.Request.Context()
	if _, ok := tenant.FromContext(request); !ok || tenant.IsSystemScope(request) || strings.TrimSpace(scope.Role) == "" || scope.UserID == 0 {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return scope, false
	}
	return scope, true
}

func (c *DialogueMemoryController) readSessionMemory(ctx *gin.Context) *model.DialogueMemory {
	sessionID := strings.TrimSpace(ctx.Query("session_id"))
	if sessionID == "" {
		response.Error(ctx, http.StatusBadRequest, "session_id 必填")
		return nil
	}
	scope, ok := dialogueMemoryScope(ctx)
	if !ok {
		return nil
	}
	session, err := c.sessionSvc.GetSessionByIDStringScoped(ctx.Request.Context(), sessionID, scope)
	if errors.Is(err, service.ErrSessionForbidden) {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return nil
	}
	if err != nil {
		replyMemoryError(ctx, err, "会话不存在")
		return nil
	}
	memory, err := c.svc.GetLongTermMemory(ctx.Request.Context(), session.SessionID)
	if err != nil {
		replyMemoryError(ctx, err, "查询长期记忆失败")
		return nil
	}
	legacyProfile := memory.CustomerID != "" && memory.CustomerID != session.UserID && memory.CustomerID != session.OneID
	if legacyProfile && !requireCustomerRowScope(ctx, memory.CustomerID) {
		return nil
	}
	return memory
}

func (c *DialogueMemoryController) ensureSessionScoped(ctx *gin.Context, sessionID string) bool {
	if _, err := c.sessionSvc.GetSessionByIDStringScoped(ctx.Request.Context(), sessionID, sessionScopeFromCtx(ctx)); err != nil {
		writeSessionScopedError(ctx, err, "会话不存在")
		return false
	}
	return true
}

type AppendMessageRequest struct {
	SessionID  string `json:"session_id" binding:"required"`
	CustomerID string `json:"customer_id"`
	Role       string `json:"role" binding:"required"`
	Content    string `json:"content" binding:"required"`
}

// @Summary 追加消息
// @Tags      dialogue-memory
// @Router    /api/memory/messages [post]
func (c *DialogueMemoryController) AppendMessage(ctx *gin.Context) {
	var req AppendMessageRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：session_id、role、content 均为必填，customer_id 可选")
		return
	}
	if !c.ensureSessionScoped(ctx, req.SessionID) {
		return
	}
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
func (c *DialogueMemoryController) ShortTerm(ctx *gin.Context) {
	memory := c.readSessionMemory(ctx)
	if memory == nil {
		return
	}
	msgs, err := c.svc.GetShortTermMemory(ctx.Request.Context(), memory.SessionID)
	if err != nil {
		replyMemoryError(ctx, err, "查询短期记忆失败")
		return
	}
	response.Success(ctx, msgs, "查询成功")
}

// @Summary      查询客户长期记忆
// @Tags      dialogue-memory
// @Router    /api/memory/long [get]
func (c *DialogueMemoryController) LongTerm(ctx *gin.Context) {
	mem := c.readSessionMemory(ctx)
	if mem == nil {
		return
	}
	response.Success(ctx, mem, "查询成功")
}

type UpdateKeyFactsRequest struct {
	SessionID string            `json:"session_id" binding:"required"`
	Facts     map[string]string `json:"facts" binding:"required"`
}

// @Summary      更新客户关键事实
// @Tags      dialogue-memory
// @Router    /api/memory/facts [post]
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

type RecordObjectionRequest struct {
	SessionID     string `json:"session_id" binding:"required"`
	ObjectionType string `json:"objection_type" binding:"required"`
	Content       string `json:"content" binding:"required"`
}

// @Summary 记录异议
// @Tags      dialogue-memory
// @Router    /api/memory/objections [post]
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

type UpdatePurchaseIntentRequest struct {
	SessionID string `json:"session_id" binding:"required"`
	Level     string `json:"level" binding:"required"`
}

// @Summary      更新客户购买意向
// @Tags      dialogue-memory
// @Router    /api/memory/purchase-intent [post]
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

type RecordIntentRequest struct {
	SessionID  string `json:"session_id" binding:"required"`
	IntentType string `json:"intent_type" binding:"required"`
}

// @Summary 记录意图
// @Tags      dialogue-memory
// @Router    /api/memory/intent-trail [post]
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

type RecordSOPRequest struct {
	SessionID string `json:"session_id" binding:"required"`
	SOPName   string `json:"sop_name" binding:"required"`
}

// @Summary 记录 SOP
// @Tags      dialogue-memory
// @Router    /api/memory/sop-history [post]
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
func (c *DialogueMemoryController) BuildContext(ctx *gin.Context) {
	memory := c.readSessionMemory(ctx)
	if memory == nil {
		return
	}
	s, err := c.svc.BuildSessionContext(ctx.Request.Context(), memory)
	if err != nil {
		replyMemoryError(ctx, err, "构建记忆上下文失败")
		return
	}
	response.Success(ctx, gin.H{"context": s}, "查询成功")
}

// @Summary      客户会话列表
// @Tags      dialogue-memory
// @Router    /api/memory/list [get]
func (c *DialogueMemoryController) Stats(ctx *gin.Context) {
	scope, ok := dialogueMemoryScope(ctx)
	if !ok {
		return
	}
	pageSize := memoryPageSize(ctx)
	page := memoryPage(ctx)
	mems, total, err := c.svc.ListVisibleMemories(ctx.Request.Context(), scope, ctx.Query("customer_id"), page, pageSize)
	if err != nil {
		replyMemoryError(ctx, err, "获取记忆列表失败")
		return
	}
	response.SuccessWithPage(ctx, mems, int64(page), int64(pageSize), total)
}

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

func memoryPage(ctx *gin.Context) int {
	raw := strings.TrimSpace(ctx.Query("page"))
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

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

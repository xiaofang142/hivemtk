package controller

import (
	"context"
	"errors"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type customerRecordPermissionResolver interface {
	Resolve(context.Context, uint) (service.CustomerDataScope, error)
}

// Customer360Controller 客户 360° 视图控制器
//
// 通过以下三个 service 访问数据：
//   - UserTagService       用户标签（user_tags 表）
//   - UserProfileService   客户档案（users 表）
//   - TagRuleService       自动标签规则（customer_tags 表）
type Customer360Controller struct {
	customer360Service *service.Customer360Service
	permission         customerRecordPermissionResolver
	userTagSvc         *service.UserTagService
	userProfileSvc     *service.UserProfileService
	tagRuleSvc         *service.TagRuleService
}

// NewCustomer360Controller 创建客户 360° 视图控制器（主服务由装配点注入）
func NewCustomer360Controller(customer360Service *service.Customer360Service) *Customer360Controller {
	return &Customer360Controller{
		customer360Service: customer360Service,
		permission:         service.NewCustomerPermissionService(),
		userTagSvc:         service.NewUserTagService(),
		userProfileSvc:     service.NewUserProfileService(),
		tagRuleSvc:         service.NewTagRuleService(),
	}
}

// replyCustomer360Error 统一客户 360 的错误出口。
// 原来多数 handler 对任何错误都回 404 + err.Error()，DB 抖动会被伪装成
// 「客户不存在」，同时把英文/驱动错误原文透给前端。
func replyCustomer360Error(ctx *gin.Context, err error, fallback string) {
	if errors.Is(err, service.ErrCRMCustomerForbidden) {
		response.Error(ctx, http.StatusForbidden, response.ErrPermissionDenied)
		return
	}
	if errors.Is(err, service.ErrCustomerForbidden) {
		// 行级隔离拒绝（2026-11-15 审计 H-1）：与 DataScopeGuard 的 403 同档，
		// 文案按会话域既有口径，不区分「没这行」和「不是你的行」。
		response.Error(ctx, http.StatusForbidden, service.ErrCustomerForbidden.Error())
		return
	}
	if errors.Is(err, service.ErrCustomerNotFound) || errhttp.IsNotFoundError(err) {
		response.NotFound(ctx, "客户不存在")
		return
	}
	errhttp.HandleDBError(ctx, err, fallback)
}

// customerRecordView 在读取档案及其关联资料之前解析 CRM 配对权限。
func (c *Customer360Controller) customerRecordView(ctx *gin.Context, id string) (*service.Customer360DTO, error) {
	uid := getUserIDFromContext(ctx)
	if uid == 0 || c.permission == nil {
		return nil, service.ErrCRMCustomerForbidden
	}
	scope, err := c.permission.Resolve(ctx.Request.Context(), uid)
	if err != nil {
		return nil, err
	}
	return c.customer360Service.GetCustomer360ByCustomerIDScoped(ctx.Request.Context(), scope, id)
}

// customerScopeFromCtx 从登录态组装客户域数据隔离身份（与会话域 sessionScopeFromCtx 同形）。
func customerScopeFromCtx(ctx *gin.Context) service.SessionScope {
	return service.SessionScope{
		Role:   ctx.GetString("role"),
		UserID: getUserIDFromContext(ctx),
	}
}

// @Summary      获取客户 360° 视图
// @Tags      customer360
// @Router    /api/customer-360 [get]
// GetCustomer360 获取客户 360° 视图
func (c *Customer360Controller) GetCustomer360(ctx *gin.Context) {
	userID := ctx.Query("user_id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}

	dto, err := c.customer360Service.GetCustomer360(ctx.Request.Context(), userID, customerScopeFromCtx(ctx))
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户 360 视图失败")
		return
	}

	response.Success(ctx, dto, "获取成功")
}

// @Summary      分页查询客户列表（支持平台/活跃度/购买力筛选）
// @Tags      customer360
// @Router    /api/customer-360/list [get]
// GetCustomerList 获取客户列表
func (c *Customer360Controller) GetCustomerList(ctx *gin.Context) {
	page := 1
	pageSize := 20

	if p := ctx.Query("page"); p != "" {
		if n, err := strconv.Atoi(p); err == nil && n > 0 {
			page = n
		}
	}

	if ps := ctx.Query("page_size"); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil && n > 0 {
			pageSize = n
			if pageSize > 100 {
				pageSize = 100
			}
		}
	}

	filters := crmCustomerFilters(ctx)
	if groupCode := ctx.Query("group_code"); groupCode != "" {
		filters["group_code"] = groupCode
	}
	if activityLevel := ctx.Query("activity_level"); activityLevel != "" {
		filters["activity_level"] = activityLevel
	}
	if purchasePower := ctx.Query("purchase_power"); purchasePower != "" {
		filters["purchase_power"] = purchasePower
	}
	if sourceChannel := strings.TrimSpace(ctx.Query("source_channel")); sourceChannel != "" {
		filters["source_channel"] = sourceChannel
	}

	result, total, err := c.customer360Service.GetCustomerListScoped(ctx.Request.Context(), page, pageSize, filters, getUserIDFromContext(ctx))
	if err != nil {
		replyCRMResourceError(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      result,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

// @Summary      获取客户基本信息与用户画像（快速接口）
// @Tags      customer360
// @Router    /api/customer-360/basic [get]
// GetCustomerBasicInfo 获取客户基本信息（快速接口）
func (c *Customer360Controller) GetCustomerBasicInfo(ctx *gin.Context) {
	userID := ctx.Query("user_id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}

	dto, err := c.customer360Service.GetCustomer360(ctx.Request.Context(), userID, customerScopeFromCtx(ctx))
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户 360 视图失败")
		return
	}

	response.Success(ctx, gin.H{
		"basic_info":   dto.BasicInfo,
		"user_profile": dto.UserProfile,
	}, "获取成功")
}

// @Summary      获取客户会话与互动统计
// @Tags      customer360
// @Router    /api/customer-360/stats [get]
// GetCustomerStats 获取客户统计信息
func (c *Customer360Controller) GetCustomerStats(ctx *gin.Context) {
	userID := ctx.Query("user_id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}

	dto, err := c.customer360Service.GetCustomer360(ctx.Request.Context(), userID, customerScopeFromCtx(ctx))
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户 360 视图失败")
		return
	}

	response.Success(ctx, gin.H{
		"session_stats":     dto.SessionStats,
		"interaction_stats": dto.InteractionStats,
	}, "获取成功")
}

// @Summary      获取客户会话历史
// @Tags      customer360
// @Router    /api/customer-360/sessions [get]
// GetCustomerSessions 获取客户会话历史
func (c *Customer360Controller) GetCustomerSessions(ctx *gin.Context) {
	userID := ctx.Query("user_id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}

	dto, err := c.customer360Service.GetCustomer360(ctx.Request.Context(), userID, customerScopeFromCtx(ctx))
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户 360 视图失败")
		return
	}

	response.Success(ctx, gin.H{
		"session_history": dto.SessionHistory,
		"total":           len(dto.SessionHistory),
	}, "获取成功")
}

// @Summary      获取客户行为事件流水
// @Tags      customer360
// @Router    /api/customer-360/events [get]
// GetCustomerEvents 获取客户行为事件流水（前端 GET /api/customer-360/events?user_id=&limit=）
func (c *Customer360Controller) GetCustomerEvents(ctx *gin.Context) {
	customerID := ctx.Query("user_id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}
	limit := 50
	if v, err := strconv.Atoi(ctx.Query("limit")); err == nil && v > 0 {
		limit = v
	}

	events, err := c.customer360Service.GetCustomerEventsScoped(ctx.Request.Context(), customerID, limit, customerScopeFromCtx(ctx))
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户行为事件失败")
		return
	}

	response.Success(ctx, gin.H{
		"events": events,
		"total":  len(events),
	}, "获取成功")
}

// @Summary      获取客户订单列表
// @Tags      customer360
// @Router    /api/customer-360/orders [get]
func (c *Customer360Controller) GetCustomerOrders(ctx *gin.Context) {
	replyCustomerOrders(ctx, c.permission, ctx.Query("user_id"))
}

// @Summary      获取客户消息记录
// @Tags      customer360
// @Router    /api/customer-360/messages [get]
func (c *Customer360Controller) GetCustomerMessages(ctx *gin.Context) {
	userID := strings.TrimSpace(ctx.Query("user_id"))
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}
	query, ok := customerMessageQuery(ctx)
	if !ok {
		return
	}
	page, err := c.customer360Service.GetCustomerMessages(ctx.Request.Context(), userID, customerScopeFromCtx(ctx), query)
	replyCustomerMessages(ctx, page, err)
}

// @Summary      整体替换客户标签集
// @Tags      customer360
// @Router    /api/customer-360/tags [put]
// UpdateCustomerTags 更新客户标签
func (c *Customer360Controller) UpdateCustomerTags(ctx *gin.Context) {
	userID := ctx.Query("user_id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}

	var req struct {
		Tags *[]string `json:"tags"`
	}

	if err := ctx.ShouldBindJSON(&req); err != nil || req.Tags == nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请求体必须是 {\"tags\": [\"标签1\", \"标签2\"]}，tags 为字符串数组（传空数组表示清空标签）")
		return
	}

	c.changeCustomerTags(ctx, userID, "replace", *req.Tags, "更新成功")
}

// @Summary      获取客户标签列表
// @Tags      customer360
// @Router    /api/customer-360/tags [get]
// GetCustomerTags 获取客户标签
func (c *Customer360Controller) GetCustomerTags(ctx *gin.Context) {
	userID := ctx.Query("user_id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少 user_id 参数")
		return
	}

	scope, ok := c.customerTagScope(ctx)
	if !ok {
		return
	}
	view, err := c.customer360Service.CustomerTagsScoped(ctx.Request.Context(), scope, userID)
	if err != nil {
		replyCustomer360Error(ctx, err, "获取标签失败")
		return
	}

	tags, profileTags, manualTags, importTags := view.Tags, view.ProfileTags, view.ManualTags, view.ImportTags
	if len(tags) == 0 {
		legacyTags, legacyErr := c.userTagSvc.GetUserTags(ctx.Request.Context(), userID)
		if legacyErr == nil {
			tags = legacyTags
			profileTags = []string{}
			manualTags = legacyTags
			importTags = []string{}
		}
	}
	if tags == nil {
		tags = []string{}
	}
	if manualTags == nil {
		manualTags = []string{}
	}
	if profileTags == nil {
		profileTags = []string{}
	}
	if importTags == nil {
		importTags = []string{}
	}
	profileTagEvidence, err := c.customer360Service.CustomerTagEvidenceByKey(ctx.Request.Context(), userID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取标签证据失败")
		return
	}

	response.Success(ctx, gin.H{
		"user_id":              userID,
		"tags":                 tags,
		"profile_tags":         profileTags,
		"manual_tags":          manualTags,
		"import_tags":          importTags,
		"profile_tag_evidence": profileTagEvidence,
	}, "获取成功")
}

// @Summary      按客户 ID 获取 360° 视图（路径参数版）
// @Tags      customer360
// @Router    /api/customer/360/{id} [get]
// GetCustomer360ByID 通过路径参数 :id 获取客户 360° 视图（兼容前端 /api/customer/360/:id）
func (c *Customer360Controller) GetCustomer360ByID(ctx *gin.Context) {
	userID := ctx.Param("id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	dto, err := c.customerRecordView(ctx, userID)
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户 360 视图失败")
		return
	}

	response.Success(ctx, dto, "获取成功")
}

// AddCustomerTag 添加客户标签（兼容前端 POST /api/customer/:id/tags）
// @Summary 添加客户标签
// @Description 给客户追加一个标签，返回追加后的全部标签；请求体是单数字段 tag，不是标签数组
// @Tags CDP-客户管理
// @Accept json
// @Produce json
// @Param id path string true "客户 ID"
// @Param request body object{tag=string} true "单个标签"
// @Success 200 {object} object{message=string} "添加成功"
// @Router /api/customer/{id}/tags [post]
func (c *Customer360Controller) AddCustomerTag(ctx *gin.Context) {
	userID := ctx.Param("id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	var req struct {
		Tag string `json:"tag" binding:"required"`
	}
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	c.changeCustomerTags(ctx, userID, "add", []string{req.Tag}, "添加成功")
}

// @Summary 移除客户标签（兼容前端 DELETE /api/customer/:id/tags/:tag）
// @Tags      customer360
// @Router    /api/customer/{id}/tags/{tag} [delete]
// RemoveCustomerTag 移除客户标签（兼容前端 DELETE /api/customer/:id/tags/:tag）
func (c *Customer360Controller) RemoveCustomerTag(ctx *gin.Context) {
	userID := ctx.Param("id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	tagName := ctx.Param("tag")
	if tagName == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少标签名称")
		return
	}

	c.changeCustomerTags(ctx, userID, "remove", []string{tagName}, "移除成功")
}

// GetCustomerDetail 获取客户详情（兼容前端 GET /api/customer/:id）
// @Summary 获取客户详情
// @Description 按客户 ID 返回客户 360° 视图；前端 GET /api/customer/:id 打的是这里
// @Tags CDP-客户管理
// @Produce json
// @Security BearerAuth
// @Param id path string true "客户 ID"
// @Success 200 {object} object{data=service.Customer360DTO} "获取成功"
// @Failure 404 {object} object{code=string,message=string} "客户不存在"
// @Router /api/customer/{id} [get]
func (c *Customer360Controller) GetCustomerDetail(ctx *gin.Context) {
	userID := ctx.Param("id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	dto, err := c.customerRecordView(ctx, userID)
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户详情失败")
		return
	}

	response.Success(ctx, dto, "获取成功")
}

// @Summary      更新客户资料（姓名/邮箱/电话/状态）
// @Tags      customer360
// @Router    /api/customer/{id} [put]
// UpdateCustomer 更新客户信息（兼容前端 PUT /api/customer/:id）
func (c *Customer360Controller) UpdateCustomer(ctx *gin.Context) {
	userID := ctx.Param("id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	var raw map[string]any
	if err := ctx.ShouldBindJSON(&raw); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	input := service.UserUpdateInput{}
	if v, ok := raw["real_name"].(string); ok && v != "" {
		input.RealName = &v
	}
	if v, ok := raw["email"].(string); ok {
		input.Email = &v
	}
	if v, ok := raw["phone"].(string); ok {
		input.Phone = &v
	}
	if v, ok := raw["status"].(float64); ok {
		status := int(v)
		input.Status = &status
	}

	view, err := c.userProfileSvc.UpdateUserByID(ctx.Request.Context(), userID, input)
	if err != nil {
		if err.Error() == "客户不存在" {
			response.Error(ctx, http.StatusNotFound, err.Error())
		} else if err.Error() == "没有可更新的字段" {
			response.Error(ctx, http.StatusBadRequest, err.Error())
		} else {
			response.ErrorFromDB(ctx, err, "更新客户失败，请稍后重试")
		}
		return
	}

	dto, dtoErr := c.customer360Service.GetCustomer360ByCustomerID(ctx.Request.Context(), userID)
	if dtoErr != nil {
		response.Success(ctx, gin.H{
			"id":          view.ID,
			"username":    view.Username,
			"real_name":   view.RealName,
			"email":       view.Email,
			"phone":       view.Phone,
			"status":      view.Status,
			"update_time": view.UpdateTime,
		}, "更新成功")
		return
	}

	response.Success(ctx, dto, "更新成功")
}

// @Summary      获取客户行为记录（会话史+互动统计）
// @Tags      customer360
// @Router    /api/customer/{id}/behaviors [get]
// GetCustomerBehaviors 获取客户行为记录（兼容前端 GET /api/customer/:id/behaviors）
func (c *Customer360Controller) GetCustomerBehaviors(ctx *gin.Context) {
	userID := ctx.Param("id")
	if userID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	dto, err := c.customer360Service.GetCustomer360(ctx.Request.Context(), userID, customerScopeFromCtx(ctx))
	if err != nil {
		replyCustomer360Error(ctx, err, "获取客户 360 视图失败")
		return
	}

	response.Success(ctx, gin.H{
		"session_history":   dto.SessionHistory,
		"interaction_stats": dto.InteractionStats,
		"total":             len(dto.SessionHistory),
	}, "获取成功")
}

// @Summary      获取客户沟通记录（消息史）
// @Tags      customer360
// @Router    /api/customer/{id}/communications [get]
func (c *Customer360Controller) GetCustomerCommunications(ctx *gin.Context) {
	customerID := ctx.Param("id")
	if customerID == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少客户ID")
		return
	}

	query, ok := customerMessageQuery(ctx)
	if !ok {
		return
	}
	uid := getUserIDFromContext(ctx)
	if uid == 0 || c.permission == nil {
		replyCustomerMessages(ctx, nil, service.ErrCRMCustomerForbidden)
		return
	}
	scope, err := c.permission.Resolve(ctx.Request.Context(), uid)
	if err != nil {
		replyCustomerMessages(ctx, nil, err)
		return
	}
	page, err := c.customer360Service.GetCustomerCommunications(ctx.Request.Context(), customerID, scope, query)
	replyCustomerMessages(ctx, page, err)
}

// @Summary      获取自动标签规则列表
// @Tags      customer360
// @Router    /api/customer-360/tag-rules [get]
// ListTagRules 获取自动标签规则列表
// GET /api/customer-360/tag-rules
func (c *Customer360Controller) ListTagRules(ctx *gin.Context) {
	rules, err := c.tagRuleSvc.ListTagRules(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取标签规则失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{
		"items": rules,
		"total": len(rules),
	}, "获取成功")
}

type saveTagRuleRequest struct {
	ID       string         `json:"id"`
	Name     string         `json:"name" binding:"required"`
	Category string         `json:"category"`
	Rule     map[string]any `json:"rule"`
	Active   *bool          `json:"active"`
}

// @Summary      创建或更新自动标签规则
// @Tags      customer360
// @Router    /api/customer-360/tag-rules [post]
// SaveTagRule 创建或更新自动标签规则
// POST /api/customer-360/tag-rules
func (c *Customer360Controller) SaveTagRule(ctx *gin.Context) {
	var req saveTagRuleRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}
	result, err := c.tagRuleSvc.SaveTagRule(ctx.Request.Context(), service.SaveTagRuleInput{
		ID:       req.ID,
		Name:     req.Name,
		Category: req.Category,
		Rule:     req.Rule,
		Active:   req.Active,
	})
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "规则格式错误: "+err.Error())
		return
	}
	response.Success(ctx, result, "保存成功")
}

// @Summary      更新指定自动标签规则
// @Tags      customer360
// @Router    /api/customer-360/tag-rules/{id} [put]
// UpdateTagRule 更新指定自动标签规则
// PUT /api/customer-360/tag-rules/:id
func (c *Customer360Controller) UpdateTagRule(ctx *gin.Context) {
	id := ctx.Param("id")
	if id == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少规则ID")
		return
	}
	var req saveTagRuleRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误：请检查字段类型与必填项")
		return
	}
	result, err := c.tagRuleSvc.UpdateTagRule(ctx.Request.Context(), id, service.SaveTagRuleInput{
		ID:       id,
		Name:     req.Name,
		Category: req.Category,
		Rule:     req.Rule,
		Active:   req.Active,
	})
	if err != nil {
		if err.Error() == "规则不存在" {
			response.Error(ctx, http.StatusNotFound, err.Error())
		} else {
			response.Error(ctx, http.StatusBadRequest, "规则格式错误: "+err.Error())
		}
		return
	}
	response.Success(ctx, result, "更新成功")
}

// @Summary      删除自动标签规则
// @Tags      customer360
// @Router    /api/customer-360/tag-rules/{id} [delete]
// DeleteTagRule 删除自动标签规则
// DELETE /api/customer-360/tag-rules/:id
func (c *Customer360Controller) DeleteTagRule(ctx *gin.Context) {
	id := ctx.Param("id")
	if id == "" {
		response.Error(ctx, http.StatusBadRequest, "缺少规则ID")
		return
	}
	if err := c.tagRuleSvc.DeleteTagRule(ctx.Request.Context(), id); err != nil {
		response.ErrorFromDB(ctx, err, "删除失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"id": id}, "删除成功")
}

// @Summary      获取标签统计
// @Tags      customer360
// @Router    /api/customer-360/tag-stats [get]
// GetTagStats 获取标签统计
// GET /api/customer-360/tag-stats
func (c *Customer360Controller) GetTagStats(ctx *gin.Context) {
	stats, err := c.tagRuleSvc.GetTagStats(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取标签失败，请稍后重试")
		return
	}
	response.Success(ctx, stats, "获取成功")
}

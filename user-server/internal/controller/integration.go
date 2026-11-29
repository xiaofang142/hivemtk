package controller

import (
	"encoding/json"
	"errors"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/pagination"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// IntegrationController 第三方对接控制器
type IntegrationController struct {
	integrationService *service.IntegrationService
}

// NewIntegrationController 创建第三方对接控制器实例
func NewIntegrationController() *IntegrationController {
	return &IntegrationController{
		integrationService: service.NewIntegrationService(),
	}
}

// @Summary      创建平台集成账号
// @Tags      integration
// @Router    /api/integrations [post]
// CreateAccount 创建对接账号
func (c *IntegrationController) CreateAccount(ctx *gin.Context) {

	var req service.CreateIntegrationAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	account, err := c.integrationService.CreateIntegrationAccount(ctx.Request.Context(), &req)
	if HandleDBError(ctx, err, "创建对接账号") {
		return
	}
	maskIntegrationAccountCredential(account)

	response.Success(ctx, account, "创建成功")
}

func maskCredential(s string) string {
	if s == "" {
		return ""
	}
	if len(s) <= 4 {
		return "****"
	}
	return s[:2] + "****" + s[len(s)-2:]
}

// maskConfigJSON config 自由 JSON 的按键名脱敏（2026-11-17 审计 P2-1）：
// presets 里的 server_key 等签名密钥存在该列，整列明文回传可伪造对 ERP/电商侧的
// 签名调用。命中敏感键名的值打码，其余键保留（管理员仍能核对配置形状）；
// 非 JSON 或解析失败时整值打码，向拒的方向收。
func maskConfigJSON(raw string) string {
	if raw == "" {
		return ""
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil || obj == nil {
		return maskCredential(raw)
	}
	sensitive := map[string]bool{
		"key": true, "api_key": true, "apikey": true, "secret": true,
		"secret_key": true, "server_key": true, "token": true,
		"access_token": true, "app_secret": true, "password": true,
	}
	for k, v := range obj {
		if s, ok := v.(string); ok && sensitive[strings.ToLower(k)] {
			obj[k] = maskCredential(s)
		}
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return maskCredential(raw)
	}
	return string(out)
}

// maskIntegrationAccountCredential 对账号出参统一脱敏。
//
// 2026-11-29 审计 F-S029-03：Create/Update 曾把 service 返回的
// model.IntegrationAccount 原样回传，明文 api_key/api_secret/access_token/
// refresh_token/config 会重新进入浏览器内存、访问日志与 APM。GET 早在
// 2026-11-17 审计 P2-1 就已掩码，这里把四个出口（list/get/create/update）
// 收口成同一份掩码口径，避免新增写口时又漏。
func maskIntegrationAccountCredential(account *model.IntegrationAccount) {
	if account == nil {
		return
	}
	account.APISecret = maskCredential(account.APISecret)
	account.AccessToken = maskCredential(account.AccessToken)
	account.RefreshToken = maskCredential(account.RefreshToken)
	account.APIKey = maskCredential(account.APIKey)
	account.Config = maskConfigJSON(account.Config)
}

// @Summary      获取平台集成账号列表
// @Tags      integration
// @Router    /api/integrations [get]
func (c *IntegrationController) GetAccountList(ctx *gin.Context) {

	accounts, err := c.integrationService.GetIntegrationAccountList(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	for _, acc := range accounts {
		maskIntegrationAccountCredential(acc)
	}

	response.Success(ctx, accounts, "获取成功")
}

// @Summary      获取平台集成账号详情
// @Tags      integration
// @Router    /api/integrations/{id} [get]
// GetAccountByID 获取对接账号详情
func (c *IntegrationController) GetAccountByID(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	account, err := c.integrationService.GetIntegrationAccountByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.Error(ctx, http.StatusNotFound, err.Error())
		return
	}
	maskIntegrationAccountCredential(account)

	response.Success(ctx, account, "获取成功")
}

// @Summary      更新平台集成账号
// @Tags      integration
// @Router    /api/integrations/{id} [put]
// UpdateAccount 更新对接账号
func (c *IntegrationController) UpdateAccount(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	var req service.UpdateIntegrationAccountRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求参数错误："+err.Error())
		return
	}

	account, err := c.integrationService.UpdateIntegrationAccount(ctx.Request.Context(), uint(id), &req)
	if HandleDBError(ctx, err, "更新对接账号") {
		return
	}
	maskIntegrationAccountCredential(account)

	response.Success(ctx, account, "更新成功")
}

// @Summary      删除平台集成账号
// @Tags      integration
// @Router    /api/integrations/{id} [delete]
// DeleteAccount 删除对接账号
func (c *IntegrationController) DeleteAccount(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	if HandleDBError(ctx, c.integrationService.DeleteIntegrationAccount(ctx.Request.Context(), uint(id)), "删除对接账号") {
		return
	}

	response.Success(ctx, nil, "删除成功")
}

// @Summary      同步平台外部客户
// @Tags      integration
// @Router    /api/integrations/{id}/sync-customers [post]
// SyncCustomers 同步客户数据
func (c *IntegrationController) SyncCustomers(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	account, err := c.integrationService.GetIntegrationAccountByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.Error(ctx, http.StatusNotFound, err.Error())
		return
	}

	count, err := c.integrationService.SyncCustomers(ctx.Request.Context(), account)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{"count": count}, "同步成功")
}

// SyncOrders 同步订单数据
func (c *IntegrationController) SyncOrders(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	account, err := c.integrationService.GetIntegrationAccountByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.Error(ctx, http.StatusNotFound, err.Error())
		return
	}

	count, err := c.integrationService.SyncOrders(ctx.Request.Context(), account)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{"count": count}, "同步成功")
}

// @Summary      同步平台商品数据
// @Tags      integration
// @Router    /api/integrations/{id}/sync-products [post]
// SyncProducts 同步商品数据
func (c *IntegrationController) SyncProducts(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	account, err := c.integrationService.GetIntegrationAccountByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.Error(ctx, http.StatusNotFound, err.Error())
		return
	}

	count, err := c.integrationService.SyncProducts(ctx.Request.Context(), account)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{"count": count}, "同步成功")
}

// @Summary 测试对接账号连接
// @Tags      integration
// @Router    /api/integrations/{id}/test [post]
// TestIntegration 测试对接账号连接
func (c *IntegrationController) TestIntegration(ctx *gin.Context) {

	idStr := ctx.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 32)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "无效的账号 ID")
		return
	}

	account, err := c.integrationService.GetIntegrationAccountByID(ctx.Request.Context(), uint(id))
	if err != nil {
		response.Error(ctx, http.StatusNotFound, err.Error())
		return
	}

	if err := c.integrationService.TestConnection(ctx.Request.Context(), account); err != nil {
		response.Error(ctx, http.StatusBadRequest, "连接测试失败: "+err.Error())
		return
	}

	response.Success(ctx, gin.H{
		"account_id": account.ID,
		"platform":   account.Platform,
		"status":     "ok",
	}, "连接测试成功")
}

// @Summary      获取平台同步日志
// @Tags      integration
// @Router    /api/integration/sync-logs [get]
// GetSyncLogs 获取同步日志
func (c *IntegrationController) GetSyncLogs(ctx *gin.Context) {

	page, pageSize, err := pagination.Parse(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	logs, total, err := c.integrationService.GetSyncLogs(ctx.Request.Context(), page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      logs,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

// @Summary      获取平台外部客户列表
// @Tags      integration
// @Router    /api/integration/external-customers [get]
// GetExternalCustomers 获取外部客户列表
func (c *IntegrationController) GetExternalCustomers(ctx *gin.Context) {

	platform := ctx.Query("platform")
	page, pageSize, err := pagination.Parse(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	customers, total, err := c.integrationService.GetExternalCustomers(ctx.Request.Context(), platform, page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      customers,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

// @Summary      获取平台外部订单列表
// @Tags      integration
// @Router    /api/integration/external-orders [get]
// GetExternalOrders 获取外部订单列表
func (c *IntegrationController) GetExternalOrders(ctx *gin.Context) {

	platform := ctx.Query("platform")
	page, pageSize, err := pagination.Parse(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	orders, total, err := c.integrationService.GetExternalOrders(ctx.Request.Context(), platform, page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      orders,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

// @Summary      按客户获取平台外部订单
// @Tags      integration
// @Router    /api/integration/external-orders-by-customer [get]
// GetExternalOrdersByCustomer 按客户手机/姓名查询近期外部订单（客服 360 视图）
func (c *IntegrationController) GetExternalOrdersByCustomer(ctx *gin.Context) {
	phone := ctx.Query("phone")
	name := ctx.Query("name")
	if phone == "" && name == "" {
		response.Error(ctx, http.StatusBadRequest, "phone 与 name 至少提供一个")
		return
	}
	orders, err := c.integrationService.GetExternalOrdersByCustomer(ctx.Request.Context(), phone, name)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"list": orders, "count": len(orders)}, "获取成功")
}

// @Summary      已接收并处理
// @Tags      integration
// @Router    /api/integration/webhook/order/{platform} [post]
// ReceiveOrderWebhook 接收电商订单状态推送（近实时刷新本地订单镜像）。
// 仅接受平台侧推送；镜像为只读，客服不创建/履约订单。
//
// 两个入口共用本方法：公开 + HMAC 的新契约（/api/integration/webhook/order/:platform）
// 与 auth 组里的旧契约（/api/integration/order-webhook/:platform，已标 deprecation）。
// 因此下面按**入口**分流，而不是假设"一定是验签进来的"。
func (c *IntegrationController) ReceiveOrderWebhook(ctx *gin.Context) {
	platform := ctx.Param("platform")

	// 租户归属：旧 auth 入口已由 JWT 中间件绑定；公开入口在 on 模式下无绑定，
	// 先接受显式 tenant_code，再尝试由平台名自证（integration_accounts），
	// 两者都定不下来就拒绝 —— webhook_events/external_orders 都是租户表，
	// 无绑定 ctx 会被隔离闸 fail-closed，错误只会在深处冒出来。
	rctx, terr := publicWebhookTenantCtx(ctx)
	if terr != nil {
		response.Error(ctx, http.StatusBadRequest, "无法确定租户："+terr.Error())
		return
	}
	rctx, terr = c.integrationService.ResolveWebhookTenant(rctx, platform)
	if terr != nil {
		if errors.Is(terr, service.ErrTenantUnresolved) {
			response.Error(ctx, http.StatusBadRequest,
				"多租户模式下该回调无法确定租户，请在回调 URL 携带 tenant_code")
			return
		}
		logger.Errorf("[order-webhook] %v", terr)
		response.Error(ctx, http.StatusInternalServerError, "解析回调租户失败")
		return
	}
	// 验签在中间件里做，这里只做一次事后核对：公开入口的身份由路径前缀决定，
	// 而"这条路由挂了 guard"目前是注册处的约定 —— 约定会在有人新注册一条同类路由、
	// 或把 guard 挪走时失效。核对失败就当场拒，绝不把未验签的推送写成订单镜像。
	if strings.HasPrefix(ctx.FullPath(), middleware.OrderWebhookVerifiedPathPrefix) {
		if verified := ctx.GetString(middleware.VerifiedWebhookKey); verified != platform {
			logger.Warnf("[order-webhook] 公开入口缺少验签凭据：path=%s ctx平台=%q 参数平台=%q ⇒ 拒绝（路由是否挂了 guard 需排查）",
				ctx.FullPath(), verified, platform)
			response.Error(ctx, http.StatusForbidden, "回调未经签名校验")
			return
		}
	}
	var body map[string]any
	if err := ctx.ShouldBindJSON(&body); err != nil {
		response.Error(ctx, http.StatusBadRequest, "请求体解析失败："+err.Error())
		return
	}
	orderID, _ := body["order_id"].(string)
	status, _ := body["status"].(string)
	if orderID == "" {
		response.Error(ctx, http.StatusBadRequest, "order_id 不能为空")
		return
	}
	if status == "" {
		status = "unknown"
	}
	res, err := c.integrationService.UpsertOrderFromWebhook(rctx, platform, orderID, status, body)
	if err != nil {
		orderWebhookFailure(ctx, err)
		return
	}
	response.Success(ctx, gin.H{
		"platform": platform, "order_id": orderID, "status": status,
		"payment_present": res.PaymentPresent,
		"payment":         res.Payment,
	}, "已接收并处理")
}

// orderWebhookFailure 把订单回调这一腿的错误分档成 HTTP 状态码。
//
// 分档只有一把尺子：**渠道这一侧该怎么办**。
//   - 4xx ⇒ 重投同一份载荷永远修不好（改载荷、或先去处理那张应收），渠道应当停止重试并报警；
//   - 409 ⇒ 我们这边的数据与它报的对不上（单子作废了、这个流水号已经是另一笔钱了）。
//     与 400 分开是因为载荷本身没坏：修的是数据，改不动载荷；
//   - 503 ⇒ 回款腿没装配起来，这是部署的事，**渠道重投正是我们要的**（钱不能因为少配一个
//     构造函数就永远进不来）；
//   - 其余走 ErrorFromDB：ErrPaymentStatusStuck（钱已入账而状态没落）与真的存储故障都落 500，
//     前两类的处置动作都是"人工看这一笔"，绝不能被压成 4xx 让渠道以为不用重投了。
//
// 全部保留 err.Error() 原文：这一腿的文案里写着"镜像有没有动过"，
// 那是渠道决定重投是否安全的唯一依据。
func orderWebhookFailure(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrPaymentInputInvalid):
		response.Error(ctx, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrPaymentBillNotFound):
		response.Error(ctx, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrPaymentBillVoided),
		errors.Is(err, service.ErrPaymentRefReuse),
		errors.Is(err, service.ErrPaymentCurrencyMismatch),
		errors.Is(err, service.ErrPaymentAlreadyReversed),
		errors.Is(err, service.ErrPaymentNothingToReverse):
		response.Error(ctx, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrPaymentServiceUnavailable):
		response.Error(ctx, http.StatusServiceUnavailable, err.Error())
	default:
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
	}
}

// @Summary      第三方对接模板列表（integration_templates 表）
// @Tags      integration
// @Router    /api/integrations/templates [get]
// GetTemplates 第三方对接模板列表（integration_templates 表）
// GET /api/integrations/templates?platform=dingtalk&category=erp&page=1&page_size=20
func (c *IntegrationController) GetTemplates(ctx *gin.Context) {
	platform := ctx.Query("platform")
	category := ctx.Query("category")
	var enabled *bool
	if v := ctx.Query("enabled"); v != "" {
		b := v == "true"
		enabled = &b
	}
	page, pageSize, err := pagination.Parse(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	tplSvc := service.NewIntegrationTemplateService()
	templates, total, err := tplSvc.List(ctx.Request.Context(), platform, category, enabled, page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取模板列表失败")
		return
	}
	response.SuccessWithPage(ctx, templates, int64(page), int64(pageSize), total)
}

// @Summary      获取平台商品类目
// @Tags      integration
// @Router    /api/integrations/categories [get]
// GetCategories 对接模板分类分组（从 integration_templates 聚合 distinct category）
// GET /api/integrations/categories
func (c *IntegrationController) GetCategories(ctx *gin.Context) {
	tplSvc := service.NewIntegrationTemplateService()
	all, err := tplSvc.ListBuiltIn(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "获取分类失败")
		return
	}

	type catItem struct {
		Category  string   `json:"category"`
		Label     string   `json:"label"`
		Count     int      `json:"count"`
		Platforms []string `json:"platforms"`
	}
	catMap := make(map[string]*catItem)
	for _, t := range all {
		cat, ok := catMap[t.Category]
		if !ok {
			cat = &catItem{Category: t.Category, Label: categoryLabel(t.Category), Platforms: []string{}}
			catMap[t.Category] = cat
		}
		cat.Count++
		found := false
		for _, p := range cat.Platforms {
			if p == t.Platform {
				found = true
				break
			}
		}
		if !found {
			cat.Platforms = append(cat.Platforms, t.Platform)
		}
	}
	result := make([]catItem, 0, len(catMap))
	for _, v := range catMap {
		result = append(result, *v)
	}
	response.Success(ctx, result, "获取成功")
}

func categoryLabel(cat string) string {
	labels := map[string]string{
		model.CategoryERP:     "ERP 企业资源计划",
		model.CategoryCRM:     "CRM 客户关系管理",
		model.CategoryHR:      "HR 人力资源",
		model.CategoryFinance: "Finance 财务管理",
	}
	if l, ok := labels[cat]; ok {
		return l
	}
	return cat
}

// @Summary      获取平台外部商品列表
// @Tags      integration
// @Router    /api/integration/external-products [get]
// GetExternalProducts 获取外部商品列表
func (c *IntegrationController) GetExternalProducts(ctx *gin.Context) {

	platform := ctx.Query("platform")
	page, pageSize, err := pagination.Parse(ctx)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}

	products, total, err := c.integrationService.GetExternalProducts(ctx.Request.Context(), platform, page, pageSize)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}

	response.Success(ctx, gin.H{
		"list":      products,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "获取成功")
}

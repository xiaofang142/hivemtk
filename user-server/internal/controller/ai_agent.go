package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/config"
	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type AIAgentController struct {
	svc    *service.AIAgentService
	engine *service.SalesEngine
}

func NewAIAgentControllerWithService(svc *service.AIAgentService) *AIAgentController {
	return &AIAgentController{svc: svc}
}

func (ctrl *AIAgentController) SetSalesEngine(engine *service.SalesEngine) {
	ctrl.engine = engine
}

func (ctrl *AIAgentController) RegisterRoutes(router *gin.RouterGroup) {
	g := router.Group("/ai-agents")
	{
		// 读侧对登录态开放（aiAgent 列表/详情是 staff 可见页面）；
		// 2026-11-29 S026-02（BFLA）：写侧此前只要求登录，任意 staff/customer_service
		// 都能创建/改写/停用/删除回答真实客户的智能体。菜单注册表里
		// aiAgentCreate 本就是 admin 专属（model/menu.go），这里按同一口径收口，
		// 与同文件 channel-agent-bindings 的 A-8 写法一致。
		g.GET("", ctrl.List)
		g.GET("/by-code", ctrl.FindByCode)
		g.GET("/:id", ctrl.Get)
		g.POST("", middleware.RequireAdminMiddleware(), ctrl.Create)
		g.PUT("/:id", middleware.RequireAdminMiddleware(), ctrl.Update)
		g.DELETE("/:id", middleware.RequireAdminMiddleware(), ctrl.Delete)
		g.POST("/:id/toggle", middleware.RequireAdminMiddleware(), ctrl.Toggle)
		g.POST("/:id/test", middleware.RequireAdminMiddleware(), ctrl.Test)
		g.GET("/:id/context", ctrl.GetContext)
	}
	router.GET("/ai-agents-enabled", ctrl.ListEnabled)
}

// List godoc
// @Summary      AI 智能体列表
// @Description  分页/筛选查询 AI 智能体
// @Tags         AI Agent
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        type    query  string  false  "类型：sales/sop/faq"
// @Param        status  query  int     false  "状态：1-启用 0-禁用"
// @Param        keyword query  string  false  "关键词"
// @Success      200  {object}  response.Response  "成功"
// @Router       /api/ai-agents [get]
func (ctrl *AIAgentController) List(c *gin.Context) {
	agentType := c.Query("type")
	statusStr := c.Query("status")
	keyword := c.Query("keyword")
	status := -1
	if statusStr != "" {
		if v, err := strconv.Atoi(statusStr); err == nil {
			status = v
		}
	}
	list, err := ctrl.listAgentsForGeneralPage(c, agentType, status, keyword)
	if err != nil {
		response.ErrorFromDB(c, err, "查询失败")
		return
	}
	// S026-03：llm_provider_config.api_key 不出网。
	list = model.SanitizeAIAgentsForResponse(list)
	response.SuccessWithList(c, list, int64(len(list)))
}

func (ctrl *AIAgentController) listAgentsForGeneralPage(c *gin.Context, agentType string, status int, keyword string) ([]*model.AIAgent, error) {
	if strings.TrimSpace(agentType) != "" {
		return ctrl.svc.List(c.Request.Context(), agentType, status, keyword)
	}
	return ctrl.svc.ListExcludingTypes(c.Request.Context(), model.AgentTypesWithOwnManagementPage, status, keyword)
}

// FindByCode 精确恢复创建身份；不存在与读取失败保持不同响应。
// @Summary 精确查询智能体编码
// @Tags AI Agent
// @Security BearerAuth
// @Param agent_code query string true "智能体唯一编码"
// @Success 200 {object} response.Response
// @Router /api/ai-agents/by-code [get]
func (ctrl *AIAgentController) FindByCode(c *gin.Context) {
	agent, err := ctrl.svc.FindByCode(c.Request.Context(), c.Query("agent_code"))
	if err != nil {
		response.ErrorFromDB(c, err, "查询智能体编码失败")
		return
	}
	// S026-03：与 Get/List 同一脱敏口径（此前遗漏的读取路径同样会带出 key）。
	response.Success(c, model.SanitizeAIAgentForResponse(agent), "获取成功")
}

// ListEnabled godoc
// @Summary      启用的 AI 智能体列表
// @Description  仅返回启用状态的智能体，用于前台展示
// @Tags         AI Agent
// @Produce      json
// @Success      200  {object}  response.Response  "成功"
// @Router       /api/ai-agents-enabled [get]
func (ctrl *AIAgentController) ListEnabled(c *gin.Context) {
	list, err := ctrl.svc.ListEnabled(c.Request.Context())
	if err != nil {
		response.ErrorFromDB(c, err, "查询失败")
		return
	}
	// S026-03：启用列表同样可能带出已配置的 key。
	list = model.SanitizeAIAgentsForResponse(list)
	response.SuccessWithList(c, list, int64(len(list)))
}

// Get godoc
// @Summary      AI 智能体详情
// @Description  根据 ID 返回智能体完整配置
// @Tags         AI Agent
// @Produce      json
// @Security     BearerAuth
// @Param        id  path  int  true  "智能体 ID"
// @Success      200  {object}  response.Response  "成功"
// @Failure      404  {object}  response.Response  "未找到"
// @Router       /api/ai-agents/{id} [get]
func (ctrl *AIAgentController) Get(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	agent, err := ctrl.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Error(c, http.StatusNotFound, "智能体不存在", err.Error())
		return
	}
	// S026-03：详情是最容易被逐页截图/落 APM 的读取路径，key 必须掩码。
	response.Success(c, model.SanitizeAIAgentForResponse(agent), "获取成功")
}

// temperatureOrDefault 三态浮点落到「默认值」：nil（未传）= def；显式 0 原样保留。
func temperatureOrDefault(v *float64, def float64) float64 {
	if v == nil {
		return def
	}
	return *v
}

// boolPtrOrDefaultTrue 三态布尔落到「默认开启」能力开关：nil（未传）= true。
func boolPtrOrDefaultTrue(v *bool) *bool {
	if v == nil {
		return boolPtr(true)
	}
	return v
}

// strOrEmpty / intOrZero 把 PATCH 语义的可选字段落到 Create 的默认值。
func strOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func intOrZero(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

type aiAgentCreateReq struct {
	AgentCode         string                  `json:"agent_code" binding:"required"`
	Name              string                  `json:"name" binding:"required"`
	Description       string                  `json:"description"`
	Avatar            string                  `json:"avatar"`
	AgentType         string                  `json:"agent_type"`
	AgentMode         string                  `json:"agent_mode"`
	Persona           string                  `json:"persona" binding:"required"`
	SystemPrompt      string                  `json:"system_prompt"`
	Greeting          string                  `json:"greeting"`
	AssetBundleID     string                  `json:"asset_bundle_id"`
	RagProductIDs     []string                `json:"rag_product_ids"`
	FAQEntryIDs       []string                `json:"faq_entry_ids"`
	SOPTemplateIDs    []string                `json:"sop_template_ids"`
	SOPIDs            []string                `json:"sop_ids"`
	ScriptLibraryIDs  []string                `json:"script_library_ids"`
	LLMModel          string                  `json:"llm_model"`
	LLMProviderConfig model.LLMProviderConfig `json:"llm_provider_config"`
	// 指针：未传 → 0.7 默认值；显式 0 → 确定性输出，必须保留。
	Temperature      *float64 `json:"temperature"`
	MaxTokens        int      `json:"max_tokens"`
	TopP             float64  `json:"top_p"`
	FrequencyPenalty float64  `json:"frequency_penalty"`
	PresencePenalty  float64  `json:"presence_penalty"`
	// 指针用于区分「未传」与「显式 false」：未传走能力默认值，显式 false 必须落库。
	EnableRAG            *bool   `json:"enable_rag"`
	EnableScriptMatch    *bool   `json:"enable_script_match"`
	EnableHumanizePolish *bool   `json:"enable_humanize_polish"`
	EnableContentAudit   *bool   `json:"enable_content_audit"`
	EnablePlaybook       *bool   `json:"enable_playbook"`
	RAGTopK              int     `json:"rag_top_k"`
	ConfidenceThreshold  float64 `json:"confidence_threshold"`
	MaxAIConsecutive     int     `json:"max_ai_consecutive"`
	// 指针用于区分「未传」与「显式 0」：未传走默认值，显式 0 必须落库
	// （温度 0 是有意义的确定性参数；status=0 表示创建即停用）。
	Status           *int   `json:"status"`
	InternalLanguage string `json:"internal_language"`
	TargetLanguage   string `json:"target_language"`
}

// @Summary      创建 AI 智能体
// @Tags      a-i-agent
// @Router    /api/ai-agents [post]
func (ctrl *AIAgentController) Create(c *gin.Context) {
	var req aiAgentCreateReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "参数错误", err.Error())
		return
	}
	agent := &model.AIAgent{
		AgentCode:            req.AgentCode,
		Name:                 req.Name,
		Description:          req.Description,
		Avatar:               req.Avatar,
		AgentType:            req.AgentType,
		AgentMode:            req.AgentMode,
		Persona:              req.Persona,
		SystemPrompt:         req.SystemPrompt,
		Greeting:             req.Greeting,
		AssetBundleID:        req.AssetBundleID,
		RagProductIDs:        req.RagProductIDs,
		FAQEntryIDs:          req.FAQEntryIDs,
		SOPTemplateIDs:       req.SOPTemplateIDs,
		SOPIDs:               req.SOPIDs,
		ScriptLibraryIDs:     req.ScriptLibraryIDs,
		LLMModel:             req.LLMModel,
		LLMProviderConfig:    req.LLMProviderConfig,
		Temperature:          temperatureOrDefault(req.Temperature, 0.7),
		MaxTokens:            req.MaxTokens,
		TopP:                 req.TopP,
		FrequencyPenalty:     req.FrequencyPenalty,
		PresencePenalty:      req.PresencePenalty,
		EnableRAG:            boolPtrOrDefaultTrue(req.EnableRAG),
		EnableScriptMatch:    boolPtrOrDefaultTrue(req.EnableScriptMatch),
		EnableHumanizePolish: boolPtrOrDefaultTrue(req.EnableHumanizePolish),
		EnableContentAudit:   req.EnableContentAudit != nil && *req.EnableContentAudit,
		EnablePlaybook:       boolPtrOrDefaultTrue(req.EnablePlaybook),
		RAGTopK:              req.RAGTopK,
		ConfidenceThreshold:  req.ConfidenceThreshold,
		MaxAIConsecutive:     req.MaxAIConsecutive,
		InternalLanguage:     req.InternalLanguage,
		TargetLanguage:       req.TargetLanguage,
	}
	if agent.AgentType == "" {
		agent.AgentType = string(model.AgentTypeSales)
	}
	if req.Status != nil {
		agent.Status = *req.Status
	} else {
		agent.Status = 1
	}
	if agent.LLMModel == "" {
		agent.LLMModel = config.DefaultLLMModel()
	}
	if agent.MaxTokens == 0 {
		agent.MaxTokens = 800
	}
	if agent.RAGTopK == 0 {
		agent.RAGTopK = 3
	}
	if agent.ConfidenceThreshold == 0 {
		agent.ConfidenceThreshold = 0.5
	}
	if err := ctrl.svc.Create(c.Request.Context(), agent); err != nil {
		response.Error(c, http.StatusBadRequest, "创建失败", err.Error())
		return
	}
	// S026-03：创建回显脱敏，只回 api_key_set。
	response.Success(c, model.SanitizeAIAgentForResponse(agent), "创建成功")
}

// @Summary      更新 AI 智能体
// @Tags      a-i-agent
// @Router    /api/ai-agents/{id} [put]
func (ctrl *AIAgentController) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	existing, err := ctrl.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.Error(c, http.StatusNotFound, "智能体不存在", err.Error())
		return
	}
	raw, err := c.GetRawData()
	_ = c.Request.Body.Close()
	if err != nil {
		response.Error(c, http.StatusBadRequest, "参数错误", err.Error())
		return
	}
	var reqMap map[string]any
	if err := json.Unmarshal(raw, &reqMap); err != nil || reqMap == nil {
		response.Error(c, http.StatusBadRequest, "参数错误", "请求体必须是 JSON 对象")
		return
	}

	hasKey := func(k string) bool { _, ok := reqMap[k]; return ok }

	var req aiAgentCreateReq
	if err := json.Unmarshal(raw, &req); err != nil {
		response.Error(c, http.StatusBadRequest, "参数错误", err.Error())
		return
	}

	if hasKey("agent_code") {
		existing.AgentCode = req.AgentCode
	}
	if hasKey("name") && req.Name != "" {
		existing.Name = req.Name
	}
	if hasKey("agent_type") && req.AgentType != "" {
		existing.AgentType = req.AgentType
	}
	if hasKey("agent_mode") {
		existing.AgentMode = req.AgentMode
	}
	if hasKey("description") {
		existing.Description = req.Description
	}
	if hasKey("avatar") {
		existing.Avatar = req.Avatar
	}
	if hasKey("persona") && req.Persona != "" {
		existing.Persona = req.Persona
	}
	if hasKey("system_prompt") {
		existing.SystemPrompt = req.SystemPrompt
	}
	if hasKey("greeting") {
		existing.Greeting = req.Greeting
	}
	if hasKey("asset_bundle_id") {
		existing.AssetBundleID = req.AssetBundleID
	}
	if hasKey("rag_product_ids") {
		existing.RagProductIDs = req.RagProductIDs
	}
	if hasKey("faq_entry_ids") {
		existing.FAQEntryIDs = req.FAQEntryIDs
	}
	if hasKey("sop_template_ids") {
		existing.SOPTemplateIDs = req.SOPTemplateIDs
	}
	if hasKey("sop_ids") {
		existing.SOPIDs = req.SOPIDs
	}
	if hasKey("script_library_ids") {
		existing.ScriptLibraryIDs = req.ScriptLibraryIDs
	}
	if hasKey("llm_model") && req.LLMModel != "" {
		existing.LLMModel = req.LLMModel
	}
	if hasKey("llm_provider_config") {
		cfg := req.LLMProviderConfig
		// S026-03：出参已脱敏（api_key 恒为空）。前端编辑表单原样回存时，
		// 空 key 按「保留旧值」处理，避免保存一次就把已配置的凭据清掉；
		// 与 RAG Update 的 SELECT-then-MERGE 语义一致。
		if cfg.APIKey == "" {
			cfg.APIKey = existing.LLMProviderConfig.APIKey
		}
		existing.LLMProviderConfig = cfg
	}
	if hasKey("temperature") && req.Temperature != nil {
		existing.Temperature = *req.Temperature
	}
	if hasKey("max_tokens") && req.MaxTokens != 0 {
		existing.MaxTokens = req.MaxTokens
	}
	if hasKey("top_p") {
		existing.TopP = req.TopP
	}
	if hasKey("frequency_penalty") {
		existing.FrequencyPenalty = req.FrequencyPenalty
	}
	if hasKey("presence_penalty") {
		existing.PresencePenalty = req.PresencePenalty
	}
	if hasKey("enable_rag") && req.EnableRAG != nil {
		existing.EnableRAG = req.EnableRAG
	}
	if hasKey("enable_script_match") && req.EnableScriptMatch != nil {
		existing.EnableScriptMatch = req.EnableScriptMatch
	}
	if hasKey("enable_humanize_polish") && req.EnableHumanizePolish != nil {
		existing.EnableHumanizePolish = req.EnableHumanizePolish
	}
	if hasKey("enable_content_audit") && req.EnableContentAudit != nil {
		existing.EnableContentAudit = *req.EnableContentAudit
	}
	if hasKey("enable_playbook") && req.EnablePlaybook != nil {
		existing.EnablePlaybook = req.EnablePlaybook
	}
	if hasKey("rag_top_k") && req.RAGTopK != 0 {
		existing.RAGTopK = req.RAGTopK
	}
	if hasKey("confidence_threshold") {
		existing.ConfidenceThreshold = req.ConfidenceThreshold
	}
	if hasKey("max_ai_consecutive") && req.MaxAIConsecutive != 0 {
		existing.MaxAIConsecutive = req.MaxAIConsecutive
	}
	if hasKey("status") && req.Status != nil {
		existing.Status = *req.Status
	}
	if hasKey("internal_language") {
		existing.InternalLanguage = req.InternalLanguage
	}
	if hasKey("target_language") {
		existing.TargetLanguage = req.TargetLanguage
	}

	if err := ctrl.svc.Update(c.Request.Context(), existing); err != nil {
		response.ErrorFromDB(c, err, "更新智能体失败")
		return
	}
	// S026-03：回显同样脱敏。
	response.Success(c, model.SanitizeAIAgentForResponse(existing), "更新成功")
}

// @Summary      删除 AI 智能体
// @Tags      a-i-agent
// @Router    /api/ai-agents/{id} [delete]
func (ctrl *AIAgentController) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	if err := ctrl.svc.Delete(c.Request.Context(), uint(id)); err != nil {
		// 与 Get 同族口径：查无此条（含跨租户不可见）回 404，不再压成 400，
		// 也不把 gorm 错误原文（"record not found"）带进响应 data。
		if errhttp.IsNotFoundError(err) {
			response.NotFound(c, "智能体不存在")
			return
		}
		// 业务拒绝（"智能体被 N 个渠道账号绑定…"）是 service 层有意的用户可见文案，
		// 原样透出；其余错误经 response.Error 兜底剥离内部细节。
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(c, nil, "删除成功")
}

// @Summary POST /api/ai-agents/{id}/toggle
// @Tags      a-i-agent
// @Router    /api/ai-agents/{id}/toggle [post]
func (ctrl *AIAgentController) Toggle(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	var req struct {
		Status *int `json:"status"`
	}
	_ = c.ShouldBindJSON(&req)
	var newStatus int
	if req.Status != nil {
		newStatus = *req.Status
		if newStatus != 0 && newStatus != 1 {
			newStatus = 1
		}
	} else {
		agent, err := ctrl.svc.GetByID(c.Request.Context(), uint(id))
		if err != nil {
			response.Error(c, http.StatusNotFound, "智能体不存在", err.Error())
			return
		}
		if agent.Status == 1 {
			newStatus = 0
		} else {
			newStatus = 1
		}
	}
	if err := ctrl.svc.UpdateStatus(c.Request.Context(), uint(id), newStatus); err != nil {
		response.ErrorFromDB(c, err, "状态更新失败")
		return
	}
	response.Success(c, gin.H{"id": id, "status": newStatus}, "状态更新成功")
}

// @Summary POST /api/ai-agents/{id}/test
// @Tags      a-i-agent
// @Router    /api/ai-agents/{id}/test [post]
func (ctrl *AIAgentController) Test(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	var req struct {
		CustomerID string `json:"customer_id"`
		Message    string `json:"message" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "参数错误", err.Error())
		return
	}
	if ctrl.engine == nil {
		response.Error(c, http.StatusServiceUnavailable, "SalesEngine 未注入", "请联系管理员")
		return
	}
	resp, err := ctrl.svc.TestAgent(c.Request.Context(), uint(id), req.CustomerID, req.Message, ctrl.engine)
	if err != nil {
		response.ErrorFromDB(c, err, "测试失败")
		return
	}
	response.Success(c, resp, "测试成功")
}

// @Summary      加载 AI 智能体运行上下文
// @Tags      a-i-agent
// @Router    /api/ai-agents/{id}/context [get]
func (ctrl *AIAgentController) GetContext(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	ctx, err := ctrl.svc.LoadContext(c.Request.Context(), uint(id))
	if err != nil {
		response.ErrorFromDB(c, err, "加载失败")
		return
	}
	if ctx == nil {
		response.Error(c, http.StatusNotFound, "智能体不存在或已禁用", "")
		return
	}
	// S026-03：AgentContext 与 Get 同源（含 llm_provider_config），同样脱敏。
	// SanitizeAgentContextForResponse 返回副本，service 缓存里的真实 key 不受影响。
	response.Success(c, dto.SanitizeAgentContextForResponse(ctx), "加载成功")
}

type ChannelAgentBindingController struct {
	svc *service.ChannelAgentBindingService
}

func NewChannelAgentBindingControllerWithService(svc *service.ChannelAgentBindingService) *ChannelAgentBindingController {
	return &ChannelAgentBindingController{svc: svc}
}

func (ctrl *ChannelAgentBindingController) RegisterRoutes(router *gin.RouterGroup) {
	g := router.Group("/channel-agent-bindings")
	{
		// 绑定关系只读对 staff 开放（aiAgent List 页展示），写操作仅超管（A-8 收口：
		// 旧 ManagerOrAdmin 门里的 manager 角色已无签发链，RequireAdmin 与其行为等价）
		g.GET("", ctrl.List)
		g.POST("", middleware.RequireAdminMiddleware(), ctrl.Create)
		g.PUT("/:id", middleware.RequireAdminMiddleware(), ctrl.Update)
		g.DELETE("/:id", middleware.RequireAdminMiddleware(), ctrl.Delete)
		g.GET("/by-agent/:agent_id", ctrl.ListByAgent)
	}
}

// @Summary      参数缺失
// @Tags      channel-agent-binding
// @Router    /api/channel-agent-bindings [get]
func (ctrl *ChannelAgentBindingController) List(c *gin.Context) {
	channelType := c.Query("channel_type")
	accountID := c.Query("account_id")
	if channelType == "" || accountID == "" {
		response.Error(c, http.StatusBadRequest, "参数缺失", "channel_type 和 account_id 必填")
		return
	}
	channelType = service.NormalizeChannelType(channelType)
	list, err := ctrl.svc.ListByChannelAccount(c.Request.Context(), channelType, accountID)
	if err != nil {
		replyChannelBindingError(c, err, "查询绑定失败")
		return
	}
	response.SuccessWithList(c, list, int64(len(list)))
}

// @Summary      无效的智能体ID
// @Tags      channel-agent-binding
// @Router    /api/channel-agent-bindings/by-agent/{agent_id} [get]
func (ctrl *ChannelAgentBindingController) ListByAgent(c *gin.Context) {
	agentID, err := strconv.ParseUint(c.Param("agent_id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的智能体ID", err.Error())
		return
	}
	list, err := ctrl.svc.ListByAgentID(c.Request.Context(), uint(agentID))
	if err != nil {
		replyChannelBindingError(c, err, "查询绑定失败")
		return
	}
	response.SuccessWithList(c, list, int64(len(list)))
}

type channelBindingReq struct {
	GroupCode   string `json:"group_code"`
	ChannelType string `json:"channel_type"`
	AccountID   string `json:"account_id" binding:"required"`
	AgentID     uint   `json:"agent_id" binding:"required"`
	// ChatID/ChatType/Priority 同样是 PATCH 语义（指针）：未传 = Update 保留原值。
	// 否则前端只改主绑定（不传 chat_id）时会把群组级绑定的 chat_id 清空，
	// 既把群路由悄悄降级成账号默认绑定，又会与同账号的默认绑定撞唯一键（409）。
	ChatID   *string `json:"chat_id"`   // 群组/会话 ID（空=account 级默认绑定）
	ChatType *string `json:"chat_type"` // group | dm | thread（可选）
	Priority *int    `json:"priority"`  // 手动优先级，高优先匹配
	// PATCH 语义：nil = 未传 = Update 保留原值 / Create 走默认
	IsPrimary *bool `json:"is_primary"`
	Enabled   *bool `json:"enabled"`
}

// @Summary      创建渠道-智能体绑定
// @Tags      channel-agent-binding
// @Router    /api/channel-agent-bindings [post]
func (ctrl *ChannelAgentBindingController) Create(c *gin.Context) {
	var req channelBindingReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：channel_type、account_id、agent_id 均为必填")
		return
	}
	bindingGroup := req.GroupCode
	if bindingGroup == "" {
		bindingGroup = req.ChannelType
	}
	b := &model.ChannelAgentBinding{
		GroupCode: service.NormalizeChannelType(bindingGroup),
		AccountID: req.AccountID,
		AgentID:   req.AgentID,
		ChatID:    strOrEmpty(req.ChatID),
		ChatType:  strOrEmpty(req.ChatType),
		Priority:  intOrZero(req.Priority),
		IsPrimary: boolPtrOrDefaultTrue(req.IsPrimary),
		Enabled:   boolPtrOrDefaultTrue(req.Enabled),
	}
	if err := service.ValidateBridgeOutboundCapabilityPreflight(b.GroupCode, b.AccountID); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := ctrl.svc.Create(c.Request.Context(), b); err != nil {
		replyChannelBindingError(c, err, "创建绑定失败")
		return
	}
	response.Success(c, b, "创建成功")
}

// @Summary      更新渠道-智能体绑定
// @Tags      channel-agent-binding
// @Router    /api/channel-agent-bindings/{id} [put]
func (ctrl *ChannelAgentBindingController) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	existing, err := ctrl.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		response.NotFound(c, "绑定不存在")
		return
	}
	var req channelBindingReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：channel_type、account_id、agent_id 均为必填")
		return
	}
	updateGroup := req.GroupCode
	if updateGroup == "" {
		updateGroup = req.ChannelType
	}
	existing.GroupCode = service.NormalizeChannelType(updateGroup)
	existing.AccountID = req.AccountID
	existing.AgentID = req.AgentID
	// chat_id/chat_type/priority 允许修改（群组路由调整场景），未传保留原值
	if req.ChatID != nil {
		existing.ChatID = *req.ChatID
	}
	if req.ChatType != nil {
		existing.ChatType = *req.ChatType
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}
	// PATCH 语义：未传保留原值，防止漏字段把绑定意外停用
	if req.IsPrimary != nil {
		existing.IsPrimary = req.IsPrimary
	}
	if req.Enabled != nil {
		existing.Enabled = req.Enabled
	}
	if err := service.ValidateBridgeOutboundCapabilityPreflight(existing.GroupCode, existing.AccountID); err != nil {
		response.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := ctrl.svc.Update(c.Request.Context(), existing); err != nil {
		replyChannelBindingError(c, err, "更新绑定失败")
		return
	}
	response.Success(c, existing, "更新成功")
}

// @Summary      删除渠道-智能体绑定
// @Tags      channel-agent-binding
// @Router    /api/channel-agent-bindings/{id} [delete]
func (ctrl *ChannelAgentBindingController) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	if err := ctrl.svc.Delete(c.Request.Context(), uint(id)); err != nil {
		replyChannelBindingError(c, err, "绑定不存在")
		return
	}
	response.Success(c, nil, "删除成功")
}

// replyChannelBindingError 渠道绑定的统一错误出口。
//
// bizerr(CodeConflict) 走 409（撞唯一键 = 该账号已绑过），其余交给 ErrorFromDB
// 按哨兵/文本分流；fallback 只写「操作名」，不再把 err.Error() 透给前端。
func replyChannelBindingError(c *gin.Context, err error, fallback string) {
	var be *bizerr.BizError
	if errors.As(err, &be) && be.Code == bizerr.CodeConflict {
		response.Error(c, http.StatusConflict, be.Message)
		return
	}
	response.ErrorFromDB(c, err, fallback)
}

type CustomerServiceAgentController struct {
	svc *service.CustomerServiceAgentService
}

func NewCustomerServiceAgentControllerWithService(svc *service.CustomerServiceAgentService) *CustomerServiceAgentController {
	return &CustomerServiceAgentController{svc: svc}
}

func (ctrl *CustomerServiceAgentController) RegisterRoutes(router *gin.RouterGroup) {
	g := router.Group("/customer-service-agents")
	{
		g.GET("", ctrl.List)
		g.POST("", ctrl.Create)
		g.PUT("/:id", ctrl.Update)
		g.DELETE("/:id", ctrl.Delete)
		g.GET("/by-ai-agent/:ai_agent_id", ctrl.ListByAIAgent)
		g.GET("/by-user/:user_id", ctrl.ListByUser)
		g.POST("/by-user/:user_id", ctrl.CreateByUser)
	}
}

// @Summary      参数缺失
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents [get]
func (ctrl *CustomerServiceAgentController) List(c *gin.Context) {
	agentStatusIDStr := c.Query("agent_status_id")
	if agentStatusIDStr == "" {
		response.Error(c, http.StatusBadRequest, "请求参数错误：agent_status_id（坐席主键）必填")
		return
	}
	agentStatusID, err := strconv.ParseUint(agentStatusIDStr, 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：agent_status_id 必须是数字主键")
		return
	}
	list, err := ctrl.svc.ListByAgentStatusID(c.Request.Context(), uint(agentStatusID))
	if err != nil {
		response.ErrorFromDB(c, err, "查询客服挂载失败")
		return
	}
	response.SuccessWithList(c, list, int64(len(list)))
}

// @Summary      无效的智能体ID
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents/by-ai-agent/{ai_agent_id} [get]
func (ctrl *CustomerServiceAgentController) ListByAIAgent(c *gin.Context) {
	aiAgentID, err := strconv.ParseUint(c.Param("ai_agent_id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：ai_agent_id 必须是数字主键")
		return
	}
	list, err := ctrl.svc.ListByAIAgentID(c.Request.Context(), uint(aiAgentID))
	if err != nil {
		response.ErrorFromDB(c, err, "查询客服挂载失败")
		return
	}
	response.SuccessWithList(c, list, int64(len(list)))
}

type csAgentMountReq struct {
	AgentStatusID uint `json:"agent_status_id" binding:"required"`
	AIAgentID     uint `json:"ai_agent_id" binding:"required"`
	// PATCH 语义：nil = 未传 = Update 保留原值 / Create 走默认
	IsPrimary *bool `json:"is_primary"`
	Enabled   *bool `json:"enabled"`
}

// @Summary      创建客服智能体挂载
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents [post]
func (ctrl *CustomerServiceAgentController) Create(c *gin.Context) {
	var req csAgentMountReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：agent_status_id（坐席主键）与 ai_agent_id（智能体主键）均为必填，is_primary / enabled 可选")
		return
	}
	m := &model.CustomerServiceAgent{
		AgentStatusID: req.AgentStatusID,
		AIAgentID:     req.AIAgentID,
		IsPrimary:     boolPtrOrDefaultTrue(req.IsPrimary),
		Enabled:       boolPtrOrDefaultTrue(req.Enabled),
	}
	if err := ctrl.svc.Create(c.Request.Context(), m); err != nil {
		replyCSMountError(c, err, "创建客服挂载失败")
		return
	}
	response.Success(c, m, "创建成功")
}

// @Summary      更新客服智能体挂载
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents/{id} [put]
// Update 更新挂载
// PUT /api/customer-service-agents/:id
func (ctrl *CustomerServiceAgentController) Update(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：挂载 ID 必须是数字主键")
		return
	}
	existing, err := ctrl.svc.GetByID(c.Request.Context(), uint(id))
	if err != nil {
		replyCSMountError(c, err, "查询客服挂载失败")
		return
	}
	var req csAgentMountReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：agent_status_id（坐席主键）与 ai_agent_id（智能体主键）均为必填，is_primary / enabled 可选")
		return
	}
	existing.AgentStatusID = req.AgentStatusID
	existing.AIAgentID = req.AIAgentID
	// PATCH 语义：未传保留原值，防止漏字段把挂载意外停用
	if req.IsPrimary != nil {
		existing.IsPrimary = req.IsPrimary
	}
	if req.Enabled != nil {
		existing.Enabled = req.Enabled
	}
	if err := ctrl.svc.Update(c.Request.Context(), existing); err != nil {
		replyCSMountError(c, err, "更新客服挂载失败")
		return
	}
	response.Success(c, existing, "更新成功")
}

// @Summary      删除客服智能体挂载
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents/{id} [delete]
// Delete 删除挂载
// DELETE /api/customer-service-agents/:id
func (ctrl *CustomerServiceAgentController) Delete(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "无效的ID", err.Error())
		return
	}
	if err := ctrl.svc.Delete(c.Request.Context(), uint(id)); err != nil {
		replyCSMountError(c, err, "删除客服挂载失败")
		return
	}
	response.Success(c, nil, "删除成功")
}

// @Summary      按用户ID查询挂载（团队成员即座席）
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents/by-user/{user_id} [get]
// ListByUser 按用户ID查询挂载（团队成员即座席）
// GET /api/customer-service-agents/by-user/:user_id
func (ctrl *CustomerServiceAgentController) ListByUser(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 64)
	if err != nil || userID == 0 {
		response.Error(c, http.StatusBadRequest, "请求参数错误：user_id 必须是正整数（团队成员的用户主键）")
		return
	}
	list, err := ctrl.svc.ListByUserID(c.Request.Context(), uint(userID))
	if err != nil {
		replyCSMountError(c, err, "查询客服挂载失败")
		return
	}
	response.SuccessWithList(c, list, int64(len(list)))
}

// @Summary      按用户 ID 创建座席挂载（自动创建座席状态）
// @Tags      customer-service-agent
// @Router    /api/customer-service-agents/by-user/{user_id} [post]
// CreateByUser 按用户ID创建挂载（自动创建座席状态）
// POST /api/customer-service-agents/by-user/:user_id
// body: {"ai_agent_id": 1, "is_primary": true, "user_name": "张三"}
func (ctrl *CustomerServiceAgentController) CreateByUser(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("user_id"), 10, 64)
	if err != nil || userID == 0 {
		response.Error(c, http.StatusBadRequest, "请求参数错误：user_id 必须是正整数（团队成员的用户主键）")
		return
	}
	var req struct {
		AIAgentID uint   `json:"ai_agent_id" binding:"required"`
		IsPrimary bool   `json:"is_primary"`
		UserName  string `json:"user_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "请求参数错误：ai_agent_id（智能体主键）必填，is_primary / user_name 可选")
		return
	}
	m, err := ctrl.svc.CreateByUserID(c.Request.Context(), uint(userID), req.UserName, req.AIAgentID, req.IsPrimary)
	if err != nil {
		replyCSMountError(c, err, "创建客服挂载失败")
		return
	}
	response.Success(c, m, "创建成功")
}

// replyCSMountError 客服挂载的统一错误出口：坐席/用户不存在回 404，
// 其余参数类错误回 400，彻底不再把 gorm 原文（"record not found"）透给前端。
func replyCSMountError(c *gin.Context, err error, fallback string) {
	switch {
	case errors.Is(err, service.ErrCSMountDuplicated):
		response.Error(c, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrCSMountNotFound),
		errors.Is(err, service.ErrCSSeatNotFound),
		errors.Is(err, service.ErrCSUserNotFound),
		errors.Is(err, service.ErrCSAgentNotFound):
		response.NotFound(c, err.Error())
	case errhttp.IsNotFoundError(err):
		response.NotFound(c, fallback)
	default:
		response.ErrorFromDB(c, err, fallback)
	}
}

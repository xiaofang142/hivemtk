package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"hivemtk-user/internal/config"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
)

// boolDefaultTrue 三态布尔落到「默认开启」能力开关：nil（未传）= true，显式 false 保留。
func boolDefaultTrue(v *bool) *bool {
	b := v == nil || *v
	return &b
}

// boolOrDefaultTrue 三态布尔落到「默认启用」开关：nil（未传）= true。
// 2026-10-25：model 层三态布尔方法（RAGEnabled/Primary 等）按架构铁律删除后，
// 默认值判定收敛到 service 层这一处。
func boolOrDefaultTrue(v *bool) bool {
	if v == nil {
		return true
	}
	return *v
}

// boolOrDefaultFalse 三态布尔落到「默认关闭」开关：nil（未传）= false。
func boolOrDefaultFalse(v *bool) bool {
	return v != nil && *v
}

// AIAgentCreateDTO 智能体创建/更新 DTO（脱离 model 的入参）
type AIAgentCreateDTO struct {
	AgentCode            string          `json:"agent_code"`
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	Avatar               string          `json:"avatar"`
	AgentType            string          `json:"agent_type"`
	AgentMode            string          `json:"agent_mode"`
	Persona              string          `json:"persona"`
	SystemPrompt         string          `json:"system_prompt"`
	Greeting             string          `json:"greeting"`
	AssetBundleID        string          `json:"asset_bundle_id"`
	RagProductIDs        []string        `json:"rag_product_ids"`
	SOPIDs               []string        `json:"sop_ids"`
	ScriptLibraryIDs     []string        `json:"script_library_ids"`
	LLMModel             string          `json:"llm_model"`
	LLMProviderConfig    json.RawMessage `json:"llm_provider_config"`
	Temperature          float64         `json:"temperature"`
	MaxTokens            int             `json:"max_tokens"`
	TopP                 float64         `json:"top_p"`
	FrequencyPenalty     float64         `json:"frequency_penalty"`
	PresencePenalty      float64         `json:"presence_penalty"`
	EnableRAG            *bool           `json:"enable_rag"`
	EnableScriptMatch    *bool           `json:"enable_script_match"`
	EnableHumanizePolish *bool           `json:"enable_humanize_polish"`
	EnableContentAudit   *bool           `json:"enable_content_audit"`
	EnablePlaybook       *bool           `json:"enable_playbook"`
	RAGTopK              int             `json:"rag_top_k"`
	ConfidenceThreshold  float64         `json:"confidence_threshold"`
	MaxAIConsecutive     int             `json:"max_ai_consecutive"`
	Status               int             `json:"status"`
	// 多语言：与 controller/ai_agent.go 的 aiAgentCreateReq 同口径。model 侧
	// 这三列早已存在（AgentMode/InternalLanguage/TargetLanguage），缺在 DTO 上，
	// 任何走本入口的创建/更新都会静默丢弃（S124-01）。
	InternalLanguage string `json:"internal_language"`
	TargetLanguage   string `json:"target_language"`
}

// CreateAIAgent 创建智能体（组装 model 并应用默认值）
func (s *AIAgentService) CreateAIAgent(ctx context.Context, req *AIAgentCreateDTO) (*model.AIAgent, error) {
	systemPrompt := req.SystemPrompt
	greeting := req.Greeting
	if r := GetAssetResolver(); r != nil && req.Persona != "" && systemPrompt == "" {
		if p, err := r.LoadPersona(ctx, req.Persona); err == nil && p != nil {
			systemPrompt = p.SystemPrompt
			if greeting == "" && len(p.GreetingTemplates) > 0 {
				greeting = strings.Join(p.GreetingTemplates, "\n")
			}
		}
	}

	agent := &model.AIAgent{
		AgentCode:        req.AgentCode,
		Name:             req.Name,
		Description:      req.Description,
		Avatar:           req.Avatar,
		AgentType:        req.AgentType,
		AgentMode:        req.AgentMode,
		Persona:          req.Persona,
		SystemPrompt:     systemPrompt,
		Greeting:         greeting,
		AssetBundleID:    req.AssetBundleID,
		RagProductIDs:    req.RagProductIDs,
		SOPIDs:           req.SOPIDs,
		ScriptLibraryIDs: req.ScriptLibraryIDs,
		LLMModel:         req.LLMModel,
		Temperature:      req.Temperature,
		MaxTokens:        req.MaxTokens,
		TopP:             req.TopP,
		FrequencyPenalty: req.FrequencyPenalty,
		PresencePenalty:  req.PresencePenalty,
		// 四个默认开启的开关：nil=未传 → 显式 true（不依赖 DB 默认值，响应与落库一致）；
		// 显式 false 原样保留（以前这里被 `!req.X` 强制拉回 true，创建时关不掉能力）。
		EnableRAG:            boolDefaultTrue(req.EnableRAG),
		EnableScriptMatch:    boolDefaultTrue(req.EnableScriptMatch),
		EnableHumanizePolish: boolDefaultTrue(req.EnableHumanizePolish),
		EnableContentAudit:   boolOrDefaultFalse(req.EnableContentAudit),
		EnablePlaybook:       boolDefaultTrue(req.EnablePlaybook),
		RAGTopK:              req.RAGTopK,
		ConfidenceThreshold:  req.ConfidenceThreshold,
		MaxAIConsecutive:     req.MaxAIConsecutive,
		Status:               req.Status,
		InternalLanguage:     req.InternalLanguage,
		TargetLanguage:       req.TargetLanguage,
	}
	if len(req.LLMProviderConfig) > 0 {
		var cfg model.LLMProviderConfig
		if err := json.Unmarshal(req.LLMProviderConfig, &cfg); err == nil {
			agent.LLMProviderConfig = cfg
		}
	}

	if agent.AgentType == "" {
		agent.AgentType = string(model.AgentTypeSales)
	}
	if agent.Status == 0 {
		agent.Status = 1
	}
	if agent.LLMModel == "" {
		agent.LLMModel = config.DefaultLLMModel()
	}
	if agent.Temperature == 0 {
		agent.Temperature = 0.7
	}
	if agent.MaxTokens == 0 {
		agent.MaxTokens = 2048
	}
	if agent.RAGTopK == 0 {
		agent.RAGTopK = 3
	}
	if agent.ConfidenceThreshold == 0 {
		agent.ConfidenceThreshold = 0.5
	}
	if err := s.Create(ctx, agent); err != nil {
		return nil, err
	}
	return agent, nil
}

// UpdateAIAgentFromJSON 按原始 JSON 的部分字段更新智能体，保留未提供字段原值
func (s *AIAgentService) UpdateAIAgentFromJSON(ctx context.Context, id uint, rawJSON []byte) (*model.AIAgent, error) {
	existing, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("智能体不存在")
	}

	var reqMap map[string]any
	_ = json.Unmarshal(rawJSON, &reqMap)
	hasKey := func(k string) bool {
		_, ok := reqMap[k]
		return ok
	}

	var req AIAgentCreateDTO
	_ = json.Unmarshal(rawJSON, &req)

	if hasKey("agent_code") {
		existing.AgentCode = req.AgentCode
	}
	if hasKey("name") && req.Name != "" {
		existing.Name = req.Name
	}
	if hasKey("agent_type") && req.AgentType != "" {
		existing.AgentType = req.AgentType
	}
	// agent_mode 的取值校验由 s.Update 统一执行（非法值返回 400），这里只落字段。
	if hasKey("agent_mode") {
		existing.AgentMode = req.AgentMode
	}
	if hasKey("persona") && req.Persona != "" {
		existing.Persona = req.Persona
	}
	if hasKey("asset_bundle_id") {
		existing.AssetBundleID = req.AssetBundleID
	}
	if hasKey("description") {
		existing.Description = req.Description
	}
	if hasKey("avatar") {
		existing.Avatar = req.Avatar
	}
	if hasKey("system_prompt") {
		existing.SystemPrompt = req.SystemPrompt
	}
	if hasKey("greeting") {
		existing.Greeting = req.Greeting
	}
	if hasKey("rag_product_ids") {
		existing.RagProductIDs = req.RagProductIDs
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
	if hasKey("llm_provider_config") && len(req.LLMProviderConfig) > 0 {
		var cfg model.LLMProviderConfig
		if err := json.Unmarshal(req.LLMProviderConfig, &cfg); err == nil {
			existing.LLMProviderConfig = cfg
		}
	}
	if hasKey("temperature") {
		existing.Temperature = req.Temperature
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
	// JSON null 与「未传」同义：保持原值，不把开关写成 NULL。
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
	if hasKey("status") && req.Status != 0 {
		existing.Status = req.Status
	}
	// 语言字段允许显式清空（target_language="" 是「跟随渠道/默认」的合法值），
	// 因此只按 hasKey 判断，不跳过空串。
	if hasKey("internal_language") {
		existing.InternalLanguage = req.InternalLanguage
	}
	if hasKey("target_language") {
		existing.TargetLanguage = req.TargetLanguage
	}

	if err := s.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

// ChannelBindingDTO 渠道绑定创建 DTO（脱离 model 的入参）
type ChannelBindingDTO struct {
	GroupCode string `json:"group_code" binding:"required"`
	AccountID string `json:"account_id" binding:"required"`
	AgentID   uint   `json:"agent_id" binding:"required"`
	IsPrimary *bool  `json:"is_primary"`
	Enabled   *bool  `json:"enabled"`
}

// CreateChannelBinding 创建渠道绑定
func (s *ChannelAgentBindingService) CreateChannelBinding(ctx context.Context, req *ChannelBindingDTO) (*model.ChannelAgentBinding, error) {
	b := &model.ChannelAgentBinding{
		GroupCode: sourcechannel.GroupCode(req.GroupCode),
		AccountID: req.AccountID,
		AgentID:   req.AgentID,
		IsPrimary: boolDefaultTrue(req.IsPrimary),
		Enabled:   boolDefaultTrue(req.Enabled),
	}
	if err := s.Create(ctx, b); err != nil {
		return nil, err
	}
	return b, nil
}

// UpdateChannelBindingFromJSON 按原始 JSON 更新渠道绑定
func (s *ChannelAgentBindingService) UpdateChannelBindingFromJSON(ctx context.Context, id uint, rawJSON []byte) (*model.ChannelAgentBinding, error) {
	existing, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("绑定不存在")
	}
	var req ChannelBindingDTO
	if err := json.Unmarshal(rawJSON, &req); err != nil {
		return nil, err
	}
	// PATCH 语义：未传的字段保留原值，防止漏字段把绑定意外停用
	var rawKeys map[string]json.RawMessage
	_ = json.Unmarshal(rawJSON, &rawKeys)
	existing.GroupCode = sourcechannel.GroupCode(req.GroupCode)
	existing.AccountID = req.AccountID
	existing.AgentID = req.AgentID
	if _, ok := rawKeys["is_primary"]; ok && req.IsPrimary != nil {
		existing.IsPrimary = req.IsPrimary
	}
	if _, ok := rawKeys["enabled"]; ok && req.Enabled != nil {
		existing.Enabled = req.Enabled
	}
	if err := s.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

// CSAgentMountDTO 客服挂载创建 DTO（脱离 model 的入参）
type CSAgentMountDTO struct {
	AgentStatusID uint  `json:"agent_status_id" binding:"required"`
	AIAgentID     uint  `json:"ai_agent_id" binding:"required"`
	IsPrimary     *bool `json:"is_primary"`
	Enabled       *bool `json:"enabled"`
}

// CreateCSAgentMount 创建客服挂载
func (s *CustomerServiceAgentService) CreateCSAgentMount(ctx context.Context, req *CSAgentMountDTO) (*model.CustomerServiceAgent, error) {
	m := &model.CustomerServiceAgent{
		AgentStatusID: req.AgentStatusID,
		AIAgentID:     req.AIAgentID,
		IsPrimary:     boolDefaultTrue(req.IsPrimary),
		Enabled:       boolDefaultTrue(req.Enabled),
	}
	if err := s.Create(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

// UpdateCSAgentMountFromJSON 按原始 JSON 更新客服挂载
func (s *CustomerServiceAgentService) UpdateCSAgentMountFromJSON(ctx context.Context, id uint, rawJSON []byte) (*model.CustomerServiceAgent, error) {
	existing, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, errors.New("挂载不存在")
	}
	var req CSAgentMountDTO
	if err := json.Unmarshal(rawJSON, &req); err != nil {
		return nil, err
	}
	// PATCH 语义：未传的字段保留原值，防止漏字段把挂载意外停用
	var rawKeys map[string]json.RawMessage
	_ = json.Unmarshal(rawJSON, &rawKeys)
	existing.AgentStatusID = req.AgentStatusID
	existing.AIAgentID = req.AIAgentID
	if _, ok := rawKeys["is_primary"]; ok && req.IsPrimary != nil {
		existing.IsPrimary = req.IsPrimary
	}
	if _, ok := rawKeys["enabled"]; ok && req.Enabled != nil {
		existing.Enabled = req.Enabled
	}
	if err := s.Update(ctx, existing); err != nil {
		return nil, err
	}
	return existing, nil
}

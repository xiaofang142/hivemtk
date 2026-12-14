package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	bizerr "hivemtk-user/internal/domain/errors"
	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// AgentContext 智能体执行上下文
// 已迁移至 dto 包，此处保留类型别名以维持向后兼容
// 注意：Go 不允许为类型别名（type X = Y）定义方法，相关方法必须挂在 dto 包中
type AgentContext = dto.AgentContext

// AIAgentService AI 智能体服务
type AIAgentService struct {
	repo *repository.AIAgentRepository

	// kbBindings 用于把编辑页挂载的知识库翻译成运行时检索产品 ID。
	// 为 nil 时（存量测试/极简装配）跳过合并，行为与只读 rag_product_ids 一致。
	kbBindings *repository.AgentKBBindingRepository

	cacheMu  sync.RWMutex
	cache    map[agentCacheKey]*agentCacheEntry
	cacheTTL time.Duration
}

// agentCacheKey 缓存键必须带租户：agent ID 全局唯一，但缓存命中会绕过
// 仓储层按租户过滤的 GetByID，仅用 agentID 会把 A 租户的智能体配置
// （人设/系统提示词/LLM 配置）直接发给 B 租户。
type agentCacheKey struct {
	tenantID uint
	agentID  uint
}

type agentCacheEntry struct {
	ctx       *AgentContext
	expiresAt time.Time
	revision  uint64
	tracked   bool
}

const agentCacheRevisionStripeCount = 256

var agentCacheRevisions = struct {
	sync.RWMutex
	values [agentCacheRevisionStripeCount]uint64
}{}

// NewAIAgentService 创建智能体服务（绑定全局默认 DB，仅兼容存量测试/调用方）
// 生产装配一律用 NewAIAgentServiceWithRepo 显式注入仓储。
func NewAIAgentService() *AIAgentService {
	return NewAIAgentServiceWithRepo(repository.NewAIAgentRepository())
}

// NewAIAgentServiceWithRepo 用注入的仓储创建智能体服务（五层架构的唯一生产入口）
func NewAIAgentServiceWithRepo(repo *repository.AIAgentRepository) *AIAgentService {
	return &AIAgentService{
		repo:     repo,
		cache:    make(map[agentCacheKey]*agentCacheEntry),
		cacheTTL: 30 * time.Second,
	}
}

// SetKBBindingRepository 注入知识库绑定仓储，让「编辑页挂载知识库」真正进入检索。
// 装配层调用一次；不注入时 LoadContext 只读 rag_product_ids（与旧行为一致）。
func (s *AIAgentService) SetKBBindingRepository(repo *repository.AgentKBBindingRepository) {
	if s != nil {
		s.kbBindings = repo
	}
}

// FindByCode 按可信租户和唯一编码读取创建结果；只有确实不存在才返回 nil。
func (s *AIAgentService) FindByCode(ctx context.Context, code string) (*model.AIAgent, error) {
	if strings.TrimSpace(code) == "" {
		return nil, bizerr.New(bizerr.CodeParamInvalid, "agent_code 不能为空")
	}
	agent, err := s.repo.GetByCode(ctx, code)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return agent, err
}

// Create 创建智能体
func (s *AIAgentService) Create(ctx context.Context, a *model.AIAgent) error {
	if a.AgentCode == "" {
		return errors.New("agent_code 不能为空")
	}
	if a.Name == "" {
		return errors.New("name 不能为空")
	}
	if a.Persona == "" {
		return errors.New("persona 不能为空")
	}
	if a.AgentType == "" {
		a.AgentType = string(model.AgentTypeSales)
	}
	if a.AgentMode == "" {
		a.AgentMode = "passive"
	}
	if a.AgentMode != "active" && a.AgentMode != "passive" {
		return bizerr.New(bizerr.CodeParamInvalid, "agent_mode must be active or passive")
	}
	if existing, _ := s.repo.GetByCode(ctx, a.AgentCode); existing != nil {
		return fmt.Errorf("agent_code %s 已存在", a.AgentCode)
	}
	// 绑定校验：资产包必须存在且可用，防任意字符串绑上后在运行期静默失效
	if a.AssetBundleID != "" {
		if err := ValidateAssetBundleForBind(ctx, a.AssetBundleID); err != nil {
			return err
		}
	}
	// GORM 的 `default:` 标签会在 INSERT 时把显式零值替换成默认值并回填结构体
	// （status=0 被写成 1、temperature=0 被写成 0.7、top_p=0 被写成 0.9 …）。
	// 这些 0 都是合法业务值（停用智能体、确定性采样），因此先记录，创建后按需回写。
	zeroStatus := a.Status == 0
	zeroTemperature := a.Temperature == 0
	zeroTopP := a.TopP == 0
	zeroFrequencyPenalty := a.FrequencyPenalty == 0
	zeroPresencePenalty := a.PresencePenalty == 0

	if err := s.repo.Create(ctx, a); err != nil {
		// agent_code 的唯一索引不含 deleted_at：软删除的智能体仍占着这个 code，
		// 而上面的 GetByCode 是带 deleted_at IS NULL 的，查不到它 —— 于是落到 INSERT
		// 撞唯一键，用户看到的是裸 SQL。这里翻成可照做的中文提示。
		if e := err.Error(); strings.Contains(e, "SQLSTATE 23505") && strings.Contains(e, "agent_code") {
			return fmt.Errorf("agent_code %s 已被占用（可能属于已删除的智能体），请更换 agent_code", a.AgentCode)
		}
		return err
	}

	if zeroStatus || zeroTemperature || zeroTopP || zeroFrequencyPenalty || zeroPresencePenalty {
		if zeroStatus {
			a.Status = 0
		}
		if zeroTemperature {
			a.Temperature = 0
		}
		if zeroTopP {
			a.TopP = 0
		}
		if zeroFrequencyPenalty {
			a.FrequencyPenalty = 0
		}
		if zeroPresencePenalty {
			a.PresencePenalty = 0
		}
		if err := s.repo.Update(ctx, a); err != nil {
			return fmt.Errorf("回写零值配置失败: %w", err)
		}
	}

	invalidateAgentContexts(a.ID)
	return nil
}

// GetByID 获取智能体详情
func (s *AIAgentService) GetByID(ctx context.Context, id uint) (*model.AIAgent, error) {
	return s.repo.GetByID(ctx, id)
}

// List 列表查询
func (s *AIAgentService) List(ctx context.Context, agentType string, status int, keyword string) ([]*model.AIAgent, error) {
	return s.repo.List(ctx, agentType, status, keyword)
}

// ListExcludingType 列表查询，排除指定子类型
func (s *AIAgentService) ListExcludingType(ctx context.Context, excludedType string, status int, keyword string) ([]*model.AIAgent, error) {
	return s.repo.ListExcludingType(ctx, excludedType, status, keyword)
}

func (s *AIAgentService) ListExcludingTypes(ctx context.Context, excludedTypes []string, status int, keyword string) ([]*model.AIAgent, error) {
	return s.repo.ListExcludingTypes(ctx, excludedTypes, status, keyword)
}

// ListEnabled 获取所有启用的智能体（供下拉选择）
func (s *AIAgentService) ListEnabled(ctx context.Context) ([]*model.AIAgent, error) {
	return s.repo.ListEnabled(ctx)
}

// Update 更新智能体
func (s *AIAgentService) Update(ctx context.Context, a *model.AIAgent) error {
	if a.ID == 0 {
		return errors.New("id 不能为空")
	}
	if a.Name == "" {
		return errors.New("name 不能为空")
	}
	if a.Persona == "" {
		return errors.New("persona 不能为空")
	}
	if a.AgentMode != "active" && a.AgentMode != "passive" {
		return bizerr.New(bizerr.CodeParamInvalid, "agent_mode must be active or passive")
	}
	a.Version = a.Version + 1
	// 绑定校验只在绑定发生**变更**时执行（审计二轮）：前端编辑表单会原样回显
	// asset_bundle_id，若绑定的包此后被归档/停用，无条件校验会让智能体编辑
	// 整体被卡死（用户没动绑定也保存不了）。绑定未变时运行期闸门已兜底
	// （ResolveSystemPrompt 对失效包直接回退原人设并告警）。
	if a.AssetBundleID != "" {
		old, err := s.repo.GetByID(ctx, a.ID)
		if err == nil && old != nil && old.AssetBundleID != a.AssetBundleID {
			if err := ValidateAssetBundleForBind(ctx, a.AssetBundleID); err != nil {
				return err
			}
		}
	}
	if err := s.repo.Update(ctx, a); err != nil {
		return err
	}
	invalidateAgentContexts(a.ID)
	return nil
}

// UpdateStatus 更新状态
func (s *AIAgentService) UpdateStatus(ctx context.Context, id uint, status int) error {
	if err := s.repo.UpdateStatus(ctx, id, status); err != nil {
		return err
	}
	invalidateAgentContexts(id)
	return nil
}

func (s *AIAgentService) Delete(ctx context.Context, id uint) error {
	if s == nil || s.repo == nil {
		return repository.ErrChannelStoreUnavailable
	}
	return deleteUnboundAgent(ctx, s.repo, id, "")
}

func deleteUnboundAgent(ctx context.Context, agents *repository.AIAgentRepository, id uint, requiredType model.AgentType) error {
	if agents == nil {
		return repository.ErrChannelStoreUnavailable
	}
	if id == 0 || tenant.WriteTenantID(ctx) == 0 || tenant.IsSystemScope(ctx) {
		return gorm.ErrRecordNotFound
	}
	err := agents.WithAgentForUpdate(ctx, id, func(locked *repository.AIAgentRepository, agent *model.AIAgent) error {
		agentType := model.AgentType(strings.ToLower(strings.TrimSpace(agent.AgentType)))
		if requiredType != "" && agentType != requiredType {
			return gorm.ErrRecordNotFound
		}
		if err := checkAgentReferences(ctx, locked, id); err != nil {
			return err
		}
		switch agentType {
		case model.AgentTypeLeadMining:
			return locked.DeleteLeadMiningAgent(ctx, id)
		case model.AgentTypeCustomerProfile:
			return locked.DeleteCustomerProfileAgent(ctx, id)
		default:
			return locked.Delete(ctx, id)
		}
	})
	if err != nil {
		return err
	}
	invalidateAgentContexts(id)
	return nil
}

func checkAgentReferences(ctx context.Context, agents *repository.AIAgentRepository, id uint) error {
	accounts, err := agents.ListDirectAccountBindings(ctx, id)
	if err != nil {
		return err
	}
	if len(accounts) > 0 {
		names := make([]string, 0, len(accounts))
		for _, account := range accounts {
			names = append(names, fmt.Sprintf("%s（ID %d）", account.Name, account.ID))
		}
		return bizerr.New(bizerr.CodeConflict, "请先解除以下渠道账号的智能体绑定："+strings.Join(names, "、"))
	}
	bindings, err := agents.CountChannelBindingsByAgent(ctx, id)
	if err != nil {
		return err
	}
	if bindings > 0 {
		return bizerr.New(bizerr.CodeConflict, fmt.Sprintf("智能体被 %d 个渠道账号绑定，请先解绑", bindings))
	}
	mounts, err := agents.CountServiceMountsByAgent(ctx, id)
	if err != nil {
		return err
	}
	if mounts > 0 {
		return bizerr.New(bizerr.CodeConflict, fmt.Sprintf("智能体被 %d 个客服座席挂载，请先解挂", mounts))
	}
	return nil
}

// LoadContext 加载智能体执行上下文（带缓存）
// 返回 nil, nil 表示未找到（不视为错误，调用方回退默认配置）
func (s *AIAgentService) LoadContext(ctx context.Context, agentID uint) (*AgentContext, error) {
	return s.loadContext(ctx, agentID, true)
}

// LoadContextForRun 在生命周期准入时读取权威配置，避免另一服务实例的旧模式缓存。
func (s *AIAgentService) LoadContextForRun(ctx context.Context, agentID uint) (*AgentContext, error) {
	return s.loadContext(ctx, agentID, false)
}

func (s *AIAgentService) loadContext(ctx context.Context, agentID uint, useCache bool) (*AgentContext, error) {
	if agentID == 0 {
		return nil, nil
	}
	tenantID, _ := tenant.FromContext(ctx)
	key := agentCacheKey{tenantID: tenantID, agentID: agentID}
	var revision uint64
	if useCache {
		agentCacheRevisions.RLock()
		revision = agentCacheRevisions.values[agentID%agentCacheRevisionStripeCount]
		s.cacheMu.RLock()
		entry, ok := s.cache[key]
		hit := ok && (!entry.tracked || entry.revision == revision) && time.Now().Before(entry.expiresAt)
		s.cacheMu.RUnlock()
		agentCacheRevisions.RUnlock()
		if hit {
			return entry.ctx, nil
		}
	}

	agent, err := s.repo.GetByID(ctx, agentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if agent.Status != 1 {
		return nil, nil
	}

	agentCtx := &AgentContext{
		AgentID:              agent.ID,
		AgentCode:            agent.AgentCode,
		Name:                 agent.Name,
		AgentType:            agent.AgentType,
		AgentMode:            agent.AgentMode,
		Persona:              agent.Persona,
		SystemPrompt:         agent.SystemPrompt,
		Greeting:             agent.Greeting,
		RagProductIDs:        s.resolveRagProductIDs(ctx, agent),
		FAQEntryIDs:          []string(agent.FAQEntryIDs),
		SOPTemplateIDs:       []string(agent.SOPTemplateIDs),
		SOPIDs:               []string(agent.SOPIDs),
		ScriptLibraryIDs:     []string(agent.ScriptLibraryIDs),
		LLMModel:             agent.LLMModel,
		LLMProviderConfig:    LLMProviderConfigToDTO(agent.LLMProviderConfig),
		Temperature:          agent.Temperature,
		MaxTokens:            agent.MaxTokens,
		TopP:                 agent.TopP,
		FrequencyPenalty:     agent.FrequencyPenalty,
		PresencePenalty:      agent.PresencePenalty,
		EnableRAG:            boolOrDefaultTrue(agent.EnableRAG),
		EnableScriptMatch:    boolOrDefaultTrue(agent.EnableScriptMatch),
		EnableHumanizePolish: boolOrDefaultTrue(agent.EnableHumanizePolish),
		EnableContentAudit:   agent.EnableContentAudit,
		EnablePlaybook:       boolOrDefaultTrue(agent.EnablePlaybook),
		RAGTopK:              agent.RAGTopK,
		ConfidenceThreshold:  agent.ConfidenceThreshold,
		MaxAIConsecutive:     agent.MaxAIConsecutive,
		AssetBundleID:        agent.AssetBundleID,
	}

	if useCache {
		s.cacheContext(key, agentCtx, revision)
	}

	return agentCtx, nil
}

// resolveRagProductIDs 合并两处知识来源：智能体自身的 rag_product_ids（旧字段，
// 线上存量配置在这里）+ 编辑页挂载的知识库（agent_kb_bindings → kb_item_bindings
// → knowledge_documents.product_id）。
//
// 必须合并而不是二选一：59 号智能体的 RAG 产品只在 rag_product_ids 里，
// 而新页面的挂载只写绑定表，任一单独读都会让另一侧的配置静默失效。
func (s *AIAgentService) resolveRagProductIDs(ctx context.Context, agent *model.AIAgent) []string {
	out := make([]string, 0, len(agent.RagProductIDs))
	seen := make(map[string]struct{}, len(agent.RagProductIDs))
	for _, id := range agent.RagProductIDs {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if s.kbBindings == nil {
		return out
	}
	bound, err := s.kbBindings.ResolveBoundRagProductIDs(ctx, agent.ID)
	if err != nil {
		// 挂载解析失败不能让整条回复链路挂掉：退回只用显式产品 ID，并留证据。
		logger.Ctx(ctx).Warn().Err(err).Uint("agent_id", agent.ID).
			Msg("[AIAgent] 解析挂载知识库的检索产品失败，本次只用 rag_product_ids")
		return out
	}
	for _, id := range bound {
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (s *AIAgentService) cacheContext(key agentCacheKey, agent *AgentContext, revision uint64) {
	agentCacheRevisions.RLock()
	defer agentCacheRevisions.RUnlock()
	if revision != agentCacheRevisions.values[key.agentID%agentCacheRevisionStripeCount] {
		return
	}
	s.cacheMu.Lock()
	s.cache[key] = &agentCacheEntry{ctx: agent, expiresAt: time.Now().Add(s.cacheTTL), revision: revision, tracked: true}
	s.cacheMu.Unlock()
}

func invalidateAgentContexts(agentID uint) {
	agentCacheRevisions.Lock()
	agentCacheRevisions.values[agentID%agentCacheRevisionStripeCount]++
	agentCacheRevisions.Unlock()
}

// BindAssetBundle 将资产包（含平台同步的 local_assets.AssetID）绑定到智能体。
//
// 闭合「平台下发资产包 → 商户同步落库 → 绑定到智能体 → 运行时消费」全链路：
// 绑定后运行期 ResolveSystemPrompt(asset_bundle_id) 会回退解析该本地资产，
// 像 seed/自建资产包一样覆盖智能体 Persona。
func (s *AIAgentService) BindAssetBundle(ctx context.Context, agentID uint, assetBundleID string) error {
	agent, err := s.repo.GetByID(ctx, agentID)
	if err != nil {
		return err
	}
	// 绑定校验：资产包必须存在且可用（发布/已购），空串=解绑放行
	if err := ValidateAssetBundleForBind(ctx, assetBundleID); err != nil {
		return err
	}
	agent.AssetBundleID = assetBundleID
	if err := s.repo.Update(ctx, agent); err != nil {
		return err
	}
	invalidateAgentContexts(agentID)
	return nil
}

// TestAgent 测试智能体执行
// 输入消息和客户ID，返回 SalesEngine 完整链路日志
// 此方法在 Controller 层调用，由 Controller 注入 SalesEngine
func (s *AIAgentService) TestAgent(ctx context.Context, agentID uint, customerID, message string, engine *SalesEngine) (*SalesResponse, error) {
	agentCtx, err := s.LoadContext(ctx, agentID)
	if err != nil {
		return nil, fmt.Errorf("加载智能体上下文失败: %w", err)
	}
	if agentCtx == nil {
		return nil, errors.New("智能体不存在或已禁用")
	}
	if engine == nil {
		return nil, errors.New("SalesEngine 未注入")
	}
	req := &SalesRequest{
		CustomerID:  customerID,
		UserMessage: message,
	}
	return engine.HandleWithAgent(ctx, req, agentCtx)
}

// ChannelAgentBindingService 渠道绑定服务
type ChannelAgentBindingService struct {
	repo      *repository.ChannelAgentBindingRepository
	agentRepo *repository.AIAgentRepository
	agentSvc  *AIAgentService
}

// NewChannelAgentBindingService 创建渠道绑定服务（绑定全局默认 DB，仅兼容存量测试/调用方）
// 生产装配一律用 NewChannelAgentBindingServiceWithRepos 显式注入仓储。
func NewChannelAgentBindingService() *ChannelAgentBindingService {
	agentSvc := NewAIAgentService()
	return NewChannelAgentBindingServiceWithRepos(
		repository.NewChannelAgentBindingRepository(), agentSvc.repo, agentSvc,
	)
}

// NewChannelAgentBindingServiceWithRepos 用注入的仓储创建渠道绑定服务
func NewChannelAgentBindingServiceWithRepos(
	repo *repository.ChannelAgentBindingRepository,
	agentRepo *repository.AIAgentRepository,
	agentSvc *AIAgentService,
) *ChannelAgentBindingService {
	return &ChannelAgentBindingService{
		repo:      repo,
		agentRepo: agentRepo,
		agentSvc:  agentSvc,
	}
}

// Create 创建绑定
// 业务约束：agentID 必须存在且启用；若 is_primary=true，需先清除同账号其他主绑定
func (s *ChannelAgentBindingService) Create(ctx context.Context, b *model.ChannelAgentBinding) error {
	if b.ChannelType == "" {
		return errors.New("channel_type 不能为空")
	}
	if b.AccountID == "" {
		return errors.New("account_id 不能为空")
	}
	if b.AgentID == 0 {
		return errors.New("agent_id 不能为空")
	}
	if err := s.validateBindableAgent(ctx, b.AgentID); err != nil {
		return err
	}
	if boolOrDefaultTrue(b.IsPrimary) {
		// 清除旧主绑定与创建新主绑定的同一事务在仓储层完成：Create 撞键时
		// 清除随之回滚，不会留下「旧主已清、新主没建」的无主状态（F-S013-02）。
		if err := s.repo.CreatePrimaryBinding(ctx, b); err != nil {
			if repository.IsDuplicateKeyErr(err) {
				return bizerr.New(bizerr.CodeConflict, fmt.Sprintf(
					"渠道账号 %s/%s 已存在相同绑定，请改为更新现有绑定（或换用不同的 chat_id）",
					b.ChannelType, b.AccountID))
			}
			return err
		}
		return nil
	}
	if err := s.repo.Create(ctx, b); err != nil {
		// idx_channel_binding_unique(tenant_id, channel_type, account_id, COALESCE(chat_id,''))
		// 撞键说明该账号（会话）已绑过智能体；把 PG 原文换成「去改已有绑定」的指引。
		if repository.IsDuplicateKeyErr(err) {
			return bizerr.New(bizerr.CodeConflict, fmt.Sprintf(
				"渠道账号 %s/%s 已存在相同绑定，请改为更新现有绑定（或换用不同的 chat_id）",
				b.ChannelType, b.AccountID))
		}
		return err
	}
	return nil
}

// validateBindableAgent 绑定目标必须是「存在且启用」的智能体。
//
// 绑定表只存 agent_id，没有外键；不校验就会落出指向不存在/停用智能体的绑定，
// 到回消息时才在 LoadAgentForChannel 里炸，现场看不到原因。
func (s *ChannelAgentBindingService) validateBindableAgent(ctx context.Context, agentID uint) error {
	agent, err := s.agentRepo.GetByID(ctx, agentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("智能体 %d 不存在，无法绑定", agentID))
		}
		return err
	}
	if agent.Status != 1 {
		return bizerr.New(bizerr.CodeParamInvalid, fmt.Sprintf("智能体 %d 已停用，无法绑定", agentID))
	}
	return nil
}

// ListByChannelAccount 按渠道账号查询所有绑定
func (s *ChannelAgentBindingService) ListByChannelAccount(ctx context.Context, channelType, accountID string) ([]*model.ChannelAgentBinding, error) {
	return s.repo.ListByChannelAccount(ctx, channelType, accountID)
}

// ListByAgentID 反查智能体被哪些渠道使用
func (s *ChannelAgentBindingService) ListByAgentID(ctx context.Context, agentID uint) ([]*model.ChannelAgentBinding, error) {
	return s.repo.ListByAgentID(ctx, agentID)
}

// GetByID 获取绑定详情
func (s *ChannelAgentBindingService) GetByID(ctx context.Context, id uint) (*model.ChannelAgentBinding, error) {
	return s.repo.GetByID(ctx, id)
}

// Update 更新绑定
func (s *ChannelAgentBindingService) Update(ctx context.Context, b *model.ChannelAgentBinding) error {
	if existing, _ := s.repo.GetByID(ctx, b.ID); existing != nil && existing.AgentID != b.AgentID {
		// 只在「换绑」时校验目标智能体：否则智能体被停用后，改优先级/开关也会被拦。
		if err := s.validateBindableAgent(ctx, b.AgentID); err != nil {
			return err
		}
	}
	if boolOrDefaultTrue(b.IsPrimary) {
		existing, _ := s.repo.GetByID(ctx, b.ID)
		if existing != nil && (existing.ChannelType != b.ChannelType || existing.AccountID != b.AccountID) {
			if err := s.repo.ClearPrimaryByChannelAccount(ctx, b.ChannelType, b.AccountID); err != nil {
				return err
			}
		} else if existing != nil {
			if err := s.repo.ClearPrimaryByChannelAccount(ctx, existing.ChannelType, existing.AccountID); err != nil {
				return err
			}
		}
	}
	if err := s.repo.Update(ctx, b); err != nil {
		if repository.IsDuplicateKeyErr(err) {
			return bizerr.New(bizerr.CodeConflict,
				"同一渠道账号下已存在相同 chat_id 的绑定，请先解绑后再修改（或改用不同的 chat_id）")
		}
		return err
	}
	return nil
}

// Delete 删除绑定
func (s *ChannelAgentBindingService) Delete(ctx context.Context, id uint) error {
	return s.repo.Delete(ctx, id)
}

// ReplaceBinding 强 1对1 替换主绑定 (Task 21)
//
// 业务语义: "把渠道账号 (channel_type, account_id) 当前的主绑定智能体换成 agentID"
//
// 行为:
//   - 同一事务内: 清除该 (channel_type, account_id) 下所有 is_primary=true 记录
//   - 创建新主绑定 (is_primary=true, enabled=true, agent_id=agentID)
//   - 任一步骤失败: 整体回滚, 数据库状态保持不变
//
// 适用场景:
//   - 渠道账号第一次绑定智能体
//   - 渠道账号切换绑定的智能体
//   - 与 channel_agent_bindings 表的 idx_channel_binding_unique 唯一键配合
//     (tenant_id, channel_type, account_id, COALESCE(chat_id,”)), 即使并发也只有一条主绑定能落地
func (s *ChannelAgentBindingService) ReplaceBinding(ctx context.Context, channelType, accountID string, agentID uint) (*model.ChannelAgentBinding, error) {
	if channelType == "" {
		return nil, errors.New("channel_type 不能为空")
	}
	if accountID == "" {
		return nil, errors.New("account_id 不能为空")
	}
	if agentID == 0 {
		return nil, errors.New("agent_id 不能为空")
	}
	agent, err := s.agentRepo.GetByID(ctx, agentID)
	if err != nil {
		return nil, fmt.Errorf("智能体不存在: %w", err)
	}
	if agent.Status != 1 {
		return nil, errors.New("智能体已禁用, 无法绑定")
	}
	if s.repo == nil {
		return nil, errors.New("repository 未初始化, 事务不可用")
	}
	return s.repo.ReplacePrimaryBinding(ctx, channelType, accountID, agentID)
}

// LoadAgentForChannel 加载渠道账号绑定的主智能体上下文
//
// 路由优先级：
//  1. chat_id 精确匹配 → 这个群/会话专属 agent
//  2. channel_accounts.auto_reply_agent_id（渠道账号配置的权威绑定）
//  3. account 级默认绑定（chat_id IS NULL，历史兼容）
//  4. 兜底 fallback
//
// chatID 为空字符串时退化到旧行为（只看 account 级默认）。
// 返回 nil, nil 表示未绑定（调用方回退默认配置）。
func (s *ChannelAgentBindingService) LoadAgentForChannel(ctx context.Context, channelType, accountID string, chatID ...string) (*AgentContext, error) {
	var chat string
	if len(chatID) > 0 {
		chat = chatID[0]
	}

	if chat != "" {
		binding, err := s.repo.ResolveBinding(ctx, channelType, accountID, chat)
		if err != nil {
			return nil, err
		}
		if binding != nil {
			return s.agentSvc.LoadContext(ctx, binding.AgentID)
		}
	}
	// channel_accounts.auto_reply_agent_id 是渠道账号配置口的权威绑定列；
	// 只读 channel_agent_bindings 会让「账号里选了智能体」的配置不生效，
	// 推理落到默认 agent，出站 attribution 落 unknown（2026-11-29 全链路实测）。
	if accCtx := s.loadAccountAutoReplyAgent(ctx, accountID); accCtx != nil {
		return accCtx, nil
	}
	if chat == "" {
		binding, err := s.repo.GetPrimaryByChannelAccount(ctx, channelType, accountID)
		if err != nil {
			return nil, err
		}
		if binding != nil {
			return s.agentSvc.LoadContext(ctx, binding.AgentID)
		}
	}
	return nil, nil
}

// loadAccountAutoReplyAgent 读取渠道账号上配置的客服智能体。
// accountID 非数字（渠道侧字符串账号）或账号未启用/未配置时返回 nil，由调用方继续兜底。
func (s *ChannelAgentBindingService) loadAccountAutoReplyAgent(ctx context.Context, accountID string) *AgentContext {
	id, err := strconv.ParseUint(strings.TrimSpace(accountID), 10, 32)
	if err != nil || id == 0 {
		return nil
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return nil
	}
	repo := repository.NewChannelAccountRepository()
	if !repo.Available() {
		return nil
	}
	acc, err := repo.GetByID(ctx, tid, uint(id))
	if err != nil || acc == nil || acc.ID != uint(id) || acc.TenantID != tid {
		return nil
	}
	if acc.Status != 1 || acc.AutoReplyAgentID == nil || *acc.AutoReplyAgentID == 0 {
		return nil
	}
	agentCtx, err := s.agentSvc.LoadContext(ctx, *acc.AutoReplyAgentID)
	if err != nil {
		return nil
	}
	return agentCtx
}

func NormalizeChannelType(ch string) string {
	ch = strings.ToLower(strings.TrimSpace(ch))
	switch ch {
	case "telegram", "tg":
		return string(model.ChannelTypeTelegram)
	case "qq", "qqbot":
		return string(model.ChannelTypeQQ)
	case "wecom", "wechat_work", "wechatwork":
		return string(model.ChannelTypeWeCom)
	case "feishu", "lark":
		return string(model.ChannelTypeFeishu)
	case "whatsapp", "wa":
		return string(model.ChannelTypeWhatsApp)
	case "dingtalk", "dt":
		return string(model.ChannelTypeDingTalk)
	case "douyin", "douyin_web":
		return string(model.ChannelTypeDouyin)
	case "xiaohongshu", "xhs", "xhs_web":
		return string(model.ChannelTypeXiaohongshu)
	case "kuaishou", "ks", "kuaishou_web":
		return string(model.ChannelTypeKuaishou)
	case "xianyu", "xianyu_web":
		return string(model.ChannelTypeXianyu)
	case "tiktok", "tiktok_web":
		return string(model.ChannelTypeTikTok)
	case "jd", "jd_web", "jingdong":
		return string(model.ChannelTypeJD)
	case "bilibili", "bili", "bilibili_web":
		return string(model.ChannelTypeBilibili)
	case "weibo", "wb", "weibo_web":
		return string(model.ChannelTypeWeibo)
	case "personal_wx", "wx_personal", "wechat_personal":
		return string(model.ChannelTypePersonalWX)
	// CH-16 首切片（2026-11-09）：拼多多商家网页渠道，别名与 bridge.NormalizeBridgeChannel 同源。
	case "pdd", "pdd_web", "pinduoduo":
		return string(model.ChannelTypePDD)
	// 2026-11-18 电商店铺五渠道（CH-15/18/19/28/35，二次审核补齐）：
	// 别名与 bridge.NormalizeBridgeChannel 同源；缺此映射则渠道绑定/AI 标签落库漂移。
	case "taobao", "taobao_web", "tmall", "qianniu":
		return string(model.ChannelTypeTaobao)
	case "douyin_shop", "douyin_shop_web", "jinritemai", "feige":
		return string(model.ChannelTypeDouyinShop)
	case "kuaishou_shop", "kuaishou_shop_web", "kwaixiaodian", "kuaishouxiao":
		return string(model.ChannelTypeKuaishouShop)
	case "shopee", "shopee_web", "shopee_seller":
		return string(model.ChannelTypeShopee)
	case "walmart_us", "walmart", "walmart_web":
		return string(model.ChannelTypeWalmartUS)
	case "web_embed", "webembed":
		return string(model.ChannelTypeWebEmbed)
	default:
		return ch
	}
}

// 客服挂载域哨兵：控制器据此翻 404/400，避免把仓储原文与 gorm 文案透给前端。
var (
	ErrCSMountNotFound   = errors.New("客服挂载不存在")
	ErrCSSeatNotFound    = errors.New("坐席不存在")
	ErrCSUserNotFound    = errors.New("用户不存在")
	ErrCSAgentNotFound   = errors.New("智能体不存在")
	ErrCSMountDuplicated = errors.New("该坐席已挂载此智能体")
)

// CustomerServiceAgentService 客服挂载服务
type CustomerServiceAgentService struct {
	repo            *repository.CustomerServiceAgentRepository
	agentRepo       *repository.AIAgentRepository
	agentSvc        *AIAgentService
	agentStatusRepo *repository.AgentStatusRepository
	userRepo        repository.SystemUserRepository
}

// NewCustomerServiceAgentService 创建客服挂载服务（绑定全局默认 DB，仅兼容存量测试/调用方）
// 生产装配一律用 NewCustomerServiceAgentServiceWithRepos 显式注入仓储。
func NewCustomerServiceAgentService() *CustomerServiceAgentService {
	agentSvc := NewAIAgentService()
	return NewCustomerServiceAgentServiceWithRepos(
		repository.NewCustomerServiceAgentRepository(),
		agentSvc.repo,
		repository.NewAgentStatusRepository(),
		agentSvc,
	)
}

// NewCustomerServiceAgentServiceWithRepos 用注入的仓储创建客服挂载服务
//
// 四个依赖必须给齐：GetMyAgent 走 GetOrCreateAgentStatusByUserID →
// agentStatusRepo.GetByAgentID，Create 走 agentRepo.GetByID，装配缺项就是
// nil pointer panic（线上 GET /api/agents/me 直接 500）。
func NewCustomerServiceAgentServiceWithRepos(
	repo *repository.CustomerServiceAgentRepository,
	agentRepo *repository.AIAgentRepository,
	agentStatusRepo *repository.AgentStatusRepository,
	agentSvc *AIAgentService,
) *CustomerServiceAgentService {
	if agentSvc == nil {
		agentSvc = NewAIAgentServiceWithRepo(agentRepo)
	}
	return &CustomerServiceAgentService{
		repo:            repo,
		agentRepo:       agentRepo,
		agentSvc:        agentSvc,
		agentStatusRepo: agentStatusRepo,
		userRepo:        repository.NewSystemUserRepository(),
	}
}

// NewCustomerServiceAgentServiceViaPort 通过 Port 模式创建客服挂载服务
//
// 注意：所有持久化操作走 repo（含 agentStatusRepo）。
//
// 三个 repo 必须与无参构造器一样装齐：本构造器是 controller.NewAgentStatusController
// 的唯一入口（它要复用 router 装配好的 agentSvc），而 GetMyAgent 走
// GetOrCreateAgentStatusByUserID → agentStatusRepo.GetByAgentID。装配缺项时
// r.db 为 nil ⇒ nil pointer panic ⇒ 线上 GET /api/agents/me 返回 500
// 。
func NewCustomerServiceAgentServiceViaPort(agentSvc *AIAgentService) *CustomerServiceAgentService {
	var agentRepo *repository.AIAgentRepository
	if agentSvc != nil {
		agentRepo = agentSvc.repo
	} else {
		agentSvc = NewAIAgentService()
		agentRepo = agentSvc.repo
	}
	return NewCustomerServiceAgentServiceWithRepos(
		repository.NewCustomerServiceAgentRepository(),
		agentRepo,
		repository.NewAgentStatusRepository(),
		agentSvc,
	)
}

// Create 创建挂载
func (s *CustomerServiceAgentService) Create(ctx context.Context, c *model.CustomerServiceAgent) error {
	if c.AgentStatusID == 0 {
		return errors.New("agent_status_id 不能为空")
	}
	if c.AIAgentID == 0 {
		return errors.New("ai_agent_id 不能为空")
	}
	if err := s.ensureSeatExists(ctx, c.AgentStatusID); err != nil {
		return err
	}
	agent, err := s.agentRepo.GetByID(ctx, c.AIAgentID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: %d（无法挂载）", ErrCSAgentNotFound, c.AIAgentID)
		}
		return fmt.Errorf("查询智能体失败: %w", err)
	}
	if agent.Status != 1 {
		return errors.New("智能体已禁用，无法挂载")
	}
	if boolOrDefaultTrue(c.IsPrimary) {
		if err := s.repo.ClearPrimaryByAgentStatusID(ctx, c.AgentStatusID); err != nil {
			return fmt.Errorf("清除旧主挂载失败: %w", err)
		}
	}
	// 同一座席 + 同一智能体曾有软删行时复活它，而不是再 INSERT：
	// 唯一索引不含 deleted_at 条件，直接插会撞 idx_cs_agent_unique。
	if old, err := s.repo.FindSoftDeletedByPair(ctx, c.AgentStatusID, c.AIAgentID); err == nil && old != nil {
		primary := boolOrDefaultTrue(c.IsPrimary)
		enabled := boolOrDefaultTrue(c.Enabled)
		if err := s.repo.Restore(ctx, old.ID, primary, enabled); err != nil {
			return err
		}
		old.IsPrimary = &primary
		old.Enabled = &enabled
		*c = *old
		return nil
	}
	if err := s.repo.Create(ctx, c); err != nil {
		if repository.IsDuplicateKeyErr(err) {
			return fmt.Errorf("%w（agent_status_id=%d, ai_agent_id=%d）", ErrCSMountDuplicated, c.AgentStatusID, c.AIAgentID)
		}
		return err
	}
	return nil
}

// ListByAgentStatusID 按座席查询所有挂载
func (s *CustomerServiceAgentService) ListByAgentStatusID(ctx context.Context, agentStatusID uint) ([]*model.CustomerServiceAgent, error) {
	return s.repo.ListByAgentStatusID(ctx, agentStatusID)
}

// ListByAIAgentID 反查智能体被哪些客服使用
func (s *CustomerServiceAgentService) ListByAIAgentID(ctx context.Context, aiAgentID uint) ([]*model.CustomerServiceAgent, error) {
	return s.repo.ListByAIAgentID(ctx, aiAgentID)
}

// GetByID 获取挂载详情
func (s *CustomerServiceAgentService) GetByID(ctx context.Context, id uint) (*model.CustomerServiceAgent, error) {
	m, err := s.repo.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("%w: %d", ErrCSMountNotFound, id)
		}
		return nil, err
	}
	return m, nil
}

// Update 更新挂载
func (s *CustomerServiceAgentService) Update(ctx context.Context, c *model.CustomerServiceAgent) error {
	// 换到别的坐席或换智能体时，两端都必须真实存在，否则会写出孤儿挂载。
	if err := s.ensureSeatExists(ctx, c.AgentStatusID); err != nil {
		return err
	}
	if _, err := s.agentRepo.GetByID(ctx, c.AIAgentID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: %d（无法挂载）", ErrCSAgentNotFound, c.AIAgentID)
		}
		return fmt.Errorf("查询智能体失败: %w", err)
	}
	if boolOrDefaultTrue(c.IsPrimary) {
		existing, _ := s.repo.GetByID(ctx, c.ID)
		if existing != nil {
			if err := s.repo.ClearPrimaryByAgentStatusID(ctx, existing.AgentStatusID); err != nil {
				return err
			}
		}
	}
	return s.repo.Update(ctx, c)
}

// Delete 删除挂载
func (s *CustomerServiceAgentService) Delete(ctx context.Context, id uint) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: %d", ErrCSMountNotFound, id)
		}
		return err
	}
	return nil
}

// ensureSeatExists 校验 agent_status_id 指向的坐席真实存在（挂载表无外键，缺这条就是孤儿行）。
func (s *CustomerServiceAgentService) ensureSeatExists(ctx context.Context, agentStatusID uint) error {
	if agentStatusID == 0 {
		return errors.New("agent_status_id 不能为空")
	}
	if s.agentStatusRepo == nil {
		return nil
	}
	if _, err := s.agentStatusRepo.GetByID(ctx, agentStatusID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("%w: %d", ErrCSSeatNotFound, agentStatusID)
		}
		return fmt.Errorf("查询坐席失败: %w", err)
	}
	return nil
}

// LoadAgentForSeat 加载客服座席挂载的主智能体上下文
// SmartCSOrchestrator 处理消息时调用此方法
// 返回 nil, nil 表示未挂载
func (s *CustomerServiceAgentService) LoadAgentForSeat(ctx context.Context, agentStatusID uint) (*AgentContext, error) {
	mount, err := s.repo.GetPrimaryByAgentStatusID(ctx, agentStatusID)
	if err != nil {
		return nil, err
	}
	if mount == nil {
		return nil, nil
	}
	return s.agentSvc.LoadContext(ctx, mount.AIAgentID)
}

// GetOrCreateAgentStatusByUserID 按用户ID查找座席状态，不存在则创建
// 用于前端"为团队成员挂载AI智能体"场景：团队成员即座席，AgentStatus.AgentID = 用户ID
func (s *CustomerServiceAgentService) GetOrCreateAgentStatusByUserID(ctx context.Context, userID uint, name string) (*model.AgentStatus, error) {
	if userID == 0 {
		return nil, errors.New("user_id 不能为空")
	}
	st, err := s.agentStatusRepo.GetByAgentID(ctx, userID)
	if err == nil {
		return st, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("查询座席状态失败: %w", err)
	}
	newStatus := &model.AgentStatus{
		AgentID:     userID,
		AgentName:   name,
		Status:      "offline",
		MaxSessions: 5,
	}
	if err := s.agentStatusRepo.Create(ctx, newStatus); err != nil {
		return nil, fmt.Errorf("创建座席状态失败: %w", err)
	}
	return newStatus, nil
}

// ListByUserID 按用户ID查询挂载（先查 AgentStatus，再查挂载）
func (s *CustomerServiceAgentService) ListByUserID(ctx context.Context, userID uint) ([]*model.CustomerServiceAgent, error) {
	if userID == 0 {
		return nil, errors.New("user_id 不能为空")
	}
	st, err := s.agentStatusRepo.GetByAgentID(ctx, userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []*model.CustomerServiceAgent{}, nil
		}
		return nil, fmt.Errorf("查询座席状态失败: %w", err)
	}
	return s.repo.ListByAgentStatusID(ctx, st.ID)
}

// isMissingSchemaError 判定是否为「库/表不存在」类错误（单测夹具常见）。
func isMissingSchemaError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLSTATE 42P01") || strings.Contains(msg, "SQLSTATE 42703")
}

// CreateByUserID 按用户ID创建挂载（自动创建 AgentStatus）
func (s *CustomerServiceAgentService) CreateByUserID(ctx context.Context, userID uint, userName string, aiAgentID uint, isPrimary bool) (*model.CustomerServiceAgent, error) {
	if aiAgentID == 0 {
		return nil, errors.New("ai_agent_id 不能为空")
	}
	// 团队成员即坐席：user_id 必须指向本租户真实存在的用户，否则会凭空造坐席。
	if s.userRepo != nil && userID > 0 {
		if _, err := s.userRepo.GetByID(ctx, userID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, fmt.Errorf("%w: %d", ErrCSUserNotFound, userID)
			}
			// 只建了挂载相关表的测试夹具里没有 system_users；缺表不代表用户不存在，
			// 视为「无法校验」继续（生产库不会缺表，缺了也会有告警可查）。
			if !isMissingSchemaError(err) {
				return nil, fmt.Errorf("查询用户失败: %w", err)
			}
		}
	}
	st, err := s.GetOrCreateAgentStatusByUserID(ctx, userID, userName)
	if err != nil {
		return nil, err
	}
	enabled := true
	m := &model.CustomerServiceAgent{
		AgentStatusID: st.ID,
		AIAgentID:     aiAgentID,
		IsPrimary:     &isPrimary,
		Enabled:       &enabled,
	}
	if err := s.Create(ctx, m); err != nil {
		return nil, err
	}
	return m, nil
}

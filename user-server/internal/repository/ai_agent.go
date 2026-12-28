package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// aiAgentListLimit 智能体列表上限：管理端下拉/列表全量拉取，封顶防止无界扫描。
	aiAgentListLimit = 500
	// channelBindingListLimit 单渠道账号/单智能体的绑定行数上限：业务上远小于该值。
	channelBindingListLimit = 500
	// csAgentMountListLimit 单座席/单智能体的挂载行数上限。
	csAgentMountListLimit = 500
)

// AIAgentRepository AI 智能体仓库
type AIAgentRepository struct {
	db *gorm.DB
}

// NewAIAgentRepository 创建智能体仓库（绑定全局默认 DB，仅兼容存量测试）
// 生产装配一律用 NewAIAgentRepositoryWithDB 显式注入句柄。
func NewAIAgentRepository() *AIAgentRepository {
	return &AIAgentRepository{db: GetDB()}
}

func NewAIAgentRepositoryWithDB(db *gorm.DB) *AIAgentRepository {
	return &AIAgentRepository{db: db}
}

// Create 创建智能体
func (r *AIAgentRepository) Create(ctx context.Context, agent *model.AIAgent) error {
	return r.db.WithContext(ctx).Create(agent).Error
}

// CountChannelBindingsByAgent 统计智能体被渠道账号绑定的数量
func (r *AIAgentRepository) CountChannelBindingsByAgent(ctx context.Context, agentID uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.ChannelAgentBinding{}).
		Where("agent_id = ?", agentID).Count(&n).Error
	return n, err
}

// CountServiceMountsByAgent 统计智能体被客服座席挂载的数量
func (r *AIAgentRepository) CountServiceMountsByAgent(ctx context.Context, agentID uint) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&model.CustomerServiceAgent{}).
		Where("ai_agent_id = ?", agentID).Count(&n).Error
	return n, err
}

func (r *AIAgentRepository) GetByID(ctx context.Context, id uint) (*model.AIAgent, error) {
	var a model.AIAgent
	if err := r.db.WithContext(ctx).First(&a, id).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *AIAgentRepository) WithBindingAgents(ctx context.Context, ids []uint, save func(context.Context, []model.AIAgent) error) error {
	if r == nil || r.db == nil {
		return ErrChannelStoreUnavailable
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var agents []model.AIAgent
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).
			Select("id", "tenant_id", "agent_type", "status").
			Where("tenant_id = ? AND id IN ?", tenant.WriteTenantID(ctx), ids).
			Order("id ASC").Find(&agents).Error; err != nil {
			return err
		}
		return save(context.WithValue(ctx, txContextKey{}, tx), agents)
	})
}

func (r *AIAgentRepository) WithAgentForUpdate(ctx context.Context, id uint, apply func(*AIAgentRepository, *model.AIAgent) error) error {
	if r == nil || r.db == nil {
		return ErrChannelStoreUnavailable
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var agent model.AIAgent
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), id).First(&agent).Error; err != nil {
			return err
		}
		return apply(NewAIAgentRepositoryWithDB(tx), &agent)
	})
}

func (r *AIAgentRepository) ListDirectAccountBindings(ctx context.Context, agentID uint) ([]model.ChannelAccount, error) {
	if r == nil || r.db == nil {
		return nil, ErrChannelStoreUnavailable
	}
	var accounts []model.ChannelAccount
	err := r.db.WithContext(ctx).Select("id", "name").
		Where("tenant_id = ?", tenant.WriteTenantID(ctx)).
		Where("(auto_reply_agent_id = ? OR lead_mining_agent_id = ? OR customer_profile_agent_id = ?)", agentID, agentID, agentID).
		Order("id ASC").Find(&accounts).Error
	return accounts, err
}

// GetByCode 根据 agent_code 获取
func (r *AIAgentRepository) GetByCode(ctx context.Context, code string) (*model.AIAgent, error) {
	var a model.AIAgent
	if err := r.db.WithContext(ctx).Where("agent_code = ?", code).First(&a).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *AIAgentRepository) listFiltered(ctx context.Context, status int, keyword string) *gorm.DB {
	q := r.db.WithContext(ctx).Model(&model.AIAgent{}).
		Where("tenant_id = ?", tenant.WriteTenantID(ctx))
	if status >= 0 {
		q = q.Where("status = ?", status)
	}
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("name LIKE ? OR agent_code LIKE ? OR description LIKE ?", like, like, like)
	}
	return q
}

// List 列表查询（支持类型/状态/关键字筛选）
func (r *AIAgentRepository) List(ctx context.Context, agentType string, status int, keyword string) ([]*model.AIAgent, error) {
	q := r.listFiltered(ctx, status, keyword)
	if agentType != "" {
		q = q.Where("agent_type = ?", agentType)
	}
	var list []*model.AIAgent
	if err := q.Order("id DESC").Limit(aiAgentListLimit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (r *AIAgentRepository) ListExcludingType(ctx context.Context, excludedType string, status int, keyword string) ([]*model.AIAgent, error) {
	if excludedType == "" {
		return r.List(ctx, "", status, keyword)
	}
	return r.ListExcludingTypes(ctx, []string{excludedType}, status, keyword)
}

func (r *AIAgentRepository) ListExcludingTypes(ctx context.Context, excludedTypes []string, status int, keyword string) ([]*model.AIAgent, error) {
	q := r.listFiltered(ctx, status, keyword)
	excluded := make([]string, 0, len(excludedTypes))
	for _, agentType := range excludedTypes {
		if trimmed := strings.TrimSpace(agentType); trimmed != "" {
			excluded = append(excluded, trimmed)
		}
	}
	if len(excluded) > 0 {
		q = q.Where("agent_type NOT IN (?)", excluded)
	}
	var list []*model.AIAgent
	if err := q.Order("id DESC").Limit(aiAgentListLimit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ListEnabled 获取所有启用的智能体
func (r *AIAgentRepository) ListEnabled(ctx context.Context) ([]*model.AIAgent, error) {
	return r.ListExcludingTypes(ctx, model.AgentTypesWithOwnManagementPage, 1, "")
}

// Update 更新智能体
//
// 不用 Save：Save 的 UPDATE 命中 0 行时会回退成 ON CONFLICT(裸主键) DO UPDATE，
// 而租户闸对 excluded.tenant_id 是放行的 —— 跨租户按主键 Save 会把整行搬到
// 调用方租户下。这里用显式列 map：谓词只剩 WHERE id +
// 注入的 tenant_id，0 行就是 0 行；同时 map 不做零值裁剪，显式 false/0 能落库。
// 四个 *bool 能力开关为 nil 时跳过该列（保留原值），不解引用、不写 NULL。
func (r *AIAgentRepository) Update(ctx context.Context, agent *model.AIAgent) error {
	updates := map[string]any{
		"agent_code": agent.AgentCode, "name": agent.Name, "description": agent.Description,
		"avatar": agent.Avatar, "agent_type": agent.AgentType, "agent_mode": agent.AgentMode,
		"persona": agent.Persona, "system_prompt": agent.SystemPrompt, "greeting": agent.Greeting,
		"rag_product_ids": agent.RagProductIDs, "faq_entry_ids": agent.FAQEntryIDs,
		"sop_template_ids": agent.SOPTemplateIDs, "sop_ids": agent.SOPIDs,
		"script_library_ids": agent.ScriptLibraryIDs, "ab_experiment_ids": agent.ABExperimentIDs,
		"asset_bundle_id": agent.AssetBundleID,
		"llm_model":       agent.LLMModel, "llm_api_key": agent.LLMProviderConfig.APIKey,
		"llm_base_url": agent.LLMProviderConfig.BaseURL, "llm_api_type": agent.LLMProviderConfig.APIType,
		"llm_model_detail": agent.LLMProviderConfig.Model, "llm_max_retries": agent.LLMProviderConfig.MaxRetries,
		"llm_request_timeout": agent.LLMProviderConfig.RequestTimeout,
		"temperature":         agent.Temperature, "max_tokens": agent.MaxTokens, "top_p": agent.TopP,
		"frequency_penalty": agent.FrequencyPenalty, "presence_penalty": agent.PresencePenalty,
		"internal_language": agent.InternalLanguage, "target_language": agent.TargetLanguage,
		"enable_content_audit": agent.EnableContentAudit, "rag_top_k": agent.RAGTopK,
		"confidence_threshold": agent.ConfidenceThreshold, "max_ai_consecutive": agent.MaxAIConsecutive,
		"status": agent.Status, "version": agent.Version,
	}
	if agent.EnableRAG != nil {
		updates["enable_rag"] = *agent.EnableRAG
	}
	if agent.EnableScriptMatch != nil {
		updates["enable_script_match"] = *agent.EnableScriptMatch
	}
	if agent.EnableHumanizePolish != nil {
		updates["enable_humanize_polish"] = *agent.EnableHumanizePolish
	}
	if agent.EnablePlaybook != nil {
		updates["enable_playbook"] = *agent.EnablePlaybook
	}

	res := r.db.WithContext(ctx).Model(&model.AIAgent{}).
		Where("id = ?", agent.ID).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateStatus 更新状态
func (r *AIAgentRepository) UpdateStatus(ctx context.Context, id uint, status int) error {
	result := r.db.WithContext(ctx).Model(&model.AIAgent{}).Where("id = ?", id).Update("status", status)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Delete 删除智能体
// 注意：关联的 channel_agent_bindings 和 customer_service_agents 由数据库外键 ON DELETE CASCADE 自动级联删除
func (r *AIAgentRepository) Delete(ctx context.Context, id uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var agent model.AIAgent
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&agent, id).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.AgentKBBinding{}).Where("tenant_id = ? AND agent_id = ? AND enabled = ?", agent.TenantID, id, true).Update("enabled", false).Error; err != nil {
			return err
		}
		result := tx.Delete(&agent)
		if result.Error == nil && result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return result.Error
	})
}

func (r *AIAgentRepository) DeleteLeadMiningAgent(ctx context.Context, id uint) error {
	return r.deleteAgentWithRules(ctx, id, &model.LeadMiningRule{})
}

func (r *AIAgentRepository) DeleteCustomerProfileAgent(ctx context.Context, id uint) error {
	return r.deleteAgentWithRules(ctx, id, &model.CustomerProfileRule{})
}

func (r *AIAgentRepository) deleteAgentWithRules(ctx context.Context, id uint, rules any) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope = ? AND scope_id = ?",
			tenant.WriteTenantID(ctx), "agent", id).
			Delete(rules).Error; err != nil {
			return err
		}
		return NewAIAgentRepositoryWithDB(tx).Delete(ctx, id)
	})
}

// ChannelAgentBindingRepository 渠道绑定仓库
type ChannelAgentBindingRepository struct {
	db *gorm.DB
}

func NewChannelAgentBindingRepository() *ChannelAgentBindingRepository {
	return &ChannelAgentBindingRepository{db: GetDB()}
}

func NewChannelAgentBindingRepositoryWithDB(db *gorm.DB) *ChannelAgentBindingRepository {
	return &ChannelAgentBindingRepository{db: db}
}

// Create 创建绑定
//
// IsPrimary/Enabled 是 *bool：nil 落 DB 默认 true，显式 false 真写 false（GORM 对
// 非 nil 指针不做零值替换）。
//
// idx_channel_binding_unique 是普通唯一索引（不含 `deleted_at IS NULL`），软删行仍
// 占着 (tenant_id, group_code, account_id, COALESCE(chat_id,”))。因此「解绑后
// 重新绑定同一渠道账号」不能直接 INSERT：先在事务里找同键软删行并就地复活，找不到
// 才新建。同键仍有活行时保持原语义（INSERT 撞键 → 调用方提示改已有绑定）。
func (r *ChannelAgentBindingRepository) Create(ctx context.Context, b *model.ChannelAgentBinding) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return createOrRestoreChannelBinding(tx, b)
	})
}

// CreatePrimaryBinding 事务内「清同账号旧主标记 + 创建/复活新主绑定」。
//
// 与 service 层原来的 Clear + Create 两步相比：清除不再是独立提交，Create 撞键时
// 整个事务回滚，旧的主绑定保持 is_primary=true —— 不会出现清完插入失败、渠道账号
// 从此没有主智能体的状态。
func (r *ChannelAgentBindingRepository) CreatePrimaryBinding(ctx context.Context, b *model.ChannelAgentBinding) error {
	b.GroupCode = sourcechannel.GroupCode(b.GroupCode)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.ChannelAgentBinding{}).
			Scopes(groupCodeScope(b.GroupCode)).Where("account_id = ?", b.AccountID).
			Update("is_primary", false).Error; err != nil {
			return err
		}
		return createOrRestoreChannelBinding(tx, b)
	})
}

// createOrRestoreChannelBinding 同键软删行复活，否则插入。
func createOrRestoreChannelBinding(tx *gorm.DB, b *model.ChannelAgentBinding) error {
	b.GroupCode = sourcechannel.GroupCode(b.GroupCode)
	var existing model.ChannelAgentBinding
	err := tx.Unscoped().
		Scopes(groupCodeScope(b.GroupCode)).Where("account_id = ? AND COALESCE(chat_id, '') = ? AND deleted_at IS NOT NULL", b.AccountID, b.ChatID).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return tx.Create(b).Error
	}
	if err != nil {
		return err
	}
	updates := map[string]any{
		"deleted_at": nil,
		"chat_id":    b.ChatID,
		"chat_type":  b.ChatType,
		"priority":   b.Priority,
		"agent_id":   b.AgentID,
	}
	if b.IsPrimary != nil {
		updates["is_primary"] = *b.IsPrimary
	}
	if b.Enabled != nil {
		updates["enabled"] = *b.Enabled
	}
	if err := tx.Unscoped().Model(&model.ChannelAgentBinding{}).
		Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
		return err
	}
	b.ID = existing.ID
	return tx.First(b, existing.ID).Error
}

// ReplacePrimaryBinding 事务替换渠道账号主绑定: 清除旧主绑定 + 更新/创建新主绑定
//
// 旧主绑定行不能只把 is_primary 置 false 后再 INSERT 同键：该行仍占用
// idx_channel_binding_unique (tenant_id, group_code, account_id, COALESCE(chat_id,”))，
// 第二次切换必然 23505。这里在清除后按同键就地更新（软删行一并复活），只有确实
// 不存在同键行时才 INSERT。任一步骤失败整体回滚。
func (r *ChannelAgentBindingRepository) ReplacePrimaryBinding(ctx context.Context, channelType, accountID string, agentID uint) (*model.ChannelAgentBinding, error) {
	channelType = sourcechannel.GroupCode(channelType)
	var created *model.ChannelAgentBinding
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.ChannelAgentBinding{}).
			Scopes(groupCodeScope(channelType)).Where("account_id = ?", accountID).
			Update("is_primary", false).Error; err != nil {
			return err
		}

		var existing model.ChannelAgentBinding
		err := tx.Unscoped().
			Scopes(groupCodeScope(channelType)).Where("account_id = ? AND COALESCE(chat_id, '') = ''", accountID).
			First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			primary, enabled := true, true
			b := &model.ChannelAgentBinding{
				GroupCode: channelType,
				AccountID: accountID,
				AgentID:   agentID,
				IsPrimary: &primary,
				Enabled:   &enabled,
			}
			if err := tx.Create(b).Error; err != nil {
				return err
			}
			created = b
			return nil
		case err != nil:
			return err
		}

		if err := tx.Unscoped().Model(&model.ChannelAgentBinding{}).
			Where("id = ?", existing.ID).
			Updates(map[string]any{
				"deleted_at": nil,
				"chat_id":    "",
				"agent_id":   agentID,
				"is_primary": true,
				"enabled":    true,
			}).Error; err != nil {
			return err
		}
		var out model.ChannelAgentBinding
		if err := tx.First(&out, existing.ID).Error; err != nil {
			return err
		}
		created = &out
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (r *ChannelAgentBindingRepository) GetByID(ctx context.Context, id uint) (*model.ChannelAgentBinding, error) {
	var b model.ChannelAgentBinding
	if err := r.db.WithContext(ctx).First(&b, id).Error; err != nil {
		return nil, err
	}
	return &b, nil
}

// ListByChannelAccount 按渠道+账号ID查询所有绑定
func (r *ChannelAgentBindingRepository) ListByChannelAccount(ctx context.Context, channelType, accountID string) ([]*model.ChannelAgentBinding, error) {
	var list []*model.ChannelAgentBinding
	if err := r.db.WithContext(ctx).Scopes(groupCodeScope(channelType)).Where("account_id = ?", accountID).
		Order("is_primary DESC, id DESC").Limit(channelBindingListLimit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetPrimaryByChannelAccount 按渠道+账号ID查询主绑定
// 返回 nil, nil 表示未绑定（不视为错误）
func (r *ChannelAgentBindingRepository) GetPrimaryByChannelAccount(ctx context.Context, channelType, accountID string) (*model.ChannelAgentBinding, error) {
	var b model.ChannelAgentBinding
	err := r.db.WithContext(ctx).Scopes(groupCodeScope(channelType)).Where("account_id = ? AND is_primary = ? AND enabled = ?", accountID, true, true).First(&b).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &b, nil
}

// ListByAgentID 反查智能体被哪些渠道账号使用
func (r *ChannelAgentBindingRepository) ListByAgentID(ctx context.Context, agentID uint) ([]*model.ChannelAgentBinding, error) {
	var list []*model.ChannelAgentBinding
	if err := r.db.WithContext(ctx).Where("agent_id = ?", agentID).Order("id DESC").
		Limit(channelBindingListLimit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// ResolveBinding 按优先级路由查找渠道+账号+会话的最佳绑定
//
// 匹配优先级（从高到低）：
//  1. chat_id 精确匹配  + priority DESC（最具体）
//  2. chat_id IS NULL（account 级默认）+ priority DESC
//  3. is_primary=true 兜底
//
// 返回 nil, nil 表示未绑定
//
// 实现策略：两次参数化查询（先精确后默认），避免 OR 条件导致 Seq Scan + 消除 SQL 注入风险。
func (r *ChannelAgentBindingRepository) ResolveBinding(ctx context.Context, channelType, accountID, chatID string) (*model.ChannelAgentBinding, error) {
	// Step 1: chat_id 精确匹配 + 高 priority
	if chatID != "" {
		var b model.ChannelAgentBinding
		err := r.db.WithContext(ctx).
			Scopes(groupCodeScope(channelType)).Where("account_id = ? AND chat_id = ? AND enabled = ?", accountID, chatID, true).
			Order("priority DESC").
			Order("is_primary DESC").
			Order("id DESC").
			Limit(1).
			First(&b).Error
		if err == nil {
			return &b, nil
		}
		if err != gorm.ErrRecordNotFound {
			return nil, err
		}
	}

	// Step 2: chat_id IS NULL 的 account 级默认绑定
	{
		var b model.ChannelAgentBinding
		err := r.db.WithContext(ctx).
			Scopes(groupCodeScope(channelType)).Where("account_id = ? AND chat_id IS NULL AND enabled = ?", accountID, true).
			Order("priority DESC").
			Order("is_primary DESC").
			Order("id DESC").
			Limit(1).
			First(&b).Error
		if err == nil {
			return &b, nil
		}
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
}

// GetBindingByChatID 按渠道+账号+chat_id 精确查询（不含默认绑定）
func (r *ChannelAgentBindingRepository) GetBindingByChatID(ctx context.Context, channelType, accountID, chatID string) (*model.ChannelAgentBinding, error) {
	var b model.ChannelAgentBinding
	err := r.db.WithContext(ctx).Scopes(groupCodeScope(channelType)).Where("account_id = ? AND chat_id = ? AND enabled = ?", accountID, chatID, true).First(&b).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &b, nil
}

// Update 更新绑定
//
// 不用 Save（0 行命中会退化成按裸主键 ON CONFLICT，跨租户能把整行搬走）；用列 map
// 保留零值语义：is_primary/enabled 为 nil 时跳过（保留原值），显式 false 落库。
func (r *ChannelAgentBindingRepository) Update(ctx context.Context, b *model.ChannelAgentBinding) error {
	updates := map[string]any{
		"group_code": sourcechannel.GroupCode(b.GroupCode),
		"account_id": b.AccountID,
		"chat_id":    b.ChatID,
		"chat_type":  b.ChatType,
		"priority":   b.Priority,
		"agent_id":   b.AgentID,
	}
	if b.IsPrimary != nil {
		updates["is_primary"] = *b.IsPrimary
	}
	if b.Enabled != nil {
		updates["enabled"] = *b.Enabled
	}
	res := r.db.WithContext(ctx).Model(&model.ChannelAgentBinding{}).
		Where("id = ?", b.ID).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Delete 删除绑定
func (r *ChannelAgentBindingRepository) Delete(ctx context.Context, id uint) error {
	res := r.db.WithContext(ctx).Delete(&model.ChannelAgentBinding{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ClearPrimaryByChannelAccount 清除指定渠道账号下的所有主绑定标记
// 用于切换主智能体时先清空再设置
func (r *ChannelAgentBindingRepository) ClearPrimaryByChannelAccount(ctx context.Context, channelType, accountID string) error {
	return r.db.WithContext(ctx).Model(&model.ChannelAgentBinding{}).
		Scopes(groupCodeScope(channelType)).Where("account_id = ?", accountID).
		Update("is_primary", false).Error
}

// DeleteByChannelAccount 删除指定渠道账号下的所有绑定
func (r *ChannelAgentBindingRepository) DeleteByChannelAccount(ctx context.Context, channelType, accountID string) error {
	return r.db.WithContext(ctx).Scopes(groupCodeScope(channelType)).Where("account_id = ?", accountID).
		Delete(&model.ChannelAgentBinding{}).Error
}

// CustomerServiceAgentRepository 客服挂载仓库
type CustomerServiceAgentRepository struct {
	db *gorm.DB
}

func NewCustomerServiceAgentRepository() *CustomerServiceAgentRepository {
	return &CustomerServiceAgentRepository{db: GetDB()}
}

func NewCustomerServiceAgentRepositoryWithDB(db *gorm.DB) *CustomerServiceAgentRepository {
	return &CustomerServiceAgentRepository{db: db}
}

// Create 创建挂载
func (r *CustomerServiceAgentRepository) Create(ctx context.Context, c *model.CustomerServiceAgent) error {
	return r.db.WithContext(ctx).Create(c).Error
}

// FindSoftDeletedByPair 查同一座席 + 同一智能体的软删行（绕过 deleted_at 过滤）。
//
// 存在意义：`idx_cs_agent_unique (tenant_id, agent_status_id, ai_agent_id)` 是普通
// 唯一索引，不含 `deleted_at IS NULL` 条件。软删一行之后再点「新增同样的挂载」，
// INSERT 会撞唯一键，把一条正常业务操作报成数据库错误（还把 SQLSTATE 原话漏给前端）。
func (r *CustomerServiceAgentRepository) FindSoftDeletedByPair(ctx context.Context, agentStatusID, aiAgentID uint) (*model.CustomerServiceAgent, error) {
	var c model.CustomerServiceAgent
	err := r.db.WithContext(ctx).Unscoped().
		Where("agent_status_id = ? AND ai_agent_id = ? AND deleted_at IS NOT NULL", agentStatusID, aiAgentID).
		First(&c).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Restore 复活软删行（清 deleted_at 并写回本次的启用/主挂载标记）。
func (r *CustomerServiceAgentRepository) Restore(ctx context.Context, id uint, isPrimary, enabled bool) error {
	return r.db.WithContext(ctx).Unscoped().Model(&model.CustomerServiceAgent{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"deleted_at": nil,
			"is_primary": isPrimary,
			"enabled":    enabled,
		}).Error
}

func (r *CustomerServiceAgentRepository) GetByID(ctx context.Context, id uint) (*model.CustomerServiceAgent, error) {
	var c model.CustomerServiceAgent
	if err := r.db.WithContext(ctx).First(&c, id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// ListByAgentStatusID 按客服座席ID查询所有挂载
func (r *CustomerServiceAgentRepository) ListByAgentStatusID(ctx context.Context, agentStatusID uint) ([]*model.CustomerServiceAgent, error) {
	var list []*model.CustomerServiceAgent
	if err := r.db.WithContext(ctx).Where("agent_status_id = ?", agentStatusID).
		Order("is_primary DESC, id DESC").Limit(csAgentMountListLimit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// GetPrimaryByAgentStatusID 按座席ID查询主挂载
// 返回 nil, nil 表示未挂载
func (r *CustomerServiceAgentRepository) GetPrimaryByAgentStatusID(ctx context.Context, agentStatusID uint) (*model.CustomerServiceAgent, error) {
	var c model.CustomerServiceAgent
	err := r.db.WithContext(ctx).Where("agent_status_id = ? AND is_primary = ? AND enabled = ?",
		agentStatusID, true, true).First(&c).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

// ListByAIAgentID 反查智能体被哪些客服使用
func (r *CustomerServiceAgentRepository) ListByAIAgentID(ctx context.Context, aiAgentID uint) ([]*model.CustomerServiceAgent, error) {
	var list []*model.CustomerServiceAgent
	if err := r.db.WithContext(ctx).Where("ai_agent_id = ?", aiAgentID).Order("id DESC").
		Limit(csAgentMountListLimit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// Update 更新挂载（列 map：nil 的 is_primary/enabled 保留原值，显式 false 落库）
func (r *CustomerServiceAgentRepository) Update(ctx context.Context, c *model.CustomerServiceAgent) error {
	updates := map[string]any{
		"agent_status_id": c.AgentStatusID,
		"ai_agent_id":     c.AIAgentID,
	}
	if c.IsPrimary != nil {
		updates["is_primary"] = *c.IsPrimary
	}
	if c.Enabled != nil {
		updates["enabled"] = *c.Enabled
	}
	res := r.db.WithContext(ctx).Model(&model.CustomerServiceAgent{}).
		Where("id = ?", c.ID).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// Delete 删除挂载
func (r *CustomerServiceAgentRepository) Delete(ctx context.Context, id uint) error {
	res := r.db.WithContext(ctx).Delete(&model.CustomerServiceAgent{}, id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ClearPrimaryByAgentStatusID 清除指定座席下所有主挂载标记
func (r *CustomerServiceAgentRepository) ClearPrimaryByAgentStatusID(ctx context.Context, agentStatusID uint) error {
	return r.db.WithContext(ctx).Model(&model.CustomerServiceAgent{}).
		Where("agent_status_id = ?", agentStatusID).
		Update("is_primary", false).Error
}

// DeleteByAgentStatusID 删除指定座席下的所有挂载
func (r *CustomerServiceAgentRepository) DeleteByAgentStatusID(ctx context.Context, agentStatusID uint) error {
	return r.db.WithContext(ctx).Where("agent_status_id = ?", agentStatusID).
		Delete(&model.CustomerServiceAgent{}).Error
}

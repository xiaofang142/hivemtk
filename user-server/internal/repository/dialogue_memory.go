package repository

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

type DialogueMemoryRepository interface {
	GetDialogueMemoryBySession(ctx context.Context, sessionID string) (*model.DialogueMemory, error)
	CreateDialogueMemory(ctx context.Context, mem *model.DialogueMemory) error
	SaveDialogueMemory(ctx context.Context, mem *model.DialogueMemory) error
	ListDialogueMemoriesByCustomer(ctx context.Context, customerID string, limit int) ([]*model.DialogueMemory, int64, error)
	ListDialogueMemoriesByCustomerPaged(ctx context.Context, customerID string, page, pageSize int) ([]*model.DialogueMemory, int64, error)
	ListDialogueMemoriesBySessionScope(ctx context.Context, customerID string, agentID *uint, page, pageSize int) ([]*model.DialogueMemory, int64, error)

	ListMessageHubByConversation(ctx context.Context, conversationID string, limit int) ([]model.MessageHub, error)
}

type dialogueMemoryRepository struct {
	db *gorm.DB
}

func NewDialogueMemoryRepository() DialogueMemoryRepository {
	if db := _db.GetDB(); db != nil {
		return &dialogueMemoryRepository{db: db}
	}
	return nil
}

func NewDialogueMemoryRepositoryWithDB(db *gorm.DB) DialogueMemoryRepository {
	return &dialogueMemoryRepository{db: db}
}

func (r *dialogueMemoryRepository) GetDialogueMemoryBySession(ctx context.Context, sessionID string) (*model.DialogueMemory, error) {
	var mem model.DialogueMemory
	err := r.db.WithContext(ctx).Where("session_id = ?", sessionID).First(&mem).Error
	if err != nil {
		return nil, err
	}
	return &mem, nil
}

func (r *dialogueMemoryRepository) CreateDialogueMemory(ctx context.Context, mem *model.DialogueMemory) error {
	return r.db.WithContext(ctx).Create(mem).Error
}

func (r *dialogueMemoryRepository) SaveDialogueMemory(ctx context.Context, mem *model.DialogueMemory) error {
	res := r.db.WithContext(ctx).Model(&model.DialogueMemory{}).
		Where("id = ?", mem.ID).
		Updates(map[string]any{
			"session_id":             mem.SessionID,
			"customer_id":            mem.CustomerID,
			"summary":                mem.Summary,
			"key_facts":              mem.KeyFacts,
			"customer_name":          mem.CustomerName,
			"customer_phone":         mem.CustomerPhone,
			"customer_wechat":        mem.CustomerWechat,
			"budget":                 mem.Budget,
			"demand":                 mem.Demand,
			"objections":             mem.Objections,
			"purchase_intent":        mem.PurchaseIntent,
			"intent_trail":           mem.IntentTrail,
			"sop_history":            mem.SOPHistory,
			"last_action":            mem.LastAction,
			"next_action_suggestion": mem.NextActionSuggestion,
			"last_active_at":         mem.LastActiveAt,
			"message_count":          mem.MessageCount,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *dialogueMemoryRepository) ListDialogueMemoriesByCustomer(ctx context.Context, customerID string, limit int) ([]*model.DialogueMemory, int64, error) {
	return r.ListDialogueMemoriesByCustomerPaged(ctx, customerID, 1, limit)
}

func (r *dialogueMemoryRepository) ListDialogueMemoriesByCustomerPaged(ctx context.Context, customerID string, page, pageSize int) ([]*model.DialogueMemory, int64, error) {
	query := r.db.WithContext(ctx).Model(&model.DialogueMemory{}).Where("customer_id = ?", customerID)
	return dialogueMemoryPage(query, page, pageSize)
}

func (r *dialogueMemoryRepository) ListDialogueMemoriesBySessionScope(ctx context.Context, customerID string, agentID *uint, page, pageSize int) ([]*model.DialogueMemory, int64, error) {
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) {
		return nil, 0, errors.New("对话记忆列表缺少有效租户")
	}
	sessions := r.db.WithContext(ctx).Model(&model.CustomerSession{}).Select("1").
		Where("customer_sessions.tenant_id = dialogue_memories.tenant_id").
		Where("customer_sessions.session_id = dialogue_memories.session_id")
	query := r.db.WithContext(ctx).Model(&model.DialogueMemory{}).
		Where("dialogue_memories.tenant_id = ?", tenantID).
		Where(`dialogue_memories.session_id !~ '(^[[:space:]]|[[:space:]]$|^$)'`)
	if agentID != nil {
		sessions = sessions.Where("(agent_id = 0 OR agent_id = ? OR agent_id IS NULL)", *agentID)
		hiddenCustomers := r.db.WithContext(ctx).Unscoped().Model(&model.Customer{}).Select("1").
			Where("customers.tenant_id = dialogue_memories.tenant_id AND customers.id = dialogue_memories.customer_id").
			Where("(customers.deleted_at IS NOT NULL OR customers.owner_agent_id NOT IN (0, ?))", *agentID)
		query = query.Where("NOT EXISTS (?)", hiddenCustomers)
	}
	if customerID != "" {
		query = query.Where("dialogue_memories.customer_id = ?", customerID)
	}
	return dialogueMemoryPage(query.Where("EXISTS (?)", sessions), page, pageSize)
}

func dialogueMemoryPage(query *gorm.DB, page, pageSize int) ([]*model.DialogueMemory, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 || int64(page-1) > (total-1)/int64(pageSize) {
		return []*model.DialogueMemory{}, total, nil
	}
	var mems []*model.DialogueMemory
	if err := query.Order("updated_at DESC, id DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).Find(&mems).Error; err != nil {
		return nil, 0, err
	}
	return mems, total, nil
}

func (r *dialogueMemoryRepository) ListMessageHubByConversation(ctx context.Context, conversationID string, limit int) ([]model.MessageHub, error) {
	var records []model.MessageHub
	err := r.db.WithContext(ctx).Where("conversation_id = ?", conversationID).
		Order("sent_at DESC").Limit(limit).Find(&records).Error
	if err != nil {
		return nil, err
	}
	return records, nil
}

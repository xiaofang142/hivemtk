package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

var errCustomerOriginTenant = errors.New("客户来源修复缺少有效租户上下文")

type CustomerOriginValues struct {
	SourceChannel        string
	SourceAccountID      string
	SourceConversationID string
	SourceMessageID      string
	FirstTouchAt         *time.Time
	LastTouchAt          *time.Time
}

type CustomerOriginCustomerPage struct {
	AfterID string
	Limit   int
}

type CustomerOriginEvidenceQuery struct {
	Platforms      []string
	AccountID      string
	SenderID       string
	ConversationID string
	AfterID        uint
	Limit          int
}

type CustomerOriginApplyRequest struct {
	CustomerID string
	Original   CustomerOriginValues
	Suggested  CustomerOriginValues
}

type CustomerOriginRestoreRequest struct {
	CustomerID string
	Applied    CustomerOriginValues
	Original   CustomerOriginValues
}

type CustomerOriginRepairRepository interface {
	ListCustomers(ctx context.Context, page CustomerOriginCustomerPage) ([]*model.Customer, error)
	GetCustomer(ctx context.Context, id string) (*model.Customer, error)
	ListEvidence(ctx context.Context, query CustomerOriginEvidenceQuery) ([]*model.MessageHub, error)
	FindSourceMessages(ctx context.Context, platform, accountID, conversationID, msgID string) ([]*model.MessageHub, error)
	FindBatchByRequestID(ctx context.Context, requestID string) (*model.CustomerOriginRepairBatch, error)
	GetBatch(ctx context.Context, batchID string) (*model.CustomerOriginRepairBatch, error)
	ListBatches(ctx context.Context, limit int) ([]*model.CustomerOriginRepairBatch, error)
	ListItems(ctx context.Context, batchID string) ([]*model.CustomerOriginRepairItem, error)
	CreateBatch(ctx context.Context, batch *model.CustomerOriginRepairBatch) error
	CreateItems(ctx context.Context, items []*model.CustomerOriginRepairItem) error
	UpdateBatch(ctx context.Context, batch *model.CustomerOriginRepairBatch, columns ...string) error
	UpdateItem(ctx context.Context, item *model.CustomerOriginRepairItem, columns ...string) error
	ApplyRepair(ctx context.Context, request CustomerOriginApplyRequest) (bool, error)
	RestoreRepair(ctx context.Context, request CustomerOriginRestoreRequest) (bool, error)
	WithTransaction(ctx context.Context, fn func(context.Context) error) error
}

type customerOriginRepository struct{}

func NewCustomerOriginRepairRepository() CustomerOriginRepairRepository {
	return &customerOriginRepository{}
}

func customerOriginTenant(ctx context.Context) (uint, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || tenant.IsSystemScope(ctx) {
		return 0, errCustomerOriginTenant
	}
	return tid, nil
}

func (r *customerOriginRepository) ListCustomers(ctx context.Context, page CustomerOriginCustomerPage) ([]*model.Customer, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	limit := page.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := dbFromCtx(ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND (merged_into_id IS NULL OR merged_into_id = '')", tid)
	if page.AfterID != "" {
		query = query.Where("id > ?", page.AfterID)
	}
	var rows []*model.Customer
	err = query.Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *customerOriginRepository) GetCustomer(ctx context.Context, id string) (*model.Customer, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, nil
	}
	var row model.Customer
	err = dbFromCtx(ctx).Where("tenant_id = ? AND id = ? AND (merged_into_id IS NULL OR merged_into_id = '')", tid, id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *customerOriginRepository) ListEvidence(ctx context.Context, query CustomerOriginEvidenceQuery) ([]*model.MessageHub, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 500
	}
	if limit > 1000 {
		limit = 1000
	}
	if len(query.Platforms) == 0 || query.AccountID == "" || query.SenderID == "" {
		return nil, nil
	}
	conditions := make([]string, 0, len(query.Platforms))
	args := make([]any, 0, len(query.Platforms)*3)
	for _, platform := range query.Platforms {
		platform = strings.ToLower(strings.TrimSpace(platform))
		if platform == "" {
			continue
		}
		condition, conditionArgs := messageHubGroupScopeSQL("", platform)
		conditions = append(conditions, condition)
		args = append(args, conditionArgs...)
	}
	if len(conditions) == 0 {
		return nil, nil
	}
	rowsQuery := dbFromCtx(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND account_id = ? AND sender_id = ? AND direction = ? AND deleted_at IS NULL",
			tid, query.AccountID, query.SenderID, "inbound").
		Where("("+strings.Join(conditions, " OR ")+")", args...)
	if query.ConversationID != "" {
		rowsQuery = rowsQuery.Where("conversation_id = ?", query.ConversationID)
	}
	if query.AfterID > 0 {
		rowsQuery = rowsQuery.Where("id > ?", query.AfterID)
	}
	var rows []*model.MessageHub
	err = rowsQuery.Order("id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *customerOriginRepository) FindSourceMessages(ctx context.Context, platform, accountID, conversationID, msgID string) ([]*model.MessageHub, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(accountID) == "" || strings.TrimSpace(conversationID) == "" || strings.TrimSpace(msgID) == "" {
		return nil, nil
	}
	var rows []*model.MessageHub
	err = dbFromCtx(ctx).Unscoped().Model(&model.MessageHub{}).
		Scopes(messageHubGroupScope(strings.ToLower(strings.TrimSpace(platform)))).
		Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ?",
			tid, accountID, conversationID, msgID).
		Order("id ASC").Limit(2).Find(&rows).Error
	return rows, err
}

func (r *customerOriginRepository) FindBatchByRequestID(ctx context.Context, requestID string) (*model.CustomerOriginRepairBatch, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(requestID) == "" {
		return nil, nil
	}
	var batch model.CustomerOriginRepairBatch
	err = dbFromCtx(ctx).Where("tenant_id = ? AND request_id = ?", tid, requestID).Order("created_at ASC").First(&batch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &batch, nil
}

func (r *customerOriginRepository) GetBatch(ctx context.Context, batchID string) (*model.CustomerOriginRepairBatch, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(batchID) == "" {
		return nil, nil
	}
	var batch model.CustomerOriginRepairBatch
	err = dbFromCtx(ctx).Where("tenant_id = ? AND id = ?", tid, batchID).First(&batch).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &batch, nil
}

func (r *customerOriginRepository) ListBatches(ctx context.Context, limit int) ([]*model.CustomerOriginRepairBatch, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	var rows []*model.CustomerOriginRepairBatch
	err = dbFromCtx(ctx).Where("tenant_id = ?", tid).Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *customerOriginRepository) ListItems(ctx context.Context, batchID string) ([]*model.CustomerOriginRepairItem, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return nil, err
	}
	var rows []*model.CustomerOriginRepairItem
	err = dbFromCtx(ctx).Where("tenant_id = ? AND batch_id = ?", tid, batchID).Order("id ASC").Find(&rows).Error
	return rows, err
}

func (r *customerOriginRepository) CreateBatch(ctx context.Context, batch *model.CustomerOriginRepairBatch) error {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return err
	}
	if batch == nil {
		return errors.New("修复批次不能为空")
	}
	batch.TenantID = tid
	return dbFromCtx(ctx).Create(batch).Error
}

func (r *customerOriginRepository) CreateItems(ctx context.Context, items []*model.CustomerOriginRepairItem) error {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	for _, item := range items {
		if item == nil {
			return errors.New("修复明细不能为空")
		}
		item.TenantID = tid
	}
	return dbFromCtx(ctx).Create(&items).Error
}

func (r *customerOriginRepository) UpdateBatch(ctx context.Context, batch *model.CustomerOriginRepairBatch, columns ...string) error {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return err
	}
	if batch == nil || batch.ID == "" {
		return errors.New("修复批次缺少编号")
	}
	query := dbFromCtx(ctx).Model(&model.CustomerOriginRepairBatch{}).Where("tenant_id = ? AND id = ?", tid, batch.ID)
	if len(columns) > 0 {
		query = query.Select(columns)
	}
	return query.Updates(batch).Error
}

func (r *customerOriginRepository) UpdateItem(ctx context.Context, item *model.CustomerOriginRepairItem, columns ...string) error {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return err
	}
	if item == nil || item.ID == 0 {
		return errors.New("修复明细缺少编号")
	}
	query := dbFromCtx(ctx).Model(&model.CustomerOriginRepairItem{}).Where("tenant_id = ? AND id = ?", tid, item.ID)
	if len(columns) > 0 {
		query = query.Select(columns)
	}
	return query.Updates(item).Error
}

func (r *customerOriginRepository) ApplyRepair(ctx context.Context, request CustomerOriginApplyRequest) (bool, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(request.CustomerID) == "" {
		return false, errors.New("客户编号不能为空")
	}
	result := dbFromCtx(ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ? AND (merged_into_id IS NULL OR merged_into_id = '')", tid, request.CustomerID).
		Where("COALESCE(source_channel, '') = ? AND COALESCE(source_account_id, '') = ? AND COALESCE(source_conversation_id, '') = ? AND COALESCE(source_message_id, '') = ?",
			request.Original.SourceChannel, request.Original.SourceAccountID, request.Original.SourceConversationID, request.Original.SourceMessageID).
		Where("first_touch_at IS NOT DISTINCT FROM ? AND last_touch_at IS NOT DISTINCT FROM ?",
			request.Original.FirstTouchAt, request.Original.LastTouchAt).
		Updates(map[string]any{
			"source_channel":         request.Suggested.SourceChannel,
			"source_account_id":      request.Suggested.SourceAccountID,
			"source_conversation_id": request.Suggested.SourceConversationID,
			"source_message_id":      request.Suggested.SourceMessageID,
			"first_touch_at":         request.Suggested.FirstTouchAt,
			"last_touch_at":          request.Suggested.LastTouchAt,
			"updated_at":             time.Now().UTC(),
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *customerOriginRepository) RestoreRepair(ctx context.Context, request CustomerOriginRestoreRequest) (bool, error) {
	tid, err := customerOriginTenant(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(request.CustomerID) == "" {
		return false, errors.New("客户编号不能为空")
	}
	result := dbFromCtx(ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ? AND (merged_into_id IS NULL OR merged_into_id = '')", tid, request.CustomerID).
		Where("COALESCE(source_channel, '') = ? AND COALESCE(source_account_id, '') = ? AND COALESCE(source_conversation_id, '') = ? AND COALESCE(source_message_id, '') = ?",
			request.Applied.SourceChannel, request.Applied.SourceAccountID, request.Applied.SourceConversationID, request.Applied.SourceMessageID).
		Where("first_touch_at IS NOT DISTINCT FROM ? AND last_touch_at IS NOT DISTINCT FROM ?",
			request.Applied.FirstTouchAt, request.Applied.LastTouchAt).
		Updates(map[string]any{
			"source_channel":         request.Original.SourceChannel,
			"source_account_id":      request.Original.SourceAccountID,
			"source_conversation_id": request.Original.SourceConversationID,
			"source_message_id":      request.Original.SourceMessageID,
			"first_touch_at":         request.Original.FirstTouchAt,
			"last_touch_at":          request.Original.LastTouchAt,
			"updated_at":             time.Now().UTC(),
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (r *customerOriginRepository) WithTransaction(ctx context.Context, fn func(context.Context) error) error {
	if _, err := customerOriginTenant(ctx); err != nil {
		return err
	}
	if _, ok := ctx.Value(txContextKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	return dbFromCtx(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txContextKey{}, tx))
	})
}

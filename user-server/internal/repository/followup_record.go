package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type FollowupRecordRepository interface {
	Create(ctx context.Context, r *model.FollowupRecord) error
	Update(ctx context.Context, r *model.FollowupRecord) error
	GetByRecordID(ctx context.Context, recordID string) (*model.FollowupRecord, error)
	List(ctx context.Context, customerID, reminderID string, ownerID uint, page, pageSize int) ([]model.FollowupRecord, int64, error)
	ListAccounts(ctx context.Context, customerID, reminderID string, ownerID uint, accounts []string, page, pageSize int) ([]model.FollowupRecord, int64, error)
	ListByCustomerIDs(ctx context.Context, customerIDs []string) ([]model.FollowupRecord, error)
}

const (
	FollowupRecordDefaultPageSize = 20
	FollowupRecordMaxPageSize     = 100
)

type followupRecordRepository struct{}

func NewFollowupRecordRepository() FollowupRecordRepository { return &followupRecordRepository{} }

func (r *followupRecordRepository) db(ctx context.Context) *gorm.DB { return dbFromCtx(ctx) }

func (r *followupRecordRepository) Create(ctx context.Context, rec *model.FollowupRecord) error {
	rec.TenantID = tenant.WriteTenantID(ctx)
	if rec.TenantID == 0 {
		return errors.New("缺少租户上下文")
	}
	return r.db(ctx).Create(rec).Error
}

func (r *followupRecordRepository) Update(ctx context.Context, rec *model.FollowupRecord) error {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return errors.New("缺少租户上下文")
	}
	result := r.db(ctx).Model(&model.FollowupRecord{}).
		Where("tenant_id=? AND record_id=? AND customer_id=? AND deleted_at IS NULL", tid, rec.RecordID, rec.CustomerID).
		Select("CompanyID", "ContactID", "OpportunityID", "OpportunityRef", "SourceAccountID", "OwnerID", "FollowupType", "Channel", "Content", "Result", "NextAction", "NextFollowupAt", "Source", "SourceRef", "EvidenceJSON", "UpdatedBy", "UpdatedAt").Updates(rec)
	return followupMutationResult(result)
}

func followupMutationResult(result *gorm.DB) error {
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *followupRecordRepository) GetByRecordID(ctx context.Context, recordID string) (*model.FollowupRecord, error) {
	tid := tenant.WriteTenantID(ctx)
	var rec model.FollowupRecord
	query := r.db(ctx).Where("tenant_id=? AND record_id=? AND deleted_at IS NULL", tid, recordID)
	if ctx.Value(txContextKey{}) != nil {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := query.First(&rec).Error
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (r *followupRecordRepository) List(ctx context.Context, customerID, reminderID string, ownerID uint, page, pageSize int) ([]model.FollowupRecord, int64, error) {
	return r.ListAccounts(ctx, customerID, reminderID, ownerID, nil, page, pageSize)
}

func (r *followupRecordRepository) ListAccounts(ctx context.Context, customerID, reminderID string, ownerID uint, accounts []string, page, pageSize int) ([]model.FollowupRecord, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = FollowupRecordDefaultPageSize
	}
	if pageSize > FollowupRecordMaxPageSize {
		pageSize = FollowupRecordMaxPageSize
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return nil, 0, errors.New("缺少租户上下文")
	}
	q := r.db(ctx).Model(&model.FollowupRecord{}).Where("tenant_id=? AND deleted_at IS NULL", tid)
	if accounts != nil {
		q = q.Where("source_account_id IN ?", accounts)
	}
	if customerID != "" {
		q = q.Where("customer_id=?", customerID)
	}
	if reminderID != "" {
		q = q.Where("reminder_id=?", reminderID)
	}
	if ownerID > 0 {
		q = q.Where("owner_id=?", ownerID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.FollowupRecord
	if total == 0 || int64(page-1) > (total-1)/int64(pageSize) {
		return []model.FollowupRecord{}, total, nil
	}
	err := q.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	return items, total, err
}

func FollowupCustomer(ctx context.Context, customerID string) (*model.Customer, error) {
	query := dbFromCtx(ctx).Where("tenant_id = ? AND id = ?", tenant.WriteTenantID(ctx), customerID)
	if ctx.Value(txContextKey{}) != nil {
		query = query.Clauses(clause.Locking{Strength: "SHARE"})
	}
	var customer model.Customer
	err := query.First(&customer).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &customer, err
}

func FollowupOwners(ctx context.Context, ownerID uint) ([]model.SystemUser, error) {
	query := dbFromCtx(ctx).Select("id", "username", "real_name", "role").Where("tenant_id = ? AND enabled AND status = 1", tenant.WriteTenantID(ctx))
	if ownerID != 0 {
		query = query.Where("id = ?", ownerID)
	}
	var owners []model.SystemUser
	err := query.Order("id").Find(&owners).Error
	return owners, err
}

func FollowupPlans(ctx context.Context, customerID, recordID string) ([]model.FollowUpReminder, error) {
	query := dbFromCtx(ctx).Where("tenant_id = ? AND customer_id = ? AND status = ?", tenant.WriteTenantID(ctx), customerID, "pending")
	if recordID != "" {
		query = query.Where("plan_record_id = ?", recordID)
	}
	var plans []model.FollowUpReminder
	err := query.Order("due_at, id").Find(&plans).Error
	return plans, err
}

func SetFollowupPlanDate(ctx context.Context, plan *model.FollowUpReminder, due *time.Time) error {
	result := dbFromCtx(ctx).Model(&model.FollowupRecord{}).
		Where("tenant_id = ? AND customer_id = ? AND record_id = ? AND deleted_at IS NULL", tenant.WriteTenantID(ctx), plan.CustomerID, plan.PlanRecordID).
		Update("next_followup_at", due)
	return followupMutationResult(result)
}

func CreateFollowupEvent(ctx context.Context, event *model.SalesEvent) error {
	event.TenantID = tenant.WriteTenantID(ctx)
	if event.TenantID == 0 {
		return errors.New("缺少租户上下文")
	}
	return dbFromCtx(ctx).Create(event).Error
}

func (r *followupRecordRepository) ListByCustomerIDs(ctx context.Context, customerIDs []string) ([]model.FollowupRecord, error) {
	if len(customerIDs) == 0 {
		return []model.FollowupRecord{}, nil
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return nil, errors.New("缺少租户上下文")
	}
	var items []model.FollowupRecord
	err := r.db(ctx).Where("tenant_id=? AND deleted_at IS NULL AND customer_id IN ?", tid, customerIDs).Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}

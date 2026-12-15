package repository

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CustomerImportJobRepository interface {
	Create(ctx context.Context, j *model.CustomerImportJob) error
	GetByJobID(ctx context.Context, jobID string) (*model.CustomerImportJob, error)
	List(ctx context.Context, page, pageSize int) ([]model.CustomerImportJob, int64, error)
	ListByCreator(ctx context.Context, creator uint, page, pageSize int) ([]model.CustomerImportJob, int64, error)
	UpdateStatus(ctx context.Context, jobID, status string, total, success, failed, skipped, updated int, errReport string) error
	Update(ctx context.Context, j *model.CustomerImportJob) error
}

type customerImportJobRepository struct{}

func NewCustomerImportJobRepository() CustomerImportJobRepository {
	return &customerImportJobRepository{}
}
func (r *customerImportJobRepository) db(ctx context.Context) *gorm.DB { return dbFromCtx(ctx) }

func (r *customerImportJobRepository) Create(ctx context.Context, j *model.CustomerImportJob) error {
	j.TenantID = tenant.WriteTenantID(ctx)
	if j.TenantID == 0 {
		return gorm.ErrInvalidData
	}
	return r.db(ctx).Create(j).Error
}

func (r *customerImportJobRepository) GetByJobID(ctx context.Context, jobID string) (*model.CustomerImportJob, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || jobID == "" {
		return nil, gorm.ErrInvalidData
	}
	var j model.CustomerImportJob
	err := r.db(ctx).Where("tenant_id=? AND job_id=? AND deleted_at IS NULL", tid, jobID).First(&j).Error
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (r *customerImportJobRepository) List(ctx context.Context, page, pageSize int) ([]model.CustomerImportJob, int64, error) {
	return r.ListByCreator(ctx, 0, page, pageSize)
}

func (r *customerImportJobRepository) ListByCreator(ctx context.Context, creator uint, page, pageSize int) ([]model.CustomerImportJob, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return nil, 0, gorm.ErrInvalidData
	}
	q := r.db(ctx).Model(&model.CustomerImportJob{}).Where("tenant_id=? AND deleted_at IS NULL", tid)
	if creator != 0 {
		q = q.Where("created_by = ?", creator)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.CustomerImportJob
	err := q.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error
	return items, total, err
}

func (r *customerImportJobRepository) UpdateStatus(ctx context.Context, jobID, status string, total, success, failed, skipped, updated int, errReport string) error {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || jobID == "" {
		return gorm.ErrInvalidData
	}
	res := r.db(ctx).Model(&model.CustomerImportJob{}).Where("tenant_id=? AND job_id=? AND deleted_at IS NULL", tid, jobID).
		Updates(map[string]any{
			"status":       status,
			"total_rows":   total,
			"success_rows": success,
			"failed_rows":  failed,
			"skipped_rows": skipped,
			"updated_rows": updated,
			"error_report": errReport,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *customerImportJobRepository) Update(ctx context.Context, j *model.CustomerImportJob) error {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || (j.TenantID != 0 && j.TenantID != tid) {
		return gorm.ErrInvalidData
	}
	query := r.db(ctx).Model(&model.CustomerImportJob{}).
		Where("tenant_id=? AND job_id=? AND deleted_at IS NULL", tid, j.JobID)
	if j.Status == "running" {
		query = query.Where("status IN ?", []string{"prechecked", "failed", "pending", "queued"})
	}
	result := query.Updates(map[string]any{
		"entity_type":     j.EntityType,
		"file_name":       j.FileName,
		"file_path":       j.FilePath,
		"status":          j.Status,
		"total_rows":      j.TotalRows,
		"success_rows":    j.SuccessRows,
		"failed_rows":     j.FailedRows,
		"skipped_rows":    j.SkippedRows,
		"updated_rows":    j.UpdatedRows,
		"dedup_strategy":  j.DedupStrategy,
		"mapping_json":    j.MappingJSON,
		"precheck_report": j.PrecheckReport,
		"error_report":    j.ErrorReport,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func FindCustomerImportMatches(ctx context.Context, candidate *model.Customer, lock bool) ([]model.Customer, error) {
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return nil, gorm.ErrInvalidData
	}
	conditions := make([]clause.Expression, 0, 7)
	for column, value := range map[string]string{"phone": candidate.Phone, "wechat_open_id": candidate.WechatOpenID, "douyin_open_id": candidate.DouyinOpenID, "xiaohongshu_id": candidate.XiaohongshuID, "whats_app_phone": candidate.WhatsAppPhone} {
		if value != "" {
			conditions = append(conditions, clause.Eq{Column: column, Value: value})
		}
	}
	if candidate.TelegramChatID != 0 {
		conditions = append(conditions, clause.Eq{Column: "telegram_chat_id", Value: candidate.TelegramChatID})
	}
	if candidate.Email != "" {
		conditions = append(conditions, clause.Expr{SQL: "LOWER(email) = LOWER(?)", Vars: []any{candidate.Email}})
	}
	if len(conditions) == 0 {
		return nil, nil
	}
	query := dbFromCtx(ctx).Where("tenant_id = ?", tenantID).Where(clause.Or(conditions...))
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var matches []model.Customer
	err := query.Order("id").Limit(2).Find(&matches).Error
	return matches, err
}

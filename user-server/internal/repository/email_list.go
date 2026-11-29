package repository

import (
	"context"
	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type EmailListRepository interface {
	Create(ctx context.Context, list *model.EmailList) error
	BatchCreate(ctx context.Context, list []*model.EmailList) (int64, error)
	GetByID(ctx context.Context, id uuid.UUID) (*model.EmailList, error)
	List(ctx context.Context, page int, pageSize int) ([]*model.EmailList, int64, error)
	Update(ctx context.Context, list *model.EmailList) error
	// UpdateEditable 只写调用方显式给出的可编辑列（subject/content/attachments）。
	// DTO 更新不能用 Update：整行回写会把未提供的 tenant_id/to/from/jobs_id/
	// trace_id/is_send 一起写成零值（审计 F-S053-01）。
	UpdateEditable(ctx context.Context, id uuid.UUID, columns map[string]any) error
	// MarkSkipped 只收口 is_send/is_success 两列（合规跳过用）。
	// 不能用 Update 整行回写：SaveWholeRow 会把 SendTime 的零值一起写进库，
	// 于是"没拨过 SMTP 的行"在 send_time 上留下 0001-01-01（审计 F-S002-07）。
	MarkSkipped(ctx context.Context, id uuid.UUID) error
	Delete(ctx context.Context, id uuid.UUID) error
	GetUnsentEmailList(ctx context.Context, limit int) ([]*model.EmailList, error)
	GetTodayCountByFrom(ctx context.Context, from string) (int64, error)
	GetByTraceID(ctx context.Context, traceID uuid.UUID) (*model.EmailList, error)
}

type emailListRepo struct {
	db *gorm.DB
}

func NewEmailListRepository() EmailListRepository {
	return &emailListRepo{db: _db.GetDB()}
}

func (r *emailListRepo) Create(ctx context.Context, list *model.EmailList) error {
	return r.db.WithContext(ctx).Create(list).Error
}

func (r *emailListRepo) BatchCreate(ctx context.Context, list []*model.EmailList) (int64, error) {
	result := r.db.WithContext(ctx).CreateInBatches(list, 100)
	if result.Error != nil {
		// 过去这里只返回 RowsAffected：插入失败被当成"0 条线索"上报，
		// 调用方已经建好的 email_jobs 就变成一个永远发不出去的孤儿任务
		// （审计 F-S053-02）。
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

func (r *emailListRepo) GetByID(ctx context.Context, id uuid.UUID) (*model.EmailList, error) {
	var list model.EmailList
	if err := r.db.WithContext(ctx).First(&list, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &list, nil
}

func (r *emailListRepo) List(ctx context.Context, page int, pageSize int) ([]*model.EmailList, int64, error) {
	var emailLists []*model.EmailList
	var total int64
	db := r.db.WithContext(ctx)
	err := db.Model(&model.EmailList{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	err = db.Offset((page - 1) * pageSize).Limit(pageSize).Order("created_at DESC").Find(&emailLists).Error
	if err != nil {
		return nil, 0, err
	}
	return emailLists, total, err
}

func (r *emailListRepo) Update(ctx context.Context, list *model.EmailList) error {
	return saveWholeRow(r.db.WithContext(ctx), list)
}

// UpdateEditable 定向更新用户可编辑列：columns 之外的列（tenant_id/to/from/
// jobs_id/trace_id/is_send/is_success ...）保持库里原值。
//
// 为什么不复用 Update：saveWholeRow 走 Select("*").Save，未赋值的字段会以零值
// 落库；DTO 请求不带这些字段，于是"改一个标题"会把收件人、发信账号和任务归属
// 一起清空（审计 F-S053-01）。定向 Updates 没有 INSERT 回退，0 行命中仍按包内
// 契约翻成 gorm.ErrRecordNotFound。
func (r *emailListRepo) UpdateEditable(ctx context.Context, id uuid.UUID, columns map[string]any) error {
	if len(columns) == 0 {
		return gorm.ErrInvalidData
	}
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.EmailList{}).
		Where("id = ?", id).
		Updates(columns))
}

// MarkSkipped 合规跳过只写"已收口 + 未成功"两列，**不碰 send_time/from**。
// 定向 Updates 不经过 SaveWholeRow 的 Select("*")，零值字段不会落库；
// 0 行命中仍按包内契约翻成 ErrRecordNotFound。
func (r *emailListRepo) MarkSkipped(ctx context.Context, id uuid.UUID) error {
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.EmailList{}).
		Where("id = ?", id).
		Updates(map[string]any{"is_send": 1, "is_success": 0}))
}

func (r *emailListRepo) Delete(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Delete(&model.EmailList{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *emailListRepo) GetUnsentEmailList(ctx context.Context, limit int) ([]*model.EmailList, error) {
	var emailLists []*model.EmailList
	err := r.db.WithContext(ctx).Where("is_send = ?", 0).Order("created_at ASC").Limit(limit).Find(&emailLists).Error
	if err != nil {
		return nil, err
	}
	return emailLists, nil
}

func (r *emailListRepo) GetTodayCountByFrom(ctx context.Context, from string) (int64, error) {
	var count int64
	now := time.Now()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 1, 0, now.Location())
	end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())

	err := r.db.WithContext(ctx).Model(&model.EmailList{}).
		Where("\"from\" = ? AND send_time >= ? AND send_time < ?", from, start, end).
		Count(&count).Error
	if err != nil {
		return 0, err
	}
	return count, nil
}

func (r *emailListRepo) GetByTraceID(ctx context.Context, traceID uuid.UUID) (*model.EmailList, error) {
	var emailList model.EmailList
	err := r.db.WithContext(ctx).First(&emailList, "trace_id = ?", traceID).Error
	if err != nil {
		return nil, err
	}
	return &emailList, nil
}

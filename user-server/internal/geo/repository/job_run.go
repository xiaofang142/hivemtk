package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/geo/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type GeoJobRunRepository interface {
	Create(ctx context.Context, run *model.GeoJobRun) error
	Finish(ctx context.Context, id uint, status, summary, errMsg string, durationMs int64) error
	List(ctx context.Context, jobName string, page, limit int) ([]*model.GeoJobRun, int64, error)
	Latest(ctx context.Context, jobName string) (*model.GeoJobRun, error)
	FailInterrupted(ctx context.Context, jobName string, startedBefore time.Time) error
	DeleteBefore(ctx context.Context, before time.Time) error
}

type geoJobRunRepo struct {
	db *gorm.DB
}

func NewGeoJobRunRepository() GeoJobRunRepository {
	return &geoJobRunRepo{db: _db.GetDB()}
}

func NewGeoJobRunRepositoryWithDB(db *gorm.DB) GeoJobRunRepository {
	return &geoJobRunRepo{db: db}
}

func (r *geoJobRunRepo) Create(ctx context.Context, run *model.GeoJobRun) error {
	// 写入必须显式填租户：该表没有 BeforeCreate 钩子，留空会落 tenant_id=0，
	// 读侧按租户过滤后永远查不到自己刚写的运行记录（历史列表整片空白）。
	if run.TenantID == 0 {
		run.TenantID = tenant.WriteTenantID(ctx)
	}
	return r.db.WithContext(ctx).Create(run).Error
}

func (r *geoJobRunRepo) Finish(ctx context.Context, id uint, status, summary, errMsg string, durationMs int64) error {
	now := time.Now()
	res := r.db.WithContext(ctx).Model(&model.GeoJobRun{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"status":      status,
			"summary":     summary,
			"error":       errMsg,
			"finished_at": &now,
			"duration_ms": durationMs,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *geoJobRunRepo) List(ctx context.Context, jobName string, page, limit int) ([]*model.GeoJobRun, int64, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	base := func() *gorm.DB {
		q := r.db.WithContext(ctx).Model(&model.GeoJobRun{}).
			Where("tenant_id = ?", tenant.WriteTenantID(ctx))
		if jobName != "" {
			q = q.Where("job_name = ?", jobName)
		}
		return q
	}
	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []*model.GeoJobRun
	if err := base().Order("id DESC").Offset((page - 1) * limit).Limit(limit).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (r *geoJobRunRepo) Latest(ctx context.Context, jobName string) (*model.GeoJobRun, error) {
	var run model.GeoJobRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ?", tenant.WriteTenantID(ctx)).
		Where("job_name = ?", jobName).
		Order("id DESC").First(&run).Error
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *geoJobRunRepo) FailInterrupted(ctx context.Context, jobName string, startedBefore time.Time) error {
	tid, ok := tenant.FromContext(ctx)
	if !ok || jobName == "" || startedBefore.IsZero() {
		return errors.New("回收运行记录必须指定租户、任务及超时边界")
	}
	now := time.Now()
	return r.db.WithContext(ctx).Model(&model.GeoJobRun{}).
		Where("tenant_id = ? AND job_name = ? AND status = ? AND started_at < ?", tid, jobName, "running", startedBefore).
		Updates(map[string]any{
			"status":      "failed",
			"error":       "运行终态未完成回写，执行结果未知",
			"finished_at": &now,
		}).Error
}

func (r *geoJobRunRepo) DeleteBefore(ctx context.Context, before time.Time) error {
	return r.db.WithContext(ctx).Where("created_at < ?", before).Delete(&model.GeoJobRun{}).Error
}

package repository

import (
	"context"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/timeutil"

	"gorm.io/gorm"
)

type LiveCodeQRRepository interface {
	Create(ctx context.Context, qrCode *model.LiveCodeQR) error
	Update(ctx context.Context, qrCode *model.LiveCodeQR) error
	Delete(ctx context.Context, id string) error
	GetByID(ctx context.Context, id string) (*model.LiveCodeQR, error)
	GetByLiveCodeID(ctx context.Context, liveCodeID string) ([]*model.LiveCodeQR, error)
	GetStats(ctx context.Context, qrID string) ([]*model.LiveCodeQRStat, error)
	IncrementViewStat(ctx context.Context, qrID string) error
	IncrementClickStat(ctx context.Context, qrID string) error
	SumStats(ctx context.Context, qrID string) (views int64, clicks int64, err error)
	SumLiveCodeStats(ctx context.Context, liveCodeID string) (views int64, clicks int64, err error)
}

type liveCodeQRRepository struct {
	db *gorm.DB
}

// NewLiveCodeQRRepositoryDefault 默认构造（全局句柄）。
func NewLiveCodeQRRepositoryDefault() LiveCodeQRRepository {
	return NewLiveCodeQRRepository(GetDB())
}

func NewLiveCodeQRRepository(db *gorm.DB) LiveCodeQRRepository {
	return &liveCodeQRRepository{db: db}
}

func (r *liveCodeQRRepository) Create(ctx context.Context, qrCode *model.LiveCodeQR) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	qrCode.TenantID = tid
	return r.db.WithContext(ctx).Create(qrCode).Error
}

func (r *liveCodeQRRepository) Update(ctx context.Context, qrCode *model.LiveCodeQR) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	qrCode.TenantID = tid
	return _db.SaveWholeRow(r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, qrCode.ID), qrCode)
}

func (r *liveCodeQRRepository) Delete(ctx context.Context, id string) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	return _db.EnsureAffected(r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, id).Delete(&model.LiveCodeQR{}))
}

func (r *liveCodeQRRepository) GetByID(ctx context.Context, id string) (*model.LiveCodeQR, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var qrCode model.LiveCodeQR
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tid, id).First(&qrCode).Error
	if err != nil {
		return nil, err
	}
	return &qrCode, nil
}

func (r *liveCodeQRRepository) GetByLiveCodeID(ctx context.Context, liveCodeID string) ([]*model.LiveCodeQR, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var qrCodes []*model.LiveCodeQR
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND live_code_id = ?", tid, liveCodeID).Order("created_at DESC, id DESC").Find(&qrCodes).Error
	if err != nil {
		return nil, err
	}
	return qrCodes, nil
}

func (r *liveCodeQRRepository) GetStats(ctx context.Context, qrID string) ([]*model.LiveCodeQRStat, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return nil, err
	}
	var stats []*model.LiveCodeQRStat
	err = r.db.WithContext(ctx).Where("tenant_id = ? AND qr_code_id = ?", tid, qrID).Order("date DESC").Find(&stats).Error
	if err != nil {
		return nil, err
	}
	return stats, nil
}

// incrementStat 给「二维码 × 业务日」那一行的计数列 +1：先 UPDATE、命中 0 行才
// INSERT。表上没有 (tenant_id, qr_code_id, date) 唯一索引，首次并发点击仍可能
// 插出两行日桶（不影响 SumStats 合计，只是日桶重复）。
// column 只由本文件两个固定调用点传入（view_count / click_count），不接受外部输入。
func (r *liveCodeQRRepository) incrementStat(ctx context.Context, qrID, column string) error {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return err
	}
	day := timeutil.StartOfBusinessDay(time.Now())
	res := r.db.WithContext(ctx).Model(&model.LiveCodeQRStat{}).
		Where("tenant_id = ? AND qr_code_id = ? AND date = ?", tid, qrID, day).
		UpdateColumn(column, gorm.Expr(column+" + 1"))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected > 0 {
		return nil
	}
	stat := model.LiveCodeQRStat{TenantID: tid, QRCodeID: qrID, Date: day}
	if column == "view_count" {
		stat.ViewCount = 1
	} else {
		stat.ClickCount = 1
	}
	return r.db.WithContext(ctx).Create(&stat).Error
}

func (r *liveCodeQRRepository) IncrementViewStat(ctx context.Context, qrID string) error {
	return r.incrementStat(ctx, qrID, "view_count")
}

func (r *liveCodeQRRepository) IncrementClickStat(ctx context.Context, qrID string) error {
	return r.incrementStat(ctx, qrID, "click_count")
}

func (r *liveCodeQRRepository) SumStats(ctx context.Context, qrID string) (int64, int64, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return 0, 0, err
	}
	var views, clicks int64
	if err := r.db.WithContext(ctx).Model(&model.LiveCodeQRStat{}).
		Where("tenant_id = ? AND qr_code_id = ?", tid, qrID).
		Select("COALESCE(SUM(view_count),0), COALESCE(SUM(click_count),0)").
		Row().Scan(&views, &clicks); err != nil {
		return 0, 0, err
	}
	return views, clicks, nil
}

func (r *liveCodeQRRepository) SumLiveCodeStats(ctx context.Context, liveCodeID string) (int64, int64, error) {
	tid, err := liveCodeWriteTenantID(ctx)
	if err != nil {
		return 0, 0, err
	}
	var views, clicks int64
	// 子查询选 live_code_qrs 的主键 id（qr_code_id 是 live_code_qr_stats 的列，
	// live_code_qrs 上没有这一列，选了它 PG 直接报 column does not exist）。
	// 内外两层都带 tenant_id：只挡外层会让别租户同 id 的日桶混进统计。
	if err := r.db.WithContext(ctx).Model(&model.LiveCodeQRStat{}).
		Where("tenant_id = ? AND qr_code_id IN (?)", tid,
			r.db.WithContext(ctx).Model(&model.LiveCodeQR{}).
				Select("id").Where("tenant_id = ? AND live_code_id = ?", tid, liveCodeID)).
		Select("COALESCE(SUM(view_count),0), COALESCE(SUM(click_count),0)").
		Row().Scan(&views, &clicks); err != nil {
		return 0, 0, err
	}
	return views, clicks, nil
}

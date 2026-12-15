package repository

import (
	"context"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/dbencrypt"
	_pagination "hivemtk-user/internal/pkg/pagination"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// OperationLogRepository 操作日志仓库接口（独立部署版本，无 merchantID 作用域）。
type OperationLogRepository interface {
	Create(ctx context.Context, log *model.OperationLog) error
	GetByID(ctx context.Context, id uint) (*model.OperationLog, error)
	GetAll(ctx context.Context, page, pageSize int, filters map[string]any) ([]*model.OperationLog, int64, error)
	// GetAllKeyset 使用 keyset（cursor）分页读取操作日志。
	// cursor 为空表示首页；返回的 nextCursor 为空表示已到末页。
	GetAllKeyset(ctx context.Context, cursor string, pageSize int, filters map[string]any) ([]*model.OperationLog, int64, string, error)
	GetByUserID(ctx context.Context, userID uint, page, pageSize int) ([]*model.OperationLog, int64, error)
	DeleteOldLogs(ctx context.Context, beforeDate time.Time) error
	DeleteByIDs(ctx context.Context, ids []uint) (int64, error)
	UpdateNewValue(ctx context.Context, id uint, newValue string) error
}

type operationLogRepo struct {
	db *gorm.DB
}

func NewOperationLogRepository() OperationLogRepository {
	return &operationLogRepo{db: _db.GetDB()}
}

// NewOperationLogRepositoryWithDB 指定数据库连接构造（用于测试 / 多 DB 场景）
func NewOperationLogRepositoryWithDB(db *gorm.DB) OperationLogRepository {
	return &operationLogRepo{db: db}
}

func (r *operationLogRepo) Create(ctx context.Context, log *model.OperationLog) error {
	// 敏感字段 IP / User-Agent 落库前加密；dbencrypt 永不失败，
	// MASTER_KEY 缺失时降级明文，存量明文行读取时原样透传。
	log.IP = dbencrypt.Encrypt(log.IP)
	log.UserAgent = dbencrypt.Encrypt(log.UserAgent)
	return withTx(ctx, r.db).Create(log).Error
}

func (r *operationLogRepo) GetByID(ctx context.Context, id uint) (*model.OperationLog, error) {
	var log model.OperationLog
	err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant.WriteTenantID(ctx)).First(&log, id).Error
	if err == nil {
		decryptOperationLog(&log)
	}
	return &log, err
}

// applyOperationLogFilters 把调用方的过滤条件贴到 query 上，并强制本租户范围。
// 租户条件不可由调用方关闭：审计日志一旦跨租户可读，等于把别家的操作轨迹当自己的看。
// 用户名走 ILIKE 模糊匹配：页面上的「操作人」输入框填的是 username，
// 而 user_id 是数字外键，直接拿用户名比 user_id 永远命中 0 行。
// start/end 是前端历史参数名，与仓库的 start_time/end_time 同义，两者都收。
func applyOperationLogFilters(ctx context.Context, query *gorm.DB, filters map[string]any) *gorm.DB {
	query = query.Where("tenant_id = ?", tenant.WriteTenantID(ctx))
	str := func(key string) string {
		if v, ok := filters[key]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
		return ""
	}

	if username := str("username"); username != "" {
		query = query.Where("username ILIKE ?", "%"+username+"%")
	}
	if userID := str("user_id"); userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	if action := str("action"); action != "" {
		query = query.Where("action = ?", action)
	}
	if module := str("module"); module != "" {
		query = query.Where("module = ?", module)
	}
	if resource := str("resource"); resource != "" {
		query = query.Where("resource = ?", resource)
	}
	if resourceID := str("resource_id"); resourceID != "" {
		query = query.Where("resource_id = ?", resourceID)
	}
	if start, ok := filters["start_time"].(time.Time); ok {
		query = query.Where("created_at >= ?", start)
	}
	if end, ok := filters["end_time"].(time.Time); ok {
		query = query.Where("created_at <= ?", end)
	}
	startTime := str("start_time")
	if startTime == "" {
		startTime = str("start")
	}
	if startTime != "" {
		query = query.Where("created_at >= ?", startTime)
	}
	endTime := str("end_time")
	if endTime == "" {
		endTime = str("end")
	}
	if endTime != "" {
		query = query.Where("created_at < CAST(? AS date) + interval '1 day'", endTime)
	}
	return query
}

func (r *operationLogRepo) GetAll(ctx context.Context, page, pageSize int, filters map[string]any) ([]*model.OperationLog, int64, error) {
	// 夹取分页：page ≤ 0 时 offset 为负（PG 直接报错），pageSize 无上界时会整表拖进内存。
	page, pageSize = clampOperationLogPage(page, pageSize)
	var logs []*model.OperationLog
	var total int64

	query := applyOperationLogFilters(ctx, r.db.WithContext(ctx).Model(&model.OperationLog{}), filters)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	err = query.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	decryptOperationLogs(logs)
	return logs, total, nil
}

// GetAllKeyset 使用 keyset（cursor）分页读取操作日志。
// cursor 复用 pagination 包 EncodeCursor/DecodeCursor（<unix_nano>:<id>），
// 排序统一为 created_at DESC, id DESC；多取 1 条判断是否还有下一页。
func (r *operationLogRepo) GetAllKeyset(ctx context.Context, cursor string, pageSize int, filters map[string]any) ([]*model.OperationLog, int64, string, error) {
	var logs []*model.OperationLog
	var total int64

	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}

	query := applyOperationLogFilters(ctx, r.db.WithContext(ctx).Model(&model.OperationLog{}), filters)

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, "", err
	}

	if cursor != "" {
		ts, id, ok := _pagination.DecodeCursor(_pagination.Cursor(cursor))
		if !ok {
			return nil, 0, "", fmt.Errorf("invalid cursor: %s", cursor)
		}
		query = query.Where("(created_at, id) < (?, ?)", ts, id)
	}

	if err := query.Order("created_at DESC, id DESC").Limit(pageSize + 1).Find(&logs).Error; err != nil {
		return nil, 0, "", err
	}

	nextCursor := ""
	if len(logs) > pageSize {
		last := logs[pageSize-1]
		logs = logs[:pageSize]
		nextCursor = string(_pagination.EncodeCursor(last.CreatedAt, uint64(last.ID)))
	}

	decryptOperationLogs(logs)
	return logs, total, nextCursor, nil
}

func (r *operationLogRepo) GetByUserID(ctx context.Context, userID uint, page, pageSize int) ([]*model.OperationLog, int64, error) {
	page, pageSize = clampOperationLogPage(page, pageSize)
	var logs []*model.OperationLog
	var total int64

	query := r.db.WithContext(ctx).Model(&model.OperationLog{}).Where("tenant_id = ? AND user_id = ?", tenant.WriteTenantID(ctx), userID)

	err := query.Count(&total).Error
	if err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	err = query.Offset(offset).Limit(pageSize).Order("created_at DESC").Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	decryptOperationLogs(logs)
	return logs, total, nil
}

func (r *operationLogRepo) DeleteOldLogs(ctx context.Context, beforeDate time.Time) error {
	return r.db.WithContext(ctx).Where("created_at < ?", beforeDate).Delete(&model.OperationLog{}).Error
}

func (r *operationLogRepo) DeleteByIDs(ctx context.Context, ids []uint) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result := r.db.WithContext(ctx).Where("id IN ?", ids).Delete(&model.OperationLog{})
	return result.RowsAffected, result.Error
}

// UpdateNewValue 只改 new_value 一列；0 行经 db.EnsureAffected 报错，不把改不存在的 id 当成功。
func (r *operationLogRepo) UpdateNewValue(ctx context.Context, id uint, newValue string) error {
	return _db.EnsureAffected(r.db.WithContext(ctx).Model(&model.OperationLog{}).
		Where("id = ?", id).
		Update("new_value", newValue))
}

// clampOperationLogPage 统一分页夹取（对齐 pagination.MaxPageSize = 100）。
func clampOperationLogPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// decryptOperationLog 读取出口解密单条操作日志的敏感字段。
// dbencrypt.Decrypt 对非 enc:v1: 前缀（存量明文）原样透传，故可无条件调用。
func decryptOperationLog(log *model.OperationLog) {
	if log == nil {
		return
	}
	log.IP = dbencrypt.Decrypt(log.IP)
	log.UserAgent = dbencrypt.Decrypt(log.UserAgent)
}

func decryptOperationLogs(logs []*model.OperationLog) {
	for _, l := range logs {
		decryptOperationLog(l)
	}
}

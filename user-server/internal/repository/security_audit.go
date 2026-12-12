package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hivemtk-user/internal/model"
	_pagination "hivemtk-user/internal/pkg/pagination"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type SecurityAuditRepository struct {
	db *gorm.DB
}

func NewSecurityAuditRepository() *SecurityAuditRepository {
	return &SecurityAuditRepository{}
}

func (r *SecurityAuditRepository) SetDB(ctx context.Context, db *gorm.DB) {
	if db != nil {
		r.db = db
	}
}

func (r *SecurityAuditRepository) GetDB(ctx context.Context) *gorm.DB {
	if r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx)
}

var errSecurityAuditUnavailable = errors.New("security audit repository not initialized")

func (r *SecurityAuditRepository) Create(ctx context.Context, a *model.SecurityAudit) error {
	if r == nil || r.db == nil {
		return errSecurityAuditUnavailable
	}
	return r.db.WithContext(ctx).Create(a).Error
}

func (r *SecurityAuditRepository) List(ctx context.Context, page, pageSize int) ([]model.SecurityAudit, int64, error) {
	return r.ListByStartedAt(ctx, page, pageSize, nil, nil)
}

func (r *SecurityAuditRepository) startedAtQuery(ctx context.Context, from, before *time.Time) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, errSecurityAuditUnavailable
	}
	query, err := tenant.ScopeQuery(ctx, r.db.WithContext(ctx).Model(&model.SecurityAudit{}))
	if err != nil {
		return nil, err
	}
	if from != nil {
		query = query.Where("started_at >= ?", *from)
	}
	if before != nil {
		query = query.Where("started_at < ?", *before)
	}
	return query, nil
}

func (r *SecurityAuditRepository) ListByStartedAt(ctx context.Context, page, pageSize int, from, before *time.Time) ([]model.SecurityAudit, int64, error) {
	query, err := r.startedAtQuery(ctx, from, before)
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	pageSize = _pagination.ClampLimit(pageSize)

	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var list []model.SecurityAudit
	offset := (page - 1) * pageSize
	if err := query.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list).Error; err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func (r *SecurityAuditRepository) ListKeyset(ctx context.Context, cursor string, pageSize int) ([]model.SecurityAudit, int64, string, error) {
	return r.ListKeysetByStartedAt(ctx, cursor, pageSize, nil, nil)
}

func (r *SecurityAuditRepository) ListKeysetByStartedAt(ctx context.Context, cursor string, pageSize int, from, before *time.Time) ([]model.SecurityAudit, int64, string, error) {
	query, err := r.startedAtQuery(ctx, from, before)
	if err != nil {
		return nil, 0, "", err
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	pageSize = _pagination.ClampLimit(pageSize)

	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, "", err
	}

	if cursor != "" {
		ts, id, ok := _pagination.DecodeCursor(_pagination.Cursor(cursor))
		if !ok {
			return nil, 0, "", fmt.Errorf("invalid cursor: %s", cursor)
		}
		query = query.Where("(created_at, id) < (?, ?)", ts, id)
	}

	var list []model.SecurityAudit
	if err := query.Order("created_at DESC, id DESC").Limit(pageSize + 1).Find(&list).Error; err != nil {
		return nil, 0, "", err
	}

	nextCursor := ""
	if len(list) > pageSize {
		last := list[pageSize-1]
		list = list[:pageSize]
		nextCursor = string(_pagination.EncodeCursor(last.CreatedAt, uint64(last.ID)))
	}

	return list, total, nextCursor, nil
}

func (r *SecurityAuditRepository) GetByID(ctx context.Context, id uint) (*model.SecurityAudit, error) {
	if r == nil || r.db == nil {
		return nil, errSecurityAuditUnavailable
	}
	var a model.SecurityAudit
	if err := r.db.WithContext(ctx).Preload("Items").First(&a, id).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *SecurityAuditRepository) PingDB(ctx context.Context) error {
	if r == nil || r.db == nil {
		return errors.New("security audit repository not initialized")
	}
	sqlDB, err := r.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

func (r *SecurityAuditRepository) CountSystemUserByRole(ctx context.Context, role string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("security audit repository not initialized")
	}
	var cnt int64
	if err := r.db.WithContext(ctx).Model(&model.SystemUser{}).
		Where("role = ?", role).Count(&cnt).Error; err != nil {
		return 0, err
	}
	return cnt, nil
}

func (r *SecurityAuditRepository) FirstSystemUserByRole(ctx context.Context, role string) (*model.SystemUser, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	var u model.SystemUser
	if err := r.db.WithContext(ctx).Where("role = ?", role).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *SecurityAuditRepository) CountEnabledLLMProviders(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("security audit repository not initialized")
	}
	var cnt int64
	if err := r.db.WithContext(ctx).Model(&model.LLMProvider{}).Where("enabled = ?", true).Count(&cnt).Error; err != nil {
		return 0, err
	}
	return cnt, nil
}

func (r *SecurityAuditRepository) ListDomainPoolDomains(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	var rows []model.DomainPool
	if err := r.db.WithContext(ctx).Model(&model.DomainPool{}).
		Select("domain").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Domain)
	}
	return out, nil
}

func (r *SecurityAuditRepository) ListShortLinkOriginalURLs(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	var rows []model.ShortLink
	if err := r.db.WithContext(ctx).Select("original_url").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.OriginalURL)
	}
	return out, nil
}

func (r *SecurityAuditRepository) ListLiveCodeOutboundURLs(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	var rows []model.LiveCode
	if err := r.db.WithContext(ctx).Select("entry_url, landing_url").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows)*2)
	for _, r := range rows {
		if r.EntryURL != "" {
			out = append(out, r.EntryURL)
		}
		if r.LandingURL != "" {
			out = append(out, r.LandingURL)
		}
	}
	return out, nil
}

func (r *SecurityAuditRepository) CountLoginEventsSince(ctx context.Context, since time.Time) (total, high int64, err error) {
	if r == nil || r.db == nil {
		return 0, 0, errors.New("security audit repository not initialized")
	}
	base := r.db.WithContext(ctx).Model(&model.LoginEvent{}).Where("login_at >= ?", since)
	if err := base.Count(&total).Error; err != nil {
		return 0, 0, err
	}
	err = r.db.WithContext(ctx).Model(&model.LoginEvent{}).
		Where("login_at >= ? AND risk_level IN ?", since, []model.RiskLevel{model.RiskLevelHigh, model.RiskLevelCritical}).
		Count(&high).Error
	return total, high, err
}

func (r *SecurityAuditRepository) CountOpenAlertsBySeverity(ctx context.Context) (map[string]int64, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	type row struct {
		RiskLevel string
		Cnt       int64
	}
	var rows []row
	err := r.db.WithContext(ctx).Model(&model.SecurityAlert{}).
		Select("risk_level, count(*) as cnt").
		Where("status = ?", model.SecurityAlertStatusOpen).
		Group("risk_level").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, rw := range rows {
		out[rw.RiskLevel] = rw.Cnt
	}
	return out, nil
}

func (r *SecurityAuditRepository) LatestSecurityAudit(ctx context.Context) (*model.SecurityAudit, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	var audit model.SecurityAudit
	err := r.db.WithContext(ctx).Preload("Items").Order("id DESC").First(&audit).Error
	if err != nil {
		return nil, err
	}
	return &audit, nil
}

func (r *SecurityAuditRepository) ListActiveUserPasswordHashes(ctx context.Context, limit int) ([]model.SystemUser, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("security audit repository not initialized")
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	var users []model.SystemUser
	err := r.db.WithContext(ctx).
		Select("id, username, password").
		Where("status = ?", 1).
		Order("id ASC").Limit(limit).Find(&users).Error
	return users, err
}

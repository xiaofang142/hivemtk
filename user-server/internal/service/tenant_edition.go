package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const tenantEditionCacheTTL = 60 * time.Second

var (
	ErrTenantEditionValueInvalid = errors.New("版本类型只能是 opensource 或 custom")
	ErrTenantEditionTenantAbsent = errors.New("缺少租户上下文，无法读写版本类型")
)

type TenantEditionService interface {
	Resolve(ctx context.Context) (string, bool)
	Local(ctx context.Context, tenantID uint) (string, bool, error)
	Save(ctx context.Context, tenantID uint, versionType string, actorID uint) error
	Reset(ctx context.Context, tenantID uint) error
	Invalidate(tenantID uint)
}

type tenantEditionCacheEntry struct {
	value     string
	found     bool
	expiresAt time.Time
}

type tenantEditionService struct {
	repo *repository.TenantEditionRepository

	mu    sync.RWMutex
	cache map[uint]tenantEditionCacheEntry
	now   func() time.Time
}

func NewTenantEditionService(repo *repository.TenantEditionRepository) TenantEditionService {
	return &tenantEditionService{
		repo:  repo,
		cache: make(map[uint]tenantEditionCacheEntry),
		now:   time.Now,
	}
}

func NewTenantEditionServiceDefault() TenantEditionService {
	return NewTenantEditionService(repository.NewTenantEditionRepositoryDefault())
}

func editionScopedTenantID(ctx context.Context) (uint, bool) {
	if tenantID, ok := tenant.FromContext(ctx); ok && tenantID != 0 {
		return tenantID, true
	}
	if !tenant.IsMultiTenant() {
		return tenant.DefaultTenantID, true
	}
	return 0, false
}

func (s *tenantEditionService) Resolve(ctx context.Context) (string, bool) {
	tenantID, ok := editionScopedTenantID(ctx)
	if !ok {
		return "", false
	}
	value, found, err := s.Local(ctx, tenantID)
	if err != nil {
		if !errors.Is(err, repository.ErrTenantEditionStoreUnavailable) {
			logger.Warnf("[edition] 读取租户 %d 版本类型失败，本次沿用平台默认值: %v", tenantID, err)
		}
		return "", false
	}
	return value, found
}

func (s *tenantEditionService) Local(ctx context.Context, tenantID uint) (string, bool, error) {
	if tenantID == 0 {
		return "", false, ErrTenantEditionTenantAbsent
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return "", false, repository.ErrTenantEditionStoreUnavailable
	}
	if value, found, hit := s.cached(tenantID); hit {
		return value, found, nil
	}
	raw, found, err := s.repo.Get(ctx, tenantID)
	if err != nil {
		return "", false, err
	}
	value := ""
	if found {
		if canonical, ok := edition.Canonical(raw); ok {
			value = canonical
		} else {
			value = edition.TypeOpensource
		}
	}
	s.store(tenantID, value, found)
	return value, found, nil
}

func (s *tenantEditionService) Save(ctx context.Context, tenantID uint, versionType string, actorID uint) error {
	if tenantID == 0 {
		return ErrTenantEditionTenantAbsent
	}
	canonical, ok := edition.Canonical(versionType)
	if !ok {
		return ErrTenantEditionValueInvalid
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return repository.ErrTenantEditionStoreUnavailable
	}
	if err := s.repo.Upsert(ctx, tenantID, canonical, actorID); err != nil {
		return err
	}
	s.Invalidate(tenantID)
	return nil
}

func (s *tenantEditionService) Reset(ctx context.Context, tenantID uint) error {
	if tenantID == 0 {
		return ErrTenantEditionTenantAbsent
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return repository.ErrTenantEditionStoreUnavailable
	}
	if _, err := s.repo.Delete(ctx, tenantID); err != nil {
		return err
	}
	s.Invalidate(tenantID)
	return nil
}

func (s *tenantEditionService) Invalidate(tenantID uint) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if tenantID == 0 {
		s.cache = make(map[uint]tenantEditionCacheEntry)
		return
	}
	delete(s.cache, tenantID)
}

func (s *tenantEditionService) cached(tenantID uint) (string, bool, bool) {
	s.mu.RLock()
	entry, ok := s.cache[tenantID]
	s.mu.RUnlock()
	if !ok || !s.now().Before(entry.expiresAt) {
		return "", false, false
	}
	return entry.value, entry.found, true
}

func (s *tenantEditionService) store(tenantID uint, value string, found bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache[tenantID] = tenantEditionCacheEntry{
		value:     value,
		found:     found,
		expiresAt: s.now().Add(tenantEditionCacheTTL),
	}
}

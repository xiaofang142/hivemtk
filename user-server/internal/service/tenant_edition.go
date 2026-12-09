package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

const (
	TenantEditionSourceTenant  = "tenant"
	TenantEditionSourceEnv     = "env"
	TenantEditionSourceDefault = "default"

	tenantEditionCacheTTL = 30 * time.Second
)

var ErrTenantEditionInvalid = errors.New("版本类型只能是 opensource 或 custom")

type TenantEditionResolution struct {
	VersionType string
	Source      string
}

type tenantEditionCacheEntry struct {
	resolution TenantEditionResolution
	expiresAt  time.Time
}

type TenantEditionService struct {
	repo     repository.TenantEditionRepository
	mu       sync.RWMutex
	cache    map[uint]tenantEditionCacheEntry
	cacheTTL time.Duration
	nowFn    func() time.Time
}

func NewTenantEditionService() *TenantEditionService {
	return newTenantEditionService(repository.NewTenantEditionRepository(), tenantEditionCacheTTL, time.Now)
}

var (
	globalTenantEditionMu sync.RWMutex
	globalTenantEdition   *TenantEditionService
)

func SetGlobalTenantEdition(svc *TenantEditionService) {
	globalTenantEditionMu.Lock()
	globalTenantEdition = svc
	globalTenantEditionMu.Unlock()
}

func GlobalTenantEdition() *TenantEditionService {
	globalTenantEditionMu.RLock()
	svc := globalTenantEdition
	globalTenantEditionMu.RUnlock()
	if svc != nil {
		return svc
	}
	return NewTenantEditionService()
}

func NewTenantEditionServiceWithRepo(repo repository.TenantEditionRepository) *TenantEditionService {
	return newTenantEditionService(repo, tenantEditionCacheTTL, time.Now)
}

func newTenantEditionService(repo repository.TenantEditionRepository, cacheTTL time.Duration, nowFn func() time.Time) *TenantEditionService {
	return &TenantEditionService{
		repo:     repo,
		cache:    make(map[uint]tenantEditionCacheEntry),
		cacheTTL: cacheTTL,
		nowFn:    nowFn,
	}
}

func (s *TenantEditionService) Resolve(ctx context.Context) (string, bool) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 {
		return "", false
	}
	resolution, err := s.Resolution(ctx, tenantID)
	if err != nil {
		logger.Warnf("[edition] 读取租户 %d 版本类型失败，按兜底处理: %v", tenantID, err)
		return "", false
	}
	return resolution.VersionType, resolution.Source != TenantEditionSourceDefault
}

func (s *TenantEditionService) Resolution(ctx context.Context, tenantID uint) (TenantEditionResolution, error) {
	if tenantID == 0 {
		return TenantEditionResolution{}, ErrTenantEditionInvalid
	}
	if cached, ok := s.cached(tenantID); ok {
		return cached, nil
	}
	resolution, err := s.load(ctx, tenantID)
	if err != nil {
		return TenantEditionResolution{}, err
	}
	s.store(tenantID, resolution)
	return resolution, nil
}

func (s *TenantEditionService) View(ctx context.Context, tenantID uint) (*dto.ChannelEditionView, error) {
	resolution, err := s.Resolution(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &dto.ChannelEditionView{
		VersionType: resolution.VersionType,
		Source:      resolution.Source,
	}, nil
}

func (s *TenantEditionService) Set(ctx context.Context, tenantID uint, versionType string, actorID uint) error {
	canonical, ok := edition.CanonicalType(versionType)
	if !ok || tenantID == 0 {
		return ErrTenantEditionInvalid
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return repository.ErrTenantEditionStoreUnavailable
	}
	if err := s.repo.Upsert(ctx, tenantID, canonical, actorID); err != nil {
		return err
	}
	s.invalidate(tenantID)
	return nil
}

func (s *TenantEditionService) load(ctx context.Context, tenantID uint) (TenantEditionResolution, error) {
	if s == nil || s.repo == nil || !s.repo.Available() {
		return fallbackResolution(), repository.ErrTenantEditionStoreUnavailable
	}
	row, err := s.repo.Get(ctx, tenantID)
	if err != nil {
		return fallbackResolution(), err
	}
	if row != nil {
		versionType, ok := edition.CanonicalType(row.VersionType)
		if !ok {
			versionType = edition.TypeOpensource
		}
		return TenantEditionResolution{VersionType: versionType, Source: TenantEditionSourceTenant}, nil
	}
	return fallbackResolution(), nil
}

func fallbackResolution() TenantEditionResolution {
	if versionType, ok := edition.EnvVersion(); ok {
		return TenantEditionResolution{VersionType: versionType, Source: TenantEditionSourceEnv}
	}
	return TenantEditionResolution{VersionType: edition.TypeOpensource, Source: TenantEditionSourceDefault}
}

func (s *TenantEditionService) cached(tenantID uint) (TenantEditionResolution, bool) {
	s.mu.RLock()
	entry, ok := s.cache[tenantID]
	s.mu.RUnlock()
	if !ok || !s.nowFn().Before(entry.expiresAt) {
		return TenantEditionResolution{}, false
	}
	return entry.resolution, true
}

func (s *TenantEditionService) store(tenantID uint, resolution TenantEditionResolution) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache[tenantID] = tenantEditionCacheEntry{resolution: resolution, expiresAt: s.nowFn().Add(s.cacheTTL)}
}

func (s *TenantEditionService) invalidate(tenantID uint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cache, tenantID)
}

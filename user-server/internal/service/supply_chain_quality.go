package service

import (
	"context"
	"errors"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var ErrSupplyChainQualityUnavailable = errors.New("supply-chain quality summary unavailable")

type SupplyChainQualityService interface {
	GetSupplyChainQualitySummary(context.Context, uint) (*repository.SupplyChainQualitySummary, error)
}

type supplyChainQualityService struct {
	repository repository.SupplyChainQualityRepository
}

func NewSupplyChainQualityService(qualityRepository repository.SupplyChainQualityRepository) SupplyChainQualityService {
	return &supplyChainQualityService{repository: qualityRepository}
}

func (service *supplyChainQualityService) GetSupplyChainQualitySummary(ctx context.Context, tenantID uint) (*repository.SupplyChainQualitySummary, error) {
	if service == nil || service.repository == nil || ctx == nil || tenantID == 0 || tenant.IsSystemScope(ctx) {
		return nil, ErrSupplyChainQualityUnavailable
	}
	contextTenantID, ok := tenant.FromContext(ctx)
	if !ok || contextTenantID == 0 || contextTenantID != tenantID {
		return nil, ErrSupplyChainQualityUnavailable
	}
	result, err := service.repository.LoadSupplyChainQualitySummary(ctx, tenantID)
	if err != nil || result == nil {
		return nil, ErrSupplyChainQualityUnavailable
	}
	return result, nil
}

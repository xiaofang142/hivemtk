package service

import (
	"context"
	"strconv"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type LeadEvidenceService struct {
	hits       repository.LeadMiningHitRepository
	judgements repository.LeadMiningJudgementRepository
}

func NewLeadEvidenceService() *LeadEvidenceService {
	return &LeadEvidenceService{
		hits:       repository.NewLeadMiningHitRepository(),
		judgements: repository.NewLeadMiningJudgementRepository(),
	}
}

func (s *LeadEvidenceService) Hits(ctx context.Context, judgementID string) ([]model.LeadMiningHit, error) {
	if s == nil || s.hits == nil {
		return nil, ErrLeadNotInitialized
	}
	return s.hits.ListByJudgement(ctx, judgementID)
}

func (s *LeadEvidenceService) HitsScoped(ctx context.Context, judgementID string, scope CustomerDataScope) ([]model.LeadMiningHit, error) {
	if s == nil || s.hits == nil || s.judgements == nil {
		return nil, ErrLeadNotInitialized
	}
	if scope.AllAccounts {
		return s.hits.ListByJudgement(ctx, judgementID)
	}
	if scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	rec, err := s.judgements.GetByID(ctx, judgementID)
	if err != nil || rec == nil {
		return nil, err
	}
	if rec.AccountID != "" && !containsCRMString(scope.AccountIDs, rec.AccountID) {
		resolved, rerr := NewChannelResolver().ResolveByAccountRef(ctx, rec.Platform, rec.AccountID)
		if rerr != nil || resolved == nil ||
			!containsCRMString(scope.AccountIDs, toCRMUintString(resolved.AccountID)) {
			return nil, ErrCRMCustomerForbidden
		}
	}
	return s.hits.ListByJudgement(ctx, judgementID)
}

func toCRMUintString(v uint) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(v), 10)
}

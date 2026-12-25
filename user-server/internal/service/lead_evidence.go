package service

import (
	"context"
	"encoding/json"
	"strconv"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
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
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || judgementID == "" || (!scope.AllAccounts && len(scope.AccountIDs) == 0) {
		return nil, ErrCRMCustomerForbidden
	}
	rec, err := s.judgements.GetByID(ctx, judgementID)
	if err != nil {
		return nil, err
	}
	if rec == nil || rec.TenantID != tenantID || rec.JudgementID != judgementID || !leadEvidenceAccountAllowed(ctx, rec, scope) {
		return nil, ErrCRMCustomerForbidden
	}
	hits, err := s.hits.ListByJudgement(ctx, judgementID)
	if err != nil || len(hits) > 0 || rec.ContextJSON == "" {
		return hits, err
	}
	return frozenLeadEvidence(rec)
}

func leadEvidenceAccountAllowed(ctx context.Context, rec *model.LeadMiningJudgement, scope CustomerDataScope) bool {
	if scope.AllAccounts {
		return true
	}
	if rec.ChannelAccountID != 0 {
		return containsCRMString(scope.AccountIDs, toCRMUintString(rec.ChannelAccountID))
	}
	if rec.AccountID == "" {
		return false
	}
	if containsCRMString(scope.AccountIDs, rec.AccountID) {
		return true
	}
	resolved, err := NewChannelAccountResolver().ResolveByAccountRef(ctx, rec.GroupCode, rec.AccountID)
	return err == nil && resolved != nil && resolved.AccountID != 0 && containsCRMString(scope.AccountIDs, toCRMUintString(resolved.AccountID))
}

func frozenLeadEvidence(rec *model.LeadMiningJudgement) ([]model.LeadMiningHit, error) {
	var snapshot struct {
		JudgementID      string
		GroupCode        string
		AccountID        string
		ChannelAccountID uint
		Hits             []model.LeadMiningHit
	}
	if err := json.Unmarshal([]byte(rec.ContextJSON), &snapshot); err != nil {
		return nil, err
	}
	if len(snapshot.Hits) == 0 {
		return snapshot.Hits, nil
	}
	if snapshot.JudgementID != rec.JudgementID || snapshot.GroupCode != rec.GroupCode ||
		snapshot.AccountID != rec.AccountID || snapshot.ChannelAccountID != rec.ChannelAccountID {
		return nil, ErrCRMCustomerForbidden
	}
	for i := range snapshot.Hits {
		hit := &snapshot.Hits[i]
		if (hit.TenantID != 0 && hit.TenantID != rec.TenantID) || (hit.JudgementID != "" && hit.JudgementID != rec.JudgementID) {
			return nil, ErrCRMCustomerForbidden
		}
		hit.TenantID, hit.JudgementID = rec.TenantID, rec.JudgementID
	}
	return snapshot.Hits, nil
}

func toCRMUintString(v uint) string {
	if v == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(v), 10)
}

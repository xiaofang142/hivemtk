package service

import (
	"context"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type leadSchedulerClaimOutcome struct {
	Cycle    *model.LeadAnalysisCycle
	Identity repository.LeadAnalysisIdentity
}

func (s *Service) claimLeadAnalysisCycle(ctx context.Context, identity repository.LeadAnalysisIdentity, threshold int, policyJSON string) (*leadSchedulerClaimOutcome, error) {
	if err := leadSubjectStreamError(identity); err != nil {
		return nil, err
	}
	if identity.SubjectStream {
		if scheduler, ok := s.cycleRepo.(repository.LeadSchedulerRepository); ok {
			claim, err := scheduler.ClaimScheduledLead(ctx, leadSubjectSchedulerRequest(threshold, policyJSON))
			if err != nil || claim == nil || claim.Cycle == nil {
				return nil, err
			}
			if err := leadCycleIdentityScopeMatch(ctx, *claim.Cycle, claim.Identity); err != nil {
				return nil, err
			}
			return &leadSchedulerClaimOutcome{Cycle: claim.Cycle, Identity: claim.Identity}, nil
		}
	}
	cycle, err := s.cycleRepo.Claim(ctx, identity, threshold, leadCycleLease, policyJSON)
	if err != nil || cycle == nil {
		return nil, err
	}
	return &leadSchedulerClaimOutcome{Cycle: cycle, Identity: identity}, nil
}

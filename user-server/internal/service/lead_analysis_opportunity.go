package service

import (
	"context"
	"fmt"

	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

func (s *Service) convertLeadCycleOpportunity(ctx context.Context, identity repository.LeadAnalysisIdentity, result leadCycleResult) error {
	converter := GlobalOpportunityConverter()
	if !converter.Available() {
		logger.Warnf("[lead-opportunity] 商机转换器未装配，线索 %s 未生成商机", result.Context.JudgementID)
		return nil
	}
	if s.clueRepo == nil {
		return fmt.Errorf("lead opportunity repository unavailable")
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return repository.ErrLeadAnalysisIdentity
	}
	subject := leadCycleSubject(result)
	if subject == nil {
		return repository.ErrLeadAnalysisIdentity
	}
	account := leadCycleArchiveAccount(identity, subject, result.Judgement)
	clue, err := s.clueRepo.FindByTypeAndAccount(ctx, ClueTypeLeadMining, account)
	if err != nil {
		return err
	}
	if clue == nil {
		return fmt.Errorf("archived lead unavailable for opportunity conversion")
	}
	if clue.TenantID != tid || clue.Account != account || clue.SourceID != "lead_mining" ||
		!sourcechannel.GroupMatches(clue.SourceChannel, identity.GroupCode) || clue.SourceAccountID != identity.AccountID ||
		clue.IsGroup != identity.IsGroup || clue.GroupID != subject.GroupID || clue.CustomerID == "" {
		return repository.ErrLeadAnalysisIdentity
	}
	converted, err := converter.ConvertFromClue(ctx, OpportunityConversion{
		ClueID: clue.ID, CustomerID: clue.CustomerID, OneID: clue.OneID,
		LeadScore: result.Judgement.IntentScore, Confidence: result.Judgement.Confidence,
	})
	if err != nil {
		return err
	}
	if converted.AuditError != "" {
		return fmt.Errorf("lead opportunity audit: %s", converted.AuditError)
	}
	return nil
}

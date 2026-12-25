package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

func (s *Service) archiveLeadCycle(ctx context.Context, identity repository.LeadAnalysisIdentity, cycleID string, result leadCycleResult) error {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || result.Hub.TenantID != tid || result.Context.ChannelAccountID != identity.CanonicalAccountID {
		return repository.ErrLeadAnalysisIdentity
	}
	if s.custRepo == nil || s.clueRepo == nil {
		return fmt.Errorf("lead archive repositories unavailable")
	}
	if result.Judgement.Qualification != "" && result.Judgement.Qualification != "qualified" && result.Judgement.Qualification != "legacy" {
		return repository.ErrLeadAnalysisIdentity
	}
	if result.Judgement.PolicyVersion > 0 {
		policy, err := s.resolveLeadQualificationPolicy(ctx, tid, identity.CanonicalAccountID, result.Judgement.AgentID, identity.GroupCode)
		if err != nil || policy == nil || policy.Mode != "enforce" || policy.Version != result.Judgement.PolicyVersion {
			return repository.ErrLeadAnalysisIdentity
		}
		decision, err := decideLeadQualification(result, policy, currentLeadMinScore(result.Config), time.Now())
		if err != nil || decision.Qualification != "qualified" || decision.EffectiveMinScore > result.Judgement.EffectiveMinScore {
			return repository.ErrLeadAnalysisIdentity
		}
	}
	ctx = context.WithValue(ctx, leadHistoryScopeKey{}, &leadHistoryScope{
		MessageHubHistoryScope: repository.MessageHubHistoryScope{GroupCode: identity.GroupCode, AccountIDs: []string{identity.AccountID}, IsGroup: identity.IsGroup},
		tenantID:               tid, namespace: leadHistoryNamespace(result.Hub.Extra), accountID: identity.CanonicalAccountID, sourceRef: identity.AccountID,
	})
	hub, judgement := leadCycleSubject(result), result.Judgement
	if hub == nil {
		return repository.ErrLeadAnalysisIdentity
	}
	var clue *model.Clue
	var customer *model.Customer
	var demandID string
	var evidenceJSON string
	notify := false
	account := leadCycleArchiveAccount(identity, hub, judgement)
	sourceChannel := messageSourcePlatform(hub)
	err := s.custRepo.WithTransaction(ctx, func(txCtx context.Context) error {
		var txErr error
		customer, txErr = s.resolveLeadCycleCustomer(txCtx, identity, hub)
		if txErr != nil {
			return txErr
		}
		s.attachGroupContextToCustomer(txCtx, customer, hub)
		var expectedTags []string
		if result.Context.AgentSnapshot != nil {
			expectedTags = result.Context.AgentSnapshot.Tags
		}
		if tags := mergeTags(expectedTags, judgement.MatchedTags); len(tags) > 0 {
			if txErr := s.tagCustomer(txCtx, customer, tags); txErr != nil {
				return txErr
			}
		}
		demandID = leadDemandIDFor(*hub, hub.SenderID, judgement.EarliestEvidenceHubID)
		if demandID == "" && judgement.Qualification == "qualified" {
			return repository.ErrLeadAnalysisIdentity
		}
		existing, txErr := s.clueRepo.FindByTypeAndAccount(txCtx, ClueTypeLeadMining, account)
		if txErr != nil {
			return txErr
		}
		now := time.Now().Unix()
		status := classifyLeadStatus(judgement)
		conversationType := "private"
		if hub.IsGroup {
			conversationType = "group"
		}
		groupName, _ := hub.Extra["group_name"].(string)
		evidenceJSON = leadMiningEvidenceJSON(hub, judgement, result.Context)
		clue = &model.Clue{TenantID: tid, Type: ClueTypeLeadMining, Account: account, Name: displayName(customer, hub),
			Desc: judgement.Summary, IntentScore: int64(judgement.IntentScore), IsOpportunity: boolToInt(judgement.IsLead),
			ConversationID: hub.ConversationID, OneID: customer.UnifiedID, SourceID: "lead_mining", MessageID: strconv.FormatUint(uint64(hub.ID), 10),
			OwnerAccount: hub.AccountID, IsGroup: hub.IsGroup, GroupID: hub.GroupID, GroupName: groupName,
			LeadRole: normalizeLeadRole(judgement.LeadRole), Status: status, EvidenceJSON: evidenceJSON, Summary: judgement.Summary,
			FollowupSuggestion: judgement.FollowupSuggestion, LastJudgedAt: &now, SourceChannel: sourceChannel, SourceAccountID: hub.AccountID,
			ConversationType: conversationType, CustomerID: customer.ID, UserInfo: leadMiningUserInfoWithKeywords(customer, hub, judgement.MatchedKeywords),
			SourceHitIDs: leadMiningSourceHitIDs(result.Context), ArchivedAt: &now, DemandID: demandID}
		if result.Judgement.Qualification != "" {
			evidence, evidenceErr := leadDemandEvidenceJSON(result)
			if evidenceErr != nil {
				return evidenceErr
			}
			clue.EvidenceJSON = evidence
		}
		notify = clue.Status == "new"
		if existing == nil {
			if txErr := s.clueRepo.Create(txCtx, clue); txErr != nil {
				return txErr
			}
		} else {
			if existing.DemandID != "" && demandID != "" && existing.DemandID != demandID {
				return repository.ErrLeadAnalysisIdentity
			}
			if demandID == "" {
				demandID = existing.DemandID
				clue.DemandID = demandID
			}
			clue.ID = existing.ID
			clue.Status = promoteStatus(existing.Status, judgement)
			notify = existing.Status == "candidate" && clue.Status != "candidate"
			updates := map[string]any{"status": clue.Status, "intent_score": clue.IntentScore, "desc": clue.Desc,
				"is_opportunity": clue.IsOpportunity, "conversation_id": clue.ConversationID, "message_id": clue.MessageID,
				"is_group": clue.IsGroup, "group_id": clue.GroupID, "group_name": clue.GroupName, "lead_role": clue.LeadRole,
				"evidence_json": clue.EvidenceJSON, "summary": clue.Summary, "followup_suggestion": clue.FollowupSuggestion,
				"last_judged_at": now, "source_channel": clue.SourceChannel, "source_account_id": clue.SourceAccountID,
				"conversation_type": clue.ConversationType, "customer_id": clue.CustomerID, "one_id": clue.OneID, "user_info": clue.UserInfo, "demand_id": clue.DemandID,
				"source_hit_ids": clue.SourceHitIDs, "archived_at": clue.ArchivedAt}
			if txErr := s.clueRepo.UpdateByID(txCtx, clue.ID, updates); txErr != nil {
				return txErr
			}
		}
		return s.persistLeadDemandEvidence(txCtx, result, demandID)
	})
	if err != nil {
		return err
	}
	if s.cycleRepo != nil {
		if err := s.cycleRepo.UpdateJudgementClueID(ctx, identity, cycleID, clue.ID); err != nil {
			return err
		}
	}
	if !notify {
		return nil
	}
	notifier, ok := s.notifier.(interface {
		EnqueueOwner(context.Context, ArchiveClueInput, string) error
	})
	if !ok {
		return fmt.Errorf("durable lead notification enqueue unavailable")
	}
	return notifier.EnqueueOwner(ctx, ArchiveClueInput{ClueID: clue.ID, CustomerID: customer.ID, Name: clue.Name, DemandID: demandID,
		Summary: judgement.Summary, EvidenceJSON: evidenceJSON, SourceAccountID: hub.AccountID, SourceChannel: sourceChannel,
		Status: clue.Status, LeadRole: clue.LeadRole, IntentScore: clue.IntentScore,
		MatchedKeywords: judgement.MatchedKeywords, PolicyVersion: judgement.PolicyVersion, Qualification: judgement.Qualification}, customer.ID)
}

func (s *Service) persistLeadDemandEvidence(ctx context.Context, result leadCycleResult, demandID string) error {
	if s == nil || s.demandEvidenceRepo == nil || demandID == "" || result.Judgement == nil {
		return nil
	}
	rows, _, err := leadQualificationEvidence(result)
	if err != nil {
		return repository.ErrLeadAnalysisIdentity
	}
	expiresAt := time.Now().Add(24 * time.Hour)
	if result.Judgement.ExpiresAt != nil {
		expiresAt = *result.Judgement.ExpiresAt
	}
	evidence := make([]model.LeadDemandEvidence, 0, len(rows))
	for _, row := range rows {
		evidenceAt := row.CreatedAt
		if row.OccurredAt != nil {
			evidenceAt = *row.OccurredAt
		}
		judgementID := ""
		if result.Context != nil {
			judgementID = result.Context.JudgementID
		}
		evidence = append(evidence, model.LeadDemandEvidence{TenantID: row.TenantID, DemandID: demandID, HubID: row.ID,
			JudgementID: judgementID, GroupCode: row.GroupCode, AccountID: row.AccountID,
			ConversationID: row.ConversationID, SenderID: row.SenderID, SupportKind: "direct", EvidenceAt: evidenceAt, ExpiresAt: expiresAt})
	}
	return s.demandEvidenceRepo.CreateMany(ctx, evidence)
}

func leadCycleArchiveAccount(identity repository.LeadAnalysisIdentity, hub *model.MessageHub, judgement *LeadJudgement) string {
	if hub != nil && judgement != nil && judgement.PolicyVersion > 0 && judgement.EarliestEvidenceHubID > 0 {
		if demandID := leadDemandIDFor(*hub, hub.SenderID, judgement.EarliestEvidenceHubID); demandID != "" {
			return demandID
		}
	}
	return fmt.Sprintf("lead:%d:%s", identity.CanonicalAccountID,
		leadDemandKeyFor(*hub, hub.SenderID, "", leadRoleOf(judgement)))
}

func (s *Service) resolveLeadCycleCustomer(ctx context.Context, identity repository.LeadAnalysisIdentity, hub *model.MessageHub) (*model.Customer, error) {
	platform := messageSourcePlatform(hub)
	if isPersonalWechatPlatform(platform) || isWebVisitorPlatform(platform) {
		if identity.CanonicalAccountID == 0 || identity.AccountID != hub.AccountID {
			return nil, repository.ErrLeadAnalysisIdentity
		}
		candidate := &model.Customer{TenantID: hub.TenantID, Name: strings.TrimSpace(hub.SenderName), SourceChannel: platform,
			SourceAccountID: hub.AccountID, SourceConversationID: hub.ConversationID, SourceMessageID: hub.MsgID}
		if isPersonalWechatPlatform(platform) {
			if normalizeServiceGroupCode(identity.GroupCode) != normalizeServiceGroupCode(platform) {
				return nil, repository.ErrLeadAnalysisIdentity
			}
			customer, _, err := resolvePersonalWechatCustomer(ctx, s.custRepo, candidate, hub.SenderID)
			return customer, err
		}
		if identity.GroupCode != hub.GroupCode || identity.Namespace != AccountNamespaceChannel {
			return nil, repository.ErrLeadAnalysisIdentity
		}
		if hub.Direction == "inbound" {
			recordCustomerTouch(candidate, inboundTouchTime(hub))
		}
		customer, created, err := resolveWebVisitorCustomer(ctx, s.custRepo, candidate, hub.SenderID, identity.CanonicalAccountID)
		if err == nil && !created {
			return recordInboundOrigin(ctx, s.custRepo, customer, candidate, hub)
		}
		return customer, err
	}
	source := strconv.FormatUint(uint64(identity.CanonicalAccountID), 10)
	unifiedID := leadMiningUnifiedIDFor(platform, source, hub.SenderID)
	name := strings.TrimSpace(hub.SenderName)
	if unifiedID == "" {
		return nil, repository.ErrLeadAnalysisIdentity
	}
	customer, err := findInboundCustomer(ctx, s.custRepo, unifiedID)
	if err != nil {
		return nil, err
	}
	tid, _ := tenant.FromContext(ctx)
	candidate := &model.Customer{TenantID: tid, Name: name, UnifiedID: unifiedID, SourceChannel: platform,
		SourceAccountID: hub.AccountID, SourceConversationID: hub.ConversationID, SourceMessageID: hub.MsgID}
	if customer != nil {
		return recordInboundOrigin(ctx, s.custRepo, customer, candidate, hub)
	}
	customer = candidate
	if hub.Direction == "inbound" {
		recordCustomerTouch(customer, inboundTouchTime(hub))
	}
	applyLeadMiningIdentity(customer, platform, hub.SenderID)
	if err := s.custRepo.Create(ctx, customer); err != nil {
		if existing, gerr := findInboundCustomer(ctx, s.custRepo, unifiedID); gerr == nil && existing != nil {
			return recordInboundOrigin(ctx, s.custRepo, existing, candidate, hub)
		}
		return nil, err
	}
	return customer, nil
}

func (s *Service) attachGroupContextToCustomer(ctx context.Context, customer *model.Customer, hub *model.MessageHub) {
	if customer == nil || hub == nil || !hub.IsGroup {
		return
	}
	groupName, _ := hub.Extra["group_name"].(string)
	groupName = strings.TrimSpace(groupName)
	if groupName == "" {
		return
	}
	attributes := mergeCustomerCustomAttributes(customer.CustomAttributes, map[string]any{
		"group_name": groupName,
		"group_id":   strings.TrimSpace(hub.GroupID),
	})
	if attributes == customer.CustomAttributes {
		return
	}
	customer.CustomAttributes = attributes
	if err := s.custRepo.Update(ctx, customer); err != nil {
		logger.Warnf("[lead-archive] 群语境写入客户属性失败 customer=%s: %v", customer.ID, err)
	}
}

package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

const leadSubjectStreamWindow = 180 * time.Second

type leadSubjectMemberOutcome = model.LeadSubjectMemberOutcome

func leadSubjectPartition(hub *model.MessageHub, policy *leadQualificationPolicySnapshot) string {
	if hub == nil || policy == nil || policy.Mode != "enforce" {
		return "fresh"
	}
	if policy.MaxHubID > 0 && hub.ID <= policy.MaxHubID {
		return "history"
	}
	if policy.CutoverAt != nil && (hub.CreatedAt.Before(*policy.CutoverAt) || hub.CreatedAt.Equal(*policy.CutoverAt)) {
		return "history"
	}
	return "fresh"
}

func leadSubjectStreamIdentity(base repository.LeadAnalysisIdentity, hub *model.MessageHub, policy *leadQualificationPolicySnapshot, threshold int) repository.LeadAnalysisIdentity {
	identity := base
	if hub == nil || policy == nil || policy.Mode != "enforce" || base.Module != "lead" {
		return identity
	}
	senderID := strings.TrimSpace(hub.SenderID)
	if senderID == "" || senderID != hub.SenderID {
		return identity
	}
	identity.SubjectStream = true
	identity.SenderID = senderID
	identity.Partition = leadSubjectPartition(hub, policy)
	identity.PolicyVersion = policy.Version
	identity.BatchThreshold = threshold
	return identity
}

func leadSubjectMemberOutcomes(frozen model.JSONStrings, current *model.MessageHub, judgement *LeadJudgement, jctx *LeadJudgeContext) []leadSubjectMemberOutcome {
	if judgement == nil || len(frozen) == 0 {
		return nil
	}
	outcomes := make([]leadSubjectMemberOutcome, 0, len(frozen))
	cited := map[uint]bool{}
	if judgement.IsLead && jctx != nil && jctx.Evidence != nil {
		for _, reference := range judgement.EvidenceMsgIDs {
			for _, row := range jctx.Evidence.Messages {
				if reference == "hub:"+strconv.FormatUint(uint64(row.ID), 10) || (row.MsgID != "" && reference == row.MsgID) {
					cited[row.ID] = true
				}
			}
		}
	}
	for _, raw := range frozen {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			continue
		}
		hubID := uint(parsed)
		outcome := leadSubjectMemberOutcome{HubID: hubID, Outcome: "miss"}
		switch {
		case judgement.IsLead && cited[hubID]:
			if judgement.Qualification == "review" {
				outcome.Outcome = "review"
			} else {
				outcome.Outcome = "evidence"
				outcome.EvidenceHubIDs = []uint{hubID}
			}
		case judgement.IsLead && len(judgement.EvidenceMsgIDs) == 0:
			if current != nil && hubID == current.ID && (!current.IsGroup || judgement.ScoreRubricVersion == "") {
				outcome.Outcome = "evidence"
				outcome.EvidenceHubIDs = []uint{hubID}
			} else if judgement.Qualification == "review" || (current != nil && current.IsGroup && judgement.ScoreRubricVersion != "") {
				outcome.Outcome = "review"
			}
		case judgement.IsLead && judgement.Qualification == "review":
			outcome.Outcome = "miss"
		case !judgement.IsLead && judgement.Qualification == "review":
			outcome.Outcome = "review"
		}
		outcomes = append(outcomes, outcome)
	}
	return outcomes
}

func validateLeadSubjectResultMembers(frozen model.JSONStrings, members []leadSubjectMemberOutcome) error {
	frozenSet := make(map[uint]bool, len(frozen))
	for _, raw := range frozen {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			return repository.ErrLeadAnalysisIdentity
		}
		frozenSet[uint(parsed)] = true
	}
	if len(members) != len(frozenSet) {
		return repository.ErrLeadAnalysisIdentity
	}
	seen := make(map[uint]bool, len(members))
	evidenceOwners := map[uint]uint{}
	for _, member := range members {
		if member.HubID == 0 || !frozenSet[member.HubID] || seen[member.HubID] {
			return repository.ErrLeadAnalysisIdentity
		}
		if member.Outcome != "evidence" && member.Outcome != "miss" && member.Outcome != "review" {
			return repository.ErrLeadAnalysisIdentity
		}
		for _, evidenceID := range member.EvidenceHubIDs {
			if evidenceID != 0 && !frozenSet[evidenceID] {
				return repository.ErrLeadAnalysisIdentity
			}
			if evidenceID != 0 {
				if owner, exists := evidenceOwners[evidenceID]; exists && owner != member.HubID {
					return repository.ErrLeadAnalysisIdentity
				}
				evidenceOwners[evidenceID] = member.HubID
			}
		}
		seen[member.HubID] = true
	}
	if len(seen) != len(frozenSet) {
		return repository.ErrLeadAnalysisIdentity
	}
	return nil
}

func leadSubjectHistoryResult(judgement *LeadJudgement, policy *leadQualificationPolicySnapshot) {
	if judgement == nil {
		return
	}
	judgement.Qualification = "review"
	judgement.EffectStatus = "none"
	judgement.QualificationPartition = "history"
	if judgement.QualificationReason == "" {
		judgement.QualificationReason = "history partition records isolated conclusion only"
	}
	if policy != nil {
		judgement.PolicyVersion = policy.Version
	}
}

func leadCycleFrozenIDs(snapshot model.LeadAnalysisSnapshot) model.JSONStrings {
	return append(model.JSONStrings(nil), snapshot.CycleMessageIDs...)
}

func leadSubjectSchedulerRequest(threshold int, policyJSON string) repository.LeadSchedulerClaimRequest {
	if threshold < 1 {
		threshold = 3
	}
	return repository.LeadSchedulerClaimRequest{
		Module: "lead", Threshold: threshold, Window: leadSubjectStreamWindow, Lease: leadCycleLease,
		ResourceScope: "lead", SlotCount: repository.AgentSchedulerDefaultSlots, Owner: "lead-analysis", PolicyJSON: policyJSON,
	}
}

func leadSubjectPartitionMatches(partition string) bool {
	return partition == "fresh" || partition == "history"
}

func leadSubjectStreamError(identity repository.LeadAnalysisIdentity) error {
	if !identity.SubjectStream {
		return nil
	}
	if strings.TrimSpace(identity.SenderID) == "" || !leadSubjectPartitionMatches(identity.Partition) {
		return fmt.Errorf("%w: subject stream identity is incomplete", repository.ErrLeadAnalysisIdentity)
	}
	return nil
}

func leadCycleIdentityScopeMatch(ctx context.Context, cycle model.LeadAnalysisCycle, identity repository.LeadAnalysisIdentity) error {
	if cycle.Partition != "" && cycle.Partition != identity.Partition {
		return repository.ErrLeadAnalysisIdentity
	}
	return nil
}

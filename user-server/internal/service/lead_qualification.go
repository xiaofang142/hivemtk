package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
)

type leadQualificationPolicySnapshot struct {
	Version         uint       `json:"version"`
	Mode            string     `json:"mode"`
	MinScore        int        `json:"min_score"`
	ValiditySeconds int        `json:"validity_seconds"`
	CutoverAt       *time.Time `json:"cutover_at"`
	MaxHubID        uint       `json:"max_hub_id"`
}

func currentMinScore(config *model.LeadMiningConfig) int {
	if config == nil {
		return 0
	}
	return config.MinIntentScore
}

type leadQualificationDecision struct {
	Qualification         string
	EffectiveMinScore     int
	EarliestEvidenceHubID uint
	Reason                string
	ExpiresAt             *time.Time
	Partition             string
}

func (s *Service) resolveLeadQualificationPolicy(ctx context.Context, tenantID, accountID, agentID uint, platform string) (*leadQualificationPolicySnapshot, error) {
	if s == nil || s.qualificationRepo == nil {
		return nil, nil
	}
	policy, err := s.qualificationRepo.CurrentPolicy(ctx, tenantID, platform, accountID, agentID)
	if err != nil || policy == nil {
		return nil, err
	}
	if policy.Module != "lead" || policy.Version == 0 || policy.MinScore < 0 || policy.MinScore > 100 ||
		(policy.Mode != "observe" && policy.Mode != "enforce" && policy.Mode != "paused") {
		return nil, fmt.Errorf("lead qualification policy is invalid")
	}
	validity := policy.ValiditySeconds
	if validity <= 0 || validity > int((24*time.Hour)/time.Second) {
		validity = int((24 * time.Hour) / time.Second)
	}
	return &leadQualificationPolicySnapshot{Version: policy.Version, Mode: policy.Mode, MinScore: policy.MinScore,
		ValiditySeconds: validity, CutoverAt: policy.CutoverAt, MaxHubID: policy.MaxHubID}, nil
}

func decideLeadQualification(result leadCycleResult, policy *leadQualificationPolicySnapshot, currentMinScore int, now time.Time) (leadQualificationDecision, error) {
	judgement := result.Judgement
	if judgement == nil {
		return leadQualificationDecision{}, fmt.Errorf("lead judgement is unavailable")
	}
	if judgement.IntentScore < 0 || judgement.IntentScore > 100 {
		return leadQualificationDecision{}, fmt.Errorf("lead judgement score is outside 0..100")
	}
	decision := leadQualificationDecision{Qualification: "legacy", EffectiveMinScore: leadMiningMinimumIntentScore, Partition: "fresh"}
	if policy == nil || policy.Mode == "observe" {
		return decision, nil
	}
	decision.Partition = "fresh"
	decision.EffectiveMinScore = max(leadMiningMinimumIntentScore, max(policy.MinScore, currentMinScore))
	if policy.Mode != "enforce" || (policy.MaxHubID > 0 && result.Hub.ID <= policy.MaxHubID) ||
		(policy.CutoverAt != nil && !result.Hub.CreatedAt.After(*policy.CutoverAt)) {
		decision.Qualification, decision.Partition, decision.Reason = "review", "history", "policy cutover does not admit this message"
		return decision, nil
	}
	if !judgement.IsLead {
		decision.Qualification, decision.Reason = "miss", "judgement did not identify a lead"
		return decision, nil
	}
	evidence, first, err := leadQualificationEvidence(result)
	if err != nil {
		decision.Qualification, decision.Reason = "review", err.Error()
		return decision, nil
	}
	decision.EarliestEvidenceHubID = first.ID
	evidenceAt := first.CreatedAt
	if first.OccurredAt != nil {
		evidenceAt = *first.OccurredAt
	} else {
		decision.Reason = "evidence occurrence time unavailable; ingestion time used"
	}
	if evidenceAt.After(now.Add(5 * time.Minute)) {
		decision.Qualification, decision.Reason = "review", "evidence time is more than five minutes in the future"
		return decision, nil
	}
	validity := time.Duration(policy.ValiditySeconds) * time.Second
	if validity <= 0 || validity > 24*time.Hour {
		validity = 24 * time.Hour
	}
	expiresAt := evidenceAt.Add(validity)
	for _, message := range evidence {
		deadline := leadQualificationDeadline(message)
		if deadline != nil && deadline.Before(expiresAt) {
			expiresAt = *deadline
		}
	}
	decision.ExpiresAt = &expiresAt
	if !expiresAt.After(now) {
		decision.Qualification, decision.Reason = "review", "supporting evidence has expired"
		return decision, nil
	}
	if judgement.IntentScore < decision.EffectiveMinScore {
		decision.Qualification, decision.Reason = "candidate", "score is below the effective minimum"
		return decision, nil
	}
	decision.Qualification = "qualified"
	if decision.Reason == "" {
		decision.Reason = "direct evidence, score and validity checks passed"
	}
	return decision, nil
}

func leadQualificationEvidence(result leadCycleResult) ([]model.MessageHub, model.MessageHub, error) {
	if result.Context == nil || result.Context.Evidence == nil || len(result.Judgement.EvidenceMsgIDs) == 0 {
		return nil, model.MessageHub{}, fmt.Errorf("direct evidence is missing")
	}
	rows := result.Context.Evidence.Messages
	matched := make([]model.MessageHub, 0, len(result.Judgement.EvidenceMsgIDs))
	seen := make(map[uint]bool, len(result.Judgement.EvidenceMsgIDs))
	author := ""
	for _, reference := range result.Judgement.EvidenceMsgIDs {
		var found *model.MessageHub
		for index := range rows {
			row := &rows[index]
			if reference != "hub:"+strconv.FormatUint(uint64(row.ID), 10) && reference != row.MsgID {
				continue
			}
			if found != nil {
				return nil, model.MessageHub{}, fmt.Errorf("evidence reference is ambiguous")
			}
			found = row
		}
		if found == nil || found.ID == 0 || found.DeletedAt.Valid || found.Direction != "inbound" || found.IsAIReply || strings.TrimSpace(found.SenderID) == "" ||
			(found.MsgType != "" && found.MsgType != "text") || strings.TrimSpace(found.Content) == "" || seen[found.ID] {
			return nil, model.MessageHub{}, fmt.Errorf("direct evidence is incomplete or invalid")
		}
		if author != "" && author != found.SenderID {
			return nil, model.MessageHub{}, fmt.Errorf("evidence authors conflict")
		}
		author = found.SenderID
		seen[found.ID] = true
		matched = append(matched, *found)
	}
	first := matched[0]
	for _, row := range matched[1:] {
		firstAt, rowAt := first.CreatedAt, row.CreatedAt
		if first.OccurredAt != nil {
			firstAt = *first.OccurredAt
		}
		if row.OccurredAt != nil {
			rowAt = *row.OccurredAt
		}
		if rowAt.Before(firstAt) || (rowAt.Equal(firstAt) && row.ID < first.ID) {
			first = row
		}
	}
	return matched, first, nil
}

func leadQualificationDeadline(message model.MessageHub) *time.Time {
	for _, key := range []string{"agreed_deadline", "deadline_at"} {
		value, ok := message.Extra[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
			if parsed, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
				return &parsed
			}
		}
	}
	return nil
}

func applyLeadQualificationDecision(judgement *LeadJudgement, decision leadQualificationDecision, policy *leadQualificationPolicySnapshot) {
	if judgement == nil {
		return
	}
	judgement.Qualification = decision.Qualification
	judgement.EffectStatus = "none"
	if decision.Qualification == "qualified" {
		judgement.EffectStatus = "pending"
	}
	judgement.EffectiveMinScore = decision.EffectiveMinScore
	judgement.EarliestEvidenceHubID = decision.EarliestEvidenceHubID
	judgement.QualificationReason = decision.Reason
	judgement.ExpiresAt = decision.ExpiresAt
	if policy != nil && policy.Mode == "enforce" {
		judgement.PolicyVersion = policy.Version
		judgement.QualificationPartition = decision.Partition
	} else {
		judgement.PolicyVersion = 0
		judgement.QualificationPartition = ""
	}
}

func currentLeadMinScore(config *model.LeadMiningConfig) int {
	if config == nil || config.MinIntentScore < leadMiningMinimumIntentScore {
		return leadMiningMinimumIntentScore
	}
	return config.MinIntentScore
}

func leadDemandEvidenceJSON(result leadCycleResult) (string, error) {
	rows, _, err := leadQualificationEvidence(result)
	if err != nil {
		return "", err
	}
	evidence := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		evidence = append(evidence, map[string]any{"hub_id": row.ID, "message_id": row.MsgID, "sender_id": row.SenderID, "evidence_at": row.CreatedAt})
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

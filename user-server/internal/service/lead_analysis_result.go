package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func validateLeadCycleResult(ctx context.Context, identity repository.LeadAnalysisIdentity, cycleID string, result leadCycleResult) error {
	tid, ok := tenant.FromContext(ctx)
	jctx := result.Context
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || cycleID == "" || identity.Module != "lead" || identity.CanonicalAccountID == 0 ||
		result.Judgement == nil || result.Config == nil || jctx == nil || jctx.Evidence == nil || jctx.Scope == nil || jctx.ContextView == nil ||
		jctx.JudgementID != cycleID || jctx.ChannelAccountID != identity.CanonicalAccountID || jctx.ContextView.SnapshotID != cycleID ||
		validateLeadAnalysisRow(result.Hub, tid, identity, true) != nil {
		return repository.ErrLeadAnalysisIdentity
	}
	if err := validateLeadAnalysisContext(ctx, jctx, &result.Hub); err != nil {
		return err
	}
	if err := validateLeadAnalysisHits(jctx); err != nil {
		return err
	}
	for _, scope := range []*agentcontext.ConversationScope{jctx.Scope, &jctx.ContextView.Scope} {
		if scope.TenantID != tid || scope.ChannelAccountID != identity.CanonicalAccountID || scope.GroupCode != identity.GroupCode ||
			scope.IsGroup != identity.IsGroup || (identity.IsGroup && scope.GroupID != identity.ConversationID) ||
			(!identity.IsGroup && (scope.ConversationID != identity.ConversationID || scope.GroupID != "" || scope.StablePeerID != result.Hub.SenderID)) {
			return repository.ErrLeadAnalysisIdentity
		}
	}
	currentID := "hub:" + strconv.FormatUint(uint64(result.Hub.ID), 10)
	if jctx.ContextView.Current.MessageID != currentID {
		return repository.ErrLeadAnalysisIdentity
	}
	found := false
	rowsByID := make(map[uint]model.MessageHub, len(jctx.Evidence.Messages))
	for _, row := range jctx.Evidence.Messages {
		if validateLeadAnalysisRow(row, tid, identity, false) != nil {
			return repository.ErrLeadAnalysisIdentity
		}
		rowsByID[row.ID] = row
		if row.ID == result.Hub.ID {
			found = leadCycleSameMessage(row, result.Hub)
		}
	}
	if !found {
		return fmt.Errorf("%w: frozen result message has no matching evidence", repository.ErrLeadAnalysisIdentity)
	}
	if identity.SubjectStream || len(result.Members) > 0 {
		if identity.Module != "lead" || result.Hub.SenderID != identity.SenderID {
			return repository.ErrLeadAnalysisIdentity
		}
		if err := validateLeadSubjectResultMembers(result.FrozenMessageIDs, result.Members); err != nil {
			return err
		}
		for _, raw := range result.FrozenMessageIDs {
			parsed, err := strconv.ParseUint(raw, 10, 64)
			if err != nil || parsed == 0 {
				return repository.ErrLeadAnalysisIdentity
			}
			row, exists := rowsByID[uint(parsed)]
			if !exists || row.SenderID != identity.SenderID {
				return repository.ErrLeadAnalysisIdentity
			}
		}
	}
	return nil
}

func leadCycleSameMessage(left, right model.MessageHub) bool {
	return left.MsgID == right.MsgID && left.Content == right.Content && left.SenderID == right.SenderID &&
		left.SenderName == right.SenderName && left.ConversationID == right.ConversationID && left.GroupID == right.GroupID &&
		left.Direction == right.Direction && left.IsAIReply == right.IsAIReply && left.Visibility == right.Visibility
}

func leadVerdictUnavailable(judgement *LeadJudgement) bool {
	if judgement == nil || judgement.Degraded {
		return true
	}
	reactDegraded := judgement.ReactOutcome != nil && judgement.ReactOutcome.Degraded
	return reactDegraded || slices.Contains(judgement.MissingInfo, leadMissingInfoL2Unavailable)
}

func leadCycleSubject(result leadCycleResult) *model.MessageHub {
	judgement := result.Judgement
	if leadVerdictUnavailable(judgement) {
		return nil
	}
	if !judgement.IsLead {
		return &result.Hub
	}
	if len(judgement.EvidenceMsgIDs) == 0 {
		if !result.Hub.IsGroup || judgement.ScoreRubricVersion == "" {
			return &result.Hub
		}
		return nil
	}
	if result.Context == nil || result.Context.Evidence == nil {
		return nil
	}
	var subject *model.MessageHub
	for _, reference := range judgement.EvidenceMsgIDs {
		var cited *model.MessageHub
		for index := range result.Context.Evidence.Messages {
			message := &result.Context.Evidence.Messages[index]
			if reference != "hub:"+strconv.FormatUint(uint64(message.ID), 10) && reference != message.MsgID {
				continue
			}
			if cited != nil || message.Direction != "inbound" || message.IsAIReply || strings.TrimSpace(message.SenderID) == "" {
				return nil
			}
			cited = message
		}
		if cited == nil || (subject != nil && subject.SenderID != cited.SenderID) {
			return nil
		}
		if subject == nil || cited.ID > subject.ID {
			subject = cited
		}
	}
	return subject
}

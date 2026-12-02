package service

import (
	"context"
	"fmt"
	"strconv"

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
		if scope.TenantID != tid || scope.ChannelAccountID != identity.CanonicalAccountID || scope.Platform != identity.Platform ||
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
	for _, row := range jctx.Evidence.Messages {
		if validateLeadAnalysisRow(row, tid, identity, false) != nil {
			return repository.ErrLeadAnalysisIdentity
		}
		if row.ID == result.Hub.ID {
			found = leadCycleSameMessage(row, result.Hub)
		}
	}
	if !found {
		return fmt.Errorf("%w: frozen result message has no matching evidence", repository.ErrLeadAnalysisIdentity)
	}
	return nil
}

func leadCycleSameMessage(left, right model.MessageHub) bool {
	return left.MsgID == right.MsgID && left.Content == right.Content && left.SenderID == right.SenderID &&
		left.SenderName == right.SenderName && left.ConversationID == right.ConversationID && left.GroupID == right.GroupID &&
		left.Direction == right.Direction && left.IsAIReply == right.IsAIReply && left.Visibility == right.Visibility
}

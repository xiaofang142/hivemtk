package service

import (
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
)

const (
	GroupReplyReasonContextUnverified = "group_context_unverified"
	groupVisibilityProofVerified      = "group_audienceVerified"
)

type GroupReplyDecision struct {
	Allowed bool     `json:"allowed"`
	Reasons []string `json:"reasons,omitempty"`
}

func CheckGroupReplyGate(
	isGroup bool,
	view *agentcontext.AgentConversationContext,
	currentSenderID string,
	reply string,
) GroupReplyDecision {
	if !isGroup {
		return GroupReplyDecision{Allowed: true}
	}
	if view == nil || view.Provenance.VisibilityProof != groupVisibilityProofVerified {
		return GroupReplyDecision{Reasons: []string{GroupReplyReasonContextUnverified}}
	}

	policy := GroupOutputPolicy{}
	privateFacts := make([]string, 0, 4)
	collectPrivate := func(facts []agentcontext.BusinessFact) {
		for _, fact := range facts {
			if fact.SubjectType != "group_member" || fact.SubjectID == currentSenderID {
				continue
			}
			if value := strings.TrimSpace(fact.Value); value != "" {
				privateFacts = append(privateFacts, value)
			}
		}
	}
	collectPrivate(view.SharedBusiness)
	if view.Customer != nil {
		collectPrivate(view.Customer.Facts)
	}
	if view.Lead != nil {
		collectPrivate(view.Lead.Facts)
	}
	for _, msg := range view.Recent {
		if msg.SenderID != currentSenderID && msg.Visibility == agentcontext.VisibilityPrivate {
			if content := strings.TrimSpace(msg.Content); content != "" {
				privateFacts = append(privateFacts, content)
			}
		}
	}
	policy.PrivateFacts = privateFacts

	decision := NewGroupOutputPrivacyGuard().Check(reply, policy)
	if decision.Allowed {
		return GroupReplyDecision{Allowed: true}
	}
	return GroupReplyDecision{Reasons: decision.Reasons}
}

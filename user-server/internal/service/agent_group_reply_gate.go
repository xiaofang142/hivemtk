package service

import (
	"regexp"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
)

const (
	GroupReplyReasonContextUnverified = "group_context_unverified"
	GroupReplyReasonRepeatedReminder  = "group_repeated_reminder"
	groupVisibilityProofVerified      = "group_audienceVerified"
)

var repeatedGroupReminderPattern = regexp.MustCompile(`第\s*[0-9一二三四五六七八九十两]+\s*次\s*提醒`)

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
	return CheckGroupReplyGateTexts(isGroup, view, currentSenderID, reply)
}

func CheckGroupReplyGateTexts(
	isGroup bool,
	view *agentcontext.AgentConversationContext,
	currentSenderID string,
	reply string,
	extraTexts ...string,
) GroupReplyDecision {
	if !isGroup {
		return GroupReplyDecision{Allowed: true}
	}
	if view == nil || view.Provenance.VisibilityProof != groupVisibilityProofVerified {
		return GroupReplyDecision{Reasons: []string{GroupReplyReasonContextUnverified}}
	}
	if repeatedGroupReminderPattern.MatchString(strings.TrimSpace(reply)) {
		return GroupReplyDecision{Reasons: []string{GroupReplyReasonRepeatedReminder}}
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

	guard := NewGroupOutputPrivacyGuard()
	checkReasons := make([]string, 0)
	seen := map[string]bool{}
	for _, text := range append([]string{reply}, extraTexts...) {
		decision := guard.Check(text, policy)
		if decision.Allowed {
			continue
		}
		for _, reason := range decision.Reasons {
			if !seen[reason] {
				seen[reason] = true
				checkReasons = append(checkReasons, reason)
			}
		}
	}
	if len(checkReasons) == 0 {
		return GroupReplyDecision{Allowed: true}
	}
	return GroupReplyDecision{Reasons: checkReasons}
}

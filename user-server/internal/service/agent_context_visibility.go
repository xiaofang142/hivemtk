package service

import (
	"strings"
	"time"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
)

type VisibilityOmission struct {
	MessageID string
	Reason    string
}

type VisibilityFilterResult struct {
	Visible []agentcontext.ContextMessage
	Omitted []VisibilityOmission
}

func FilterVisibleGroupMessages(
	messages []agentcontext.ContextMessage,
	memberships []model.ConversationMembership,
	scope agentcontext.ConversationScope,
	memberID string,
) VisibilityFilterResult {
	result := VisibilityFilterResult{
		Visible: []agentcontext.ContextMessage{},
		Omitted: []VisibilityOmission{},
	}
	if !validGroupVisibilityScope(scope) {
		omitAllMessages(&result, messages, "invalid_scope")
		return result
	}
	memberID = strings.TrimSpace(memberID)
	if memberID == "" {
		omitAllMessages(&result, messages, "missing_member")
		return result
	}

	for _, message := range messages {
		reason, visible := groupMessageVisible(message, memberships, scope, memberID)
		if visible {
			result.Visible = append(result.Visible, message)
			continue
		}
		result.Omitted = append(result.Omitted, VisibilityOmission{
			MessageID: message.MessageID,
			Reason:    reason,
		})
	}
	return result
}

func validGroupVisibilityScope(scope agentcontext.ConversationScope) bool {
	return scope.TenantID > 0 &&
		strings.TrimSpace(scope.GroupCode) != "" &&
		scope.ChannelAccountID > 0 &&
		scope.IsGroup &&
		strings.TrimSpace(scope.GroupID) != ""
}

func groupMessageVisible(
	message agentcontext.ContextMessage,
	memberships []model.ConversationMembership,
	scope agentcontext.ConversationScope,
	memberID string,
) (string, bool) {
	switch message.Visibility {
	case agentcontext.VisibilityPublic:
		return "", true
	case agentcontext.VisibilityPrivate:
		if audienceContains(message.Audience, memberID) || audienceContains(message.Audience, scope.GroupID) {
			return "", true
		}
		return "audience_denied", false
	case agentcontext.VisibilityMember:
		if audienceContains(message.Audience, memberID) || audienceContains(message.Audience, scope.GroupID) {
			return "", true
		}
		if audienceDenies(message.Audience, memberID, scope.GroupID) {
			return "audience_denied", false
		}
		start, end, ok := messageVisibilityInterval(message)
		if !ok {
			return "invalid_visibility_interval", false
		}
		for _, membership := range memberships {
			if membershipCovers(membership, scope, memberID, start, end) {
				return "", true
			}
		}
		return "membership_unproven", false
	case agentcontext.VisibilityUnknown:
		return "visibility_unproven", false
	default:
		return "invalid_visibility", false
	}
}

func messageVisibilityInterval(message agentcontext.ContextMessage) (time.Time, time.Time, bool) {
	start := message.SentAt
	if message.VisibleFrom != nil {
		start = *message.VisibleFrom
	}
	end := message.SentAt
	if message.VisibleTo != nil {
		end = *message.VisibleTo
	}
	return start, end, !end.Before(start)
}

func membershipCovers(
	membership model.ConversationMembership,
	scope agentcontext.ConversationScope,
	memberID string,
	messageStart time.Time,
	messageEnd time.Time,
) bool {
	if membership.TenantID != scope.TenantID ||
		!strings.EqualFold(strings.TrimSpace(membership.GroupCode), strings.TrimSpace(scope.GroupCode)) ||
		membership.ChannelAccountID != scope.ChannelAccountID ||
		strings.TrimSpace(membership.GroupID) != strings.TrimSpace(scope.GroupID) ||
		strings.TrimSpace(membership.MemberID) != memberID ||
		strings.TrimSpace(membership.EvidenceSource) == "" ||
		strings.TrimSpace(membership.EvidenceRef) == "" {
		return false
	}
	if membership.JoinedAt != nil && membership.JoinedAt.After(messageStart) {
		return false
	}
	if membership.LeftAt == nil {
		return true
	}
	if messageEnd.After(messageStart) {
		return !membership.LeftAt.Before(messageEnd)
	}
	return membership.LeftAt.After(messageStart)
}

func audienceContains(audience []string, memberID string) bool {
	for _, candidate := range audience {
		if strings.TrimSpace(candidate) == memberID {
			return true
		}
	}
	return false
}

func omitAllMessages(result *VisibilityFilterResult, messages []agentcontext.ContextMessage, reason string) {
	for _, message := range messages {
		result.Omitted = append(result.Omitted, VisibilityOmission{
			MessageID: message.MessageID,
			Reason:    reason,
		})
	}
}

func audienceDenies(audience []string, memberID, groupID string) bool {
	restricted := false
	for _, candidate := range audience {
		principal := strings.TrimSpace(candidate)
		if principal == "" {
			continue
		}
		restricted = true
		if principal == memberID || principal == groupID {
			return false
		}
	}
	return restricted
}

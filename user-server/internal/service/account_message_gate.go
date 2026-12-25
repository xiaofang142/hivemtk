package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type AccountMessageModule string

const (
	AccountMessageReply   AccountMessageModule = "reply"
	AccountMessageLead    AccountMessageModule = "lead"
	AccountMessageProfile AccountMessageModule = "profile"
)

type AccountMessageScope struct {
	Namespace          string
	GroupCode          string
	AccountID          string
	CanonicalAccountID uint
	ConversationID     string
	SenderID           string
	IsGroup            bool
}

type AccountMessageDecision struct {
	Enabled   bool
	Threshold int
	AgentID   uint
	Account   *model.ChannelAccount
}

type AccountMessageGate struct {
	resolve func(context.Context, AccountMessageScope) (*model.ChannelAccount, error)
}

func NewAccountMessageGate() *AccountMessageGate {
	return &AccountMessageGate{resolve: resolveMessagePolicyAccount}
}

func (g *AccountMessageGate) Decide(ctx context.Context, scope AccountMessageScope, module AccountMessageModule) (AccountMessageDecision, error) {
	var out AccountMessageDecision
	tid, ok := tenant.FromContext(ctx)
	scope.Namespace = strings.ToLower(strings.TrimSpace(scope.Namespace))
	scope.GroupCode = strings.ToLower(strings.TrimSpace(scope.GroupCode))
	scope.AccountID = strings.TrimSpace(scope.AccountID)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || g == nil || g.resolve == nil ||
		(scope.Namespace != AccountNamespaceChannel && scope.Namespace != AccountNamespacePlatform) ||
		scope.GroupCode == "" || scope.AccountID == "" {
		return out, ErrChannelIdentityUnresolved
	}
	account, err := g.resolve(ctx, scope)
	if err != nil {
		return out, err
	}
	if account == nil || account.ID == 0 || account.TenantID != tid ||
		(scope.CanonicalAccountID != 0 && scope.CanonicalAccountID != account.ID) {
		return out, ErrChannelIdentityInvalid
	}
	return accountMessageDecision(account, scope, module)
}

func accountMessageDecision(account *model.ChannelAccount, scope AccountMessageScope, module AccountMessageModule) (AccountMessageDecision, error) {
	out := AccountMessageDecision{Account: account}
	switch module {
	case AccountMessageReply:
		out.Threshold = account.PrivateReplyMessageThreshold
		if scope.IsGroup {
			out.Threshold = account.GroupReplyMessageThreshold
		}
		if account.AutoReplyAgentID != nil {
			out.AgentID = *account.AutoReplyAgentID
		}
		out.Enabled = account.PrivateReplyEnabled
		if scope.IsGroup {
			out.Enabled = account.GroupReplyEnabled
		}
	case AccountMessageLead:
		out.Threshold = account.PrivateLeadMessageThreshold
		out.Enabled = account.PrivateLeadEnabled
		if scope.IsGroup {
			out.Threshold, out.Enabled = account.GroupLeadMessageThreshold, account.GroupLeadEnabled
		}
		if account.LeadMiningAgentID != nil {
			out.AgentID = *account.LeadMiningAgentID
		}
	case AccountMessageProfile:
		out.Threshold = account.PrivateProfileMessageThreshold
		out.Enabled = account.PrivateProfileEnabled
		if scope.IsGroup {
			out.Threshold, out.Enabled = account.GroupProfileMessageThreshold, account.GroupProfileEnabled
		}
		if account.CustomerProfileAgentID != nil {
			out.AgentID = *account.CustomerProfileAgentID
		}
	default:
		return out, fmt.Errorf("unknown account message module %q", module)
	}
	if out.Threshold < 1 {
		out.Threshold = 1
	}
	if out.Threshold > 10000 {
		return AccountMessageDecision{}, fmt.Errorf("invalid message threshold")
	}
	out.Enabled = out.Enabled && account.Status == 1 && out.AgentID > 0
	return out, nil
}

func resolveMessagePolicyAccount(ctx context.Context, scope AccountMessageScope) (*model.ChannelAccount, error) {
	tid, _ := tenant.FromContext(ctx)
	if scope.Namespace == AccountNamespacePlatform {
		return repository.NewPlatformChannelAccountRepository().Resolve(ctx, scope.GroupCode, scope.AccountID)
	}
	resolver := NewChannelAccountResolver()
	resolved, err := resolver.ResolveByAccountRef(ctx, scope.GroupCode, scope.AccountID)
	if err != nil {
		return nil, err
	}
	if resolved == nil || resolved.TenantID != tid {
		return nil, ErrChannelIdentityInvalid
	}
	account, err := repository.NewChannelAccountRepository().GetByID(ctx, tid, resolved.AccountID)
	if err != nil || account == nil {
		return nil, err
	}
	matches, err := resolver.AccountPlatformMatches(ctx, tid, account, scope.GroupCode)
	if err != nil {
		return nil, err
	}
	if !matches {
		return nil, ErrChannelIdentityInvalid
	}
	return account, nil
}

func messagePolicyScope(platform, accountID string, isGroup bool, extra map[string]any) AccountMessageScope {
	namespace, _ := extra["account_namespace"].(string)
	return AccountMessageScope{Namespace: namespace, GroupCode: platform, AccountID: accountID, IsGroup: isGroup}
}

type accountReplyContextKey struct{}

type accountReplyPolicy struct {
	scope    AccountMessageScope
	decision AccountMessageDecision
}

func (s *WebhookService) accountReplyContext(ctx context.Context, scope AccountMessageScope) (context.Context, error) {
	gate := s.messageGate
	if gate == nil {
		gate = NewAccountMessageGate()
	}
	scope.Namespace = strings.ToLower(strings.TrimSpace(scope.Namespace))
	scope.GroupCode = strings.ToLower(strings.TrimSpace(scope.GroupCode))
	scope.AccountID = strings.TrimSpace(scope.AccountID)
	decision, err := gate.Decide(ctx, scope, AccountMessageReply)
	if err != nil {
		return ctx, err
	}
	if !decision.Enabled {
		return ctx, fmt.Errorf("account reply policy is disabled")
	}
	scope.CanonicalAccountID = decision.Account.ID
	return context.WithValue(ctx, accountReplyContextKey{}, accountReplyPolicy{scope: scope, decision: decision}), nil
}

func (s *WebhookService) accountReplyContextForEntry(ctx context.Context, scope AccountMessageScope) (context.Context, error) {
	tenantID, tenantBound := tenant.FromContext(ctx)
	policy, policyPresent := ctx.Value(accountReplyContextKey{}).(accountReplyPolicy)
	if account := policy.decision.Account; tenantBound && !tenant.IsSystemScope(ctx) && policyPresent &&
		policy.decision.Enabled && account != nil && account.ID != 0 && account.TenantID == tenantID &&
		policy.scope.CanonicalAccountID == account.ID && account.AutoReplyAgentID != nil &&
		*account.AutoReplyAgentID == policy.decision.AgentID && policy.decision.AgentID != 0 &&
		accountReplyScopesMatch(scope, policy.scope) {
		return ctx, nil
	}
	return s.accountReplyContext(ctx, scope)
}

func accountReplyScopesMatch(left, right AccountMessageScope) bool {
	return strings.EqualFold(strings.TrimSpace(left.Namespace), strings.TrimSpace(right.Namespace)) &&
		normalizeServiceGroupCode(left.GroupCode) == normalizeServiceGroupCode(right.GroupCode) &&
		strings.TrimSpace(left.AccountID) == strings.TrimSpace(right.AccountID) &&
		left.IsGroup == right.IsGroup &&
		(left.CanonicalAccountID == 0 || right.CanonicalAccountID == 0 || left.CanonicalAccountID == right.CanonicalAccountID)
}

func webhookMessagePolicyScope(channel WebhookChannel, accountID string, p *ParsedPayload, hub *model.MessageHub) AccountMessageScope {
	var extra map[string]any
	if p != nil {
		extra = p.Extra
	}
	scope := messagePolicyScope(string(channel), accountID, false, extra)
	if hub != nil {
		scope.IsGroup = hub.IsGroup
		scope.ConversationID = hub.ConversationID
		scope.SenderID = hub.SenderID
		hubNamespace, _ := hub.Extra["account_namespace"].(string)
		if hubNamespace != "" {
			if scope.Namespace != "" && scope.Namespace != hubNamespace {
				scope.Namespace = ""
				return scope
			}
			scope.Namespace = hubNamespace
		}
		if (hub.GroupCode != "" && normalizeServiceGroupCode(hub.GroupCode) != normalizeServiceGroupCode(string(channel))) || (hub.AccountID != "" && hub.AccountID != accountID) {
			scope.Namespace = ""
		}
	}
	if scope.SenderID == "" && p != nil {
		scope.SenderID = p.Sender
	}
	if scope.ConversationID == "" && p != nil {
		scope.ConversationID = p.ChatID
	}
	return scope
}

func establishWebhookAccountNamespace(channel WebhookChannel, p *ParsedPayload, hub *model.MessageHub) bool {
	if p == nil || hub == nil {
		return false
	}
	namespace := defaultAccountNamespace(string(channel))
	for _, extra := range []map[string]any{p.Extra, hub.Extra} {
		if raw, present := extra["account_namespace"]; present && raw != namespace {
			return false
		}
	}
	if p.Extra == nil {
		p.Extra = map[string]any{}
	}
	if hub.Extra == nil {
		hub.Extra = model.JSONMap{}
	}
	p.Extra["account_namespace"], hub.Extra["account_namespace"] = namespace, namespace
	return true
}

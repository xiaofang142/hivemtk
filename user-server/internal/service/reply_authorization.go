package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrReplyAuthorizationDenied = errors.New("reply authorization denied")
	ErrReplyGrantInvalid        = errors.New("reply group grant invalid")
	ErrReplyGrantNotFound       = repository.ErrReplyGroupGrantNotFound
)

const replyAuthorizationClarificationText = "请补充具体问题和已尝试的步骤。"

type ReplyAuthorizationService interface {
	AuthorizeGroupScope(context.Context, AccountMessageScope, string, string) (*ReplyAuthorizationDecision, error)
	RecheckOutbound(context.Context, *model.MessageHub) error
	RecordOutboundDispatch(context.Context, *model.MessageHub, *model.MessageHub) error
	AuthorizeDispatchHandoff(context.Context, *model.MessageHub) error
	SettleOutboundDispatch(context.Context, uint, string) error
	ConfirmOutboundDispatch(context.Context, uint) error
	ValidateReplyOutput(context.Context, *model.MessageHub, string) error
	ListGroupGrants(context.Context, uint) ([]model.ReplyGroupGrant, error)
	SaveGroupGrant(context.Context, *model.ReplyGroupGrant) error
	RevokeGroupGrant(context.Context, uint, uint) error
}

type replyAuthorizationService struct {
	repo *repository.ReplyAuthorizationRepository
	gate *AccountMessageGate
}

type ReplyAuthorizationDecision struct {
	Enforced           bool
	Allowed            bool
	Reason             string
	TenantID           uint
	AccountID          uint
	GroupCode          string
	GroupID            string
	AgentID            uint
	PolicyVersion      uint
	GrantID            uint
	GrantVersion       uint
	ClarificationKey   string
	NeedsClarification bool
}

func NewReplyAuthorizationService(repo *repository.ReplyAuthorizationRepository) ReplyAuthorizationService {
	return &replyAuthorizationService{repo: repo, gate: NewAccountMessageGate()}
}

func NewReplyAuthorizationServiceDefault() ReplyAuthorizationService {
	return NewReplyAuthorizationService(repository.NewReplyAuthorizationRepository())
}

func (s *replyAuthorizationService) AuthorizeGroupScope(ctx context.Context, scope AccountMessageScope, groupID, content string) (*ReplyAuthorizationDecision, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || s == nil || s.repo == nil || s.gate == nil {
		return nil, repository.ErrReplyAuthorizationUnavailable
	}
	accountDecision, err := s.gate.Decide(ctx, scope, AccountMessageReply)
	if err != nil || !accountDecision.Enabled || accountDecision.Account == nil {
		if err != nil {
			return nil, err
		}
		return nil, ErrReplyAuthorizationDenied
	}
	policy, err := s.repo.CurrentPolicy(ctx, accountDecision.Account.ID)
	if err != nil {
		return nil, err
	}
	decision := &ReplyAuthorizationDecision{Allowed: true}
	if policy == nil {
		return decision, nil
	}
	decision = &ReplyAuthorizationDecision{
		Enforced: true, Allowed: false, TenantID: tenantID, AccountID: accountDecision.Account.ID,
		GroupCode: scope.GroupCode, GroupID: groupID, AgentID: accountDecision.AgentID, PolicyVersion: policy.Version,
	}
	if policy.TenantID != tenantID || policy.AccountID != accountDecision.Account.ID || normalizeServiceGroupCode(policy.GroupCode) != normalizeServiceGroupCode(scope.GroupCode) || policy.Module != "reply" || policy.AgentID != accountDecision.AgentID {
		decision.Reason = "reply_binding_changed"
		return decision, nil
	}
	if policy.Mode == "observe" {
		decision.Enforced = false
		decision.Allowed = true
		decision.Reason = "reply_observed"
		return decision, nil
	}
	if policy.Mode != "enforce" {
		decision.Reason = "reply_paused"
		return decision, nil
	}
	if !scope.IsGroup {
		decision.Allowed = true
		decision.Reason = "private_reply_authorized"
		return decision, nil
	}
	if strings.TrimSpace(groupID) == "" {
		decision.Reason = "group_identity_unknown"
		return decision, nil
	}
	grant, err := s.repo.FindActiveGrant(ctx, scope.GroupCode, accountDecision.Account.ID, groupID, accountDecision.AgentID)
	if err != nil {
		return nil, err
	}
	if grant == nil {
		decision.Reason = "group_not_authorized"
		return decision, nil
	}
	decision.GrantID, decision.GrantVersion = grant.ID, grant.Version
	allowed, reason, clarify, topic := evaluateReplyRequest(content, grant)
	decision.Allowed, decision.Reason, decision.NeedsClarification = allowed, reason, clarify
	if topic != "" {
		decision.ClarificationKey = clarificationKey(tenantID, accountDecision.Account.ID, scope, groupID, topic)
		pending, err := s.repo.ClarificationPending(ctx, decision.ClarificationKey)
		if err != nil {
			return nil, err
		}
		if pending && clarify && utf8RuneCount(strings.TrimSpace(content)) <= 5 {
			decision.Allowed = false
			decision.NeedsClarification = false
			decision.Reason = "clarification_already_sent"
		} else if pending {
			decision.Allowed = true
			decision.NeedsClarification = false
			decision.Reason = "clarification_response"
		}
	}
	return decision, nil
}

func evaluateReplyRequest(content string, grant *model.ReplyGroupGrant) (bool, string, bool, string) {
	message := strings.ToLower(strings.TrimSpace(content))
	if message == "" || grant == nil {
		return false, "no_actionable_request", false, ""
	}
	for _, exclusion := range grant.Exclusions {
		if expressionMatches(message, exclusion) {
			return false, "no_actionable_request", false, ""
		}
	}
	topic := ""
	for _, candidate := range grant.Topics {
		if expressionMatches(message, candidate) {
			topic = candidate
			break
		}
	}
	if topic == "" {
		return false, "no_actionable_request", false, ""
	}
	for _, expression := range grant.HelpExpressions {
		if expressionMatches(message, expression) {
			return true, "authorized_help_request", false, topic
		}
	}
	if strings.ContainsAny(message, "?？") {
		return true, "authorized_help_request", utf8RuneCount(message) <= 5, topic
	}
	return false, "no_actionable_request", false, topic
}

func clarificationKey(tenantID, accountID uint, scope AccountMessageScope, groupID, topic string) string {
	identity := fmt.Sprintf("%d:%d:%s:%s:%s:%s:%s", tenantID, accountID, scope.GroupCode, groupID, scope.ConversationID, scope.SenderID, strings.ToLower(strings.TrimSpace(topic)))
	digest := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(digest[:])
}

func expressionMatches(message, expression string) bool {
	expression = strings.ToLower(strings.TrimSpace(expression))
	return expression != "" && strings.Contains(message, expression)
}

func utf8RuneCount(value string) int { return len([]rune(value)) }

func (s *replyAuthorizationService) currentOutboundPolicy(ctx context.Context, row *model.MessageHub) (*model.AgentQualityPolicy, *model.ReplyGroupGrant, *model.ChannelAccount, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || s == nil || s.repo == nil || row == nil || row.TenantID != 0 && row.TenantID != tid || row.TenantID == 0 && row.Direction != "inbound" {
		return nil, nil, nil, repository.ErrReplyAuthorizationUnavailable
	}
	namespace := strings.TrimSpace(stringValue(row.Extra["account_namespace"]))
	if namespace == "" {
		namespace = AccountNamespaceChannel
	}
	decision, err := s.gate.Decide(ctx, AccountMessageScope{
		Namespace: namespace, GroupCode: row.GroupCode, AccountID: row.AccountID, IsGroup: row.IsGroup,
	}, AccountMessageReply)
	if err != nil {
		return nil, nil, nil, err
	}
	account := decision.Account
	if account == nil {
		return nil, nil, nil, ErrReplyAuthorizationDenied
	}
	policy, err := s.repo.CurrentPolicy(ctx, account.ID)
	if err != nil || policy == nil {
		return policy, nil, account, err
	}
	if policy.Mode == "observe" {
		return policy, nil, account, nil
	}
	if policy.Mode != "enforce" || !decision.Enabled || policy.TenantID != tid || policy.AccountID != account.ID || normalizeServiceGroupCode(policy.GroupCode) != normalizeServiceGroupCode(row.GroupCode) || policy.AgentID == 0 || account.Status != 1 || account.AutoReplyAgentID == nil || *account.AutoReplyAgentID != policy.AgentID {
		return policy, nil, account, ErrReplyAuthorizationDenied
	}
	if !row.IsGroup {
		return policy, nil, account, nil
	}
	grant, err := s.repo.FindActiveGrant(ctx, row.GroupCode, account.ID, row.GroupID, policy.AgentID)
	if err != nil || grant == nil {
		if err == nil {
			err = ErrReplyAuthorizationDenied
		}
		return policy, grant, account, err
	}
	return policy, grant, account, nil
}

func (s *replyAuthorizationService) RecheckOutbound(ctx context.Context, row *model.MessageHub) error {
	if row == nil {
		return nil
	}
	checked := replyMetadataBool(row.Extra, "reply_authorization_checked")
	policy, grant, account, err := s.currentOutboundPolicy(ctx, row)
	if err != nil {
		if checked || errors.Is(err, ErrReplyAuthorizationDenied) {
			return err
		}
		if accountID, parseErr := strconv.ParseUint(strings.TrimSpace(row.AccountID), 10, 64); parseErr == nil {
			legacyPolicy, policyErr := s.repo.CurrentPolicy(ctx, uint(accountID))
			if policyErr != nil {
				return policyErr
			}
			if legacyPolicy != nil && legacyPolicy.Mode != "observe" {
				return ErrReplyAuthorizationDenied
			}
		}
		return nil
	}
	if policy == nil || policy.Mode == "observe" {
		if checked {
			return ErrReplyAuthorizationDenied
		}
		return nil
	}
	if !checked || account == nil || replyMetadataUint(row.Extra, "reply_authorization_account_id") != account.ID ||
		replyMetadataUint(row.Extra, "reply_authorization_agent_id") != policy.AgentID || replyMetadataUint(row.Extra, "reply_authorization_policy_version") != policy.Version {
		return ErrReplyAuthorizationDenied
	}
	if row.IsGroup && (grant == nil || grant.ID != replyMetadataUint(row.Extra, "reply_authorization_grant_id") || grant.Version != replyMetadataUint(row.Extra, "reply_authorization_grant_version")) {
		return ErrReplyAuthorizationDenied
	}
	return nil
}

func (s *replyAuthorizationService) ValidateReplyOutput(ctx context.Context, row *model.MessageHub, content string) error {
	if err := s.RecheckOutbound(ctx, row); err != nil {
		return err
	}
	if row == nil || !row.IsGroup || !replyMetadataBool(row.Extra, "reply_authorization_checked") {
		return nil
	}
	if replyMetadataBool(row.Extra, "reply_authorization_clarification") && utf8RuneCount(content) > 60 {
		return ErrReplyAuthorizationDenied
	}
	if replyMetadataBool(row.Extra, "reply_authorization_clarification") {
		if strings.TrimSpace(content) != replyMetadataString(row.Extra, "reply_authorization_clarification_text") {
			return ErrReplyAuthorizationDenied
		}
		return nil
	}
	_, grant, _, err := s.currentOutboundPolicy(ctx, row)
	if err != nil || grant == nil {
		return ErrReplyAuthorizationDenied
	}
	message := strings.ToLower(content)
	for _, exclusion := range grant.Exclusions {
		if expressionMatches(message, exclusion) {
			return ErrReplyAuthorizationDenied
		}
	}
	for _, topic := range grant.Topics {
		if expressionMatches(message, topic) {
			return nil
		}
	}
	return ErrReplyAuthorizationDenied
}

func (s *replyAuthorizationService) RecordOutboundDispatch(ctx context.Context, source, outbound *model.MessageHub) error {
	if source == nil || outbound == nil || !outbound.IsAIReply || !replyMetadataBool(outbound.Extra, "reply_authorization_checked") {
		return nil
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || source.TenantID != 0 && source.TenantID != tid || outbound.TenantID != tid || outbound.ID == 0 || s == nil || s.repo == nil {
		return repository.ErrReplyAuthorizationUnavailable
	}
	if source.ID == 0 {
		stored, err := s.repo.FindInboundReplySource(ctx, outbound)
		if err != nil {
			return err
		}
		if stored == nil {
			return ErrReplyAuthorizationDenied
		}
		source = stored
	}
	if source.Direction != "inbound" || source.ID == 0 || source.GroupCode != outbound.GroupCode || source.AccountID != outbound.AccountID || source.ConversationID != outbound.ConversationID || source.GroupID != outbound.GroupID {
		return ErrReplyAuthorizationDenied
	}
	accountID := replyMetadataUint(outbound.Extra, "reply_authorization_account_id")
	agentID := replyMetadataUint(outbound.Extra, "reply_authorization_agent_id")
	policyVersion := replyMetadataUint(outbound.Extra, "reply_authorization_policy_version")
	if accountID == 0 || agentID == 0 || policyVersion == 0 || outbound.IsGroup && (replyMetadataUint(outbound.Extra, "reply_authorization_grant_id") == 0 || replyMetadataUint(outbound.Extra, "reply_authorization_grant_version") == 0) {
		return ErrReplyAuthorizationDenied
	}
	return s.repo.RecordReplyDispatch(ctx, outbound)
}

func (s *replyAuthorizationService) AuthorizeDispatchHandoff(ctx context.Context, row *model.MessageHub) error {
	if err := s.RecheckOutbound(ctx, row); err != nil {
		return err
	}
	if row == nil || !row.IsAIReply || !replyMetadataBool(row.Extra, "reply_authorization_checked") {
		return nil
	}
	return s.repo.AuthorizeDispatchHandoff(ctx, row, time.Now().UTC())
}

func (s *replyAuthorizationService) SettleOutboundDispatch(ctx context.Context, outboundHubID uint, status string) error {
	if s == nil || s.repo == nil {
		return repository.ErrReplyAuthorizationUnavailable
	}
	return s.repo.SettleDispatch(ctx, outboundHubID, status)
}

func (s *replyAuthorizationService) ConfirmOutboundDispatch(ctx context.Context, outboundHubID uint) error {
	if s == nil || s.repo == nil {
		return repository.ErrReplyAuthorizationUnavailable
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return repository.ErrReplyAuthorizationUnavailable
	}
	return s.repo.ConfirmDispatch(ctx, outboundHubID, tid, time.Now().UTC())
}

func (s *replyAuthorizationService) ListGroupGrants(ctx context.Context, accountID uint) ([]model.ReplyGroupGrant, error) {
	if accountID == 0 || s == nil || s.repo == nil {
		return nil, ErrReplyGrantInvalid
	}
	if _, err := s.accountForGrant(ctx, accountID, 0, ""); err != nil {
		return nil, err
	}
	return s.repo.ListGroupGrants(ctx, accountID)
}

func (s *replyAuthorizationService) SaveGroupGrant(ctx context.Context, grant *model.ReplyGroupGrant) error {
	if grant == nil || grant.ID != 0 || grant.AccountID == 0 || grant.AgentID == 0 || strings.TrimSpace(grant.GroupCode) == "" || strings.TrimSpace(grant.GroupID) == "" || len(grant.Topics) == 0 || len(grant.HelpExpressions) == 0 || s == nil || s.repo == nil {
		return ErrReplyGrantInvalid
	}
	if _, err := s.accountForGrant(ctx, grant.AccountID, grant.AgentID, grant.GroupCode); err != nil {
		return err
	}
	return s.repo.SaveGroupGrant(ctx, grant)
}

func (s *replyAuthorizationService) RevokeGroupGrant(ctx context.Context, accountID, grantID uint) error {
	if accountID == 0 || grantID == 0 || s == nil || s.repo == nil {
		return ErrReplyGrantInvalid
	}
	if _, err := s.accountForGrant(ctx, accountID, 0, ""); err != nil {
		return err
	}
	return s.repo.RevokeGroupGrant(ctx, accountID, grantID)
}

func (s *replyAuthorizationService) accountForGrant(ctx context.Context, accountID, agentID uint, platform string) (*model.ChannelAccount, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return nil, repository.ErrReplyAuthorizationUnavailable
	}
	account, err := repository.NewChannelAccountRepository().GetByID(ctx, tid, accountID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.Status != 1 || !account.GroupReplyEnabled || account.AutoReplyAgentID == nil || agentID != 0 && *account.AutoReplyAgentID != agentID {
		return nil, ErrReplyGrantInvalid
	}
	matches, err := NewChannelAccountResolver().AccountPlatformMatches(ctx, tid, account, platform)
	if err != nil {
		return nil, err
	}
	if !matches {
		return nil, ErrReplyGrantInvalid
	}
	return account, nil
}

func applyReplyAuthorizationMetadata(row *model.MessageHub, decision *ReplyAuthorizationDecision) {
	if row == nil || decision == nil || !decision.Enforced || !decision.Allowed {
		return
	}
	writeReplyAuthorizationMetadata(row.Extra, decision)
}

func writeReplyAuthorizationMetadata(extra model.JSONMap, decision *ReplyAuthorizationDecision) {
	if extra == nil || decision == nil || !decision.Enforced || !decision.Allowed {
		return
	}
	extra["reply_authorization_checked"] = true
	extra["reply_authorization_account_id"] = decision.AccountID
	extra["reply_authorization_agent_id"] = decision.AgentID
	extra["reply_authorization_policy_version"] = decision.PolicyVersion
	if decision.GrantID != 0 {
		extra["reply_authorization_grant_id"] = decision.GrantID
	}
	if decision.GrantVersion != 0 {
		extra["reply_authorization_grant_version"] = decision.GrantVersion
	}
	if decision.NeedsClarification {
		extra["reply_authorization_clarification"] = true
		extra["reply_authorization_clarification_text"] = replyAuthorizationClarificationText
	}
	if decision.ClarificationKey != "" {
		extra["reply_authorization_clarification_key"] = decision.ClarificationKey
	}
}

func replyMetadataUint(extra model.JSONMap, key string) uint {
	if extra == nil {
		return 0
	}
	switch value := extra[key].(type) {
	case uint:
		return value
	case uint64:
		return uint(value)
	case int:
		if value > 0 {
			return uint(value)
		}
	case float64:
		if value > 0 {
			return uint(value)
		}
	case string:
		var parsed uint
		if _, err := fmt.Sscan(value, &parsed); err == nil {
			return parsed
		}
	}
	return 0
}

func replyMetadataString(extra model.JSONMap, key string) string {
	value, _ := extra[key].(string)
	return value
}

func replyMetadataBool(extra model.JSONMap, key string) bool {
	value, ok := extra[key].(bool)
	return ok && value
}

func stringValue(value any) string { result, _ := value.(string); return result }

package service

import (
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
)

func defaultAgentQualityPolicy(account *model.ChannelAccount, platform, module string) (model.AgentQualityPolicy, error) {
	decision, err := accountMessageDecision(account, AccountMessageScope{}, AccountMessageModule(module))
	if err != nil {
		return model.AgentQualityPolicy{}, ErrAgentQualityInvalid
	}
	policy := model.AgentQualityPolicy{TenantID: account.TenantID, GroupCode: platform, AccountID: account.ID, Module: module, AgentID: decision.AgentID, Mode: "observe", MinScore: 50, ValiditySeconds: 86400}
	switch AccountMessageModule(module) {
	case AccountMessageLead:
		policy.BatchWindowSeconds = 180
	case AccountMessageProfile:
		policy.BatchWindowSeconds = 30
	}
	return policy, nil
}

func buildAgentQualityReceipts(hub *model.MessageHub, account *model.ChannelAccount, policies []model.AgentQualityPolicy, history bool) []model.AgentQualityReceipt {
	receipts := make([]model.AgentQualityReceipt, 0, 3)
	for _, module := range []string{"reply", "lead", "profile"} {
		policy := model.AgentQualityPolicy{TenantID: hub.TenantID, GroupCode: hub.GroupCode, Module: module, Mode: "observe"}
		if account != nil {
			if defaults, err := defaultAgentQualityPolicy(account, hub.GroupCode, module); err == nil {
				policy = defaults
			}
			for _, current := range policies {
				if current.Module == module {
					policy = current
					break
				}
			}
		}
		receipts = append(receipts, agentQualityReceipt(hub, account, policy, history))
	}
	return receipts
}

func agentQualityReceipt(hub *model.MessageHub, account *model.ChannelAccount, policy model.AgentQualityPolicy, history bool) model.AgentQualityReceipt {
	receipt := model.AgentQualityReceipt{Module: policy.Module, TenantID: policy.TenantID, PolicyVersion: policy.Version, Mode: policy.Mode,
		ResultCode: "pending", EffectStatus: "none", Eligibility: "excluded", Reason: "not_eligible", InitialPartition: "fresh", Partition: "fresh"}
	if hub == nil {
		return receipt
	}
	receipt.HubID, receipt.GroupCode, receipt.IsGroup, receipt.ReceivedAt = hub.ID, hub.GroupCode, hub.IsGroup, hub.CreatedAt
	receipt.AccountID, receipt.AgentID = policy.AccountID, policy.AgentID
	if history {
		receipt.Reason, receipt.Partition, receipt.InitialPartition = "backfill", "history", "history"
		return receipt
	}
	if hub.CreatedAt.IsZero() || hub.ID == 0 || hub.TenantID != policy.TenantID || hub.GroupCode != policy.GroupCode || account == nil || account.ID == 0 || account.ID != policy.AccountID || account.TenantID != policy.TenantID {
		receipt.Eligibility, receipt.Reason = "unknown", "identity_or_policy_unverified"
		receipt.Partition, receipt.InitialPartition = "review", "review"
		return receipt
	}
	if policy.Mode != "observe" && policy.Mode != "enforce" && policy.Mode != "paused" {
		receipt.Eligibility = "unknown"
		receipt.Reason, receipt.Partition, receipt.InitialPartition = "policy_unavailable", "review", "review"
		return receipt
	}
	if policy.CutoverAt != nil && (hub.CreatedAt.Before(*policy.CutoverAt) || hub.ID <= policy.MaxHubID) {
		receipt.Partition, receipt.InitialPartition = "history", "history"
	} else if policy.Mode == "paused" {
		receipt.Partition, receipt.InitialPartition = "review", "review"
	}
	scope := AccountMessageScope{IsGroup: hub.IsGroup}
	decision, err := accountMessageDecision(account, scope, AccountMessageModule(policy.Module))
	if err != nil || !decision.Enabled || decision.AgentID != policy.AgentID {
		receipt.Reason = "account_policy_disabled_or_changed"
		return receipt
	}
	if hub.Direction != "inbound" || hub.IsAIReply {
		receipt.Reason = "message_ineligible"
		return receipt
	}
	if policy.Module == "reply" && hub.Extra[syntheticContentExtraKey] == true {
		receipt.Reason = "synthetic_content"
		return receipt
	}
	if policy.Module == "lead" {
		if hub.Extra == nil || hub.Extra["analysis_eligible"] != true || hub.Extra["analysis_account_id"] != strconv.FormatUint(uint64(policy.AccountID), 10) {
			receipt.Reason = "trusted_lead_marker_missing"
			return receipt
		}
	}
	if policy.Module == "profile" && !customerProfileMessageEligible(hub) {
		receipt.Reason = "profile_message_ineligible"
		return receipt
	}
	receipt.Eligibility, receipt.Reason = "eligible", "qualified"
	if receipt.Partition == "history" {
		return receipt
	}
	if policy.Mode == "paused" {
		receipt.Reason = "paused"
	} else if strings.TrimSpace(hub.SenderID) == "" || strings.TrimSpace(hub.ConversationID) == "" || (hub.IsGroup && strings.TrimSpace(hub.GroupID) == "") {
		receipt.Partition, receipt.InitialPartition, receipt.Reason = "review", "review", "subject_unresolved"
	}
	return receipt
}

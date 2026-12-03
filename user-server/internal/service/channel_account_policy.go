package service

import "hivemtk-user/internal/dto"

func validateAccountMessageThresholds(groupReply, groupLead, privateReply, privateLead *int) error {
	for _, value := range []*int{groupReply, groupLead, privateReply, privateLead} {
		if value != nil && (*value < 1 || *value > 10000) {
			return ErrChannelAccountInvalid
		}
	}
	return nil
}

func accountMessagePolicyUpdates(in *dto.ChannelAccountSave) map[string]any {
	updates := make(map[string]any, 8)
	for key, value := range map[string]*bool{
		"group_reply_enabled":   in.GroupReplyEnabled,
		"group_lead_enabled":    in.GroupLeadEnabled,
		"private_reply_enabled": in.PrivateReplyEnabled,
		"private_lead_enabled":  in.PrivateLeadEnabled,
	} {
		if value != nil {
			updates[key] = *value
		}
	}
	if in.GroupLeadMessageThreshold != nil {
		updates["group_lead_message_threshold"] = *in.GroupLeadMessageThreshold
	}
	if in.GroupReplyMessageThreshold != nil {
		updates["group_reply_message_threshold"] = *in.GroupReplyMessageThreshold
	}
	if in.PrivateLeadMessageThreshold != nil {
		updates["private_lead_message_threshold"] = *in.PrivateLeadMessageThreshold
	}
	if in.PrivateReplyMessageThreshold != nil {
		updates["private_reply_message_threshold"] = *in.PrivateReplyMessageThreshold
	}
	return updates
}

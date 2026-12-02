package service

import "hivemtk-user/internal/dto"

func validateAccountMessageThresholds(group, private *int) error {
	for _, value := range []*int{group, private} {
		if value != nil && (*value < 1 || *value > 10000) {
			return ErrChannelAccountInvalid
		}
	}
	return nil
}

func accountMessagePolicyUpdates(in *dto.ChannelAccountSave) map[string]any {
	updates := make(map[string]any, 6)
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
	if in.PrivateLeadMessageThreshold != nil {
		updates["private_lead_message_threshold"] = *in.PrivateLeadMessageThreshold
	}
	return updates
}

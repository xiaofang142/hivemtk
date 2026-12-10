package service

import "hivemtk-user/internal/dto"

func validateAccountMessageThresholds(groupReply, groupLead, privateReply, privateLead, groupProfile, privateProfile *int) error {
	for _, value := range []*int{groupReply, groupLead, privateReply, privateLead, groupProfile, privateProfile} {
		if value != nil && (*value < 1 || *value > 10000) {
			return ErrChannelAccountInvalid
		}
	}
	return nil
}

func accountMessagePolicyUpdates(in *dto.ChannelAccountSave) map[string]any {
	updates := make(map[string]any, 12)
	for key, value := range map[string]*bool{
		"group_reply_enabled":     in.GroupReplyEnabled,
		"group_lead_enabled":      in.GroupLeadEnabled,
		"private_reply_enabled":   in.PrivateReplyEnabled,
		"private_lead_enabled":    in.PrivateLeadEnabled,
		"group_profile_enabled":   in.GroupProfileEnabled,
		"private_profile_enabled": in.PrivateProfileEnabled,
	} {
		if value != nil {
			updates[key] = *value
		}
	}
	for key, value := range map[string]*int{
		"group_lead_message_threshold":      in.GroupLeadMessageThreshold,
		"group_reply_message_threshold":     in.GroupReplyMessageThreshold,
		"private_lead_message_threshold":    in.PrivateLeadMessageThreshold,
		"private_reply_message_threshold":   in.PrivateReplyMessageThreshold,
		"group_profile_message_threshold":   in.GroupProfileMessageThreshold,
		"private_profile_message_threshold": in.PrivateProfileMessageThreshold,
	} {
		if value != nil {
			updates[key] = *value
		}
	}
	return updates
}

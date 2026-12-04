package service

import "hivemtk-user/internal/model"

func leadChannelWiringAllowsMining(hub *model.MessageHub, senderType string, duplicate bool) bool { //nolint:unused
	if hub == nil || duplicate || hub.Direction != "inbound" || hub.IsAIReply {
		return false
	}
	switch senderType {
	case "", "customer", "user", "other":
		return true
	default:
		return false
	}
}

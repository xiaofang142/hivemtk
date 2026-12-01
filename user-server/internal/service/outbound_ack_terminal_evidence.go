package service

import "hivemtk-user/internal/model"

func outboundAckTerminalEvidence(rows []model.MessageHub) map[string]string {
	statuses := make(map[string]string, len(rows))
	for _, row := range rows {
		status, exists := statuses[row.MsgID]
		if !exists {
			statuses[row.MsgID] = row.Status
		} else if status != row.Status {
			statuses[row.MsgID] = ""
		}
	}
	for id, status := range statuses {
		if !model.IsBridgeAckTerminalStatus(status) {
			delete(statuses, id)
		}
	}
	return statuses
}

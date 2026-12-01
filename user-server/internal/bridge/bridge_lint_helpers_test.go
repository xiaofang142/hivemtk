package bridge

import (
	gw "hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/model"
)

func historyItemToEvent(m *gw.IngestMessage, it *HistoryItem) *model.MessageEvent {
	return gw.HistoryToEvent(m, it)
}

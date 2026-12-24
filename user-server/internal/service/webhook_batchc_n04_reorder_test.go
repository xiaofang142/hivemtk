package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func waSingleBody(id, ts string) []byte {
	return waBatchBody(`{"from":"+8613900000002","id":"`+id+`","timestamp":"`+ts+`","type":"text","text":{"body":"乱序-`+id+`"}}`,
		`{"profile":{"name":"Bob"},"wa_id":"+8613900000002"}`)
}

func TestDispatchWhatsApp_OutOfOrderArrivalsAreNotHeld(t *testing.T) {
	db := testutil.NewTestDB(t,
		&model.WhatsAppCloudAccount{}, &model.MessageHub{}, &model.InboxConversation{}, &model.WebhookEvent{}, &model.IntegrationAccount{},
	)
	svc := NewWebhookService()
	defer svc.Stop(context.Background())

	arrival := []struct {
		id string
		ts string
	}{
		{"wamid.N04C", "1700000300"},
		{"wamid.N04B", "1700000200"},
		{"wamid.N04A", "1700000100"},
	}
	for _, m := range arrival {
		hub, err := svc.dispatchWhatsApp(context.Background(), "1", &ParsedPayload{EventID: "evt-n04-" + m.id}, waSingleBody(m.id, m.ts))
		if err != nil {
			t.Fatalf("dispatch %s: %v", m.id, err)
		}
		if hub == nil {
			t.Errorf("%s 被滞留（返回 nil 即「交给 FlushHandler 稍后投递」）——缓冲的 delayed 分支被激活，删除它的等价性前提失效", m.id)
			continue
		}
		if hub.MsgID != m.id {
			t.Errorf("%s 返回值应就是本条：got %s", m.id, hub.MsgID)
		}
	}

	var hubs []model.MessageHub
	if err := db.Where("group_code = ? AND direction = ? AND sender_id = ?", "whatsapp", "inbound", "+8613900000002").
		Order("id ASC").Find(&hubs).Error; err != nil {
		t.Fatalf("query hubs: %v", err)
	}
	if len(hubs) != len(arrival) {
		t.Fatalf("三条乱序消息应全部入库，实际 %d 条", len(hubs))
	}
	for i, h := range hubs {
		if h.MsgID != arrival[i].id {
			t.Errorf("hub[%d] 应按到达顺序落库（乱序重排并未生效）：want %s got %s", i, arrival[i].id, h.MsgID)
		}
	}
}

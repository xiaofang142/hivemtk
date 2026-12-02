package qq

import (
	"context"
	"encoding/json"
	"testing"
)

func TestIngress_AssignsCustomerOnlyToOfficialMessageEvents(t *testing.T) {
	for _, eventType := range []string{EventGroupAtMessage, EventGroupMessage, EventC2CMessage, "GROUP_ADD_ROBOT", "GROUP_DEL_ROBOT"} {
		t.Run(eventType, func(t *testing.T) {
			event := &Event{T: eventType, D: json.RawMessage(`{"id":"sender-test","group_openid":"group-1","user_openid":"user-1","author":{"member_openid":"user-1"},"sender_type":"self","content":"test"}`)}
			handler := &fakeIngressHandler{}
			if err := event.Ingress(context.Background(), handler, "1"); err != nil {
				t.Fatal(err)
			}
			if handler.event == nil {
				t.Fatal("official event was not forwarded")
			}
			want := "system"
			switch eventType {
			case EventGroupAtMessage, EventGroupMessage, EventC2CMessage:
				want = "customer"
			}
			if handler.event.SenderType != want {
				t.Fatalf("sender type = %q, want %q", handler.event.SenderType, want)
			}
		})
	}
}

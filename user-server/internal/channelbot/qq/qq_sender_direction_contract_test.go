package qq

import (
	"context"
	"testing"
)

func TestQQIngressSenderDirectionContract(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"group at", `{"op":0,"t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"m1","group_openid":"g1","author":{"member_openid":"u1"},"content":"hi"}}`, "customer"},
		{"group", `{"op":0,"t":"GROUP_MESSAGE_CREATE","d":{"id":"m2","group_openid":"g1","author":{"member_openid":"u1"},"content":"hi"}}`, "customer"},
		{"direct", `{"op":0,"t":"C2C_MESSAGE_CREATE","d":{"id":"m3","user_openid":"u1","content":"hi"}}`, "customer"},
		{"bot invited", `{"id":"e1","op":0,"t":"GROUP_ADD_ROBOT","d":{"group_openid":"g1","op_member_openid":"u1"}}`, "system"},
		{"bot removed", `{"id":"e2","op":0,"t":"GROUP_DEL_ROBOT","d":{"group_openid":"g1","op_member_openid":"u1"}}`, "system"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event, err := ParseEvent([]byte(tt.raw))
			if err != nil {
				t.Fatal(err)
			}
			handler := &fakeIngressHandler{}
			if err := event.Ingress(context.Background(), handler, "9"); err != nil {
				t.Fatal(err)
			}
			if handler.event == nil {
				t.Fatal("missing ingress event")
			}
			if handler.event.SenderType != tt.want || handler.event.Extra["sender_type"] != tt.want {
				t.Fatalf("sender direction: field=%q extra=%v want=%q", handler.event.SenderType, handler.event.Extra["sender_type"], tt.want)
			}
		})
	}
}

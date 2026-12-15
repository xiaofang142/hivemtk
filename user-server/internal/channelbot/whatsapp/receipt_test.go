package whatsapp

import (
	"context"
	"testing"
)

func TestWhatsAppProviderReceipt(t *testing.T) {
	for _, response := range []struct {
		name string
		body string
		want string
	}{
		{"absent", `{}`, ""},
		{"empty", `{"messages":[]}`, ""},
		{"missing-id", `{"messages":[{}]}`, ""},
		{"blank", `{"messages":[{"id":" \t "}]}`, ""},
		{"malformed", `{"messages":[{"id":"wamid.1"}]`, ""},
		{"invalid-type", `{"messages":[{"id":12}]}`, ""},
		{"valid", `{"messages":[{"id":"wamid.1"}]}`, "wamid.1"},
	} {
		t.Run(response.name, func(t *testing.T) {
			text, _ := newFakeClient(response.body, 200)
			id, err := text.SendText(context.Background(), "15550001001", "test")
			if id != response.want || (err == nil) != (response.want != "") {
				t.Errorf("text receipt=%q error=%v", id, err)
			}
			template, _ := newFakeClient(response.body, 201)
			id, err = template.SendTemplate(context.Background(), "15550001001", "test", "zh_CN", nil)
			if id != response.want || (err == nil) != (response.want != "") {
				t.Errorf("template receipt=%q error=%v", id, err)
			}
		})
	}
}

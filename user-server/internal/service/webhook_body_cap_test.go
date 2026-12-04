package service

import (
	"bytes"
	"testing"
)

func TestReadAll_WebhookBodyCap(t *testing.T) {
	big := bytes.Repeat([]byte("A"), int(MaxWebhookBody)+1024)
	got, err := ReadAll(bytes.NewReader(big))
	if err != nil {
		t.Fatalf("ReadAll: %v", err)
	}
	if int64(len(got)) != MaxWebhookBody {
		t.Fatalf("应截断到 %d，got %d", MaxWebhookBody, len(got))
	}
	payload := []byte(`{"event":"msg"}`)
	got, err = ReadAll(bytes.NewReader(payload))
	if err != nil || string(got) != string(payload) {
		t.Fatalf("正常 payload 应读全: %q err=%v", got, err)
	}
}

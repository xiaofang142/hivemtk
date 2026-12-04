package service

import (
	"context"
	"testing"
)

func TestWechatService_GetFirstActiveAccount_NilDB(t *testing.T) {
	svc := NewWechatService()
	acc, err := svc.GetFirstActiveAccount(context.Background())
	if err == nil {
		t.Fatalf("expected error when db is nil, got acc=%+v", acc)
	}
}

func TestWechatService_SendCustomMessage_NilDB(t *testing.T) {
	svc := NewWechatService()
	_, err := svc.SendCustomMessage(context.Background(), 0, "openid", "text", "hello")
	if err == nil {
		t.Fatalf("expected error when db is nil, got nil")
	}
}

func TestWechatService_GetAccount_NilDB(t *testing.T) {
	svc := NewWechatService()
	_, err := svc.GetAccount(context.Background(), 1)
	if err == nil {
		t.Fatalf("expected error when db is nil, got nil")
	}
}

func TestWechatService_ListAccounts_NilDB(t *testing.T) {
	svc := NewWechatService()
	accs, err := svc.ListAccounts(context.Background())
	if err == nil {
		t.Fatalf("expected error when db is nil, got accs=%+v", accs)
	}
}

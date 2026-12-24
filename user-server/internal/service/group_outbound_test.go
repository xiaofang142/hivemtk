package service

import (
	"reflect"
	"testing"
)

func TestBridgeOutboxGroupsQueryDriven(t *testing.T) {
	previous := BridgeOutboxGroups()
	t.Cleanup(func() { SetBridgeOutboxGroups(previous) })
	SetBridgeOutboxGroups([]string{"sagex"})
	if !groupBridgeOutboxCapable("sagex") {
		t.Fatal("injected group must be bridge outbox capable")
	}
	if groupBridgeOutboxCapable("telegram") {
		t.Fatal("unknown group must not be bridge outbox capable")
	}
	if got := BridgeOutboxGroups(); !reflect.DeepEqual(got, []string{"sagex"}) {
		t.Fatalf("bridge outbox groups=%v", got)
	}
	SetBridgeOutboxGroups(nil)
	if got := BridgeOutboxGroups(); !reflect.DeepEqual(got, []string{"sagex"}) {
		t.Fatalf("empty group injection must keep previous set, got=%v", got)
	}
}

func TestOutboundSenderResolvesGroupCode(t *testing.T) {
	SetBridgeOutboxGroups([]string{"sagex"})
	svc := &WebhookService{}
	sender, ok := svc.outboundSenderFor(WebhookChannel("telegram"))
	if !ok || sender.Channel() != ChannelTelegram {
		t.Fatalf("legacy telegram sender=%T ok=%v", sender, ok)
	}
	sender, ok = svc.outboundSenderFor(WebhookChannel("sagex"))
	if !ok {
		t.Fatal("sagex group sender unavailable")
	}
	if _, matches := sender.(*bridgeOutboxSender); !matches {
		t.Fatalf("sagex group sender=%T", sender)
	}
	if _, ok := svc.outboundSenderFor(WebhookChannel("unknown_group")); ok {
		t.Fatal("unknown group must not resolve sender")
	}
}

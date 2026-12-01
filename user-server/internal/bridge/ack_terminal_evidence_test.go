package bridge

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/service"
)

func TestAckTerminalEvidence(t *testing.T) {
	for _, status := range []string{"delivered", "failed", "unknown"} {
		t.Run(status, func(t *testing.T) {
			db := setupBridgeTestDB(t, &model.MessageHub{})
			hub := &model.MessageHub{Platform: "personalwx", AccountID: "ack-proof", ConversationID: "conv", MsgID: "msg", Direction: "outbound", MsgType: "text", Content: "proof", Status: status}
			if err := db.Create(hub).Error; err != nil {
				t.Fatal(err)
			}
			result, err := service.NewInboxIngressService().AckOutboundDeliveredDetailed(context.Background(), hub.Platform, hub.AccountID, []string{hub.MsgID}, hub.ConversationID, status, nil)
			if err != nil {
				t.Fatal(err)
			}
			assertAckTerminalEvidence(t, result, "duplicate", status)
		})
	}
}

func TestAckStaleClaimHasNoTerminalEvidence(t *testing.T) {
	db := setupBridgeTestDB(t, &model.MessageHub{})
	claimed := time.Now().UTC().Truncate(time.Microsecond)
	hub := &model.MessageHub{Platform: "personalwx", AccountID: "stale-proof", ConversationID: "conv", MsgID: "msg", Direction: "outbound", MsgType: "text", Content: "proof", Status: "inflight", ClaimedAt: &claimed}
	if err := db.Create(hub).Error; err != nil {
		t.Fatal(err)
	}
	result, err := service.NewInboxIngressService().AckOutboundDeliveredDetailedFenced(context.Background(), hub.Platform, hub.AccountID, []string{hub.MsgID}, hub.ConversationID, "delivered", nil, service.AckOutboundClaimFence{hub.MsgID: claimed.Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	assertAckTerminalEvidence(t, result, "duplicate", "")
	var current model.MessageHub
	if err := db.First(&current, hub.ID).Error; err != nil {
		t.Fatal(err)
	}
	if current.Status != "inflight" {
		t.Fatalf("stale claim changed status to %q", current.Status)
	}
}

func TestAckAcceptedClaimReturnsTerminalEvidence(t *testing.T) {
	for _, status := range []string{"delivered", "failed", "unknown"} {
		t.Run(status, func(t *testing.T) {
			db := setupBridgeTestDB(t, &model.MessageHub{})
			claimed := time.Now().UTC().Truncate(time.Microsecond)
			hub := &model.MessageHub{Platform: "personalwx", AccountID: "accepted-proof", ConversationID: "conv", MsgID: "msg", Direction: "outbound", MsgType: "text", Content: "proof", Status: "inflight", ClaimedAt: &claimed}
			if err := db.Create(hub).Error; err != nil {
				t.Fatal(err)
			}
			result, err := service.NewInboxIngressService().AckOutboundDeliveredDetailedFenced(context.Background(), hub.Platform, hub.AccountID, []string{hub.MsgID}, hub.ConversationID, status, nil, service.AckOutboundClaimFence{hub.MsgID: claimed})
			if err != nil {
				t.Fatal(err)
			}
			wantStatus := status
			if status == "delivered" {
				wantStatus = "acked"
			}
			assertAckTerminalEvidence(t, result, wantStatus, status)
		})
	}
}

func TestAckMixedConversationsHaveNoTerminalEvidence(t *testing.T) {
	db := setupBridgeTestDB(t, &model.MessageHub{})
	for _, status := range []string{"delivered", "unknown"} {
		hub := &model.MessageHub{Platform: "personalwx", AccountID: "mixed-proof", ConversationID: status, MsgID: "msg", Direction: "outbound", MsgType: "text", Content: "proof", Status: status}
		if err := db.Create(hub).Error; err != nil {
			t.Fatal(err)
		}
	}
	result, err := service.NewInboxIngressService().AckOutboundDeliveredDetailed(context.Background(), "personalwx", "mixed-proof", []string{"msg"}, "", "delivered", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertAckTerminalEvidence(t, result, "duplicate", "")
}

func assertAckTerminalEvidence(t *testing.T, result *service.AckOutboundResult, status, terminal string) {
	t.Helper()
	if result == nil || len(result.Items) != 1 {
		t.Fatalf("unexpected ACK result: %+v", result)
	}
	raw, err := json.Marshal(result.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	var item map[string]string
	if err := json.Unmarshal(raw, &item); err != nil {
		t.Fatal(err)
	}
	if item["status"] != status || item["terminal_status"] != terminal {
		t.Fatalf("ACK = %s; want status=%s terminal_status=%s", raw, status, terminal)
	}
}

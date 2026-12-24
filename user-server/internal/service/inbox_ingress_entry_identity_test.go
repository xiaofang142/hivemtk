package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestIngressEntryDoesNotAcceptOtherAccountAsDuplicate(t *testing.T) {
	for _, path := range []string{"direct", "batch", "batch_base", "batch_hash", "history", "history_content"} {
		t.Run(path, func(t *testing.T) {
			svc, db, _ := companionPersistenceService(t, "direct")
			existing := &model.MessageHub{
				GroupCode: "custom", AccountID: "original", ConversationID: "identity-conv",
				MsgID: "mh:deadbeef", Direction: "inbound", MsgType: "text",
				Content: "shared text", SentAt: time.Now(), Status: "delivered",
				Extra: model.JSONMap{"sender_type": "unknown"},
			}
			if path == "history_content" {
				existing.Direction = "outbound"
			}
			if err := db.Create(existing).Error; err != nil {
				t.Fatal(err)
			}
			event := companionPersistenceEvent(existing.MsgID, "different", 0)
			event.SenderType = "system"
			event.Content = existing.Content
			switch path {
			case "batch_base":
				event.EventID += "#1"
			case "batch_hash":
				event.EventID = "another-id"
				event.Extra["content_hash"] = existing.MsgID
			case "history_content":
				event.EventID = "another-history-id"
			}
			ctx := context.Background()
			ingest := func() (*InboxIngressResult, error) {
				switch path {
				case "direct":
					return svc.HandleIngressMessage(ctx, event)
				case "batch", "batch_base", "batch_hash":
					if err := svc.NormalizeEvent(ctx, event); err != nil {
						return nil, err
					}
					return svc.handleIngressSingleForBatch(ctx, event)
				default:
					return nil, svc.PersistBridgeHistory(ctx, event, "inbound")
				}
			}
			result, err := ingest()
			if err != nil || result != nil && (!result.Accepted || result.Duplicate) {
				t.Fatalf("different account event must be accepted independently: result=%+v error=%v", result, err)
			}
			var count int64
			if err := db.Model(&model.MessageHub{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if count != 2 {
				t.Fatalf("persisted rows = %d, want two independent account events", count)
			}
			var incoming model.MessageHub
			if err := db.Where("group_code = ? AND account_id = ? AND conversation_id = ? AND msg_id = ?",
				event.GroupCode, "different", event.ConversationID, event.EventID).First(&incoming).Error; err != nil {
				t.Fatalf("different account event missing from its own scope: %v", err)
			}
			if incoming.Content != event.Content || incoming.Direction != "inbound" || incoming.ID == existing.ID {
				t.Fatalf("different account event identity mismatch: %+v", incoming)
			}
			result, err = ingest()
			if err != nil || result != nil && (!result.Accepted || !result.Duplicate) {
				t.Fatalf("same account replay must be duplicate: result=%+v error=%v", result, err)
			}
			if err := db.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 2 {
				t.Fatalf("same account replay changed row count: rows=%d error=%v", count, err)
			}
			var stored model.MessageHub
			if err := db.First(&stored, existing.ID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.AccountID != existing.AccountID || stored.Direction != existing.Direction || stored.SenderID != existing.SenderID {
				t.Fatalf("unrelated message changed: %+v", stored)
			}
		})
	}
}

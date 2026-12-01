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
				Platform: "personalwx", AccountID: "original", ConversationID: "identity-conv",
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
			wantError := path == "direct" || path == "batch" || path == "history"
			switch path {
			case "batch_base":
				event.EventID += "#1"
			case "batch_hash":
				event.EventID = "another-id"
				event.Extra["content_hash"] = existing.MsgID
			case "history_content":
				event.EventID = "another-history-id"
			}
			var err error
			ctx := context.Background()
			switch path {
			case "direct":
				_, err = svc.HandleIngressMessage(ctx, event)
			case "batch", "batch_base", "batch_hash":
				if err = svc.NormalizeEvent(ctx, event); err == nil {
					_, err = svc.handleIngressSingleForBatch(ctx, event)
				}
			default:
				err = svc.PersistBridgeHistory(ctx, event, "inbound")
			}
			if (err != nil) != wantError {
				t.Fatalf("ingress error = %v, want error %v", err, wantError)
			}
			var count int64
			if err := db.Model(&model.MessageHub{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			wantCount := int64(2)
			if wantError {
				wantCount = 1
			}
			if count != wantCount {
				t.Fatalf("persisted rows = %d, want %d", count, wantCount)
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

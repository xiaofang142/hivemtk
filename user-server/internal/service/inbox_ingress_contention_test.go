package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestIngressContentionRequiresPersistenceBeforeAcceptance(t *testing.T) {
	for _, path := range []string{"direct", "batch"} {
		t.Run(path, func(t *testing.T) {
			svc, db, _ := companionPersistenceService(t, "direct")
			memory := cache.NewMemoryCache()
			t.Cleanup(func() { memory.Close() })
			svc.cache = memory
			ctx := context.Background()
			event := companionPersistenceEvent("contended-event", "account", 1)
			event.SenderType = "system"
			if err := svc.NormalizeEvent(ctx, event); err != nil {
				t.Fatal(err)
			}
			key := tenant.RedisKey(ctx, IngestLockKey+event.ConversationID)
			if ok, err := memory.SetNX(ctx, key, "another-consumer", time.Minute); err != nil || !ok {
				t.Fatalf("hold ingestion lock: acquired=%v, error=%v", ok, err)
			}
			handle := svc.HandleIngressMessage
			if path == "batch" {
				handle = svc.handleIngressSingleForBatch
			}
			result, err := handle(ctx, event)
			if err == nil || result.Accepted {
				t.Errorf("unpersisted event: result=%+v, error=%v; want rejection", result, err)
			}
			var count int64
			if err := db.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("contended event rows=%d, error=%v; want zero rows", count, err)
			}
			if ok, err := memory.ReleaseLock(ctx, key, "another-consumer"); err != nil || !ok {
				t.Fatalf("release ingestion lock: released=%v, error=%v", ok, err)
			}
			result, err = handle(ctx, event)
			if err != nil || !result.Accepted {
				t.Fatalf("retry after releasing lock: result=%+v, error=%v", result, err)
			}
			if err := db.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("retried event rows=%d, error=%v; want one persisted event", count, err)
			}
		})
	}
}

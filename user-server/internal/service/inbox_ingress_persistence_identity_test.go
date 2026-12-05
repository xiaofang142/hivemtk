package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func (s *InboxIngressService) persistHistoryMessage(ctx context.Context, event *model.MessageEvent, direction string) error {
	_, err := s.persistHistoryMessageWithStatus(ctx, event, direction)
	return err
}

func companionPersistenceService(t *testing.T, path string) (*InboxIngressService, *gorm.DB, func(*model.MessageEvent) error) {
	t.Helper()
	db := setupInboxTestDB(t)
	if err := db.Exec(`CREATE UNIQUE INDEX uk_companion_ingress_seq_test ON message_hub
		(tenant_id, platform, account_id, COALESCE(NULLIF(conversation_key, ''), conversation_id), client_seq)
		WHERE client_seq IS NOT NULL AND deleted_at IS NULL`).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Exec("DROP INDEX IF EXISTS uk_companion_ingress_seq_test").Error; err != nil {
			t.Error(err)
		}
	})
	svc := &InboxIngressService{hubRepo: repository.NewMessageHubRepositoryWithDB(db)}
	if path == "inbox" {
		svc.inboxSvc = &InboxService{inboxRepo: repository.NewInboxConversationRepositoryWithDB(db)}
	}
	persist := func(event *model.MessageEvent) error {
		return svc.persistMessage(context.Background(), event)
	}
	if path == "history" {
		persist = func(event *model.MessageEvent) error {
			return svc.persistHistoryMessage(context.Background(), event, "inbound")
		}
	}
	return svc, db, persist
}

func companionPersistenceEvent(id, account string, seq int64) *model.MessageEvent {
	return &model.MessageEvent{
		EventID: id, Channel: "personalwx", ConversationID: "identity-conv",
		SenderID: "customer", SenderType: "customer", MsgType: "text",
		Content: id, ClientSeq: seq, Timestamp: time.Now(),
		Extra: map[string]any{"account_id": account},
	}
}

func TestIngressPersistenceRequiresMatchingEventIdentity(t *testing.T) {
	for _, path := range []string{"direct", "inbox", "history"} {
		for _, scenario := range []struct {
			name     string
			id       string
			account  string
			wantErr  bool
			wantRows int64
		}{
			{name: "sequence_conflict", id: "second", account: "account", wantErr: true, wantRows: 1},
			{name: "same_event", id: "first", account: "account", wantRows: 1},
			{name: "other_account", id: "first", account: "other-account", wantRows: 2},
		} {
			t.Run(path+"/"+scenario.name, func(t *testing.T) {
				_, db, persist := companionPersistenceService(t, path)
				if err := persist(companionPersistenceEvent("first", "account", 17)); err != nil {
					t.Fatal(err)
				}
				err := persist(companionPersistenceEvent(scenario.id, scenario.account, 17))
				if (err != nil) != scenario.wantErr {
					t.Errorf("persist error = %v, want error %v", err, scenario.wantErr)
				}
				if !scenario.wantErr {
					if err := persist(companionPersistenceEvent(scenario.id, scenario.account, 17)); err != nil {
						t.Fatalf("same account replay failed: %v", err)
					}
					var scopedRows int64
					if err := db.Model(&model.MessageHub{}).Where("platform = ? AND account_id = ? AND msg_id = ?",
						"personalwx", scenario.account, scenario.id).Count(&scopedRows).Error; err != nil || scopedRows != 1 {
						t.Fatalf("account-scoped event rows = %d, error = %v; want one", scopedRows, err)
					}
				}
				var rows int64
				if err := db.Model(&model.MessageHub{}).Count(&rows).Error; err != nil || rows != scenario.wantRows {
					t.Fatalf("message rows = %d, error = %v; want %d persisted events", rows, err, scenario.wantRows)
				}
			})
		}
	}
}

func TestIngressPersistenceMissingSequenceStaysNullable(t *testing.T) {
	for _, path := range []string{"direct", "inbox", "history"} {
		t.Run(path, func(t *testing.T) {
			_, db, persist := companionPersistenceService(t, path)
			for _, id := range []string{"first", "second"} {
				if err := persist(companionPersistenceEvent(id, "account", 0)); err != nil {
					t.Fatal(err)
				}
			}
			var rows []model.MessageHub
			if err := db.Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 {
				t.Fatalf("message rows = %d, want two distinct events", len(rows))
			}
			for _, row := range rows {
				if row.ClientSeq != nil {
					t.Errorf("event %s has sequence %d, want NULL", row.MsgID, *row.ClientSeq)
				}
			}
		})
	}
}

func TestIngressPersistenceDoesNotAcceptRollbackText(t *testing.T) {
	for _, path := range []string{"direct", "history"} {
		t.Run(path, func(t *testing.T) {
			_, db, persist := companionPersistenceService(t, path)
			if err := persist(companionPersistenceEvent("first", "account", 17)); err != nil {
				t.Fatal(err)
			}
			failure := errors.New("commit unexpectedly resulted in rollback")
			const callback = "companion:rollback_failure"
			if err := db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
				tx.AddError(failure)
			}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Callback().Create().Remove(callback) })
			if err := persist(companionPersistenceEvent("first", "account", 17)); !errors.Is(err, failure) {
				t.Fatalf("persist error = %v, want original rollback failure", err)
			}
		})
	}
}

func TestIngressPersistenceKeepsBoundTenantIdentity(t *testing.T) {
	for _, path := range []string{"direct", "inbox", "history"} {
		t.Run(path, func(t *testing.T) {
			svc, db, _ := companionPersistenceService(t, path)
			ctx := tenant.WithTenantID(context.Background(), 501)
			event := companionPersistenceEvent("bound-tenant-event", "account", 17)
			persist := func() error { return svc.persistMessage(ctx, event) }
			if path == "history" {
				persist = func() error { return svc.persistHistoryMessage(ctx, event, "inbound") }
			}
			if err := persist(); err != nil {
				t.Fatal(err)
			}
			var row model.MessageHub
			if err := db.Where("msg_id = ?", event.EventID).First(&row).Error; err != nil {
				t.Fatal(err)
			}
			if row.TenantID != 501 {
				t.Fatalf("persisted tenant = %d, want 501", row.TenantID)
			}
			if existing, err := svc.findIngressEvent(ctx, event, event.EventID); err != nil || existing == nil || existing.ID != row.ID {
				t.Fatalf("identity lookup = %+v, error = %v", existing, err)
			}
			if err := persist(); err != nil {
				t.Fatalf("replay failed: %v", err)
			}
			var count int64
			if err := db.Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 1 {
				t.Fatalf("persisted rows = %d, error = %v, want 1", count, err)
			}
		})
	}
}

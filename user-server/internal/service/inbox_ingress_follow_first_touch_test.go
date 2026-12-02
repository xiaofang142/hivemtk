package service

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestMaybeRegisterNewUserUnfollowed_ExcludesCurrentBatchHistory(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	repo := repository.NewMessageHubRepositoryWithDB(db)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	occurredAt := time.Now().Add(-time.Second)

	if err := db.WithContext(ctx).Create(&model.MessageHub{
		TenantID:       tenant.DefaultTenantID,
		Platform:       "douyin",
		AccountID:      "account-batch",
		MsgID:          "history-event",
		Direction:      "inbound",
		MsgType:        model.MsgTypeText,
		SenderID:       "customer-batch",
		ConversationID: "conversation-batch",
		Content:        "第一条消息",
		SentAt:         occurredAt,
	}).Error; err != nil {
		t.Fatalf("create history row: %v", err)
	}

	followRepo := &fakeFollowRepo{}
	svc := &InboxIngressService{hubRepo: repo}
	svc.SetBridgeFollowService(NewBridgeFollowService(followRepo))
	event := &model.MessageEvent{
		EventID:        "live-event",
		Channel:        "douyin",
		ConversationID: "conversation-batch",
		SenderID:       "customer-batch",
		SenderType:     "customer",
		Timestamp:      occurredAt,
		OccurredAt:     occurredAt,
		Extra: map[string]any{
			"account_id": "account-batch",
		},
		History: []model.MessageEventHistoryItem{{
			EventID:    "history-event",
			SenderType: "customer",
			Direction:  "inbound",
		}},
	}

	svc.maybeRegisterNewUserUnfollowed(ctx, event)
	rows := followRepo.byType(model.BridgeFollowEventFirstTouch)
	if len(rows) != 1 {
		t.Fatalf("current batch live event should register first touch, got %d rows", len(rows))
	}
	if rows[0].Signal != model.FollowSignalNotMutual {
		t.Fatalf("signal = %q, want %q", rows[0].Signal, model.FollowSignalNotMutual)
	}
}

func TestMaybeRegisterNewUserUnfollowed_RejectsUntrustedFreshnessAndDirection(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	repo := repository.NewMessageHubRepositoryWithDB(db)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	followRepo := &fakeFollowRepo{}
	svc := &InboxIngressService{hubRepo: repo}
	svc.SetBridgeFollowService(NewBridgeFollowService(followRepo))

	tests := []struct {
		name  string
		event *model.MessageEvent
	}{
		{
			name: "missing occurrence time",
			event: &model.MessageEvent{
				EventID:        "untrusted-time-event",
				Channel:        "douyin",
				ConversationID: "conversation-untrusted-time",
				SenderID:       "customer-untrusted-time",
				SenderType:     "customer",
				Extra:          map[string]any{"account_id": "account-untrusted-time"},
			},
		},
		{
			name: "unknown observed direction",
			event: &model.MessageEvent{
				EventID:        "unknown-direction-event",
				Channel:        "douyin",
				ConversationID: "conversation-unknown-direction",
				SenderID:       "customer-unknown-direction",
				SenderType:     "customer",
				Timestamp:      time.Now(),
				OccurredAt:     time.Now(),
				Extra: map[string]any{
					"account_id":         "account-unknown-direction",
					"direction_observed": "unknown",
				},
			},
		},
		{
			name: "future occurrence time",
			event: &model.MessageEvent{
				EventID:        "future-event",
				Channel:        "douyin",
				ConversationID: "conversation-future",
				SenderID:       "customer-future",
				SenderType:     "customer",
				Timestamp:      time.Now().Add(time.Minute),
				OccurredAt:     time.Now().Add(time.Minute),
				Extra:          map[string]any{"account_id": "account-future"},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "missing occurrence time" {
				if err := svc.NormalizeEvent(ctx, tc.event); err != nil {
					t.Fatalf("normalize event: %v", err)
				}
			}
			svc.maybeRegisterNewUserUnfollowed(ctx, tc.event)
		})
	}

	if rows := followRepo.byType(model.BridgeFollowEventFirstTouch); len(rows) != 0 {
		t.Fatalf("untrusted events must not register first touch, got %d rows", len(rows))
	}
}

func TestMaybeRegisterNewUserUnfollowed_PreservesPriorInboundGuard(t *testing.T) {
	db := testutil.NewTestDBOrSkip(t, &model.MessageHub{})
	repo := repository.NewMessageHubRepositoryWithDB(db)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	occurredAt := time.Now().Add(-time.Second)
	if err := db.WithContext(ctx).Create(&model.MessageHub{
		TenantID:       tenant.DefaultTenantID,
		Platform:       "xiaohongshu",
		AccountID:      "account-prior",
		MsgID:          "prior-event",
		Direction:      "inbound",
		MsgType:        model.MsgTypeText,
		SenderID:       "customer-prior",
		ConversationID: "conversation-prior",
		Content:        "更早的消息",
		SentAt:         occurredAt,
	}).Error; err != nil {
		t.Fatalf("create prior row: %v", err)
	}

	followRepo := &fakeFollowRepo{}
	svc := &InboxIngressService{hubRepo: repo}
	svc.SetBridgeFollowService(NewBridgeFollowService(followRepo))
	svc.maybeRegisterNewUserUnfollowed(ctx, &model.MessageEvent{
		EventID:        "live-prior-event",
		Channel:        "xiaohongshu",
		ConversationID: "conversation-prior",
		SenderID:       "customer-prior",
		SenderType:     "customer",
		Timestamp:      occurredAt,
		OccurredAt:     occurredAt,
		Extra:          map[string]any{"account_id": "account-prior"},
	})
	if rows := followRepo.byType(model.BridgeFollowEventFirstTouch); len(rows) != 0 {
		t.Fatalf("pre-existing inbound should block first touch, got %d rows", len(rows))
	}
}

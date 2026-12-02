package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestPrepareOutbound_AccountScopedIdentity(t *testing.T) {
	for _, preseed := range []bool{false, true} {
		name := "create"
		if preseed {
			name = "existing_other_account"
		}
		t.Run(name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			repo := NewMessageHubRepositoryWithDB(database)
			ctx := tenant.WithTenantID(context.Background(), 18)
			message := func(account, correlation string) *model.MessageHub {
				return &model.MessageHub{
					TenantID: 18, Platform: "douyin", AccountID: account,
					MsgID: "shared-event", ConversationID: "shared-conversation",
					Direction: "outbound", Status: "pending", MsgType: "text",
					Content: account + " original", SenderID: account, ReceiverID: "customer",
					SentAt: time.Now(), Extra: model.JSONMap{"correlation_id": correlation},
				}
			}
			first := message("account-a", "shared-correlation")
			if preseed {
				if err := database.WithContext(ctx).Create(first).Error; err != nil {
					t.Fatalf("seed existing account: %v", err)
				}
			} else {
				var err error
				first, err = repo.PrepareOutbound(ctx, first)
				if err != nil || first == nil || first.ID == 0 {
					t.Fatalf("prepare first account: row=%v err=%v", first, err)
				}
			}
			second, err := repo.PrepareOutbound(ctx, message("account-b", "shared-correlation"))
			if err != nil || second == nil || second.ID == 0 || second.ID == first.ID {
				t.Fatalf("prepare other account with shared correlation: row=%v err=%v", second, err)
			}
			third, err := repo.PrepareOutbound(ctx, message("account-c", "independent-correlation"))
			if err != nil || third == nil || third.ID == 0 || third.ID == first.ID || third.ID == second.ID {
				t.Fatalf("prepare other account with independent correlation: row=%v err=%v", third, err)
			}
			duplicate := message("account-a", "shared-correlation")
			duplicate.Content = "duplicate must not overwrite"
			repeated, err := repo.PrepareOutbound(ctx, duplicate)
			if err != nil || repeated == nil || repeated.ID != first.ID || repeated.Content != "account-a original" {
				t.Fatalf("repeat same account: row=%v err=%v", repeated, err)
			}
			if _, err := repo.PrepareOutbound(ctx, message("account-a", "wrong-correlation")); err == nil {
				t.Fatal("same-account correlation drift accepted")
			}
			wrongGroup := message("account-a", "shared-correlation")
			wrongGroup.IsGroup, wrongGroup.GroupID = true, "wrong-group"
			if _, err := repo.PrepareOutbound(ctx, wrongGroup); err == nil {
				t.Fatal("same-account group drift accepted")
			}
			var stored []model.MessageHub
			if err := database.WithContext(ctx).Order("id").Find(&stored).Error; err != nil {
				t.Fatalf("read canonical rows: %v", err)
			}
			if len(stored) != 3 || stored[0].ID != first.ID || stored[1].ID != second.ID || stored[2].ID != third.ID {
				t.Fatalf("expected three independent canonical rows: %+v", stored)
			}
		})
	}
}

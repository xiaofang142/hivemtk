package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestDelayedOutboundMessageHub_AccountScopedWrites(t *testing.T) {
	for _, audit := range []bool{false, true} {
		name := "delivery"
		if audit {
			name = "audit"
		}
		t.Run(name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			repo := NewDelayedOutboundRepositoryWithDB(database)
			write := repo.CreateMessageHubIdempotent
			if audit {
				write = repo.CreateMessageHubAudit
			}
			ctx := tenant.WithTenantID(context.Background(), 18)
			message := func(account, content string) *model.MessageHub {
				return &model.MessageHub{
					TenantID: 18, Platform: "douyin", AccountID: account,
					MsgID: "shared-event", ConversationID: "shared-conversation",
					Direction: "outbound", Status: "pending", MsgType: "text",
					Content: content, SenderID: account, ReceiverID: "customer",
					SentAt: time.Now(),
				}
			}
			first, err := write(ctx, message("account-a", "account a original"))
			if err != nil || first == nil || first.ID == 0 {
				t.Fatalf("persist first account: row=%v err=%v", first, err)
			}
			second, err := write(ctx, message("account-b", "account b original"))
			if err != nil || second == nil || second.ID == 0 || second.ID == first.ID {
				t.Fatalf("persist independent account: row=%v err=%v", second, err)
			}
			if _, err := write(ctx, message("account-a", "duplicate must not overwrite")); err != nil {
				t.Fatalf("repeat same account: %v", err)
			}
			var stored []model.MessageHub
			if err := database.WithContext(ctx).Order("id").Find(&stored).Error; err != nil {
				t.Fatalf("read account-scoped rows: %v", err)
			}
			if len(stored) != 2 {
				t.Fatalf("expected two independent rows, got %d", len(stored))
			}
			if stored[0].ID != first.ID || stored[0].AccountID != "account-a" || stored[0].Content != "account a original" ||
				stored[1].ID != second.ID || stored[1].AccountID != "account-b" || stored[1].Content != "account b original" {
				t.Fatalf("account identity or immutable content changed: %+v", stored)
			}
			if audit && (stored[0].Status != "failed" || stored[1].Status != "failed" ||
				stored[0].Extra["delivery_kind"] != "audit" || stored[1].Extra["delivery_kind"] != "audit") {
				t.Fatalf("audit rows became deliverable: %+v", stored)
			}
		})
	}
}

package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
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
					TenantID: 18, GroupCode: "douyin", AccountID: account,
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

func TestPrepareOutbound_IdentityDimensions(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	for _, scenario := range []struct {
		name   string
		change func(*model.MessageHub)
	}{
		{name: "tenant", change: func(message *model.MessageHub) { message.TenantID = 19 }},
		{name: "platform", change: func(message *model.MessageHub) { message.GroupCode = "telegram" }},
		{name: "account", change: func(message *model.MessageHub) { message.AccountID = "account-b" }},
		{name: "conversation", change: func(message *model.MessageHub) { message.ConversationID = "other-conversation" }},
		{name: "direction", change: func(message *model.MessageHub) { message.Direction = "inbound" }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			existing := accountScopedOutboundMessage(18, "account-a", "existing-correlation")
			scenario.change(existing)
			if err := database.WithContext(tenant.WithTenantID(context.Background(), existing.TenantID)).Create(existing).Error; err != nil {
				t.Fatalf("seed different identity: %v", err)
			}
			ctx := tenant.WithTenantID(context.Background(), 18)
			repository := NewMessageHubRepositoryWithDB(database)
			created, err := repository.PrepareOutbound(ctx, accountScopedOutboundMessage(18, "account-a", "requested-correlation"))
			if err != nil || created == nil || created.ID == 0 || created.ID == existing.ID || created.TenantID != 18 {
				t.Fatalf("prepare independent identity: created=%v err=%v", created, err)
			}
			repeated, err := repository.PrepareOutbound(ctx, accountScopedOutboundMessage(18, "account-a", "requested-correlation"))
			if err != nil || repeated == nil || repeated.ID != created.ID {
				t.Fatalf("repeat independent identity: repeated=%v err=%v", repeated, err)
			}
			wrongTenant := accountScopedOutboundMessage(19, "account-a", "requested-correlation")
			if _, err := repository.PrepareOutbound(ctx, wrongTenant); err == nil || !strings.Contains(err.Error(), "tenant binding mismatch") {
				t.Fatalf("accepts message from another tenant: %v", err)
			}
		})
	}
}

func TestPrepareOutbound_ConflictReloadValidatesIdentity(t *testing.T) {
	for _, scenario := range []struct {
		name          string
		correlationID string
		groupID       string
		wantError     string
	}{
		{name: "matching", correlationID: "requested-correlation"},
		{name: "correlation_mismatch", correlationID: "competing-correlation", wantError: "canonical row correlation mismatch"},
		{name: "group_mismatch", correlationID: "requested-correlation", groupID: "competing-group", wantError: "canonical row scope mismatch"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			ctx := tenant.WithTenantID(context.Background(), 18)
			otherAccount := accountScopedOutboundMessage(18, "account-b", "other-correlation")
			if err := database.WithContext(ctx).Create(otherAccount).Error; err != nil {
				t.Fatalf("seed earlier other-account row: %v", err)
			}
			competing := accountScopedOutboundMessage(18, "account-a", scenario.correlationID)
			competing.IsGroup, competing.GroupID = scenario.groupID != "", scenario.groupID
			inserted := false
			reads := 0
			const callbackName = "test:insert_competing_canonical_outbound"
			if err := database.Callback().Query().After("gorm:query").Register(callbackName, func(query *gorm.DB) {
				if query.Statement.Table != "message_hub" {
					return
				}
				reads++
				if inserted || !errors.Is(query.Error, gorm.ErrRecordNotFound) {
					return
				}
				inserted = true
				if err := database.WithContext(ctx).Create(competing).Error; err != nil {
					t.Fatalf("commit competing canonical row: %v", err)
				}
			}); err != nil {
				t.Fatalf("install competing insert barrier: %v", err)
			}
			t.Cleanup(func() {
				if err := database.Callback().Query().Remove(callbackName); err != nil {
					t.Errorf("remove competing insert barrier: %v", err)
				}
			})
			requested := accountScopedOutboundMessage(18, "account-a", "requested-correlation")
			requested.Content = "must not overwrite the committed row"
			result, err := NewMessageHubRepositoryWithDB(database).PrepareOutbound(ctx, requested)
			if !inserted || competing.ID == 0 || reads != 2 || requested.ID != 0 {
				t.Fatalf("conflict reload not exercised: inserted=%v competing_id=%d reads=%d requested_id=%d err=%v", inserted, competing.ID, reads, requested.ID, err)
			}
			if scenario.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), scenario.wantError) || result != nil {
					t.Fatalf("reload accepted identity drift: row=%v err=%v", result, err)
				}
			} else if err != nil || result == nil || result.ID != competing.ID || result.AccountID != "account-a" || result.Content != competing.Content {
				t.Fatalf("reload did not return committed account row: row=%v err=%v", result, err)
			}
			var stored model.MessageHub
			if err := database.WithContext(ctx).First(&stored, competing.ID).Error; err != nil || stored.Content != competing.Content {
				t.Fatalf("competing row changed: row=%v err=%v", stored, err)
			}
		})
	}
}

func TestPrepareOutbound_IncompatibleSchemaRejectsWrite(t *testing.T) {
	for _, schema := range []string{"missing_index", "legacy_five_columns"} {
		t.Run(schema, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.MessageHub{})
			t.Cleanup(func() { testutil.ResetSchema(t, database, &model.MessageHub{}) })
			systemDatabase := database.WithContext(tenant.WithSystemScope(context.Background()))
			if err := systemDatabase.Exec("DROP INDEX uni_message_hub_platform_msg_conv").Error; err != nil {
				t.Fatalf("remove account index: %v", err)
			}
			if schema == "legacy_five_columns" {
				if err := systemDatabase.Exec(`CREATE UNIQUE INDEX uni_message_hub_platform_msg_conv
					ON message_hub (tenant_id, group_code, msg_id, conversation_id, direction)`).Error; err != nil {
					t.Fatalf("install legacy index: %v", err)
				}
			}
			ctx := tenant.WithTenantID(context.Background(), 18)
			row, err := NewMessageHubRepositoryWithDB(database).PrepareOutbound(ctx, accountScopedOutboundMessage(18, "account-a", "requested-correlation"))
			var postgresError interface{ SQLState() string }
			if row != nil || !errors.As(err, &postgresError) || postgresError.SQLState() != "42P10" {
				t.Fatalf("schema error hidden or write accepted: row=%v err=%v", row, err)
			}
			var count int64
			if err := database.WithContext(ctx).Model(&model.MessageHub{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("incompatible writer stored a row: count=%d err=%v", count, err)
			}
		})
	}
}

func accountScopedOutboundMessage(tenantID uint, accountID, correlationID string) *model.MessageHub {
	return &model.MessageHub{
		TenantID: tenantID, GroupCode: "douyin", AccountID: accountID,
		MsgID: "shared-event", ConversationID: "shared-conversation",
		Direction: "outbound", Status: "pending", MsgType: "text",
		Content: accountID + " original", SenderID: accountID, ReceiverID: "synthetic-customer",
		SentAt: time.Now(), Extra: model.JSONMap{"correlation_id": correlationID},
	}
}

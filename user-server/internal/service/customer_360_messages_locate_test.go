package service

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func TestCustomer360MessagesLocateTargetByAccountAliasSessionMessageAuthor(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	target := origin
	target.ID = 0
	target.MsgID = "target-msg"
	target.Content = "供应链证据消息"
	target.SentAt = origin.SentAt.Add(time.Minute)
	if err := database.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	ctx := database.Statement.Context
	scope := SessionScope{Role: "staff", UserID: 7}
	query := CustomerMessageQuery{
		AccountID: customer.SourceAccountID,
		SessionID: target.ConversationID,
		MessageID: strconv.FormatUint(uint64(target.ID), 10),
		AuthorID:  target.SenderID,
		Limit:     50,
	}
	page, err := service.GetCustomerMessages(ctx, customer.ID, scope, query)
	if err != nil {
		t.Fatalf("locate target failed: %v", err)
	}
	if page.LocatedMessageID != fmt.Sprintf("hub:%d", target.ID) || len(page.MessageHistory) != 2 {
		t.Fatalf("located target window mismatch: %+v", page)
	}
	first := page.MessageHistory[0]
	if !first.IsTarget || first.IsOrigin || first.Content != target.Content || first.MessageID != target.MsgID ||
		first.AccountID != target.AccountID || first.ConversationID != target.ConversationID {
		t.Fatalf("target must be marked without confusing origin: %+v", first)
	}
	second := page.MessageHistory[1]
	if second.IsTarget || !second.IsOrigin || second.Content != origin.Content {
		t.Fatalf("verified origin must remain distinct from located target: %+v", second)
	}
	if len(page.Sources) != 1 || !page.Sources[0].Verified || page.SourceKey != page.Sources[0].SourceKey {
		t.Fatalf("locate response must retain verified source metadata: %+v", page)
	}
}

func TestCustomer360MessagesLocateExternalEventReference(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	target := origin
	target.ID = 0
	target.MsgID = "external-event-msg"
	target.Content = "外部事件消息"
	target.SentAt = origin.SentAt.Add(time.Minute)
	if err := database.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	page, err := service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, CustomerMessageQuery{
		AccountID: customer.SourceAccountID,
		SessionID: target.ConversationID,
		MessageID: target.MsgID,
		AuthorID:  target.SenderID,
	})
	if err != nil {
		t.Fatalf("external event locate failed: %v", err)
	}
	if page.LocatedMessageID != fmt.Sprintf("hub:%d", target.ID) || len(page.MessageHistory) == 0 ||
		!page.MessageHistory[0].IsTarget || page.MessageHistory[0].Content != target.Content {
		t.Fatalf("external event msg_id locate mismatch: %+v", page)
	}
	page, err = service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, CustomerMessageQuery{
		AccountID: customer.SourceAccountID,
		SessionID: target.ConversationID,
		MessageID: fmt.Sprintf("hub:%d", target.ID),
		AuthorID:  target.SenderID,
	})
	if err != nil || page.LocatedMessageID != fmt.Sprintf("hub:%d", target.ID) {
		t.Fatalf("hub prefixed reference locate failed: %+v err=%v", page, err)
	}
}

func TestCustomer360MessagesLocateMismatchReturnsEmptyWithoutLeak(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	target := origin
	target.ID = 0
	target.MsgID = "target-msg"
	target.Content = "仅授权来源可见的消息"
	target.SentAt = origin.SentAt.Add(time.Minute)
	if err := database.Create(&target).Error; err != nil {
		t.Fatal(err)
	}
	ctx := database.Statement.Context
	scope := SessionScope{UserID: 7}
	base := CustomerMessageQuery{
		AccountID: customer.SourceAccountID,
		SessionID: target.ConversationID,
		MessageID: strconv.FormatUint(uint64(target.ID), 10),
		AuthorID:  target.SenderID,
	}
	for _, testCase := range []struct {
		name   string
		mutate func(*CustomerMessageQuery)
	}{
		{"wrong author", func(q *CustomerMessageQuery) { q.AuthorID = "member-other" }},
		{"wrong session", func(q *CustomerMessageQuery) { q.SessionID = "other-conversation" }},
		{"wrong account", func(q *CustomerMessageQuery) { q.AccountID, q.SourceAccountID = "other-account", "other-account" }},
		{"missing message", func(q *CustomerMessageQuery) { q.MessageID = "999999999" }},
		{"unknown external event", func(q *CustomerMessageQuery) { q.MessageID = "external-event-missing" }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			query := base
			testCase.mutate(&query)
			page, err := service.GetCustomerMessages(ctx, customer.ID, scope, query)
			if err != nil {
				t.Fatalf("locate mismatch must not error: %v", err)
			}
			if page == nil || page.LocatedMessageID != "" || len(page.MessageHistory) != 0 ||
				page.Total != 0 || page.NextCursor != "" {
				t.Fatalf("locate mismatch must return empty result: %+v", page)
			}
			for _, item := range page.MessageHistory {
				if item.IsTarget || item.Content == target.Content {
					t.Fatalf("locate mismatch leaked target: %+v", item)
				}
			}
		})
	}
}

func TestCustomer360MessagesLocateMergedUnverifiedOriginCannotFabricateTarget(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	other := *customer
	other.ID, other.SourceAccountID, other.UnifiedID = "secondary-unverified", "62002", "qq:member-b"
	other.SourceConversationID, other.SourceMessageID = "secondary-thread", "missing-origin"
	encoded, err := json.Marshal([]model.Customer{*customer, other})
	if err != nil {
		t.Fatal(err)
	}
	customer.CRMOrigins = string(encoded)
	secondaryTarget := origin
	secondaryTarget.ID = 0
	secondaryTarget.AccountID, secondaryTarget.ConversationID = other.SourceAccountID, other.SourceConversationID
	secondaryTarget.MsgID, secondaryTarget.SenderID, secondaryTarget.Content = "secondary-target", "member-b", "未验证来源消息"
	if err := database.Create(&secondaryTarget).Error; err != nil {
		t.Fatal(err)
	}
	permissions := service.permission.(*customer360JourneyPermissions)
	permissions.scope = CustomerDataScope{UserID: 7, AllAccounts: true}
	page, err := service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, CustomerMessageQuery{
		AccountID: other.SourceAccountID,
		SessionID: secondaryTarget.ConversationID,
		MessageID: strconv.FormatUint(uint64(secondaryTarget.ID), 10),
		AuthorID:  secondaryTarget.SenderID,
	})
	if err != nil {
		t.Fatalf("unverified merged origin locate must fail closed as empty: %v", err)
	}
	if page.LocatedMessageID != "" || len(page.MessageHistory) != 0 || page.Total != 0 {
		t.Fatalf("unverified merged origin must not fabricate located message: %+v", page)
	}
	for _, source := range page.Sources {
		if source.SourceAccountID == other.SourceAccountID && source.Verified {
			t.Fatalf("unverified merged source must not be reported verified: %+v", source)
		}
	}
	permissions.scope = CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{customer.SourceAccountID}}
	page, err = service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, CustomerMessageQuery{
		AccountID: other.SourceAccountID,
		SessionID: secondaryTarget.ConversationID,
		MessageID: strconv.FormatUint(uint64(secondaryTarget.ID), 10),
		AuthorID:  secondaryTarget.SenderID,
	})
	if err != nil || page.LocatedMessageID != "" || len(page.MessageHistory) != 0 {
		t.Fatalf("unauthorized account locate must return empty result: %+v err=%v", page, err)
	}
}

func TestCustomer360MessagesManualEvidenceFallsBackWithoutFabricatedLocation(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	page, err := service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, CustomerMessageQuery{
		AccountID: customer.SourceAccountID,
		SessionID: "manual",
		MessageID: "manual:evidence-1",
		AuthorID:  "manual",
	})
	if err != nil {
		t.Fatalf("manual evidence fallback failed: %v", err)
	}
	if page.LocatedMessageID != "" || len(page.MessageHistory) != 1 || page.MessageHistory[0].IsTarget {
		t.Fatalf("manual evidence must not fabricate target location: %+v", page)
	}
	if page.MessageHistory[0].Content != origin.Content || !page.MessageHistory[0].IsOrigin {
		t.Fatalf("manual evidence fallback must use account source history: %+v", page.MessageHistory)
	}
}

func TestCustomer360MessagesLocateRejectsCursorAndLocateOriginConflict(t *testing.T) {
	database, service, customer, origin := customer360MessageFixture(t)
	if err := database.Create(&origin).Error; err != nil {
		t.Fatal(err)
	}
	for _, query := range []CustomerMessageQuery{
		{MessageID: strconv.FormatUint(uint64(origin.ID), 10), Cursor: "invalid"},
		{MessageID: strconv.FormatUint(uint64(origin.ID), 10), LocateOrigin: true},
	} {
		if _, err := service.GetCustomerMessages(database.Statement.Context, customer.ID, SessionScope{UserID: 7}, query); err != ErrCustomerMessageQuery {
			t.Fatalf("invalid locate combination must be rejected, got %v", err)
		}
	}
}

package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestAIReplyRecovery_TerminalAIResultRequiresExactUnsentOutcome(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageTrace{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	store := NewAIReplyRecoveryRepository(database)
	checker, ok := any(store).(interface {
		HasTerminalAIResult(context.Context, string, string, string, string) (bool, error)
	})
	if !ok {
		t.Fatal("recovery must recognize exact legacy AI terminal outcomes")
	}
	cases := []struct {
		name     string
		status   string
		output   string
		terminal bool
		invalid  bool
	}{
		{"handoff", "skipped", `{"outcome":"handoff","send_accepted":false,"enqueued":false}`, true, false},
		{"no_reply", "skipped", `{"outcome":"no_reply","send_accepted":false,"enqueued":false}`, true, false},
		{"no_answer", "skipped", `{"outcome":"no_answer","send_accepted":false,"enqueued":false}`, true, false},
		{"accepted", "success", `{"outcome":"answer_accepted","send_accepted":true,"enqueued":true}`, false, false},
		{"failed", "failed", `{"outcome":"send_failed","send_accepted":false,"enqueued":false}`, false, false},
		{"missing_send_evidence", "skipped", `{"outcome":"handoff"}`, false, false},
		{"contradictory_send", "skipped", `{"outcome":"handoff","send_accepted":true,"enqueued":false}`, false, false},
		{"unknown", "skipped", `{"outcome":"unknown","send_accepted":false,"enqueued":false}`, false, false},
		{"invalid_json", "skipped", `{`, false, true},
	}
	for _, scenario := range cases {
		t.Run(scenario.name, func(t *testing.T) {
			trace := model.MessageTrace{TenantID: 7, GroupCode: "douyin", AccountID: "account-a", ConversationID: "conversation-a", MsgID: scenario.name, Node: "ai_result", Status: scenario.status, Output: scenario.output}
			if err := database.Create(&trace).Error; err != nil {
				t.Fatal(err)
			}
			got, err := checker.HasTerminalAIResult(ctx, trace.GroupCode, trace.AccountID, trace.ConversationID, trace.MsgID)
			if got != scenario.terminal || (err != nil) != scenario.invalid {
				t.Fatalf("terminal=%v err=%v", got, err)
			}
			for _, identity := range [][4]string{{"wecom", trace.AccountID, trace.ConversationID, trace.MsgID}, {trace.GroupCode, "other-account", trace.ConversationID, trace.MsgID}, {trace.GroupCode, trace.AccountID, "other-conversation", trace.MsgID}, {trace.GroupCode, trace.AccountID, trace.ConversationID, "other-message"}} {
				if got, err := checker.HasTerminalAIResult(ctx, identity[0], identity[1], identity[2], identity[3]); err != nil || got {
					t.Fatalf("unrelated identity matched: %v %v", got, err)
				}
			}
			if got, err := checker.HasTerminalAIResult(tenant.WithTenantID(context.Background(), 8), trace.GroupCode, trace.AccountID, trace.ConversationID, trace.MsgID); err != nil || got {
				t.Fatalf("another tenant matched: %v %v", got, err)
			}
		})
	}
	newer := model.MessageTrace{TenantID: 7, GroupCode: "douyin", AccountID: "account-a", ConversationID: "conversation-a", MsgID: "handoff", Node: "ai_result", Status: "success", Output: `{"outcome":"answer_accepted","send_accepted":true,"enqueued":true}`}
	if err := database.Create(&newer).Error; err != nil {
		t.Fatal(err)
	}
	if got, err := checker.HasTerminalAIResult(ctx, newer.GroupCode, newer.AccountID, newer.ConversationID, newer.MsgID); err != nil || got {
		t.Fatalf("superseded handoff matched: %v %v", got, err)
	}
}

func TestAIReplyRecovery_StaleTerminalReceiptClosesOnlyItsOwnMessage(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.MessageTrace{}, &model.ConversationMessageDisposition{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{}, &model.AIReplyRecovery{}, &model.TenantConfigParam{})
	ctx := tenant.WithTenantID(context.Background(), 7)
	identity := ReplyMessageBatchIdentity{CanonicalAccountID: 91, GroupCode: "wecom", Namespace: "platform", AccountID: "4", ConversationID: "terminal-and-new"}
	batchStore := NewReplyMessageBatchRepositoryWithDB(database)
	for _, message := range []model.MessageHub{
		{ID: 701, TenantID: 7, GroupCode: identity.GroupCode, AccountID: identity.AccountID, ConversationID: identity.ConversationID, MsgID: "legacy-handoff", Direction: "inbound", Extra: model.JSONMap{"account_namespace": "platform"}},
		{ID: 702, TenantID: 7, GroupCode: identity.GroupCode, AccountID: identity.AccountID, ConversationID: identity.ConversationID, MsgID: "new-question", Direction: "inbound", Extra: model.JSONMap{"account_namespace": "platform"}},
	} {
		if err := database.Create(&message).Error; err != nil {
			t.Fatal(err)
		}
		if err := batchStore.Register(ctx, identity, int64(message.ID)); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Model(&model.ReplyMessageReceipt{}).Where("tenant_id = ? AND hub_id = ?", 7, 701).UpdateColumn("created_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.MessageTrace{TenantID: 7, GroupCode: identity.GroupCode, AccountID: identity.AccountID, ConversationID: identity.ConversationID, MsgID: "legacy-handoff", Node: "ai_result", Status: "skipped", Output: `{"outcome":"handoff","send_accepted":false,"enqueued":false}`}).Error; err != nil {
		t.Fatal(err)
	}
	store := NewAIReplyRecoveryRepository(database)
	for attempt := 0; attempt < 2; attempt++ {
		if queued, err := store.EnqueueStaleReplyReceipts(ctx, time.Now(), ReplyBatchPendingTimeout, 10); err != nil || queued != 0 {
			t.Fatalf("terminal receipt queued again: %d %v", queued, err)
		}
	}
	for id, want := range map[int64]string{701: "skipped", 702: "pending"} {
		var receipt model.ReplyMessageReceipt
		if err := database.Where("tenant_id = ? AND hub_id = ?", 7, id).Take(&receipt).Error; err != nil {
			t.Fatal(err)
		}
		if receipt.State != want {
			t.Fatalf("message %d: got %s want %s", id, receipt.State, want)
		}
	}
	var count int64
	if err := database.Model(&model.AIReplyRecovery{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("unexpected recovery: %d %v", count, err)
	}
}

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type failingReplyTerminalStore struct {
	*repository.AIReplyRecoveryRepository
	terminalError      error
	skipError          error
	afterTerminalCheck func()
}

func (s *failingReplyTerminalStore) HasTerminalInboundDisposition(ctx context.Context, platform, conversationID, groupID, senderID, messageID string) (bool, error) {
	if s.terminalError != nil {
		return false, s.terminalError
	}
	terminal, err := s.AIReplyRecoveryRepository.HasTerminalInboundDisposition(ctx, platform, conversationID, groupID, senderID, messageID)
	if terminal && err == nil && s.afterTerminalCheck != nil {
		s.afterTerminalCheck()
	}
	return terminal, err
}

func (s *failingReplyTerminalStore) SkipPendingReplyReceiptsForScope(ctx context.Context, platform, accountID, conversationID string, isGroup bool, groupID string) (int64, error) {
	if s.skipError != nil {
		return 0, s.skipError
	}
	return s.AIReplyRecoveryRepository.SkipPendingReplyReceiptsForScope(ctx, platform, accountID, conversationID, isGroup, groupID)
}

func (s *failingReplyTerminalStore) SkipTerminalReplyReceipt(ctx context.Context, hubID uint) (int64, error) {
	if s.skipError != nil {
		return 0, s.skipError
	}
	return s.AIReplyRecoveryRepository.SkipTerminalReplyReceipt(ctx, hubID)
}

func TestAIReplyRecovery_LegacyHandoffWithFollowClosesOnceWithoutGeneration(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	if err := f.database.AutoMigrate(&model.MessageTrace{}); err != nil {
		t.Fatal(err)
	}
	conv := "legacy-handoff-follow"
	f.seedInbound(t, conv, time.Now().Add(-time.Hour), nil)
	var inbound model.MessageHub
	if err := f.database.Where("conversation_id = ? AND direction = ?", conv, "inbound").Take(&inbound).Error; err != nil {
		t.Fatal(err)
	}
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: 1, GroupCode: inbound.GroupCode, Namespace: "channel", AccountID: inbound.AccountID, ConversationID: conv}
	if err := repository.NewReplyMessageBatchRepositoryWithDB(f.database).Register(f.ctx, identity, int64(inbound.ID)); err != nil {
		t.Fatal(err)
	}
	if err := f.database.Create(&model.MessageTrace{
		TenantID: inbound.TenantID, GroupCode: inbound.GroupCode, AccountID: inbound.AccountID,
		ConversationID: conv, MsgID: inbound.MsgID, Node: "ai_result", Status: "skipped", Output: `{"outcome":"handoff","send_accepted":false,"enqueued":false}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.database.Create(&model.MessageHub{
		TenantID: inbound.TenantID, GroupCode: inbound.GroupCode, AccountID: inbound.AccountID,
		ConversationID: conv, MsgID: "follow-legacy", Direction: "outbound", MsgType: "follow_user", SentAt: time.Now(),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.database.Model(&model.ReplyMessageReceipt{}).Where("hub_id = ?", inbound.ID).
		UpdateColumn("created_at", time.Now().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.store.Enqueue(f.ctx, &model.AIReplyRecovery{GroupCode: inbound.GroupCode, AccountID: inbound.AccountID,
		ConversationID: conv, OriginKey: inbound.MsgID, Reason: "reply_message_threshold_wait", NextAttemptAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 0 {
		t.Fatalf("legacy handoff must not generate: calls=%d", f.trigger.called)
	}
	var receipt model.ReplyMessageReceipt
	if err := f.database.Where("hub_id = ?", inbound.ID).Take(&receipt).Error; err != nil {
		t.Fatal(err)
	}
	if receipt.State != "skipped" {
		t.Fatalf("terminal receipt remains %s", receipt.State)
	}
	first := f.loadRow(t, conv)
	if first.Status != model.AIReplyRecoveryDelivered || first.DeliveredAt == nil {
		t.Fatalf("recovery did not close: %+v", first)
	}
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	second := f.loadRow(t, conv)
	if f.trigger.called != 0 || second.DeliveredAt == nil || !second.DeliveredAt.Equal(*first.DeliveredAt) || second.Revision != first.Revision {
		t.Fatal("terminal recovery was reactivated")
	}
}

func TestAIReplyRecovery_TerminalReadFailureDoesNotGenerate(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	f.seedInbound(t, "terminal-read-error", time.Now(), nil)
	f.seedTask(t, "terminal-read-error")
	f.worker.store = &failingReplyTerminalStore{AIReplyRecoveryRepository: f.store, terminalError: errors.New("terminal store unavailable")}
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 0 {
		t.Fatal("terminal read error must not permit generation")
	}
	if row := f.loadRow(t, "terminal-read-error"); row.Status != model.AIReplyRecoveryRetry {
		t.Fatalf("expected retry, got %s", row.Status)
	}
}

func TestAIReplyRecovery_TerminalReceiptFailureDoesNotMarkDelivered(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	conv := "terminal-skip-error"
	f.seedInbound(t, conv, time.Now(), nil)
	if err := f.database.Create(&model.ConversationMessageDisposition{
		TenantID: 1, GroupCode: "douyin", ChannelAccountID: 1, ConversationID: conv,
		MessageID: "in-" + conv, MessageCursor: "in-" + conv, BusLLMSessionIDBlind: "terminal-skip-error",
		Status: model.ConversationDispositionSkipped, Reason: "no_reply",
	}).Error; err != nil {
		t.Fatal(err)
	}
	f.seedTask(t, conv)
	f.worker.store = &failingReplyTerminalStore{AIReplyRecoveryRepository: f.store, skipError: errors.New("receipt store unavailable")}
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	if f.trigger.called != 0 {
		t.Fatal("terminal receipt failure must not generate")
	}
	if row := f.loadRow(t, conv); row.Status != model.AIReplyRecoveryRetry {
		t.Fatalf("must retry receipt closure, got %s", row.Status)
	}
}

func TestAIReplyRecovery_TerminalClosePreservesNewerReceipt(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	conv := "terminal-and-new-arrival"
	f.seedInbound(t, conv, time.Now(), nil)
	var inbound model.MessageHub
	if err := f.database.Where("conversation_id = ? AND direction = ?", conv, "inbound").Take(&inbound).Error; err != nil {
		t.Fatal(err)
	}
	identity := repository.ReplyMessageBatchIdentity{CanonicalAccountID: 1, GroupCode: inbound.GroupCode, Namespace: "channel", AccountID: inbound.AccountID, ConversationID: conv}
	batchStore := repository.NewReplyMessageBatchRepositoryWithDB(f.database)
	if err := batchStore.Register(f.ctx, identity, int64(inbound.ID)); err != nil {
		t.Fatal(err)
	}
	if err := f.database.Create(&model.ConversationMessageDisposition{
		TenantID: 1, GroupCode: inbound.GroupCode, ChannelAccountID: 1, ConversationID: conv,
		MessageID: inbound.MsgID, MessageCursor: inbound.MsgID, BusLLMSessionIDBlind: conv,
		Status: model.ConversationDispositionSkipped, Reason: "no_reply",
	}).Error; err != nil {
		t.Fatal(err)
	}
	newInbound := model.MessageHub{
		TenantID: 1, GroupCode: inbound.GroupCode, AccountID: inbound.AccountID, ConversationID: conv,
		MsgID: "new-arrival", SenderID: inbound.SenderID, Direction: "inbound", Content: "new question",
		SentAt: time.Now().Add(time.Second), Extra: model.JSONMap{"account_namespace": "channel"},
	}
	f.worker.store = &failingReplyTerminalStore{AIReplyRecoveryRepository: f.store, afterTerminalCheck: func() {
		if err := f.database.Create(&newInbound).Error; err != nil {
			t.Fatal(err)
		}
		if err := batchStore.Register(f.ctx, identity, int64(newInbound.ID)); err != nil {
			t.Fatal(err)
		}
	}}
	f.seedTask(t, conv)
	if _, err := f.worker.RunTenant(f.ctx); err != nil {
		t.Fatal(err)
	}
	var receipts []model.ReplyMessageReceipt
	if err := f.database.Order("hub_id").Find(&receipts).Error; err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 2 || receipts[0].HubID != int64(inbound.ID) || receipts[0].State != "skipped" || receipts[1].HubID != int64(newInbound.ID) || receipts[1].State != "pending" {
		t.Fatalf("terminal closure must preserve the new receipt: %+v", receipts)
	}
	if f.trigger.called != 0 {
		t.Fatal("terminal closure must not generate")
	}
}

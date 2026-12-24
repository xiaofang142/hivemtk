package service

import (
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func (f *replyIngressFixture) requireReplySource(t *testing.T, sourceID string) {
	t.Helper()
	trigger := f.trigger
	if trigger.called != 1 || trigger.lastEventID == "" || trigger.lastEventID == sourceID {
		t.Fatalf("应以独立事件号触发一次生成，实际触发 %d 次", trigger.called)
	}
	source := newInboundHubMessage(trigger.lastChannel, trigger.lastAccount, trigger.lastConv, trigger.lastCust, trigger.lastContent, trigger.lastEventID, trigger.lastMeta)
	if source.MsgID != sourceID {
		t.Fatal("回复来源未指向已登记的原入站消息")
	}
	stored, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, source.GroupCode, source.AccountID, source.ConversationID, source.MsgID)
	if err != nil || stored == nil || stored.SenderID != source.SenderID || stored.Extra["account_namespace"] != source.Extra["account_namespace"] {
		t.Fatalf("无法按回复来源定位同一发送者及账号范围内的入站，错误 %v", err)
	}
}

func TestInboxReplySource_MergedBatch(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc-1")
	first := f.inbound("batch-source", "batch-conversation", "合成咨询一", time.Now().Add(-time.Second))
	second := f.inbound("batch-next", first.ConversationID, "合成咨询二", time.Now())
	result, err := f.svc.HandleIngressBatch(f.ctx, []*model.MessageEvent{first, second})
	if err != nil || !result.TriggeredAI || f.trigger.lastContent != first.Content+"\n"+second.Content {
		t.Fatalf("两条入站应合并触发，错误 %v", err)
	}
	f.requireReplySource(t, first.EventID)
	f.requireClaim(t, first.EventID)
}

func TestInboxReplySource_Recheck(t *testing.T) {
	f := newReplyIngressFixture(t, "douyin", "acc-1")
	event := f.inbound("recheck-source", "recheck-conversation", "合成咨询", time.Now())
	f.registerInbound(t, event)
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, event.ConversationID, "", f.scope)
	f.requireReplySource(t, event.EventID)
	f.requireClaim(t, event.EventID)
}

func TestInboxReplySource_Recovery(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	const conversation = "recover-source"
	first := f.inbound("first-counted", conversation, "合成咨询", time.Now().Add(-time.Second))
	first.SenderID = "cust-1"
	f.registerInbound(t, first)
	f.seedInbound(t, conversation, time.Now(), nil)
	f.seedTask(t, conversation)
	if handled, err := f.worker.RunTenant(f.ctx); err != nil || handled != 1 {
		t.Fatalf("应处理一次恢复任务，实际 %d，错误 %v", handled, err)
	}
	f.requireReplySource(t, "in-"+conversation)
	f.requireClaim(t, first.EventID)
}

func TestInboxReplySource_RecoveryWaitsForActiveLease(t *testing.T) {
	f := newAIReplyRecoveryFixture(t)
	const conversation = "recover-active"
	event := f.inbound("active-source", conversation, "合成咨询", time.Now())
	f.registerInbound(t, event)
	owned, err := f.svc.claimReplyMessageBatch(f.ctx, event)
	if err != nil || owned == nil {
		t.Fatalf("首个处理者认领失败，错误 %v", err)
	}
	recorder := &fakeAIReplyRecoveryRecorder{}
	f.svc.SetAIReplyRecoveryRecorder(recorder)
	if result := f.svc.triggerAIForEvent(f.ctx, event); result != aiTriggerBatchBusy || len(recorder.snapshot()) != 0 || f.trigger.called != 0 {
		t.Fatal("实时入口遇到有效租约应跳过，不应重复生成或登记补偿")
	}
	f.seedTask(t, conversation)
	started := time.Now()
	if handled, err := f.worker.RunTenant(f.ctx); err != nil || handled != 1 {
		t.Fatalf("应处理一次恢复任务，实际 %d，错误 %v", handled, err)
	}
	row := f.loadRow(t, conversation)
	if f.trigger.called != 0 || row.Status != model.AIReplyRecoveryRetry || row.LastError != "reply_message_batch_busy" || !row.NextAttemptAt.After(started) {
		t.Fatalf("有效租约下应等待重试，触发 %d 次，状态 %s", f.trigger.called, row.Status)
	}
	if err := owned.release(f.ctx); err != nil {
		t.Fatalf("原认领应仍可释放，错误 %v", err)
	}
	due, err := f.store.ClaimDue(f.ctx, row.NextAttemptAt, aiReplyRecoveryClaimLease, 1)
	if err != nil || len(due) != 1 || due[0].ID != row.ID {
		t.Fatalf("租约释放后原任务应可按计划认领，错误 %v", err)
	}
	if err := f.worker.recover(f.ctx, &due[0]); err != nil {
		t.Fatal(err)
	}
	f.requireReplySource(t, event.EventID)
	claim := f.requireClaim(t, event.EventID)
	if claim.batch.BatchID != owned.batch.BatchID || claim.batch.LeaseToken == owned.batch.LeaseToken {
		t.Fatal("重试应以新租约接续原批次")
	}
}

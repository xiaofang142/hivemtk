package service

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func newRecheckHistoryFixture(t *testing.T) (*replyIngressFixture, *model.MessageHub, *model.MessageHub) {
	t.Helper()
	f := newReplyIngressFixtureWithDB(t, testutil.NewTestDB, "douyin", "acc1", &model.TenantConfigParam{}, &model.AIReplyRecovery{},
		&model.MessageTrace{}, &model.ConversationMessageDisposition{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{})
	t.Cleanup(func() {
		for _, record := range []any{&model.TenantConfigParam{}, &model.AgentWorkFailure{}, &model.AgentQualityReview{}} {
			if err := f.database.WithContext(tenant.OnlyTenant(f.ctx, 1)).Where("tenant_id = ?", 1).Delete(record).Error; err != nil {
				t.Errorf("清理 recheck 合成租户的 %T 失败：%v", record, err)
			}
		}
	})
	conversation := "recheck-history"
	f.registerInbound(t, f.inbound("fifo-count", conversation, "较早计数消息", time.Now().Add(-time.Minute)))
	f.registerInbound(t, f.inbound("actual-source", conversation, "实际最新来源", time.Now().Add(-time.Second)))
	old, err := f.svc.hubRepo.GetByEventIDInScope(f.ctx, f.scope.GroupCode, f.scope.AccountID, conversation, "fifo-count")
	if err != nil {
		t.Fatal(err)
	}
	latest, err := f.svc.hubRepo.GetLastInboundInScope(f.ctx, f.scope.GroupCode, f.scope.AccountID, conversation)
	if err != nil {
		t.Fatal(err)
	}
	return f, old, latest
}

func setRecheckHistoryBoundary(t *testing.T, f *replyIngressFixture, value string) {
	t.Helper()
	if err := f.database.WithContext(f.ctx).Create(&model.TenantConfigParam{TenantID: 1, Group: "smart_cs", Key: "reply_recovery_history_boundary", Value: value}).Error; err != nil {
		t.Fatal(err)
	}
}

func requireRecheckHistoryReceipt(t *testing.T, f *replyIngressFixture, source *model.MessageHub, state string) {
	t.Helper()
	var receipt model.ReplyMessageReceipt
	if err := f.database.WithContext(f.ctx).Where("tenant_id = ? AND hub_id = ?", source.TenantID, source.ID).Take(&receipt).Error; err != nil || receipt.State != state || receipt.BatchID != "" {
		t.Fatalf("来源 %d 收据应为 %s 且无批次：%+v %v", source.ID, state, receipt, err)
	}
}

func TestRecheckHistory_ReviewedActualSourceCannotUseOldPending(t *testing.T) {
	f, old, latest := newRecheckHistoryFixture(t)
	setRecheckHistoryBoundary(t, f, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, latest.ID))
	store := repository.NewAIReplyRecoveryRepository(f.database)
	if isolated, err := store.IsolateHistoryReplySource(f.ctx, nil, latest, time.Now()); err != nil || !isolated {
		t.Fatalf("预置来源复核失败：%v %v", isolated, err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, latest.ConversationID, "", f.scope)
	if f.trigger.called != 0 {
		t.Fatalf("review 实际来源不得使用旧 FIFO pending 生成：%d", f.trigger.called)
	}
	requireRecheckHistoryReceipt(t, f, old, "pending")
	requireRecheckHistoryReceipt(t, f, latest, "review")
	var recovery model.AIReplyRecovery
	if err := f.database.WithContext(f.ctx).Take(&recovery).Error; err != nil || recovery.Status != "review" || recovery.DeliveredAt != nil {
		t.Fatalf("未知来源不能收口为 delivered：%+v %v", recovery, err)
	}
}

func TestRecheckHistory_HoldInvalidAndReadErrorStopBeforeClaim(t *testing.T) {
	for _, scenario := range []string{"hold", "invalid", "read-error"} {
		t.Run(scenario, func(t *testing.T) {
			f, old, latest := newRecheckHistoryFixture(t)
			switch scenario {
			case "hold":
				setRecheckHistoryBoundary(t, f, `{"version":1,"phase":"hold","max_hub_id":"0"}`)
			case "invalid":
				setRecheckHistoryBoundary(t, f, `{}`)
			case "read-error":
				callback := "recheck_history_boundary_unavailable"
				if err := f.database.Callback().Query().Before("gorm:query").Register(callback, func(tx *gorm.DB) {
					if tx.Statement.Table == "tenant_config_params" {
						tx.AddError(errors.New("boundary unavailable"))
					}
				}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = f.database.Callback().Query().Remove(callback) })
			}
			f.svc.RecheckUnrepliedAndTrigger(f.ctx, latest.ConversationID, "", f.scope)
			if f.trigger.called != 0 {
				t.Fatalf("边界阻断或读取失败不得认领生成：%d", f.trigger.called)
			}
			requireRecheckHistoryReceipt(t, f, old, "pending")
			requireRecheckHistoryReceipt(t, f, latest, "pending")
		})
	}
}

func TestRecheckHistory_KnownTerminalClosesOnlyExactReceipt(t *testing.T) {
	f, old, latest := newRecheckHistoryFixture(t)
	setRecheckHistoryBoundary(t, f, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, latest.ID))
	if err := f.database.WithContext(f.ctx).Create(&model.MessageTrace{TenantID: latest.TenantID, GroupCode: latest.GroupCode,
		AccountID: latest.AccountID, ConversationID: latest.ConversationID, MsgID: latest.MsgID, Node: "ai_result", Status: "skipped",
		Output: `{"outcome":"handoff","send_accepted":false,"enqueued":false}`}).Error; err != nil {
		t.Fatal(err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, latest.ConversationID, "", f.scope)
	if f.trigger.called != 0 {
		t.Fatal("精确可信终态不能再次生成")
	}
	requireRecheckHistoryReceipt(t, f, latest, "skipped")
	requireRecheckHistoryReceipt(t, f, old, "pending")
	var failures int64
	if err := f.database.WithContext(f.ctx).Model(&model.AgentWorkFailure{}).Count(&failures).Error; err != nil || failures != 0 {
		t.Fatalf("可信终态不能作为未知历史隔离：%d %v", failures, err)
	}
}

func TestRecheckHistory_FutureSourceKeepsOldFIFOCounting(t *testing.T) {
	f, old, latest := newRecheckHistoryFixture(t)
	setRecheckHistoryBoundary(t, f, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, old.ID))
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, latest.ConversationID, "", f.scope)
	if f.trigger.called != 1 || f.trigger.lastContent != latest.Content || f.claim == nil || f.claim.batch == nil ||
		len(f.claim.batch.MessageIDs) != 1 || f.claim.batch.MessageIDs[0] != fmt.Sprint(old.ID) {
		t.Fatalf("未来实际来源应正常生成且允许旧 FIFO 计数：trigger=%+v claim=%+v", f.trigger, f.claim)
	}
	requireRecheckHistoryReceipt(t, f, latest, "pending")
}

func TestRecheckHistory_RunningRecoveryIsPreservedWithoutClaim(t *testing.T) {
	f, old, latest := newRecheckHistoryFixture(t)
	setRecheckHistoryBoundary(t, f, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, latest.ID))
	lease := time.Now().Add(time.Minute)
	row := model.AIReplyRecovery{TenantID: latest.TenantID, GroupCode: latest.GroupCode, AccountID: latest.AccountID,
		ConversationID: latest.ConversationID, OriginKey: "other-origin", Status: "running", ClaimToken: "worker-owns", Revision: 7, LeaseUntil: &lease}
	if err := f.database.WithContext(f.ctx).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, latest.ConversationID, "", f.scope)
	var after model.AIReplyRecovery
	if err := f.database.WithContext(f.ctx).Take(&after).Error; err != nil || after.Status != row.Status || after.ClaimToken != row.ClaimToken || after.Revision != row.Revision || after.OriginKey != row.OriginKey || f.trigger.called != 0 {
		t.Fatalf("无 worker claim 的 recheck 不能接管 running：%+v calls=%d %v", after, f.trigger.called, err)
	}
	requireRecheckHistoryReceipt(t, f, old, "pending")
	requireRecheckHistoryReceipt(t, f, latest, "pending")
}

func TestRecheckHistory_UnscopedFailedOutboundPathKeepsReview(t *testing.T) {
	f, old, latest := newRecheckHistoryFixture(t)
	setRecheckHistoryBoundary(t, f, fmt.Sprintf(`{"version":1,"phase":"frozen","max_hub_id":"%d"}`, latest.ID))
	if isolated, err := repository.NewAIReplyRecoveryRepository(f.database).IsolateHistoryReplySource(f.ctx, nil, latest, time.Now()); err != nil || !isolated {
		t.Fatalf("预置实际来源复核失败：%v %v", isolated, err)
	}
	f.svc.RecheckUnrepliedAndTrigger(f.ctx, latest.ConversationID, "")
	if f.trigger.called != 0 {
		t.Fatal("最终失败出站的无 scope 补触发路径不能绕过历史隔离")
	}
	requireRecheckHistoryReceipt(t, f, old, "pending")
	requireRecheckHistoryReceipt(t, f, latest, "review")
}

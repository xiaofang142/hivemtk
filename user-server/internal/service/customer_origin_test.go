package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

const customerOriginTestTenant uint = 18

func customerOriginTimePtr(value time.Time) *time.Time {
	copyValue := value
	return &copyValue
}

func customerOriginTestSetup(t *testing.T) (*gorm.DB, context.Context) {
	t.Helper()
	database := testutil.NewTestDB(t,
		&model.Customer{},
		&model.MessageHub{},
		&model.OperationLog{},
		&model.CustomerOriginRepairBatch{},
		&model.CustomerOriginRepairItem{},
	)
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	ctx := tenant.WithTenantID(context.Background(), customerOriginTestTenant)
	ctx = WithOperator(ctx, Operator{UserID: 91, Username: "origin-admin"})
	return database, ctx
}

func customerOriginTestScope() CustomerDataScope {
	return CustomerDataScope{UserID: 91, OperatorName: "origin-admin", AllAccounts: true}
}

func customerOriginTestSeedCustomer(t *testing.T, database *gorm.DB, ctx context.Context, customer *model.Customer) *model.Customer {
	t.Helper()
	if customer.TenantID == 0 {
		customer.TenantID = customerOriginTestTenant
	}
	if customer.Tags == "" {
		customer.Tags = "[]"
	}
	if customer.ChurnRisk == "" {
		customer.ChurnRisk = "low"
	}
	if err := database.WithContext(ctx).Create(customer).Error; err != nil {
		t.Fatalf("seed customer failed: %v", err)
	}
	return customer
}

func customerOriginTestSeedMessages(t *testing.T, database *gorm.DB, ctx context.Context, messages ...*model.MessageHub) {
	t.Helper()
	for _, message := range messages {
		if message.TenantID == 0 {
			message.TenantID = customerOriginTestTenant
		}
		if message.Direction == "" {
			message.Direction = "inbound"
		}
		if message.MsgType == "" {
			message.MsgType = "text"
		}
		if message.Content == "" {
			message.Content = "客户消息"
		}
		if err := database.WithContext(ctx).Create(message).Error; err != nil {
			t.Fatalf("seed message failed: %v", err)
		}
	}
}

func customerOriginTestWechatCustomer(id, senderID, accountID, conversationID, sourceMessageID string, firstTouch, lastTouch *time.Time) *model.Customer {
	return &model.Customer{
		ID: id, Name: "同名甲", UnifiedID: "wechat:" + senderID, WechatOpenID: senderID,
		SourceChannel: "wechat", SourceAccountID: accountID, SourceConversationID: conversationID,
		SourceMessageID: sourceMessageID, FirstTouchAt: firstTouch, LastTouchAt: lastTouch,
	}
}

func customerOriginTestInbound(platform, accountID, conversationID, msgID, senderID string, sentAt time.Time) *model.MessageHub {
	return &model.MessageHub{
		GroupCode: platform, AccountID: accountID, ConversationID: conversationID, MsgID: msgID,
		Direction: "inbound", SenderID: senderID, SenderName: "同名甲", SentAt: sentAt,
	}
}

func customerOriginTestRepairable(t *testing.T, database *gorm.DB, ctx context.Context, id, senderID, accountID, conversationID string, base time.Time) *model.Customer {
	t.Helper()
	staleFirst := base.Add(5 * time.Hour)
	staleLast := base.Add(-5 * time.Hour)
	customer := customerOriginTestSeedCustomer(t, database, ctx,
		customerOriginTestWechatCustomer(id, senderID, accountID, conversationID, "old-"+id, &staleFirst, &staleLast))
	older := customerOriginTestInbound("wechat", accountID, conversationID, "old-"+id, senderID, base.Add(time.Minute))
	newer := customerOriginTestInbound("wechat", accountID, conversationID, "new-"+id, senderID, base.Add(2*time.Hour))
	customerOriginTestSeedMessages(t, database, ctx, newer, older)
	return customer
}

func TestCustomerOriginPreviewFourScenarios(t *testing.T) {
	t.Run("time_reversed_two_inbound_is_repairable", func(t *testing.T) {
		database, ctx := customerOriginTestSetup(t)
		base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		wrongFirst := base.Add(2 * time.Hour)
		wrongLast := base.Add(30 * time.Minute)
		customer := customerOriginTestSeedCustomer(t, database, ctx,
			customerOriginTestWechatCustomer("cust-time", "wx-time", "acc-101", "conv-time", "msg-new", &wrongFirst, &wrongLast))
		earlier := customerOriginTestInbound("wechat", "acc-101", "conv-time", "msg-old", "wx-time", base.Add(time.Hour))
		earlier.OccurredAt = customerOriginTimePtr(base)
		later := customerOriginTestInbound("wechat", "acc-101", "conv-time", "msg-new", "wx-time", base.Add(2*time.Hour))
		customerOriginTestSeedMessages(t, database, ctx, later, earlier)
		svc := NewCustomerOriginRepairService()
		query := CustomerOriginRepairQuery{CustomerID: customer.ID}
		preview, err := svc.Preview(ctx, customerOriginTestScope(), query)
		if err != nil {
			t.Fatal(err)
		}
		if preview.Repairable != 1 || preview.Changed != 0 || preview.SourceComplete != 1 || preview.OriginalMessageMatched != 1 || preview.TimeTrusted != 0 || preview.StillMissing != 0 {
			t.Fatalf("unexpected preview counts: %+v", preview)
		}
		item := preview.Items[0]
		if item.Status != CustomerOriginStatusRepairable || item.Suggested == nil || len(item.Changes) != 3 {
			t.Fatalf("unexpected preview item: %+v", item)
		}
		if item.Evidence == nil || item.Evidence.MatchedMessageCount != 2 || item.Evidence.First.MessageID != "msg-old" || item.Evidence.First.TimeBasis != CustomerOriginTimeBasisOccurredAt || item.Evidence.Last.MessageID != "msg-new" || item.Evidence.Last.TimeBasis != CustomerOriginTimeBasisSentAt {
			t.Fatalf("unexpected evidence: %+v", item.Evidence)
		}
		var before model.Customer
		if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&before).Error; err != nil {
			t.Fatal(err)
		}
		if before.LastTouchAt == nil || !before.LastTouchAt.Equal(wrongLast) || before.SourceMessageID != "msg-new" || !before.FirstTouchAt.Equal(wrongFirst) {
			t.Fatalf("preview must not write customer: %+v", before)
		}
		execute, err := svc.Execute(ctx, customerOriginTestScope(), query)
		if err != nil {
			t.Fatal(err)
		}
		if execute.BatchID == "" || execute.Changed != 1 || execute.SkippedConcurrent != 0 || execute.Items[0].ApplicationStatus != "applied" {
			t.Fatalf("unexpected execute report: %+v", execute)
		}
		var after model.Customer
		if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after.SourceChannel != "wechat" || after.SourceAccountID != "acc-101" || after.SourceConversationID != "conv-time" || after.SourceMessageID != "msg-old" {
			t.Fatalf("source fields not repaired: %+v", after)
		}
		if after.FirstTouchAt == nil || !after.FirstTouchAt.Equal(base) || after.LastTouchAt == nil || !after.LastTouchAt.Equal(base.Add(2*time.Hour)) {
			t.Fatalf("touch times not repaired: first=%v last=%v", after.FirstTouchAt, after.LastTouchAt)
		}
		second, err := svc.Execute(ctx, customerOriginTestScope(), query)
		if err != nil {
			t.Fatal(err)
		}
		if second.BatchID != "" || second.Changed != 0 || second.Repairable != 0 || second.Unchanged != 1 || second.TimeTrusted != 1 || second.SourceComplete != 1 || second.OriginalMessageMatched != 1 {
			t.Fatalf("second execute must have zero diff: %+v", second)
		}
		var final model.Customer
		if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&final).Error; err != nil {
			t.Fatal(err)
		}
		if final.SourceMessageID != "msg-old" || !final.FirstTouchAt.Equal(base) || !final.LastTouchAt.Equal(base.Add(2*time.Hour)) {
			t.Fatalf("second execute changed customer: %+v", final)
		}
	})

	t.Run("cross_account_same_name_not_repaired", func(t *testing.T) {
		database, ctx := customerOriginTestSetup(t)
		base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		wrongFirst := base.Add(3 * time.Hour)
		wrongLast := base.Add(4 * time.Hour)
		customer := customerOriginTestSeedCustomer(t, database, ctx,
			customerOriginTestWechatCustomer("cust-cross", "wx-shared", "acc-a", "conv-a", "missing-msg", &wrongFirst, &wrongLast))
		foreign := customerOriginTestInbound("wechat", "acc-b", "conv-b", "msg-b", "wx-shared", base)
		customerOriginTestSeedMessages(t, database, ctx, foreign)
		svc := NewCustomerOriginRepairService()
		query := CustomerOriginRepairQuery{CustomerID: customer.ID}
		report, err := svc.Execute(ctx, customerOriginTestScope(), query)
		if err != nil {
			t.Fatal(err)
		}
		if report.Changed != 0 || report.MissingEvidence != 1 || report.Repairable != 0 || report.BatchID != "" || report.Items[0].Status != CustomerOriginStatusMissing || report.Items[0].ConflictReason != "no_valid_inbound_evidence" {
			t.Fatalf("cross account evidence must not be used: %+v", report)
		}
		var after model.Customer
		if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after.SourceAccountID != "acc-a" || after.SourceMessageID != "missing-msg" || !after.FirstTouchAt.Equal(wrongFirst) || !after.LastTouchAt.Equal(wrongLast) {
			t.Fatalf("cross account customer changed: %+v", after)
		}
	})

	t.Run("only_self_and_system_messages_missing_evidence", func(t *testing.T) {
		database, ctx := customerOriginTestSetup(t)
		base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		customer := customerOriginTestSeedCustomer(t, database, ctx,
			customerOriginTestWechatCustomer("cust-self", "wx-self", "acc-101", "conv-self", "", nil, nil))
		outbound := customerOriginTestInbound("wechat", "acc-101", "conv-self", "msg-out", "wx-self", base)
		outbound.Direction = "outbound"
		selfMessage := customerOriginTestInbound("wechat", "acc-101", "conv-self", "msg-self", "wx-self", base.Add(time.Minute))
		selfMessage.Extra = model.JSONMap{"sender_type": "self"}
		systemMessage := customerOriginTestInbound("wechat", "acc-101", "conv-self", "msg-system", "wx-self", base.Add(2*time.Minute))
		systemMessage.Extra = model.JSONMap{"sender_type": "system"}
		aiMessage := customerOriginTestInbound("wechat", "acc-101", "conv-self", "msg-ai", "wx-self", base.Add(3*time.Minute))
		aiMessage.IsAIReply = true
		deleted := customerOriginTestInbound("wechat", "acc-101", "conv-self", "msg-deleted", "wx-self", base.Add(4*time.Minute))
		deleted.DeletedAt = gorm.DeletedAt{Time: base, Valid: true}
		customerOriginTestSeedMessages(t, database, ctx, outbound, selfMessage, systemMessage, aiMessage, deleted)
		svc := NewCustomerOriginRepairService()
		report, err := svc.Execute(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
		if err != nil {
			t.Fatal(err)
		}
		if report.Changed != 0 || report.MissingEvidence != 1 || report.Repairable != 0 || report.StillMissing != 1 || report.Items[0].Evidence != nil || report.Items[0].ConflictReason != "no_valid_inbound_evidence" {
			t.Fatalf("self messages must not be evidence: %+v", report)
		}
		var after model.Customer
		if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after.SourceChannel != "wechat" || after.SourceConversationID != "conv-self" || after.SourceMessageID != "" || after.FirstTouchAt != nil || after.LastTouchAt != nil {
			t.Fatalf("self message customer changed: %+v", after)
		}
	})

	t.Run("source_conflict_skips_customer", func(t *testing.T) {
		database, ctx := customerOriginTestSetup(t)
		base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
		wrongFirst := base.Add(2 * time.Hour)
		wrongLast := base.Add(3 * time.Hour)
		customer := customerOriginTestSeedCustomer(t, database, ctx,
			customerOriginTestWechatCustomer("cust-conflict", "wx-conflict", "acc-101", "conv-conflict", "msg-conflict", &wrongFirst, &wrongLast))
		conflictSource := customerOriginTestInbound("wechat", "acc-101", "conv-conflict", "msg-conflict", "wx-other", base.Add(-time.Hour))
		validMessage := customerOriginTestInbound("wechat", "acc-101", "conv-conflict", "msg-valid", "wx-conflict", base)
		customerOriginTestSeedMessages(t, database, ctx, conflictSource, validMessage)
		svc := NewCustomerOriginRepairService()
		report, err := svc.Execute(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
		if err != nil {
			t.Fatal(err)
		}
		if report.Changed != 0 || report.Conflict != 1 || report.Repairable != 0 || report.SourceComplete != 1 || report.OriginalMessageMatched != 0 || report.Items[0].Status != CustomerOriginStatusConflict || report.Items[0].ConflictReason != "source_message_conflict" {
			t.Fatalf("source conflict must be reported and skipped: %+v", report)
		}
		var after model.Customer
		if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&after).Error; err != nil {
			t.Fatal(err)
		}
		if after.SourceMessageID != "msg-conflict" || !after.FirstTouchAt.Equal(wrongFirst) || !after.LastTouchAt.Equal(wrongLast) {
			t.Fatalf("source conflict customer changed: %+v", after)
		}
	})
}

func TestCustomerOriginTimeBasisPriorityAndStableRowOrder(t *testing.T) {
	database, ctx := customerOriginTestSetup(t)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	customer := customerOriginTestSeedCustomer(t, database, ctx,
		customerOriginTestWechatCustomer("cust-basis", "wx-basis", "acc-101", "conv-basis", "msg-missing", nil, nil))
	createdOnly := customerOriginTestInbound("wechat", "acc-101", "conv-basis", "msg-created", "wx-basis", time.Time{})
	createdOnly.CreatedAt = base.Add(time.Minute)
	sent := customerOriginTestInbound("wechat", "acc-101", "conv-basis", "msg-sent", "wx-basis", base.Add(2*time.Minute))
	occurredFirst := customerOriginTestInbound("wechat", "acc-101", "conv-basis", "msg-occurred-1", "wx-basis", base.Add(20*time.Minute))
	occurredFirst.OccurredAt = customerOriginTimePtr(base.Add(3 * time.Minute))
	occurredSecond := customerOriginTestInbound("wechat", "acc-101", "conv-basis", "msg-occurred-2", "wx-basis", base.Add(21*time.Minute))
	occurredSecond.OccurredAt = customerOriginTimePtr(base.Add(3 * time.Minute))
	customerOriginTestSeedMessages(t, database, ctx, createdOnly, sent, occurredFirst, occurredSecond)
	svc := NewCustomerOriginRepairService()
	report, err := svc.Preview(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
	if err != nil {
		t.Fatal(err)
	}
	if report.Repairable != 1 || report.SourceComplete != 1 || report.OriginalMessageMatched != 0 || len(report.Items) != 1 {
		t.Fatalf("unexpected basis preview: %+v", report)
	}
	item := report.Items[0]
	if item.Evidence == nil || item.Evidence.MatchedMessageCount != 4 || item.Evidence.First.MessageID != "msg-created" || item.Evidence.First.TimeBasis != CustomerOriginTimeBasisCreatedAt || item.Evidence.Last.MessageID != "msg-occurred-2" || item.Evidence.Last.TimeBasis != CustomerOriginTimeBasisOccurredAt {
		t.Fatalf("unexpected time basis evidence: %+v", item.Evidence)
	}
	if item.Suggested == nil || item.Suggested.SourceMessageID != "msg-created" || !item.Suggested.FirstTouchAt.Equal(base.Add(time.Minute)) || !item.Suggested.LastTouchAt.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("unexpected time basis suggestion: %+v", item.Suggested)
	}
}

func TestCustomerOriginExecuteRequestIDIdempotent(t *testing.T) {
	database, ctx := customerOriginTestSetup(t)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	customer := customerOriginTestRepairable(t, database, ctx, "cust-idem", "wx-idem", "acc-101", "conv-idem", base)
	svc := NewCustomerOriginRepairService()
	query := CustomerOriginRepairQuery{CustomerID: customer.ID, RequestID: "origin-req-1"}
	first, err := svc.Execute(ctx, customerOriginTestScope(), query)
	if err != nil {
		t.Fatal(err)
	}
	if first.BatchID == "" || first.Changed != 1 {
		t.Fatalf("first execute failed: %+v", first)
	}
	second, err := svc.Execute(ctx, customerOriginTestScope(), query)
	if err != nil {
		t.Fatal(err)
	}
	if second.BatchID != first.BatchID || second.Changed != 1 {
		t.Fatalf("same request id must return stored result: %+v", second)
	}
	var batchCount int64
	if err := database.WithContext(ctx).Model(&model.CustomerOriginRepairBatch{}).Count(&batchCount).Error; err != nil || batchCount != 1 {
		t.Fatalf("request id must create one batch: count=%d err=%v", batchCount, err)
	}
	preview, err := svc.Preview(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
	if err != nil || preview.Repairable != 0 || preview.Unchanged != 1 || preview.Changed != 0 {
		t.Fatalf("preview after execute must have zero diff: %+v err=%v", preview, err)
	}
}

func TestCustomerOriginRollbackRestoresOnlyUnchangedAndIsIdempotent(t *testing.T) {
	database, ctx := customerOriginTestSetup(t)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	customerA := customerOriginTestRepairable(t, database, ctx, "cust-rb-a", "wx-rb-a", "acc-101", "conv-rb-a", base)
	customerB := customerOriginTestRepairable(t, database, ctx, "cust-rb-b", "wx-rb-b", "acc-101", "conv-rb-b", base)
	svc := NewCustomerOriginRepairService()
	executed, err := svc.Execute(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if executed.BatchID == "" || executed.Changed != 2 || executed.Scanned != 2 {
		t.Fatalf("unexpected execute result: %+v", executed)
	}
	manualTime := base.Add(9 * time.Hour)
	if err := database.WithContext(ctx).Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", customerOriginTestTenant, customerB.ID).Update("last_touch_at", manualTime).Error; err != nil {
		t.Fatal(err)
	}
	rolledBack, err := svc.Rollback(ctx, customerOriginTestScope(), executed.BatchID, "误修回退")
	if err != nil {
		t.Fatal(err)
	}
	if rolledBack.RolledBack != 1 || rolledBack.RollbackSkipped != 1 || rolledBack.AlreadyRolledBack {
		t.Fatalf("unexpected rollback result: %+v", rolledBack)
	}
	var afterA, afterB model.Customer
	if err := database.WithContext(ctx).Where("id = ?", customerA.ID).First(&afterA).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Where("id = ?", customerB.ID).First(&afterB).Error; err != nil {
		t.Fatal(err)
	}
	if afterA.SourceMessageID != "old-"+customerA.ID || afterA.FirstTouchAt == nil || afterA.FirstTouchAt.Equal(base.Add(time.Minute)) || afterA.LastTouchAt == nil || afterA.LastTouchAt.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("unchanged customer should be restored: %+v", afterA)
	}
	if afterB.LastTouchAt == nil || !afterB.LastTouchAt.Equal(manualTime) || afterB.FirstTouchAt == nil || !afterB.FirstTouchAt.Equal(base.Add(time.Minute)) {
		t.Fatalf("concurrently updated customer must not be overwritten: %+v", afterB)
	}
	detail, err := svc.GetBatch(ctx, customerOriginTestScope(), executed.BatchID)
	if err != nil {
		t.Fatal(err)
	}
	statusByCustomer := map[string]*model.CustomerOriginRepairItem{}
	for _, item := range detail.Items {
		statusByCustomer[item.CustomerID] = item
	}
	if statusByCustomer[customerA.ID].Status != "rolled_back" || statusByCustomer[customerB.ID].Status != "rollback_skipped" || statusByCustomer[customerB.ID].RollbackReason != "current_value_mismatch" {
		t.Fatalf("unexpected persisted rollback statuses: %+v", detail.Items)
	}
	manualAfterUndo := base.Add(11 * time.Hour)
	if err := database.WithContext(ctx).Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", customerOriginTestTenant, customerA.ID).Update("first_touch_at", manualAfterUndo).Error; err != nil {
		t.Fatal(err)
	}
	again, err := svc.Rollback(ctx, customerOriginTestScope(), executed.BatchID, "重复撤销")
	if err != nil {
		t.Fatal(err)
	}
	if !again.AlreadyRolledBack || again.RolledBack != 0 || again.RollbackSkipped != 0 {
		t.Fatalf("repeat rollback must be idempotent: %+v", again)
	}
	var afterAgain model.Customer
	if err := database.WithContext(ctx).Where("id = ?", customerA.ID).First(&afterAgain).Error; err != nil {
		t.Fatal(err)
	}
	if afterAgain.FirstTouchAt == nil || !afterAgain.FirstTouchAt.Equal(manualAfterUndo) {
		t.Fatalf("repeat rollback must not overwrite later data: %+v", afterAgain)
	}
	var logs []model.OperationLog
	if err := database.WithContext(ctx).Where("action = ?", customerOriginActionRollback).Find(&logs).Error; err != nil || len(logs) < 2 {
		t.Fatalf("rollback audit missing: count=%d err=%v", len(logs), err)
	}
}

func TestCustomerOriginExecuteSkipsConcurrentUpdateAndAudits(t *testing.T) {
	database, ctx := customerOriginTestSetup(t)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	customer := customerOriginTestRepairable(t, database, ctx, "cust-concurrent", "wx-concurrent", "acc-101", "conv-concurrent", base)
	svc := NewCustomerOriginRepairService()
	concurrentTime := base.Add(8 * time.Hour)
	fired := false
	callbackName := "customer_origin_test_concurrent_update"
	if err := database.Callback().Update().Before("gorm:update").Register(callbackName, func(tx *gorm.DB) {
		if fired || tx.Statement == nil || tx.Statement.Table != "customers" {
			return
		}
		fired = true
		if err := database.WithContext(ctx).Model(&model.Customer{}).
			Where("tenant_id = ? AND id = ?", customerOriginTestTenant, customer.ID).
			UpdateColumn("first_touch_at", concurrentTime).Error; err != nil {
			tx.AddError(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer database.Callback().Update().Remove(callbackName)
	report, err := svc.Execute(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
	if err != nil {
		t.Fatal(err)
	}
	if report.BatchID == "" || report.Changed != 0 || report.SkippedConcurrent != 1 || report.Items[0].ApplicationStatus != "skipped_concurrent" || report.Items[0].ApplicationReason != "concurrent_update" {
		t.Fatalf("concurrent update must be skipped: %+v", report)
	}
	var after model.Customer
	if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.FirstTouchAt == nil || !after.FirstTouchAt.Equal(concurrentTime) || after.SourceMessageID != "old-"+customer.ID {
		t.Fatalf("concurrent customer data overwritten: %+v", after)
	}
	items, err := svc.repo.ListItems(ctx, report.BatchID)
	if err != nil || len(items) != 1 || items[0].Status != "skipped_concurrent" || items[0].Reason != "concurrent_update" {
		t.Fatalf("skipped item not recorded: items=%+v err=%v", items, err)
	}
	var log model.OperationLog
	if err := database.WithContext(ctx).Where("action = ? AND resource_id = ?", customerOriginActionExecute, report.BatchID).First(&log).Error; err != nil {
		t.Fatalf("execute audit missing: %v", err)
	}
	var outcome crmOperationOutcome
	if err := json.Unmarshal([]byte(log.Detail), &outcome); err != nil || outcome.Success == nil || !*outcome.Success || !strings.Contains(outcome.Summary, "skipped=1") {
		t.Fatalf("unexpected execute audit detail: %s err=%v", log.Detail, err)
	}
}

func TestCustomerOriginExecuteAndRollbackFailureAudits(t *testing.T) {
	database, ctx := customerOriginTestSetup(t)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	customer := customerOriginTestRepairable(t, database, ctx, "cust-failure", "wx-failure", "acc-101", "conv-failure", base)
	svc := NewCustomerOriginRepairService()
	createCallback := "customer_origin_test_fail_batch_create"
	if err := database.Callback().Create().Before("gorm:create").Register(createCallback, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "customer_origin_repair_batches" {
			tx.AddError(errors.New("injected batch create failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Execute(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
	database.Callback().Create().Remove(createCallback)
	if err == nil || !strings.Contains(err.Error(), "injected batch create failure") {
		t.Fatalf("execute failure not propagated: %v", err)
	}
	var customerAfterFailure model.Customer
	if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&customerAfterFailure).Error; err != nil {
		t.Fatal(err)
	}
	if customerAfterFailure.SourceMessageID != "old-"+customer.ID || !customerAfterFailure.FirstTouchAt.Equal(base.Add(5*time.Hour)) {
		t.Fatalf("failed execute must roll back customer: %+v", customerAfterFailure)
	}
	var batchCount, itemCount int64
	if err := database.WithContext(ctx).Model(&model.CustomerOriginRepairBatch{}).Count(&batchCount).Error; err != nil || batchCount != 0 {
		t.Fatalf("failed execute must not keep batch: count=%d err=%v", batchCount, err)
	}
	if err := database.WithContext(ctx).Model(&model.CustomerOriginRepairItem{}).Count(&itemCount).Error; err != nil || itemCount != 0 {
		t.Fatalf("failed execute must not keep items: count=%d err=%v", itemCount, err)
	}
	var failedLog model.OperationLog
	if err := database.WithContext(ctx).Where("action = ? AND resource_id = ''", customerOriginActionExecute).Order("id DESC").First(&failedLog).Error; err != nil {
		t.Fatalf("failed execute audit missing: %v", err)
	}
	var outcome crmOperationOutcome
	if err := json.Unmarshal([]byte(failedLog.Detail), &outcome); err != nil || outcome.Success == nil || *outcome.Success || !strings.Contains(outcome.Summary, "error=") {
		t.Fatalf("failed execute audit invalid: %s err=%v", failedLog.Detail, err)
	}
	executed, err := svc.Execute(ctx, customerOriginTestScope(), CustomerOriginRepairQuery{CustomerID: customer.ID})
	if err != nil || executed.Changed != 1 {
		t.Fatalf("retry execute failed: %+v err=%v", executed, err)
	}
	updateCallback := "customer_origin_test_fail_restore"
	if err := database.Callback().Update().Before("gorm:update").Register(updateCallback, func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "customers" {
			tx.AddError(fmt.Errorf("injected restore failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, rollbackErr := svc.Rollback(ctx, customerOriginTestScope(), executed.BatchID, "注入失败")
	database.Callback().Update().Remove(updateCallback)
	if rollbackErr == nil || !strings.Contains(rollbackErr.Error(), "injected restore failure") {
		t.Fatalf("rollback failure not propagated: %v", rollbackErr)
	}
	var afterFailedRollback model.Customer
	if err := database.WithContext(ctx).Where("id = ?", customer.ID).First(&afterFailedRollback).Error; err != nil {
		t.Fatal(err)
	}
	if afterFailedRollback.SourceMessageID != "old-"+customer.ID || afterFailedRollback.FirstTouchAt == nil || !afterFailedRollback.FirstTouchAt.Equal(base.Add(time.Minute)) || afterFailedRollback.LastTouchAt == nil || !afterFailedRollback.LastTouchAt.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("failed rollback must roll back restore: %+v", afterFailedRollback)
	}
	var rollbackFailLog model.OperationLog
	if err := database.WithContext(ctx).Where("action = ? AND resource_id = ?", customerOriginActionRollback, executed.BatchID).Order("id DESC").First(&rollbackFailLog).Error; err != nil {
		t.Fatalf("failed rollback audit missing: %v", err)
	}
	if err := json.Unmarshal([]byte(rollbackFailLog.Detail), &outcome); err != nil || outcome.Success == nil || *outcome.Success {
		t.Fatalf("failed rollback audit invalid: %s err=%v", rollbackFailLog.Detail, err)
	}
	rollback, err := svc.Rollback(ctx, customerOriginTestScope(), executed.BatchID, "恢复重试")
	if err != nil || rollback.RolledBack != 1 || rollback.RollbackSkipped != 0 {
		t.Fatalf("rollback retry failed: %+v err=%v", rollback, err)
	}
}

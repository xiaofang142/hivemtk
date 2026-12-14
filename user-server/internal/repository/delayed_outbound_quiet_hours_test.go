package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/pkg/tracing"

	"gorm.io/gorm"
)

func quietHoursReplayDB(t *testing.T) *gorm.DB {
	t.Helper()
	return testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{}, &model.ReplyMessageScope{}, &model.ReplyMessageReceipt{}, &model.ReplyMessageBatch{})
}

func seedQuietHoursReplySource(t *testing.T, database *gorm.DB, task *model.DelayedOutboundReply, age time.Duration) model.MessageHub {
	t.Helper()
	ctx := tenant.OnlyTenant(context.Background(), task.TenantID)
	sourceID := "in-" + task.CorrelationID
	sentAt := time.Now().Add(-age).Truncate(time.Microsecond)
	turnID := tracing.BusinessTurnID(task.TenantID, task.Platform, task.AccountID, task.ConversationID, sourceID)
	source := model.MessageHub{
		TenantID: task.TenantID, Platform: task.Platform, AccountID: task.AccountID, ConversationID: task.ConversationID,
		MsgID: sourceID, Direction: "inbound", Status: "received", MsgType: "text", SenderID: task.SenderID,
		SentAt: sentAt, CreatedAt: sentAt, IsGroup: task.IsGroup, GroupID: task.GroupID,
		Extra: model.JSONMap{"account_namespace": "channel", "turn_id": turnID},
	}
	if err := database.WithContext(ctx).Create(&source).Error; err != nil {
		t.Fatal(err)
	}
	task.Origin = "human"
	if task.HubExtra == nil {
		task.HubExtra = model.JSONMap{}
	}
	for key, value := range (model.JSONMap{
		"account_namespace": "channel", "turn_id": turnID, "source_message_id": sourceID, "source_direction": "inbound",
		"canonical_outbound": true, "origin": task.Origin, "correlation_id": task.CorrelationID,
	}) {
		task.HubExtra[key] = value
	}
	row := model.MessageHub{
		TenantID: task.TenantID, Platform: task.Platform, AccountID: task.AccountID, ConversationID: task.ConversationID,
		MsgID: task.Platform + "-out-" + task.CorrelationID, Direction: "outbound", Status: "pending", MsgType: "text",
		SenderID: task.AccountID, ReceiverID: task.SenderID, Content: task.Content, IsGroup: task.IsGroup, GroupID: task.GroupID,
		SentAt: time.Now(), Extra: task.HubExtra,
	}
	if err := database.WithContext(ctx).Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row
}

func TestDelayedOutboundDeliveryPredicateRequiresReleasedCurrentReply(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{})
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	rows := []model.MessageHub{
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "predicate-account", ConversationID: "predicate-ordinary", MsgID: "predicate-ordinary", Direction: "outbound", Status: "pending", Extra: model.JSONMap{"correlation_id": "predicate-ordinary"}},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "predicate-account", ConversationID: "predicate-held", MsgID: "predicate-held", Direction: "outbound", Status: "pending", Extra: model.JSONMap{"correlation_id": "predicate-held", "quiet_hours_hold": true}},
	}
	if err := database.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{model.DelayedStatusPending, model.DelayedStatusSending, model.DelayedStatusUnknown, model.DelayedStatusSuperseded, model.DelayedStatusFailed} {
		rec := model.DelayedOutboundReply{
			TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "predicate-account",
			ConversationID: "predicate-" + status, CorrelationID: "predicate-" + status,
			Kind: model.DelayedKindSendRetry, Status: status, SendAt: time.Now(),
		}
		row := model.MessageHub{
			TenantID: tenant.DefaultTenantID, Platform: rec.Platform, AccountID: rec.AccountID,
			ConversationID: rec.ConversationID, MsgID: rec.CorrelationID, Direction: "outbound",
			Status: "pending", Extra: model.JSONMap{"correlation_id": rec.CorrelationID},
		}
		if err := database.WithContext(ctx).Create(&rec).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.WithContext(ctx).Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	sentTask := model.DelayedOutboundReply{
		TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "predicate-account",
		ConversationID: "predicate-released", CorrelationID: "predicate-released",
		Kind: model.DelayedKindQuietHours, Status: model.DelayedStatusSent, SendAt: time.Now(),
	}
	sentRow := model.MessageHub{
		TenantID: tenant.DefaultTenantID, Platform: sentTask.Platform, AccountID: sentTask.AccountID,
		ConversationID: sentTask.ConversationID, MsgID: sentTask.CorrelationID, Direction: "outbound",
		Status: "pending", Extra: model.JSONMap{"correlation_id": sentTask.CorrelationID},
	}
	if err := database.WithContext(ctx).Create(&sentTask).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&sentRow).Error; err != nil {
		t.Fatal(err)
	}
	for _, testCase := range []struct {
		conversationID string
		wantEligible   bool
	}{
		{conversationID: "predicate-ordinary", wantEligible: true},
		{conversationID: "predicate-held", wantEligible: false},
		{conversationID: "predicate-pending", wantEligible: false},
		{conversationID: "predicate-sending", wantEligible: false},
		{conversationID: "predicate-unknown", wantEligible: false},
		{conversationID: "predicate-superseded", wantEligible: false},
		{conversationID: "predicate-failed", wantEligible: false},
		{conversationID: "predicate-released", wantEligible: true},
	} {
		var count int64
		err := database.WithContext(ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND direction = 'outbound' AND status = 'pending'",
				tenant.DefaultTenantID, "douyin", "predicate-account", testCase.conversationID).
			Where(outboundDeliveryPredicate("")).
			Where(delayedOutboundDeliveryPredicate("")).Count(&count).Error
		if err != nil {
			t.Fatalf("check eligibility %q: %v", testCase.conversationID, err)
		}
		if (count == 1) != testCase.wantEligible {
			t.Errorf("conversation %q eligibility = %v, want %v", testCase.conversationID, count == 1, testCase.wantEligible)
		}
	}
}

func TestDelayedOutboundReplayClaimsRequireKnownIntent(t *testing.T) {
	database := quietHoursReplayDB(t)
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	now := time.Now()
	rows := []model.DelayedOutboundReply{
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "quiet-marked", SenderID: "customer", CorrelationID: "quiet-marked", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "quiet-unmarked", SenderID: "customer", CorrelationID: "quiet-unmarked", Kind: model.DelayedKindQuietHours, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "retry-marked", SenderID: "customer", CorrelationID: "retry-marked", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "unknown-kind", SenderID: "customer", CorrelationID: "unknown-kind", Kind: "unknown", HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "missing-correlation", SenderID: "customer", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "legacy", SenderID: "customer", CorrelationID: "legacy", HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "missing-sender", CorrelationID: "missing-sender", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "blank-correlation", SenderID: "customer", CorrelationID: "  ", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "held-retry", SenderID: "customer", CorrelationID: "held-retry", Kind: model.DelayedKindSendRetry, HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "missing-group", IsGroup: true, SenderID: "customer", CorrelationID: "missing-group", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "unknown", SenderID: "customer", CorrelationID: "unknown", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusUnknown, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "superseded", SenderID: "customer", CorrelationID: "superseded", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusSuperseded, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "unknown", SenderID: "customer", CorrelationID: "unknown", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "superseded", SenderID: "customer", CorrelationID: "superseded", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "expired", SenderID: "customer", CorrelationID: "expired", Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: now.Add(-25 * time.Hour)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "sealed", SenderID: "customer", CorrelationID: "sealed", Kind: model.DelayedKindSendRetry, HubExtra: model.JSONMap{"delivery_state": "sealed"}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "partial", SenderID: "customer", CorrelationID: "partial", Kind: model.DelayedKindSendRetry, HubExtra: model.JSONMap{"partial": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "history", SenderID: "customer", CorrelationID: "history", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true, "sagex": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "unknown-direction", SenderID: "customer", CorrelationID: "unknown-direction", Kind: model.DelayedKindSendRetry, HubExtra: model.JSONMap{"direction_observed": "unknown"}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "old-lease", SenderID: "customer", CorrelationID: "old-lease", Kind: model.DelayedKindSendRetry, ClaimToken: "stale", Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "no-source", SenderID: "customer", CorrelationID: "no-source", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
		{TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "replay-policy-account", ConversationID: "overnight", SenderID: "customer", CorrelationID: "overnight", Kind: model.DelayedKindQuietHours, HubExtra: model.JSONMap{"quiet_hours_hold": true}, Status: model.DelayedStatusPending, SendAt: now.Add(-time.Minute)},
	}
	for index := range rows {
		task := &rows[index]
		if err := setMessageCreationTime(database.WithContext(ctx), &task.CreatedAt); err != nil {
			t.Fatal(err)
		}
		if task.Status != model.DelayedStatusPending || task.ConversationID == "no-source" {
			continue
		}
		age := time.Minute
		if task.ConversationID == "overnight" {
			age = 8 * time.Hour
		}
		seedQuietHoursReplySource(t, database, task, age)
	}
	if err := database.WithContext(ctx).Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	legacyID := rows[5].ID
	if err := database.WithContext(ctx).Model(&model.DelayedOutboundReply{}).Where("id = ?", legacyID).Update("kind", "").Error; err != nil {
		t.Fatal(err)
	}

	ids, err := repository.PluckDueIDs(ctx, now, 20)
	if err != nil {
		t.Fatalf("list eligible due IDs: %v", err)
	}
	wantIDs := map[uint]bool{rows[0].ID: true, rows[2].ID: true}
	if len(ids) != len(wantIDs) {
		t.Fatalf("eligible due IDs = %v, want only marked quiet and retry rows", ids)
	}
	for _, id := range ids {
		if !wantIDs[id] {
			t.Errorf("unqualified task %d was listed for replay", id)
		}
	}

	for index := range rows {
		if rows[index].ID == rows[2].ID {
			continue
		}
		claimed, claimErr := repository.ClaimForReplay(ctx, rows[index].ID, rows[index].Platform, rows[index].AccountID)
		if claimErr != nil {
			t.Fatalf("claim unqualified task %q: %v", rows[index].ConversationID, claimErr)
		}
		if claimed != nil {
			t.Errorf("unqualified task %q was claimed", rows[index].ConversationID)
		}
	}

	claimed, err := repository.PickDueForUpdate(ctx, now, 20)
	if err != nil {
		t.Fatalf("claim eligible due rows: %v", err)
	}
	if len(claimed) != len(wantIDs) {
		t.Fatalf("claimed %d rows, want %d qualified rows", len(claimed), len(wantIDs))
	}
	for _, row := range claimed {
		if !wantIDs[row.ID] || row.ClaimToken == "" {
			t.Errorf("unexpected replay claim: id=%d correlation=%q", row.ID, row.CorrelationID)
		}
		if _, err := repository.ConfirmReplayLease(ctx, &row, time.Now()); err != nil {
			t.Fatalf("扫描开始后创建的到期任务应取得有效租约，任务 %d，错误 %v", row.ID, err)
		}
	}
}

func TestDelayedOutboundFallbackOnlyClaimsDuePendingRows(t *testing.T) {
	database := quietHoursReplayDB(t)
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	now := time.Now()
	var ids []uint
	for _, state := range []string{"due", "legacy", "future", "unmarked"} {
		row := model.DelayedOutboundReply{
			TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "account", ConversationID: state,
			SenderID: "sender", CorrelationID: state, Kind: model.DelayedKindSendRetry, SendAt: now.Add(-time.Minute), Status: model.DelayedStatusPending,
		}
		switch state {
		case "legacy":
			row.Status = model.DelayedStatusSending
		case "future":
			row.SendAt = now.Add(time.Hour)
		case "unmarked":
			row.Kind = model.DelayedKindQuietHours
		}
		seedQuietHoursReplySource(t, database, &row, time.Minute)
		if err := createDelayedOutboundTask(database.WithContext(ctx), &row); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, row.ID)
	}
	claimed, err := repository.ClaimDueByIDs(ctx, ids, now)
	if err != nil || len(claimed) != 1 || claimed[0].ID != ids[0] || claimed[0].ClaimToken == "" || claimed[0].LeaseUntil == nil {
		t.Fatalf("备用路径仅可认领已到期且身份明确的待发任务，实际 %v，错误 %v", claimed, err)
	}
	if _, err := repository.ConfirmReplayLease(ctx, &claimed[0], time.Now()); err != nil {
		t.Fatalf("备用认领签发的租约无法通过发前复核，错误 %v", err)
	}
	if err := repository.MarkSendingUnknown(ctx, ids[0], "", "旧快照"); err == nil {
		t.Fatal("无令牌的旧快照不能覆盖已取得租约的任务")
	}
	if repeated, err := repository.ClaimDueByIDs(ctx, ids, now); err != nil || len(repeated) != 0 {
		t.Fatalf("备用认领不可重复，实际 %v，错误 %v", repeated, err)
	}
}

func TestDelayedOutboundSingleRetryRequiresScopedEvidenceToSupersede(t *testing.T) {
	database := quietHoursReplayDB(t)
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	task := model.DelayedOutboundReply{
		TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "offline-account", ConversationID: "offline-conversation",
		SenderID: "customer", CorrelationID: "offline-retry", Kind: model.DelayedKindSendRetry, Content: "retry reply",
		Status: model.DelayedStatusPending, SendAt: time.Now().Add(-time.Second),
	}
	seedQuietHoursReplySource(t, database, &task, time.Minute)
	if err := repository.CreatePending(ctx, &task); err != nil {
		t.Fatal(err)
	}
	claimed, err := repository.ClaimForReplay(ctx, task.ID, task.Platform, task.AccountID)
	if err != nil || claimed == nil || claimed.ClaimToken == "" {
		t.Fatalf("单条重试未取得租约，错误 %v", err)
	}
	if _, err := repository.ConfirmReplayLease(ctx, claimed, time.Now()); err != nil {
		t.Fatalf("单条重试租约无法复核，错误 %v", err)
	}
	replacement := model.MessageHub{
		TenantID: task.TenantID, Platform: task.Platform, AccountID: task.AccountID, ConversationID: task.ConversationID,
		SenderID: task.AccountID, ReceiverID: task.SenderID, MsgID: "another-answer", Direction: "outbound", Status: "delivered",
		MsgType: "text", SentAt: time.Now(), Extra: model.JSONMap{"account_namespace": "platform"},
	}
	if err := database.WithContext(ctx).Create(&replacement).Error; err != nil {
		t.Fatal(err)
	}
	if err := repository.FinishReplay(ctx, claimed.ID, claimed.ClaimToken, model.DelayedStatusSuperseded, time.Now(), ""); err == nil {
		t.Fatal("离线回扫不能将其他账号命名空间的送达当作替代证据")
	}
	if err := database.WithContext(ctx).Model(&replacement).Update("extra", model.JSONMap{"account_namespace": "channel"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := repository.FinishReplay(ctx, claimed.ID, claimed.ClaimToken, model.DelayedStatusSuperseded, time.Now(), ""); err != nil {
		t.Fatalf("有效替代证据无法结案，错误 %v", err)
	}
	stored, err := repository.FindByCorrelationID(ctx, task.TenantID, task.CorrelationID)
	if err != nil || stored == nil || stored.Status != model.DelayedStatusSuperseded || stored.SentAt != nil || stored.LeaseUntil != nil {
		t.Fatalf("替代结案状态不符，任务 %v，错误 %v", stored, err)
	}
}

func TestDelayedOutboundRetryRescheduleInvalidatesPreviousLease(t *testing.T) {
	database := quietHoursReplayDB(t).Session(&gorm.Session{NowFunc: func() time.Time { return time.Now().Add(time.Second) }})
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	task := model.DelayedOutboundReply{
		TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "retry-account", ConversationID: "retry-conversation",
		SenderID: "customer", CorrelationID: "retry-reschedule", Kind: model.DelayedKindSendRetry, Content: "retry reply",
		Status: model.DelayedStatusPending, SendAt: time.Now().Add(-time.Second),
	}
	seedQuietHoursReplySource(t, database, &task, time.Minute)
	if err := repository.CreatePending(ctx, &task); err != nil {
		t.Fatal(err)
	}
	first, err := repository.ClaimForReplay(ctx, task.ID, task.Platform, task.AccountID)
	if err != nil || first == nil || first.ClaimedAt == nil {
		t.Fatalf("首次认领失败，错误 %v", err)
	}
	if err := repository.ScheduleRetry(ctx, task.ID, first.ClaimToken, *first.ClaimedAt, "合成可重试错误"); err != nil {
		t.Fatal(err)
	}
	second, err := repository.PickDueForUpdate(ctx, *first.ClaimedAt, 1)
	if err != nil || len(second) != 1 || second[0].Attempts != 1 || second[0].ClaimToken == first.ClaimToken {
		t.Fatalf("改排后应以新令牌重新认领，任务 %v，错误 %v", second, err)
	}
	if _, err := repository.ConfirmReplayLease(ctx, first, time.Now()); err == nil {
		t.Fatal("旧认领不能取得投递资格")
	}
	if err := repository.MarkSent(ctx, task.ID, first.ClaimToken, time.Now()); err == nil {
		t.Fatal("旧令牌不能结案新认领")
	}
	if err := repository.ScheduleRetry(ctx, task.ID, first.ClaimToken, time.Now(), "旧令牌"); err == nil {
		t.Fatal("旧令牌不能改排新认领")
	}
	if err := repository.MarkSent(ctx, task.ID, second[0].ClaimToken, time.Now()); err != nil {
		t.Fatal(err)
	}
	stored, err := repository.FindByCorrelationID(ctx, task.TenantID, task.CorrelationID)
	if err != nil || stored == nil || stored.Status != model.DelayedStatusSent || stored.SentAt == nil || stored.LeaseUntil != nil || stored.Attempts != 1 {
		t.Fatalf("重试结案状态异常，任务 %v，错误 %v", stored, err)
	}
}

func TestDelayedOutboundFollowOnlyAdvancesOwnPendingRetry(t *testing.T) {
	database := quietHoursReplayDB(t)
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	now := time.Now().Truncate(time.Microsecond)
	future := now.Add(time.Hour)
	for _, scenario := range []string{"quiet", "retry", "sending", "foreign"} {
		task := model.DelayedOutboundReply{
			TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "follow-account", ConversationID: "follow-conversation",
			SenderID: "customer", CorrelationID: scenario, Kind: model.DelayedKindSendRetry, Status: model.DelayedStatusPending, SendAt: future,
		}
		switch scenario {
		case "quiet":
			task.Kind = model.DelayedKindQuietHours
			task.HubExtra = model.JSONMap{"quiet_hours_hold": true}
		case "sending":
			task.Status = model.DelayedStatusSending
		case "foreign":
			task.TenantID++
		}
		seedQuietHoursReplySource(t, database, &task, time.Minute)
		if err := createDelayedOutboundTask(database.WithContext(tenant.OnlyTenant(ctx, task.TenantID)), &task); err != nil {
			t.Fatal(err)
		}
	}
	changed, err := repository.MarkDueByConversation(ctx, "douyin", "follow-account", "follow-conversation", now)
	if err != nil || changed != 1 {
		t.Fatalf("关注事件应只提前本租户的待重试任务，实际 %d，错误 %v", changed, err)
	}
	var tasks []model.DelayedOutboundReply
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Find(&tasks).Error; err != nil || len(tasks) != 4 {
		t.Fatalf("读取合成任务失败，行数 %d，错误 %v", len(tasks), err)
	}
	for _, task := range tasks {
		want := future
		if task.CorrelationID == "retry" {
			want = now
		}
		if !task.SendAt.Equal(want) {
			t.Errorf("任务 %s 计划发送时间为 %v，期望 %v", task.CorrelationID, task.SendAt, want)
		}
	}
}

func TestCompleteQuietHoursReplayReleasesOnlyWithCurrentLeaseAndNoNewDeliveredReply(t *testing.T) {
	database := quietHoursReplayDB(t)
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	now := time.Now()
	for _, testCase := range []struct {
		name               string
		leaseExpired       bool
		staleToken         bool
		replacement        bool
		replacementAccount string
		replacementStatus  string
		replacementExtra   model.JSONMap
		wantStatus         string
		wantReleasedHold   bool
	}{
		{name: "有效租约放行", wantStatus: model.DelayedStatusSent, wantReleasedHold: true},
		{name: "同账号新送达替代", replacement: true, wantStatus: model.DelayedStatusSuperseded},
		{name: "其他账号送达不替代", replacement: true, replacementAccount: "other-account", wantStatus: model.DelayedStatusSent, wantReleasedHold: true},
		{name: "仅待发不替代", replacement: true, replacementStatus: "pending", wantStatus: model.DelayedStatusSent, wantReleasedHold: true},
		{name: "仅已交接不替代", replacement: true, replacementStatus: "sent", wantStatus: model.DelayedStatusSent, wantReleasedHold: true},
		{name: "审计送达不替代", replacement: true, replacementExtra: model.JSONMap{"delivery_kind": "audit"}, wantStatus: model.DelayedStatusSent, wantReleasedHold: true},
		{name: "过期租约拒绝", leaseExpired: true},
		{name: "旧令牌拒绝", staleToken: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			createdAt := now.Add(-time.Minute)
			leaseUntil := now.Add(time.Minute)
			if testCase.leaseExpired {
				leaseUntil = now.Add(-time.Second)
			}
			correlationID := "quiet-completion-" + testCase.name
			rec := model.DelayedOutboundReply{
				TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "quiet-completion-account",
				ConversationID: "quiet-completion-conversation-" + testCase.name,
				SenderID:       "customer", HubExtra: model.JSONMap{"quiet_hours_hold": true},
				CorrelationID: correlationID, Kind: model.DelayedKindQuietHours,
				Status: model.DelayedStatusSending, SendAt: createdAt, CreatedAt: createdAt,
				ClaimToken: "quiet-completion-token-" + testCase.name, ClaimedAt: &createdAt, LeaseUntil: &leaseUntil,
			}
			row := seedQuietHoursReplySource(t, database, &rec, 2*time.Minute)
			if err := database.WithContext(ctx).Create(&rec).Error; err != nil {
				t.Fatal(err)
			}
			if err := repository.MarkSent(ctx, rec.ID, rec.ClaimToken, now); err == nil {
				t.Fatal("通用交接接口不得绕过静默原记录的原子放行")
			}
			if err := repository.FinishReplay(ctx, rec.ID, rec.ClaimToken, model.DelayedStatusSent, now, ""); err == nil {
				t.Fatal("通用结案接口不得绕过静默原记录的原子放行")
			}
			if err := repository.ScheduleRetry(ctx, rec.ID, rec.ClaimToken, now, ""); err == nil {
				t.Fatal("静默任务不得通过普通重试接口重新入队")
			}
			if testCase.replacement {
				accountID := testCase.replacementAccount
				if accountID == "" {
					accountID = rec.AccountID
				}
				status := testCase.replacementStatus
				if status == "" {
					status = "delivered"
				}
				delivered := model.MessageHub{
					TenantID: rec.TenantID, Platform: rec.Platform, AccountID: accountID,
					ConversationID: rec.ConversationID, MsgID: "new-delivered-" + correlationID,
					Direction: "outbound", Status: status, MsgType: model.MsgTypeText,
					SenderID: accountID, ReceiverID: rec.SenderID,
					SentAt: now, UpdatedAt: now,
					Extra: model.JSONMap{"account_namespace": "channel"},
				}
				for key, value := range testCase.replacementExtra {
					delivered.Extra[key] = value
				}
				if err := database.WithContext(ctx).Create(&delivered).Error; err != nil {
					t.Fatal(err)
				}
			}
			snapshot := rec
			if testCase.staleToken {
				snapshot.ClaimToken = "stale-token"
			}
			status, err := repository.CompleteQuietHoursReplay(ctx, &snapshot, now)
			if testCase.leaseExpired || testCase.staleToken {
				if err == nil {
					t.Fatal("expired lease must not complete delayed replay")
				}
				var storedRow model.MessageHub
				if readErr := database.WithContext(ctx).Where("msg_id = ?", row.MsgID).First(&storedRow).Error; readErr != nil {
					t.Fatal(readErr)
				}
				var unchanged model.DelayedOutboundReply
				if readErr := database.WithContext(ctx).First(&unchanged, rec.ID).Error; readErr != nil {
					t.Fatal(readErr)
				}
				if storedRow.Extra["quiet_hours_hold"] != true || unchanged.Status != model.DelayedStatusSending || unchanged.SentAt != nil || unchanged.ClaimToken != rec.ClaimToken {
					t.Fatal("失效租约不得结案或解除静默隔离")
				}
				return
			}
			if err != nil {
				t.Fatalf("complete quiet replay: %v", err)
			}
			if status != testCase.wantStatus {
				t.Fatalf("completion status = %q, want %q", status, testCase.wantStatus)
			}
			var storedTask model.DelayedOutboundReply
			if err := database.WithContext(ctx).First(&storedTask, rec.ID).Error; err != nil {
				t.Fatal(err)
			}
			var storedRow model.MessageHub
			if err := database.WithContext(ctx).Where("msg_id = ?", row.MsgID).First(&storedRow).Error; err != nil {
				t.Fatal(err)
			}
			held, _ := storedRow.Extra["quiet_hours_hold"].(bool)
			if held != !testCase.wantReleasedHold {
				t.Fatalf("quiet hold = %v, released = %v", held, testCase.wantReleasedHold)
			}
			if storedTask.Status != testCase.wantStatus {
				t.Fatalf("stored delayed status = %q, want %q", storedTask.Status, testCase.wantStatus)
			}
			if (storedTask.SentAt != nil) != (testCase.wantStatus == model.DelayedStatusSent) || storedTask.LeaseUntil != nil {
				t.Fatalf("结案时间或租约状态错误，状态 %s，交接时间 %v，租约 %v", storedTask.Status, storedTask.SentAt, storedTask.LeaseUntil)
			}
		})
	}
}

func TestResolveExpiredQuietHoursLeaseUsesScopedDeliveredEvidence(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.DelayedOutboundReply{})
	repository := NewDelayedOutboundRepository(database)
	ctx := tenant.OnlyTenant(context.Background(), tenant.DefaultTenantID)
	now := time.Now()
	for _, testCase := range []struct {
		name            string
		platform        string
		accountID       string
		status          string
		correlationID   string
		extra           model.JSONMap
		oldDelivery     bool
		otherGroup      bool
		otherTenant     bool
		missingIdentity bool
		wantStatus      string
	}{
		{name: "同渠道同账号明确送达", status: "delivered", wantStatus: model.DelayedStatusSuperseded},
		{name: "其他账号明确送达", status: "delivered", accountID: "different-account", wantStatus: model.DelayedStatusUnknown},
		{name: "其他渠道明确送达", status: "delivered", platform: "telegram", wantStatus: model.DelayedStatusUnknown},
		{name: "待发不算送达", status: "pending", wantStatus: model.DelayedStatusUnknown},
		{name: "仅交接不算送达", status: "sent", wantStatus: model.DelayedStatusUnknown},
		{name: "审计送达不算证据", status: "delivered", extra: model.JSONMap{"delivery_kind": "audit"}, wantStatus: model.DelayedStatusUnknown},
		{name: "重复审计不算证据", status: "delivered", extra: model.JSONMap{"duplicate_of": "already-sent"}, wantStatus: model.DelayedStatusUnknown},
		{name: "其他账号命名空间不算证据", status: "delivered", extra: model.JSONMap{"account_namespace": "platform"}, wantStatus: model.DelayedStatusUnknown},
		{name: "缺少账号命名空间", status: "delivered", extra: model.JSONMap{"account_namespace": ""}, wantStatus: model.DelayedStatusUnknown},
		{name: "另一个收件人", status: "delivered", wantStatus: model.DelayedStatusUnknown},
		{name: "原记录本身", status: "delivered", wantStatus: model.DelayedStatusUnknown},
		{name: "过期认领缺令牌", status: "delivered", wantStatus: model.DelayedStatusUnknown},
		{name: "过期认领缺命名空间", status: "delivered", wantStatus: model.DelayedStatusUnknown},
		{name: "撤回消息", status: "delivered", wantStatus: model.DelayedStatusUnknown},
		{name: "仍在静默隔离不算证据", status: "delivered", extra: model.JSONMap{"quiet_hours_hold": true}, wantStatus: model.DelayedStatusUnknown},
		{name: "回填消息不算证据", status: "delivered", extra: model.JSONMap{"history_only": true}, wantStatus: model.DelayedStatusUnknown},
		{name: "部分结果不算证据", status: "delivered", extra: model.JSONMap{"partial": true}, wantStatus: model.DelayedStatusUnknown},
		{name: "当前关联键不算替代", status: "delivered", correlationID: "expired-current-correlation", wantStatus: model.DelayedStatusUnknown},
		{name: "只编辑过旧送达行", status: "delivered", oldDelivery: true, wantStatus: model.DelayedStatusUnknown},
		{name: "其他群送达", status: "delivered", otherGroup: true, wantStatus: model.DelayedStatusUnknown},
		{name: "其他租户送达", status: "delivered", otherTenant: true, wantStatus: model.DelayedStatusUnknown},
		{name: "身份不完整只可转未知", status: "delivered", missingIdentity: true, wantStatus: model.DelayedStatusUnknown},
		{name: "没有任何出站", wantStatus: model.DelayedStatusUnknown},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			conversationID := "expired-conversation-" + testCase.name
			createdAt := now.Add(-time.Minute)
			claimedAt := now.Add(-30 * time.Second)
			leaseUntil := now.Add(-time.Second)
			rec := model.DelayedOutboundReply{
				TenantID: tenant.DefaultTenantID, Platform: "douyin", AccountID: "lease-evidence-account",
				ConversationID: conversationID, CorrelationID: "expired-current-correlation", SenderID: "customer",
				Kind: model.DelayedKindQuietHours, Status: model.DelayedStatusSending,
				SendAt: createdAt, CreatedAt: createdAt, ClaimToken: "expired-evidence-token",
				ClaimedAt: &claimedAt, LeaseUntil: &leaseUntil,
				HubExtra: model.JSONMap{"account_namespace": "channel"},
			}
			if testCase.name == "过期认领缺令牌" {
				rec.ClaimToken = ""
			}
			if testCase.name == "过期认领缺命名空间" {
				delete(rec.HubExtra, "account_namespace")
			}
			if testCase.missingIdentity {
				rec.CorrelationID, rec.ClaimedAt = "", nil
			}
			if err := database.WithContext(ctx).Create(&rec).Error; err != nil {
				t.Fatal(err)
			}
			if testCase.status != "" {
				accountID := testCase.accountID
				if accountID == "" {
					accountID = rec.AccountID
				}
				platform := testCase.platform
				if platform == "" {
					platform = rec.Platform
				}
				extra := model.JSONMap{"account_namespace": "channel"}
				for key, value := range testCase.extra {
					extra[key] = value
				}
				if testCase.correlationID != "" {
					extra["correlation_id"] = testCase.correlationID
				}
				receipt := model.MessageHub{
					TenantID: rec.TenantID, Platform: platform, AccountID: accountID,
					ConversationID: rec.ConversationID, MsgID: "replacement-" + testCase.name,
					Direction: "outbound", Status: testCase.status, MsgType: model.MsgTypeText,
					SenderID: accountID, ReceiverID: rec.SenderID,
					SentAt: now, UpdatedAt: now, Extra: extra,
				}
				switch testCase.name {
				case "另一个收件人":
					receipt.ReceiverID = "another-customer"
				case "原记录本身":
					receipt.MsgID = rec.Platform + "-out-" + rec.CorrelationID
				case "撤回消息":
					receipt.RecalledAt = &now
				case "过期认领缺命名空间":
					delete(receipt.Extra, "account_namespace")
				}
				if testCase.oldDelivery {
					receipt.SentAt = createdAt.Add(-time.Hour)
				}
				if testCase.otherGroup {
					receipt.IsGroup, receipt.GroupID = true, "other-group"
				}
				if testCase.otherTenant {
					receipt.TenantID++
				}
				if err := database.WithContext(tenant.OnlyTenant(ctx, receipt.TenantID)).Create(&receipt).Error; err != nil {
					t.Fatal(err)
				}
			}
			snapshot := rec
			status, err := repository.ResolveExpiredQuietHoursLease(ctx, &snapshot, now)
			if err != nil {
				t.Fatalf("resolve expired lease: %v", err)
			}
			if status != testCase.wantStatus {
				t.Fatalf("expired lease status = %q, want %q", status, testCase.wantStatus)
			}
			var stored model.DelayedOutboundReply
			if err := database.WithContext(ctx).First(&stored, rec.ID).Error; err != nil {
				t.Fatal(err)
			}
			if stored.Status != status || stored.SentAt != nil || stored.LeaseUntil != nil || stored.LastError == "" {
				t.Fatalf("过期租约未按证据结案，状态 %s，交接时间 %v，租约 %v，原因 %q", stored.Status, stored.SentAt, stored.LeaseUntil, stored.LastError)
			}
		})
	}
}

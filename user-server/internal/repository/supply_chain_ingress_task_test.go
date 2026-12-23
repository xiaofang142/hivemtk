package repository_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestMessageHubRepository_CreateWithInboxTx_EnqueuesTaskInMessageTransaction(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{}, &model.ChannelAccount{}, &model.SupplyChainAgent{}, &model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainAccountNotificationGroup{}, &model.SupplyChainAccountGroupAssignment{}, &model.SupplyChainTask{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	callbackInvoked := false
	taskEnqueued := false
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-atomic-ingress-41", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 3, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-atomic-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	database.Callback().Create().Before("gorm:create").Register("fail_inbox_conversation_for_supply_chain_ingress_test", func(transaction *gorm.DB) {
		if _, isInboxConversation := transaction.Statement.Dest.(*model.InboxConversation); isInboxConversation {
			transaction.AddError(errors.New("injected inbox failure"))
		}
	})
	t.Cleanup(func() {
		_ = database.Callback().Create().Remove("fail_inbox_conversation_for_supply_chain_ingress_test")
	})
	hub := supplyChainIngressHub()
	hub.TenantID = 41
	hub.AccountID = "41"
	hubRepository := repository.NewMessageHubRepositoryWithDB(database).WithSupplyChainTaskEnqueue(ctx, func(callbackCtx context.Context, persistedHub *model.MessageHub, writer repository.SupplyChainTaskWriter) error {
		callbackInvoked = true
		err := writer.EnqueueSupplyChainTask(callbackCtx, persistedHub.TenantID, persistedHub.MsgID, persistedHub.ID,
			&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 7},
			&model.SupplyChainMatchScopeAuthorization{ID: "scope-atomic-41", TenantID: 41, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive})
		taskEnqueued = err == nil
		return err
	})
	inboxRepository := repository.NewInboxConversationRepositoryWithDB(database)
	err := hubRepository.CreateWithInboxTx(ctx, hub, inboxRepository, repository.UpsertFromMessageInput{
		Platform: "wechat", AccountID: "41", CustomerID: "customer-41", ConversationID: "conversation-41",
		LastMessageAt: time.Now(), LastMessageFrom: "customer", LastMessagePreview: hub.Content,
	})
	if err == nil {
		t.Fatal("注入 inbox 写入失败后应返回事务错误")
	}
	if !callbackInvoked {
		t.Fatal("inbox 写入失败前应在同一消息事务内执行供应链任务回调")
	}
	if !taskEnqueued {
		t.Fatal("inbox 写入失败前供应链任务应已成功写入当前事务")
	}
	var messageCount int64
	if err := database.Model(&model.MessageHub{}).Where("tenant_id = ? AND msg_id = ?", 41, hub.MsgID).Count(&messageCount).Error; err != nil {
		t.Fatal(err)
	}
	var taskCount int64
	if err := database.Model(&model.SupplyChainTask{}).Where("tenant_id = ? AND event_id = ?", 41, hub.MsgID).Count(&taskCount).Error; err != nil {
		t.Fatal(err)
	}
	if messageCount != 0 || taskCount != 0 {
		t.Fatalf("事务失败后消息数=%d、任务数=%d，期望均为0", messageCount, taskCount)
	}
}

func TestMessageHubRepository_CreateWithSupplyChainTask_RollsBackMessageWhenTaskWriteFails(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.SupplyChainTask{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	hubRepository := repository.NewMessageHubRepositoryWithDB(database).WithSupplyChainTaskEnqueue(ctx, func(context.Context, *model.MessageHub, repository.SupplyChainTaskWriter) error {
		return errors.New("task insert failed")
	})
	hub := supplyChainIngressHub()
	hub.TenantID = 41

	if err := hubRepository.Create(ctx, hub); err == nil {
		t.Fatal("任务入队失败时应回滚消息事务")
	}
	var messageCount int64
	if err := database.Model(&model.MessageHub{}).Where("tenant_id = ? AND msg_id = ?", 41, hub.MsgID).Count(&messageCount).Error; err != nil {
		t.Fatal(err)
	}
	if messageCount != 0 {
		t.Fatalf("任务入队失败后消息数 = %d，期望 0", messageCount)
	}
	var taskCount int64
	if err := database.Model(&model.SupplyChainTask{}).Where("tenant_id = ?", 41).Count(&taskCount).Error; err != nil {
		t.Fatal(err)
	}
	if taskCount != 0 {
		t.Fatalf("任务写入失败后任务数 = %d，期望 0", taskCount)
	}
}

func TestMessageHubRepository_CreateWithSupplyChainTask_UsesTenantEventAndMessageIdentity(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.ChannelAccount{}, &model.SupplyChainAgent{}, &model.SupplyChainMatchScopeAuthorization{}, &model.SupplyChainTask{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-ingress-41", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	hubRepository := repository.NewMessageHubRepositoryWithDB(database).WithSupplyChainTaskEnqueue(ctx, func(ctx context.Context, hub *model.MessageHub, writer repository.SupplyChainTaskWriter) error {
		binding := &model.SupplyChainAccountBinding{TenantID: hub.TenantID, ChannelAccountID: hub.AccountID, AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 7}
		authorization := &model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: hub.TenantID, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive}
		if err := writer.EnqueueSupplyChainTask(ctx, hub.TenantID, hub.MsgID, hub.ID, binding, authorization); err != nil {
			return err
		}
		return writer.EnqueueSupplyChainTask(ctx, hub.TenantID, hub.MsgID, hub.ID, binding, authorization)
	})
	hub := supplyChainIngressHub()
	hub.TenantID = 41
	hub.AccountID = "41"

	if err := hubRepository.Create(ctx, hub); err != nil {
		t.Fatalf("消息入库与任务入队失败: %v", err)
	}
	var task model.SupplyChainTask
	if err := database.Where("tenant_id = ? AND event_id = ? AND system_message_id = ?", 41, hub.MsgID, hub.ID).First(&task).Error; err != nil {
		t.Fatalf("缺少对应任务: %v", err)
	}
	if task.ChannelAccountID != hub.AccountID || task.ConfigurationVersion != 7 || task.AgentVersion != 1 || task.AuthorizationID != "scope-41" || task.AuthorizationVersion != 2 || task.AccountGroupID != "group-41" || task.AccountGroupVersion != 3 || task.AgentID != 7 || task.Status != "pending" {
		t.Fatalf("任务冻结上下文不正确: %+v", task)
	}
	var taskCount int64
	if err := database.Model(&model.SupplyChainTask{}).Where("tenant_id = ? AND event_id = ? AND system_message_id = ?", 41, hub.MsgID, hub.ID).Count(&taskCount).Error; err != nil {
		t.Fatal(err)
	}
	if taskCount != 1 || task.ID == "" {
		t.Fatalf("重复入队后任务数 = %d，期望 1；任务ID = %q", taskCount, task.ID)
	}
}

func TestMessageHubRepository_CreateWithSupplyChainTask_SkipsWhenSupplyChainSchemaIsUnavailable(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	hubRepository := repository.NewMessageHubRepositoryWithDB(database).WithSupplyChainTaskEnqueue(ctx, func(callbackCtx context.Context, hub *model.MessageHub, writer repository.SupplyChainTaskWriter) error {
		_, _, _, err := writer.FindSupplyChainTaskAuthorization(callbackCtx, hub.TenantID, hub.AccountID)
		return err
	})
	hub := supplyChainIngressHub()
	hub.TenantID = 41

	if err := hubRepository.Create(ctx, hub); err != nil {
		t.Fatalf("供应链表尚未迁移时不应阻止消息入箱: %v", err)
	}
	var messageCount int64
	if err := database.Model(&model.MessageHub{}).Where("tenant_id = ? AND msg_id = ?", 41, hub.MsgID).Count(&messageCount).Error; err != nil {
		t.Fatal(err)
	}
	if messageCount != 1 {
		t.Fatalf("供应链功能不可用时入箱消息数 = %d，期望 1", messageCount)
	}
}

func TestSupplyChainTaskRepository_CancelsClaimWhenAuthorizationWasRevoked(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainTask{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-account-41-" + t.Name(), DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 3, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 8}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusRevoked, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", ConfigurationVersion: 8, AuthorizationID: "scope-41", AuthorizationVersion: 2, AccountGroupID: "group-41", AccountGroupVersion: 3, AgentID: 7, AgentVersion: 1, Status: model.SupplyChainStatusPending}).Error; err != nil {
		t.Fatal(err)
	}

	taskRepository := repository.NewSupplyChainTaskRepositoryWithDB(database)
	task, err := taskRepository.ClaimSupplyChainTask(ctx, 41, "task-41", now, time.Minute)
	if err != nil {
		t.Fatalf("撤权后的任务领取不应返回数据库错误: %v", err)
	}
	if task == nil || task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" || task.LeaseUntil != nil {
		t.Fatalf("撤权后的任务必须取消且不得持有租约: %+v", task)
	}
}

func TestSupplyChainTaskRepository_FreezesExtractionContextOnce(t *testing.T) {
	database := testutil.NewTestDB(t, &model.SupplyChainTask{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	leaseUntil := now.Add(time.Minute)
	if err := database.WithContext(ctx).Create(&model.SupplyChainTask{
		ID: "context-task-41", TenantID: 41, EventID: "context-event-41", SystemMessageID: 41,
		ChannelAccountID: "account-41", AgentID: 7, ConfigurationVersion: 3,
		AuthorizationID: "scope-41", AuthorizationVersion: 2, AccountGroupID: "group-41",
		AccountGroupVersion: 4, Status: model.SupplyChainStatusRunning, LeaseToken: "lease-41", LeaseUntil: &leaseUntil,
	}).Error; err != nil {
		t.Fatal(err)
	}
	first := model.SupplyChainContextSnapshot{
		Messages: []model.SupplyChainContextMessage{{
			ID: 41, Ref: "hub:41", ContentHash: "hash-41", Platform: "telegram", AccountID: "account-41",
			ConversationID: "conversation-41", SenderID: "customer-41", Direction: "inbound", OccurredAt: now,
		}},
		Coverage: "complete", StartAt: now, EndAt: now,
	}
	taskRepository := repository.NewSupplyChainTaskWorkerRepositoryWithDB(database)
	frozen, err := taskRepository.FreezeSupplyChainTaskContext(ctx, 41, "context-task-41", "lease-41", first, now)
	if err != nil {
		t.Fatalf("首次上下文快照冻结失败: %v", err)
	}
	if frozen == nil || frozen.ContextMessageCount != 1 || frozen.ContextCoverage != "complete" || frozen.ContextSnapshotJSON == "" {
		t.Fatalf("上下文快照未保存完整元数据: %+v", frozen)
	}
	second := first
	second.Messages = append(second.Messages, model.SupplyChainContextMessage{ID: 42, Ref: "hub:42", ContentHash: "hash-42"})
	second.Coverage = "truncated"
	second.Truncated = true
	unchanged, err := taskRepository.FreezeSupplyChainTaskContext(ctx, 41, "context-task-41", "lease-41", second, now)
	if err != nil {
		t.Fatalf("重复冻结上下文不应失败: %v", err)
	}
	if unchanged == nil || unchanged.ContextMessageCount != 1 || unchanged.ContextCoverage != "complete" || unchanged.ContextTruncated {
		t.Fatalf("重复冻结不得替换首次快照: %+v", unchanged)
	}
}

func TestSupplyChainTaskRepository_LoadsFrozenContextAndRejectsRecalledSource(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.SupplyChainTask{})
	ctx := tenant.OnlyTenant(context.Background(), 42)
	now := time.Date(2026, time.December, 19, 11, 0, 0, 0, time.UTC)
	first := model.MessageHub{TenantID: 42, Platform: "telegram", AccountID: "account-42", ConversationID: "conversation-42", Direction: "inbound", SenderID: "customer-42", ReceiverID: "agent-42", Content: "先说预算六千元", MsgID: "context-load-first", SentAt: now.Add(-time.Minute), OccurredAt: supplyChainTestTimePtr(now.Add(-time.Minute))}
	trigger := model.MessageHub{TenantID: 42, Platform: "telegram", AccountID: "account-42", ConversationID: "conversation-42", Direction: "inbound", SenderID: "customer-42", ReceiverID: "agent-42", Content: "最后确认预算八千元", MsgID: "context-load-trigger", SentAt: now, OccurredAt: supplyChainTestTimePtr(now)}
	if err := database.WithContext(ctx).Create(&first).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&trigger).Error; err != nil {
		t.Fatal(err)
	}
	leaseUntil := now.Add(time.Minute)
	task := model.SupplyChainTask{ID: "context-load-task-42", TenantID: 42, EventID: "context-load-event-42", SystemMessageID: uint64(trigger.ID), ChannelAccountID: "account-42", Status: model.SupplyChainStatusRunning, LeaseToken: "context-load-lease-42", LeaseUntil: &leaseUntil}
	if err := database.WithContext(ctx).Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	contentHash := func(content string) string {
		digest := sha256.Sum256([]byte(content))
		return hex.EncodeToString(digest[:])
	}
	snapshot := model.SupplyChainContextSnapshot{
		Messages: []model.SupplyChainContextMessage{
			{ID: uint64(first.ID), Ref: fmt.Sprintf("hub:%d", first.ID), ContentHash: contentHash(first.Content), Platform: first.Platform, AccountID: first.AccountID, ConversationID: first.ConversationID, SenderID: first.SenderID, Direction: first.Direction, OccurredAt: first.OccurredAt.UTC()},
			{ID: uint64(trigger.ID), Ref: fmt.Sprintf("hub:%d", trigger.ID), ContentHash: contentHash(trigger.Content), Platform: trigger.Platform, AccountID: trigger.AccountID, ConversationID: trigger.ConversationID, SenderID: trigger.SenderID, Direction: trigger.Direction, OccurredAt: trigger.OccurredAt.UTC()},
		},
		Coverage: "complete", StartAt: first.OccurredAt.UTC(), EndAt: trigger.OccurredAt.UTC(),
	}
	taskRepository := repository.NewSupplyChainTaskWorkerRepositoryWithDB(database)
	if _, err := taskRepository.FreezeSupplyChainTaskContext(ctx, 42, task.ID, task.LeaseToken, snapshot, now); err != nil {
		t.Fatalf("上下文快照冻结失败: %v", err)
	}
	messages, err := taskRepository.LoadFrozenSupplyChainContext(ctx, 42, task.ID, task.LeaseToken, now)
	if err != nil {
		t.Fatalf("冻结上下文读取失败: %v", err)
	}
	if len(messages) != 2 || messages[0].ID != first.ID || messages[1].ID != trigger.ID || messages[0].Content != first.Content || messages[1].Content != trigger.Content {
		t.Fatalf("冻结上下文必须按快照顺序返回真实消息: %+v", messages)
	}
	recalledAt := now.Add(time.Second)
	if err := database.WithContext(ctx).Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ?", 42, first.ID).Update("recalled_at", recalledAt).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := taskRepository.LoadFrozenSupplyChainContext(ctx, 42, task.ID, task.LeaseToken, now); !errors.Is(err, repository.ErrSupplyChainContextUnavailable) {
		t.Fatalf("冻结来源撤回后必须拒绝继续处理，实际错误: %v", err)
	}
}

func TestSupplyChainTaskRepository_ClaimsOnlyCurrentAuthorization(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainTask{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-account-41-" + t.Name(), DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 3, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 8}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-other", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 3, Status: model.SupplyChainStatusRevoked, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", ConfigurationVersion: 8, AuthorizationID: "scope-41", AuthorizationVersion: 2, AccountGroupID: "group-41", AccountGroupVersion: 3, AgentID: 7, AgentVersion: 1, Status: model.SupplyChainStatusPending}).Error; err != nil {
		t.Fatal(err)
	}

	task, err := repository.NewSupplyChainTaskRepositoryWithDB(database).ClaimSupplyChainTask(ctx, 41, "task-41", now, time.Minute)
	if err != nil {
		t.Fatalf("当前授权任务领取失败: %v", err)
	}
	if task == nil || task.Status != model.SupplyChainStatusRunning || task.Attempts != 1 || task.LeaseToken == "" || task.LeaseUntil == nil || !task.LeaseUntil.After(now) || task.AuthorizationID != "scope-41" || task.AuthorizationVersion != 2 || task.AccountGroupID != "group-41" || task.AccountGroupVersion != 3 || task.AgentID != 7 {
		t.Fatalf("当前授权任务必须获得租约: %+v", task)
	}
	taskRepository := repository.NewSupplyChainTaskRepositoryWithDB(database)
	if err := taskRepository.RevalidateSupplyChainTaskLease(ctx, 41, task.ID, task.LeaseToken, now); err != nil {
		t.Fatalf("权限仍然有效时处理前复核应通过: %v", err)
	}
}

func TestSupplyChainTaskRepository_ReclaimsExpiredAuthorizedLease(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainTask{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-account-41-" + t.Name(), DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 3, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 8}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))}).Error; err != nil {
		t.Fatal(err)
	}
	previousLeaseUntil := now.Add(-time.Second)
	if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", ConfigurationVersion: 8, AuthorizationID: "scope-41", AuthorizationVersion: 2, AccountGroupID: "group-41", AccountGroupVersion: 3, AgentID: 7, AgentVersion: 1, Status: model.SupplyChainStatusRunning, Attempts: 1, LeaseToken: "expired-lease", LeaseUntil: &previousLeaseUntil}).Error; err != nil {
		t.Fatal(err)
	}

	task, err := repository.NewSupplyChainTaskRepositoryWithDB(database).ClaimSupplyChainTask(ctx, 41, "task-41", now, time.Minute)
	if err != nil {
		t.Fatalf("过期租约在授权仍有效时应可重新领取: %v", err)
	}
	if task == nil || task.Status != model.SupplyChainStatusRunning || task.Attempts != 2 || task.LeaseToken == "" || task.LeaseToken == "expired-lease" || task.LeaseUntil == nil || !task.LeaseUntil.After(now) {
		t.Fatalf("过期租约应生成新令牌并递增尝试次数: %+v", task)
	}
}

func TestSupplyChainTaskRepository_CancelsExpiredLeaseAfterAuthorizationRevocation(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainTask{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-account-41-" + t.Name(), DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", Status: model.SupplyChainStatusRunning, Attempts: 1, LeaseToken: "expired-lease", LeaseUntil: supplyChainTestTimePtr(now.Add(-time.Second))}).Error; err != nil {
		t.Fatal(err)
	}

	task, err := repository.NewSupplyChainTaskRepositoryWithDB(database).ClaimSupplyChainTask(ctx, 41, "task-41", now, time.Minute)
	if err != nil {
		t.Fatalf("失权的过期任务应安全取消: %v", err)
	}
	if task == nil || task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" || task.LeaseUntil != nil {
		t.Fatalf("过期租约的授权被撤销后必须终止并清除租约: %+v", task)
	}
}

func TestSupplyChainTaskRepository_CancelsLeaseRevokedBeforeProcessing(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainTask{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-account-41-" + t.Name(), DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 3, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 8}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusRevoked}).Error; err != nil {
		t.Fatal(err)
	}
	leaseUntil := now.Add(time.Minute)
	if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", ConfigurationVersion: 8, AuthorizationID: "scope-41", AuthorizationVersion: 2, AccountGroupID: "group-41", AccountGroupVersion: 3, AgentID: 7, AgentVersion: 1, Status: model.SupplyChainStatusRunning, Attempts: 1, LeaseToken: "lease-41", LeaseUntil: &leaseUntil}).Error; err != nil {
		t.Fatal(err)
	}

	repository := repository.NewSupplyChainTaskRepositoryWithDB(database)
	err := repository.RevalidateSupplyChainTaskLease(ctx, 41, "task-41", "lease-41", now)
	if err == nil {
		t.Fatal("模型处理前撤销撮合授权后必须拒绝租约")
	}
	var task model.SupplyChainTask
	if err := database.Where("tenant_id = ? AND id = ?", 41, "task-41").First(&task).Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" || task.LeaseUntil != nil {
		t.Fatalf("模型处理前发现撤权后必须取消并清除租约: %+v", task)
	}
}

func TestSupplyChainTaskRepository_CancelsWhenMultipleActiveScopesExist(t *testing.T) {
	database := testutil.NewTestDB(t,
		&model.SupplyChainTask{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
		t.Fatal(err)
	}
	ctx := tenant.OnlyTenant(context.Background(), 41)
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: 1, IdentifyCode: "synthetic-multiple-scope-41", DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 3, CreatedBy: 23}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 3, Enabled: true, Version: 8}).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []model.SupplyChainMatchScopeAuthorization{
		{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 2, Status: model.SupplyChainStatusActive, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))},
		{ID: "scope-42", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 3, AccountIDsJSON: `["41"]`, Version: 1, Status: model.SupplyChainStatusActive, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))},
	} {
		if err := database.Create(&scope).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", ConfigurationVersion: 8, AuthorizationID: "scope-41", AuthorizationVersion: 2, AccountGroupID: "group-41", AccountGroupVersion: 3, AgentID: 7, AgentVersion: 1, Status: model.SupplyChainStatusPending}).Error; err != nil {
		t.Fatal(err)
	}
	task, err := repository.NewSupplyChainTaskRepositoryWithDB(database).ClaimSupplyChainTask(ctx, 41, "task-41", now, time.Minute)
	if err != nil {
		t.Fatalf("多活动授权下任务应安全取消: %v", err)
	}
	if task == nil || task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" {
		t.Fatalf("多活动授权必须拒绝领取并取消任务: %+v", task)
	}
}

func supplyChainTestTimePtr(value time.Time) *time.Time {
	return &value
}

func supplyChainIngressHub() *model.MessageHub {
	return &model.MessageHub{
		Platform:       "wechat",
		AccountID:      "41",
		MsgID:          "event-41",
		ConversationID: "conversation-41",
		Direction:      "inbound",
		Status:         "received",
		MsgType:        "text",
		Content:        "synthetic supply request",
		SenderID:       "customer-41",
		SentAt:         time.Now().Add(-time.Minute),
	}
}

func TestSupplyChainTaskRepository_CancelsDisabledAccountAndChangedAgentVersion(t *testing.T) {
	run := func(t *testing.T, accountStatus int, taskAgentVersion, currentAgentVersion uint) model.SupplyChainTask {
		database := testutil.NewTestDB(t,
			&model.SupplyChainTask{},
			&model.ChannelAccount{},
			&model.SupplyChainAgent{},
			&model.SupplyChainAccountBinding{},
			&model.SupplyChainMatchScopeAuthorization{},
			&model.SupplyChainAccountNotificationGroup{},
			&model.SupplyChainAccountGroupAssignment{},
			&model.SupplyChainAccountGroupSnapshot{},
			&model.SupplyChainAccountGroupAudit{},
		)
		if err := migrations.NewSupplyChainMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
			t.Fatal(err)
		}
		if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(tenant.WithTenantID(context.Background(), 41)); err != nil {
			t.Fatal(err)
		}
		ctx := tenant.OnlyTenant(context.Background(), 41)
		now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
		if err := database.Create(&model.ChannelAccount{ID: 41, TenantID: 41, ChannelID: 1, Name: "synthetic-41", Type: "dm", Status: accountStatus, IdentifyCode: "synthetic-task-identity-41-" + t.Name(), DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&model.SupplyChainAgent{ID: 7, TenantID: 41, Name: "synthetic-agent", Status: model.SupplyChainStatusActive, Version: currentAgentVersion}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&model.SupplyChainAccountNotificationGroup{TenantID: 41, GroupID: "group-41", Version: 1, CreatedBy: 23}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&model.SupplyChainAccountGroupAssignment{TenantID: 41, ChannelAccountID: "41", GroupID: "group-41", GroupVersion: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&model.SupplyChainAccountBinding{TenantID: 41, ChannelAccountID: "41", AgentID: 7, AccountGroupID: "group-41", AccountGroupVersion: 1, Enabled: true, Version: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&model.SupplyChainMatchScopeAuthorization{ID: "scope-41", TenantID: 41, GrantedByUserID: 23, GrantedToGroupID: "group-41", GroupVersion: 1, AccountIDsJSON: `["41"]`, Version: 1, Status: model.SupplyChainStatusActive, ExpiresAt: supplyChainTestTimePtr(now.Add(time.Hour))}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&model.SupplyChainTask{ID: "task-41", TenantID: 41, EventID: "event-41", SystemMessageID: 41, ChannelAccountID: "41", ConfigurationVersion: 1, AuthorizationID: "scope-41", AuthorizationVersion: 1, AccountGroupID: "group-41", AccountGroupVersion: 1, AgentID: 7, AgentVersion: taskAgentVersion, Status: model.SupplyChainStatusPending}).Error; err != nil {
			t.Fatal(err)
		}
		task, err := repository.NewSupplyChainTaskRepositoryWithDB(database).ClaimSupplyChainTask(ctx, 41, "task-41", now, time.Minute)
		if err != nil {
			t.Fatalf("claim task failed: %v", err)
		}
		if task == nil {
			t.Fatal("task claim result missing")
		}
		return *task
	}
	t.Run("disabled account", func(t *testing.T) {
		task := run(t, 0, 1, 1)
		if task.Status != "cancelled" || task.FailureCode != "authorization_revoked" || task.LeaseToken != "" {
			t.Fatalf("disabled account task must cancel: %+v", task)
		}
	})
	t.Run("changed agent version", func(t *testing.T) {
		task := run(t, 1, 1, 2)
		if task.Status != "cancelled" || task.FailureCode != "authorization_changed" || task.LeaseToken != "" {
			t.Fatalf("agent version change must cancel task: %+v", task)
		}
	})
}

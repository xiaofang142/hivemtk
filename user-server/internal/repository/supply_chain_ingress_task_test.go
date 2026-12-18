package repository_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func TestMessageHubRepository_CreateWithSupplyChainTask_KeepsMessageWhenTaskWriteFails(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.SupplyChainTask{})
	ctx := tenant.OnlyTenant(context.Background(), 41)
	hubRepository := repository.NewMessageHubRepositoryWithDB(database).WithSupplyChainTaskEnqueue(ctx, func(context.Context, *model.MessageHub, repository.SupplyChainTaskWriter) error {
		return errors.New("task insert failed")
	})
	hub := supplyChainIngressHub()
	hub.TenantID = 41

	if err := hubRepository.Create(ctx, hub); err != nil {
		t.Fatalf("任务入队失败不得回滚已持久化消息: %v", err)
	}
	var messageCount int64
	if err := database.Model(&model.MessageHub{}).Where("tenant_id = ? AND msg_id = ?", 41, hub.MsgID).Count(&messageCount).Error; err != nil {
		t.Fatal(err)
	}
	if messageCount != 1 {
		t.Fatalf("任务入队失败后消息数 = %d，期望 1", messageCount)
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

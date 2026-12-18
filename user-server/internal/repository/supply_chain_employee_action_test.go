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

func TestSupplyChainEmployeeActionRepository_RecordsDistinctImmutableEvents(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t)
	ctx := tenant.WithTenantID(context.Background(), 73)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyerItem := model.SupplyChainItem{ID: "employee-buyer", TenantID: 73, CustomerID: "customer-buyer", Role: model.SupplyChainRoleBuyer}
	if err := database.WithContext(ctx).Create(&buyerItem).Error; err != nil {
		t.Fatal(err)
	}
	sellerItem := model.SupplyChainItem{ID: "employee-seller", TenantID: 73, CustomerID: "customer-seller", Role: model.SupplyChainRoleSeller}
	if err := database.WithContext(ctx).Create(&sellerItem).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 73, ItemID: buyerItem.ID, Revision: 1},
		{TenantID: 73, ItemID: sellerItem.ID, Revision: 1},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	pair := model.SupplyChainMatchPair{ID: "employee-pair", TenantID: 73, BuyerItemID: buyerItem.ID, BuyerRevision: 1, SellerItemID: sellerItem.ID, SellerRevision: 1}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "employee-notification", TenantID: 73, PairID: pair.ID, ChannelAccountID: "employee-account", ViewLevel: "safe_task"}
	if err := database.WithContext(ctx).Create(&notification).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{
		TenantID: 73, NotificationID: notification.ID, EmployeeUserID: 23,
		ChannelIdentity: "employee-23", IdentityVersion: 1,
	}
	if err := database.WithContext(ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	evidence := model.SupplyChainItemEvidence{
		ID: "employee-evidence", TenantID: 73, ItemID: buyerItem.ID, ItemRevision: 1,
		SourceType: "system_message", ChannelAccountID: "employee-account", ConversationID: "employee-conversation",
		SystemMessageID: 918, AuthorID: "customer-buyer", ContentHash: "hash",
	}
	if err := database.WithContext(ctx).Create(&evidence).Error; err != nil {
		t.Fatal(err)
	}
	actionRepository := repository.NewSupplyChainEmployeeActionRepositoryWithDB(database)
	opened, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "opened", CustomerID: "customer-buyer", Reason: "查看待办",
		OccurredAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if opened.PairID != pair.ID || opened.CustomerID != "customer-buyer" || opened.BeforeState != "" || opened.AfterState != "" {
		t.Fatalf("打开详情事件应只记录打开行为，不推断业务状态: %+v", opened)
	}
	read, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "read", CustomerID: "customer-buyer", Reason: "阅读通知",
	})
	if err != nil {
		t.Fatal(err)
	}
	if read.Action != "read" || read.ID == opened.ID {
		t.Fatal("打开与阅读必须为独立事件")
	}
	accessed, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "evidence_accessed", CustomerID: "customer-buyer", EvidenceID: evidence.ID, Reason: "查看原话",
	})
	if err != nil {
		t.Fatal(err)
	}
	if accessed.EvidenceID != evidence.ID {
		t.Fatal("证据访问事件应绑定证据")
	}
	if _, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "opened", CustomerID: "customer-buyer", Reason: "再次打开",
	}); err != nil {
		t.Fatal("同一员工应可重复产生打开事件")
	}
	var storedNotification model.SupplyChainNotificationEvent
	if err := database.WithContext(ctx).First(&storedNotification, "tenant_id = ? AND id = ?", 73, notification.ID).Error; err != nil {
		t.Fatal(err)
	}
	if storedNotification.Status != "pending" {
		t.Fatalf("查看事件不得隐式修改通知状态: %q", storedNotification.Status)
	}
	_, err = actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "dismissed", CustomerID: "customer-buyer", BeforeState: "unhandled", AfterState: "dismissed",
	})
	if !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("忽略动作必须提供原因，实际错误: %v", err)
	}
	_, err = actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "opened", CustomerID: "other-customer", Reason: "错误客户",
	})
	if !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("不属于配对客户的关联必须拒绝，实际错误: %v", err)
	}
	_, err = actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "evidence_accessed", CustomerID: "customer-buyer", EvidenceID: "missing-evidence", Reason: "查看原话",
	})
	if !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("不存在或不属于当前配对的证据必须拒绝，实际错误: %v", err)
	}
	_, err = actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 0, Action: "opened", CustomerID: "customer-buyer", Reason: "缺少员工",
	})
	if !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("缺少员工身份必须拒绝，实际错误: %v", err)
	}
	_, err = actionRepository.RecordEmployeeAction(ctx, 74, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "opened", CustomerID: "customer-buyer", Reason: "跨租户",
	})
	if !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) && !errors.Is(err, repository.ErrSupplyChainEmployeeActionUnavailable) {
		t.Fatalf("跨租户访问必须拒绝，实际错误: %v", err)
	}
}

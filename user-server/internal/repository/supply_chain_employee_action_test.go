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

func TestSupplyChainEmployeeActionRepository_VisibleRevisionPairBinding(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t, &model.ChannelAccount{})
	ctx := tenant.WithTenantID(context.Background(), 73)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyerItem := model.SupplyChainItem{ID: "employee-visible-buyer", TenantID: 73, CustomerID: "customer-buyer", Role: model.SupplyChainRoleBuyer, SourceAccountID: "employee-account", Status: model.SupplyChainStatusActive, CurrentRevision: 2, SubstantiveRevision: 1}
	sellerItem := model.SupplyChainItem{ID: "employee-visible-seller", TenantID: 73, CustomerID: "customer-seller", Role: model.SupplyChainRoleSeller, SourceAccountID: "employee-seller-account", Status: model.SupplyChainStatusActive, CurrentRevision: 2, SubstantiveRevision: 1}
	if err := database.WithContext(ctx).Create(&buyerItem).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&sellerItem).Error; err != nil {
		t.Fatal(err)
	}
	revisions := []model.SupplyChainItemRevision{
		{TenantID: 73, ItemID: buyerItem.ID, Revision: 1},
		{TenantID: 73, ItemID: buyerItem.ID, Revision: 2},
		{TenantID: 73, ItemID: sellerItem.ID, Revision: 1},
		{TenantID: 73, ItemID: sellerItem.ID, Revision: 2},
	}
	if err := database.WithContext(ctx).Create(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	effectiveAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	scopeAuthorization := model.SupplyChainMatchScopeAuthorization{
		ID: "employee-visible-scope", TenantID: 73, GrantedByUserID: 1, GrantedToGroupID: "employee-visible-group", GroupVersion: 1,
		AccountIDsJSON: `["employee-account"]`, Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &effectiveAt,
	}
	if err := database.WithContext(ctx).Create(&scopeAuthorization).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainAgent{ID: 74, TenantID: 73, Name: "employee-visible-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.ChannelAccount{ID: 74, TenantID: 73, ChannelID: 1, Name: "employee-visible-channel", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainAccountBinding{
		TenantID: 73, ChannelAccountID: "74", AgentID: 74,
		AccountGroupID: "employee-visible-group", AccountGroupVersion: 1, Enabled: true, Version: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	pairScopeID := scopeAuthorization.ID
	pairScopeVersion := scopeAuthorization.Version
	pair := model.SupplyChainMatchPair{ID: "employee-visible-pair", TenantID: 73, BuyerItemID: buyerItem.ID, BuyerRevision: 1, SellerItemID: sellerItem.ID, SellerRevision: 1, MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion, Status: "notified"}
	if err := database.WithContext(ctx).Create(&pair).Error; err != nil {
		t.Fatal(err)
	}
	notification := model.SupplyChainNotificationEvent{ID: "employee-visible-notification", TenantID: 73, PairID: pair.ID, ChannelAccountID: "employee-account", ViewLevel: "safe_task"}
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
	actionRepository := repository.NewSupplyChainEmployeeActionRepositoryWithDB(database)
	if _, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "opened", CustomerID: "customer-buyer", Reason: "visible revision opens",
	}); err != nil {
		t.Fatalf("pair matching visible revision must accept action: %v", err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id = ?", 73, pair.ID).Update("buyer_revision", 2).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "read", CustomerID: "customer-buyer", Reason: "non-visible pair revision",
	}); !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("pair pinned to non-visible revision must reject action, got %v", err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainMatchPair{}).
		Where("tenant_id = ? AND id = ?", 73, pair.ID).Update("buyer_revision", 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", 73, buyerItem.ID).
		Updates(map[string]any{"current_revision": 3, "substantive_revision": 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainItemRevision{TenantID: 73, ItemID: buyerItem.ID, Revision: 3}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "read", CustomerID: "customer-buyer", Reason: "substantive revision moved",
	}); !errors.Is(err, repository.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("substantive revision must reject old pair action, got %v", err)
	}
}

func TestSupplyChainEmployeeActionRepository_RecordsDistinctImmutableEvents(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	database := testutil.NewTestDB(t, &model.ChannelAccount{})
	ctx := tenant.WithTenantID(context.Background(), 73)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	buyerItem := model.SupplyChainItem{ID: "employee-buyer", TenantID: 73, CustomerID: "customer-buyer", Role: model.SupplyChainRoleBuyer, SourceAccountID: "employee-account", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	if err := database.WithContext(ctx).Create(&buyerItem).Error; err != nil {
		t.Fatal(err)
	}
	sellerItem := model.SupplyChainItem{ID: "employee-seller", TenantID: 73, CustomerID: "customer-seller", Role: model.SupplyChainRoleSeller, SourceAccountID: "employee-seller-account", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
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
	effectiveAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	scopeAuthorization := model.SupplyChainMatchScopeAuthorization{
		ID: "employee-scope", TenantID: 73, GrantedByUserID: 1, GrantedToGroupID: "employee-group", GroupVersion: 1,
		AccountIDsJSON: `["employee-account"]`, Version: 1, Status: model.SupplyChainStatusActive, EffectiveAt: &effectiveAt,
	}
	if err := database.WithContext(ctx).Create(&scopeAuthorization).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainAgent{ID: 73, TenantID: 73, Name: "employee-agent", Status: model.SupplyChainStatusActive, Version: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.ChannelAccount{ID: 73, TenantID: 73, ChannelID: 1, Name: "employee-channel", Type: "dm", Status: 1, DataScope: "{}", OwnerUserIDs: model.JSONStrings{}}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.WithContext(ctx).Create(&model.SupplyChainAccountBinding{
		TenantID: 73, ChannelAccountID: "73", AgentID: 73,
		AccountGroupID: "employee-group", AccountGroupVersion: 1, Enabled: true, Version: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	pairScopeID := scopeAuthorization.ID
	pairScopeVersion := scopeAuthorization.Version
	pair := model.SupplyChainMatchPair{ID: "employee-pair", TenantID: 73, BuyerItemID: buyerItem.ID, BuyerRevision: 1, SellerItemID: sellerItem.ID, SellerRevision: 1, MatchScopeID: &pairScopeID, MatchScopeVersion: &pairScopeVersion, Status: "notified"}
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
		SystemMessageID: 918, AuthorID: "customer-buyer", QuoteReference: "原话", SupportedField: "title", ContentHash: "hash",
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
	claimWrite := repository.SupplyChainEmployeeEventWrite{
		ActorUserID: 23, Action: "claimed", CustomerID: "customer-buyer", Reason: "首次认领",
		BeforeState: "resolved", AfterState: "resolved", IdempotencyKey: "employee-idem-1",
	}
	firstClaim, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, claimWrite)
	if err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	if firstClaim.BeforeState != "unhandled" || firstClaim.AfterState != "claimed" {
		t.Fatalf("server projection state wrong: %+v", firstClaim)
	}
	replayedClaim, err := actionRepository.RecordEmployeeAction(ctx, 73, notification.ID, claimWrite)
	if err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
	if replayedClaim.ID != firstClaim.ID {
		t.Fatalf("idempotent replay must return same event: first=%s replay=%s", firstClaim.ID, replayedClaim.ID)
	}
	var claimCount int64
	if err := database.WithContext(ctx).Model(&model.SupplyChainEmployeeAction{}).
		Where("tenant_id = ? AND notification_id = ? AND action = ?", 73, notification.ID, "claimed").Count(&claimCount).Error; err != nil {
		t.Fatal(err)
	}
	if claimCount != 1 {
		t.Fatalf("idempotent replay created %d claim events", claimCount)
	}
}

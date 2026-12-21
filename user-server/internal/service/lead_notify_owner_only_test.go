package service

import (
	"context"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

func TestLeadNotifyOwnerOnlyUsesOwnerPreferredChannels(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	baseCtx := tenant.WithTenantID(context.Background(), 11)
	db := testutil.NewTestDB(t,
		&model.LeadNotifyOutbox{}, &model.LeadNotifyDelivery{}, &model.LeadMiningNotifyRoute{},
		&model.SystemUser{}, &model.EmployeeNotifyPreference{}, &model.ChannelAccount{}, &model.Channel{},
		&model.LeadNoticeEvent{},
	)
	owner := model.SystemUser{TenantID: 11, Username: "owner-42", Password: "x", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, DataScope: model.DataScopeSelf}
	other := model.SystemUser{TenantID: 11, Username: "other-43", Password: "x", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, DataScope: model.DataScopeSelf}
	for _, user := range []*model.SystemUser{&owner, &other} {
		if err := db.Session(&gorm.Session{SkipHooks: true}).WithContext(baseCtx).Create(user).Error; err != nil {
			t.Fatalf("创建用户失败: %v", err)
		}
	}
	for _, userID := range []uint{owner.ID, other.ID} {
		if err := db.WithContext(baseCtx).Create(&model.EmployeeNotifyPreference{
			TenantID: 11, UserID: userID,
			Channels:   model.JSONStrings{model.LeadNotifyChannelInApp},
			EventTypes: model.JSONStrings{model.EmployeeNotifyEventLeadDiscovery},
		}).Error; err != nil {
			t.Fatalf("创建通知偏好失败: %v", err)
		}
	}
	channel := model.Channel{TenantID: 11, Name: "telegram", Code: "telegram", Type: "dm", Enabled: true}
	if err := db.WithContext(baseCtx).Create(&channel).Error; err != nil {
		t.Fatalf("创建渠道失败: %v", err)
	}
	account := model.ChannelAccount{
		TenantID: 11, ChannelID: channel.ID, Name: "owner-notify-account", Status: 1, DataScope: "{}",
		OwnerUserIDs: model.JSONStrings{strconv.FormatUint(uint64(owner.ID), 10)},
		IdentifyCode: "owner-notify-account-11",
	}
	if err := db.WithContext(baseCtx).Create(&account).Error; err != nil {
		t.Fatalf("创建渠道账号失败: %v", err)
	}
	if err := db.WithContext(baseCtx).Create(&model.LeadMiningNotifyRoute{
		TenantID: 11, RouteID: "legacy-route-43", Channel: "telegram", Scope: "tenant", Enabled: true,
		NotifyUserIDs: model.JSONStrings{strconv.FormatUint(uint64(other.ID), 10)},
		NotifyTypes:   model.JSONStrings{model.LeadNotifyChannelTelegram, model.LeadNotifyChannelInApp},
	}).Error; err != nil {
		t.Fatalf("创建通知路由失败: %v", err)
	}
	ctx := context.WithValue(baseCtx, leadHistoryScopeKey{}, &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{Platform: "telegram"}, tenantID: 11, accountID: account.ID, sourceRef: "ext-ref"})
	sender := &durableLeadNotifySender{}
	outbox := repository.NewLeadNotifyRepository(db)
	svc := NewLeadNotifyServiceWithDeps(
		repository.NewLeadMiningNotifyRouteRepository(),
		repository.NewChannelAccountRepositoryWithDB(db),
		repository.NewLeadNotifyUserRepository(db),
		outbox,
		sender,
	)
	svc.SetEmployeeNotifyStore(repository.NewEmployeeNotifyRepositoryWithDB(db))
	if err := svc.NotifyOwner(ctx, ArchiveClueInput{ClueID: "clue-owner-only", SourceChannel: "telegram", SourceAccountID: "ext-ref"}, "customer-owner-only"); err != nil {
		t.Fatalf("通知负责人失败: %v", err)
	}
	rows := make([]model.LeadNotifyOutbox, 0)
	if err := db.WithContext(baseCtx).Where("tenant_id = ? AND clue_id = ?", 11, "clue-owner-only").Find(&rows).Error; err != nil {
		t.Fatalf("查询通知意图失败: %v", err)
	}
	if len(rows) != 1 || rows[0].Recipient != strconv.FormatUint(uint64(owner.ID), 10) || rows[0].Channel != model.LeadNotifyChannelInApp || rows[0].RouteScope != "owner" {
		t.Fatalf("必须只通知账号负责人且渠道来自负责人偏好: %+v", rows)
	}
	if sender.count() != 1 {
		t.Fatalf("应只投递一次，实际 %d", sender.count())
	}
}

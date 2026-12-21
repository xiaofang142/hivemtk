package service

import (
	"fmt"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func TestSupplyChainMatchWorkerOwnerOnlyNotifiesBothSideOwnersOnceWithoutManualGroup(t *testing.T) {
	fixture := newSupplyChainRuntimeFixture(t)
	if err := fixture.db.WithContext(fixture.ctx).AutoMigrate(&model.EmployeeNotifyPreference{}); err != nil {
		t.Fatal(err)
	}
	autoGroupID := repository.SupplyChainAutoGroupID(fixture.tenantID)
	if err := fixture.db.WithContext(fixture.ctx).Create(&model.SupplyChainAccountNotificationGroup{
		TenantID: fixture.tenantID, GroupID: autoGroupID, Version: 1, CreatedBy: fixture.admin.ID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	ownerIDs := model.JSONStrings{fmt.Sprintf("%d", fixture.employee.ID)}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id IN ?", fixture.tenantID, []uint{fixture.buyerAccount.ID, fixture.sellerAccount.ID}).
		Update("owner_user_ids", ownerIDs).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"account_group_id": autoGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"group_id": autoGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scope.ID).
		Updates(map[string]any{"granted_to_group_id": autoGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.SupplyChainTask{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.task.ID).
		Updates(map[string]any{"account_group_id": autoGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	visibility := &supplyChainWorkerVisibilityStub{deny: true}
	result, err := NewSupplyChainMatchWorker(fixture.config(visibility)).RunTaskMatch(fixture.context(), fixture.tenantID, fixture.task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil || result.Status != SupplyChainMatchRunStatusMatched || len(result.Publications) != 1 {
		t.Fatalf("owner-only match should publish, got %+v", result)
	}
	if len(visibility.requests) != 0 {
		t.Fatalf("owner-only path must use pair-scoped owner visibility, not ACL authorizer; calls=%d", len(visibility.requests))
	}
	if fixture.count(&model.SupplyChainNotificationEvent{}) != 1 || fixture.count(&model.SupplyChainNotificationRecipient{}) != 1 || fixture.count(&model.SupplyChainOutboxDelivery{}) != 1 {
		t.Fatalf("same owner on both accounts must receive one notification: events=%d recipients=%d outbox=%d",
			fixture.count(&model.SupplyChainNotificationEvent{}), fixture.count(&model.SupplyChainNotificationRecipient{}),
			fixture.count(&model.SupplyChainOutboxDelivery{}))
	}
	publication := result.Publications[0].Result
	if publication == nil || len(publication.Notifications) != 1 || len(publication.Notifications[0].Recipients) != 1 {
		t.Fatalf("publication should contain one recipient: %+v", publication)
	}
	recipientResult := publication.Notifications[0].Recipients[0]
	if recipientResult.Recipient.EmployeeUserID != fixture.employee.ID || recipientResult.Projection.Kind != "full" {
		t.Fatalf("owner must receive full pair-scoped view, got %+v projection=%+v", recipientResult.Recipient, recipientResult.Projection)
	}
}

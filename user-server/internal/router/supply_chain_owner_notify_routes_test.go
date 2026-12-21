package router

import (
	"strconv"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/service"
)

func newSupplyChainAutoOwnerNotificationFixture(t *testing.T) (*supplyChainACLRoutesFixture, model.SupplyChainNotificationRecipient) {
	t.Helper()
	fixture := newSupplyChainACLRoutesFixture(t)
	if err := fixture.database.WithContext(fixture.ctx).AutoMigrate(&model.EmployeeNotifyPreference{}); err != nil {
		t.Fatal(err)
	}
	autoGroupID := "auto-tenant-731"
	if err := fixture.database.WithContext(fixture.ctx).Create(&model.SupplyChainAccountNotificationGroup{
		TenantID: fixture.tenantID, GroupID: autoGroupID, Version: 1, CreatedBy: fixture.bothUserID,
	}).Error; err != nil {
		t.Fatal(err)
	}
	ownerIDs := model.JSONStrings{strconv.FormatUint(uint64(fixture.outsiderUserID), 10)}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id IN ?", fixture.tenantID, []uint{201, 202}).
		Update("owner_user_ids", ownerIDs).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"account_group_id": autoGroupID, "account_group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
		Where("tenant_id = ?", fixture.tenantID).
		Updates(map[string]any{"group_id": autoGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
		Updates(map[string]any{"granted_to_group_id": autoGroupID, "group_version": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainNotificationEvent{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.notificationID).
		Update("group_version", 1).Error; err != nil {
		t.Fatal(err)
	}
	recipient := model.SupplyChainNotificationRecipient{
		TenantID: fixture.tenantID, NotificationID: fixture.notificationID,
		EmployeeUserID: fixture.outsiderUserID, ChannelIdentity: "wecom-outsider-731", IdentityVersion: 1,
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&recipient).Error; err != nil {
		t.Fatal(err)
	}
	return fixture, recipient
}

func TestSupplyChainNotificationDetailAutoOwnerGetsPairScopedFullView(t *testing.T) {
	fixture, recipient := newSupplyChainAutoOwnerNotificationFixture(t)
	recorder := fixture.detailRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, recipient.ID)
	envelope := decodeSupplyChainACLDetail(t, recorder)
	if recorder.Code == 200 && envelope.Code != 0 || envelope.Data.Kind != service.SupplyChainNotificationFullView ||
		envelope.Data.Buyer == nil || envelope.Data.Seller == nil ||
		envelope.Data.Buyer.CustomerName != "买方甲" || envelope.Data.Seller.CustomerName != "卖方乙" ||
		envelope.Data.Buyer.Price != "预算8000元/项目" || envelope.Data.Seller.Price != "报价7000元/项目" {
		t.Fatalf("account owner must receive pair-scoped full view without extra ACL: code=%d envelope=%+v body=%s", recorder.Code, envelope, recorder.Body.String())
	}
}

func TestSupplyChainAutoOwnerObservationWithoutCustomerSucceeds(t *testing.T) {
	fixture, _ := newSupplyChainAutoOwnerNotificationFixture(t)
	for _, action := range []string{"read", "opened", "source_clicked"} {
		recorder := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, `{"action":"`+action+`"}`)
		if recorder.Code != 200 {
			t.Fatalf("auto owner observation %s without customer must succeed, code=%d body=%s", action, recorder.Code, recorder.Body.String())
		}
	}
	if fixture.countEmployeeActions() != 3 {
		t.Fatalf("auto owner observations must persist, got %d", fixture.countEmployeeActions())
	}
}

func TestSupplyChainAutoOwnerRecalledSourceDegradesAndBlocksEvidence(t *testing.T) {
	fixture, recipient := newSupplyChainAutoOwnerNotificationFixture(t)
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerHub.ID).
		Update("recalled_at", time.Now().UTC()).Error; err != nil {
		t.Fatal(err)
	}
	recorder := fixture.detailRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, recipient.ID)
	envelope := decodeSupplyChainACLDetail(t, recorder)
	if recorder.Code != 200 || envelope.Data.Kind != service.SupplyChainNotificationSafeTaskView {
		t.Fatalf("recalled source must degrade auto owner detail to safe task: code=%d envelope=%+v body=%s", recorder.Code, envelope, recorder.Body.String())
	}
	actionRecorder := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID,
		`{"action":"evidence_accessed","customer_id":"acl-customer-buyer-731","evidence_id":"acl-evidence-buyer-731"}`)
	if actionRecorder.Code == 200 || fixture.countEmployeeActions() != 0 {
		t.Fatalf("recalled source evidence must be rejected for auto owner: code=%d actions=%d body=%s", actionRecorder.Code, fixture.countEmployeeActions(), actionRecorder.Body.String())
	}
}

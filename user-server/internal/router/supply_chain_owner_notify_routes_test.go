package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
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

func TestSupplyChainAutoOwnerSingleSideSeesBothSidesAndBusinessActionsRequireOwnedSide(t *testing.T) {
	fixture, recipient := newSupplyChainAutoOwnerNotificationFixture(t)
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, 202).
		Update("owner_user_ids", model.JSONStrings{strconv.FormatUint(uint64(fixture.sellerOnlyUserID), 10)}).Error; err != nil {
		t.Fatal(err)
	}
	detail := fixture.detailRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, recipient.ID)
	envelope := decodeSupplyChainACLDetail(t, detail)
	if detail.Code != http.StatusOK || envelope.Data.Kind != service.SupplyChainNotificationFullView ||
		envelope.Data.Buyer == nil || envelope.Data.Seller == nil ||
		envelope.Data.Buyer.CustomerID != fixture.buyerCustomerID || envelope.Data.Seller.CustomerID != fixture.sellerCustomerID {
		t.Fatalf("single-side owner must still see both sides in detail: code=%d envelope=%+v body=%s", detail.Code, envelope, detail.Body.String())
	}
	crossSide := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID,
		fmt.Sprintf(`{"action":"claimed","customer_id":%q,"reason":"认领"}`, fixture.sellerCustomerID))
	if crossSide.Code == http.StatusOK || fixture.countEmployeeActions() != 0 {
		t.Fatalf("cross-side business action must be denied: code=%d actions=%d body=%s", crossSide.Code, fixture.countEmployeeActions(), crossSide.Body.String())
	}
	ownedSide := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID,
		fmt.Sprintf(`{"action":"claimed","customer_id":%q,"reason":"认领"}`, fixture.buyerCustomerID))
	if ownedSide.Code != http.StatusOK {
		t.Fatalf("owned-side business action must succeed: code=%d body=%s", ownedSide.Code, ownedSide.Body.String())
	}
	observation := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, `{"action":"opened"}`)
	if observation.Code != http.StatusOK {
		t.Fatalf("auto owner observation without customer must succeed: code=%d body=%s", observation.Code, observation.Body.String())
	}
	var actionEnvelope supplyChainACLEmployeeActionEnvelope
	if err := json.Unmarshal(observation.Body.Bytes(), &actionEnvelope); err != nil {
		t.Fatal(err)
	}
	if actionEnvelope.Data.CustomerID != fixture.buyerCustomerID {
		t.Fatalf("observation customer must resolve to current owned side, got %+v", actionEnvelope.Data)
	}
	if fixture.countEmployeeActions() != 2 {
		t.Fatalf("expected two persisted actions, got %d", fixture.countEmployeeActions())
	}
	ownedEvidence := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID,
		fixture.evidenceActionBody("acl-evidence-buyer-731"))
	if ownedEvidence.Code != http.StatusOK {
		t.Fatalf("owned-side evidence access must succeed: code=%d body=%s", ownedEvidence.Code, ownedEvidence.Body.String())
	}
}

func TestSupplyChainAutoOwnerRejectsRemovedOwnerAndDisabledBinding(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, fixture *supplyChainACLRoutesFixture)
	}{
		{
			name: "removed owner",
			mutate: func(t *testing.T, fixture *supplyChainACLRoutesFixture) {
				t.Helper()
				if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
					Where("tenant_id = ? AND id IN ?", fixture.tenantID, []uint{201, 202}).
					Update("owner_user_ids", model.JSONStrings{}).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "disabled binding",
			mutate: func(t *testing.T, fixture *supplyChainACLRoutesFixture) {
				t.Helper()
				if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
					Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, "201").
					Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "disabled account",
			mutate: func(t *testing.T, fixture *supplyChainACLRoutesFixture) {
				t.Helper()
				if err := fixture.database.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
					Where("tenant_id = ? AND id = ?", fixture.tenantID, 201).
					Update("status", 0).Error; err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, recipient := newSupplyChainAutoOwnerNotificationFixture(t)
			testCase.mutate(t, fixture)
			detail := fixture.detailRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, recipient.ID)
			if detail.Code == http.StatusOK {
				envelope := decodeSupplyChainACLDetail(t, detail)
				if envelope.Data.Kind == service.SupplyChainNotificationFullView || envelope.Data.Buyer != nil || envelope.Data.Seller != nil {
					t.Fatalf("invalid owner state must not expose full detail: %s", detail.Body.String())
				}
			}
			for _, hidden := range []string{"买方原话需要上海投流", "卖方原话承接上海投流", "预算8000元/项目", "报价7000元/项目"} {
				if strings.Contains(detail.Body.String(), hidden) {
					t.Fatalf("denied detail leaked %q: %s", hidden, detail.Body.String())
				}
			}
			action := fixture.actionRequest(fixture.tenantID, fixture.outsiderUserID, fixture.notificationID, `{"action":"opened"}`)
			if action.Code == http.StatusOK || fixture.countEmployeeActions() != 0 {
				t.Fatalf("invalid owner state must reject actions: code=%d actions=%d body=%s", action.Code, fixture.countEmployeeActions(), action.Body.String())
			}
		})
	}
}

func TestSupplyChainAutoOwnerEvidenceRequiresCurrentCounterpartAndPairScope(t *testing.T) {
	t.Run("baseline allowed", func(t *testing.T) {
		fixture, _ := newSupplyChainAutoOwnerNotificationFixture(t)
		acl := newSupplyChainSourceACL(fixture.database)
		allowed, err := acl.AuthorizeSupplyChainEmployeeEvidence(fixture.ctx, fixture.tenantID, fixture.outsiderUserID, "acl-evidence-buyer-731")
		if err != nil || !allowed {
			t.Fatalf("current auto owner evidence must be allowed: allowed=%t err=%v", allowed, err)
		}
	})
	t.Run("revoked pair scope rejected", func(t *testing.T) {
		fixture, _ := newSupplyChainAutoOwnerNotificationFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
			Update("status", model.SupplyChainStatusRevoked).Error; err != nil {
			t.Fatal(err)
		}
		acl := newSupplyChainSourceACL(fixture.database)
		allowed, err := acl.AuthorizeSupplyChainEmployeeEvidence(fixture.ctx, fixture.tenantID, fixture.outsiderUserID, "acl-evidence-buyer-731")
		if err != nil || allowed {
			t.Fatalf("revoked pair scope must reject evidence: allowed=%t err=%v", allowed, err)
		}
	})
	t.Run("archived counterpart rejected", func(t *testing.T) {
		fixture, _ := newSupplyChainAutoOwnerNotificationFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItemID).
			Update("status", "archived").Error; err != nil {
			t.Fatal(err)
		}
		acl := newSupplyChainSourceACL(fixture.database)
		allowed, err := acl.AuthorizeSupplyChainEmployeeEvidence(fixture.ctx, fixture.tenantID, fixture.outsiderUserID, "acl-evidence-buyer-731")
		if err != nil || allowed {
			t.Fatalf("archived counterpart must reject evidence: allowed=%t err=%v", allowed, err)
		}
	})
}

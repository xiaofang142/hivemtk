package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

func scAcceptanceFindUserKey(fixture *scAcceptanceFixture, userID uint) string {
	for key, user := range fixture.users {
		if user.ID == userID {
			return key
		}
	}
	return ""
}

func scAcceptanceFindAccountKey(fixture *scAcceptanceFixture, accountID string) string {
	for key, value := range fixture.accountIDs {
		if value == accountID {
			return key
		}
	}
	return ""
}

func scAcceptanceAssertTextContains(t *testing.T, label, text string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if !strings.Contains(text, fragment) {
			t.Fatalf("%s must contain %q, got %s", label, fragment, text)
		}
	}
}

func scAcceptanceAssertTextExcludes(t *testing.T, label, text string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		if strings.Contains(text, fragment) {
			t.Fatalf("%s must not contain %q, got %s", label, fragment, text)
		}
	}
}

func scAcceptanceFindPublicationRecipient(recipients []repository.SupplyChainNotificationPublicationRecipientResult, employeeUserID uint) (repository.SupplyChainNotificationPublicationRecipientResult, bool) {
	for _, recipient := range recipients {
		if recipient.Recipient.EmployeeUserID == employeeUserID {
			return recipient, true
		}
	}
	return repository.SupplyChainNotificationPublicationRecipientResult{}, false
}

func scAcceptanceFindRecipientDispatch(recipients []service.SupplyChainNotificationRecipientDispatchResult, recipientID string) (service.SupplyChainNotificationRecipientDispatchResult, bool) {
	for _, recipient := range recipients {
		if recipient.RecipientID == recipientID {
			return recipient, true
		}
	}
	return service.SupplyChainNotificationRecipientDispatchResult{}, false
}

func scAcceptanceFindChannelResult(channels []service.SupplyChainNotificationChannelDispatchResult, channel service.SupplyChainNotificationTemplateChannel) (service.SupplyChainNotificationChannelDispatchResult, bool) {
	for _, result := range channels {
		if result.Channel == channel {
			return result, true
		}
	}
	return service.SupplyChainNotificationChannelDispatchResult{}, false
}

func TestSCAcceptanceAdminGrantRevokeAuditAndCrossTenantRejections(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.seedAcceptanceFacts()
	admin := fixture.users["admin"]
	zhang := fixture.users["zhang"]
	otherAdmin := fixture.users["otherAdmin"]
	configService := service.NewSupplyChainConfigService(repository.NewSupplyChainConfigRepositoryWithDB(fixture.db))
	scopeService := service.NewSupplyChainScopeAdminService(
		repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db),
		repository.NewChannelAccountRepositoryWithDB(fixture.db),
	)
	groupService := service.NewSupplyChainAccountGroupService(repository.NewSupplyChainAccountGroupRepositoryWithDB(fixture.db))

	preview, err := configService.PreviewBinding(fixture.ctx, fixture.tenantID, admin.ID, fixture.accountIDs["A"])
	if err != nil {
		t.Fatalf("preview enabled synthetic binding: %v", err)
	}
	if !preview.EffectiveEnabled || len(preview.Missing) != 0 || preview.AgentStatus != model.SupplyChainStatusActive ||
		preview.AccountGroupID != fixture.group.GroupID || preview.GroupVersion != fixture.group.Version {
		t.Fatalf("configured binding must preview enabled, got %+v", preview)
	}
	disabledBinding, err := configService.UpdateBinding(fixture.ctx, admin.ID, service.SupplyChainBindingUpdateRequest{
		TenantID: fixture.tenantID, ChannelAccountID: fixture.accountIDs["A"], AgentID: fixture.agent.ID,
		Enabled: false, ExpectedVersion: fixture.bindings["A"].Version, Reason: "合成验收临时停用绑定",
	})
	if err != nil {
		t.Fatalf("disable synthetic binding: %v", err)
	}
	preview, err = configService.PreviewBinding(fixture.ctx, fixture.tenantID, admin.ID, fixture.accountIDs["A"])
	if err != nil || preview.EffectiveEnabled || !scAcceptanceContainsString(preview.Missing, "binding_enabled") {
		t.Fatalf("disabled binding must preview not enabled, got %+v err=%v", preview, err)
	}
	enabledBinding, err := configService.UpdateBinding(fixture.ctx, admin.ID, service.SupplyChainBindingUpdateRequest{
		TenantID: fixture.tenantID, ChannelAccountID: fixture.accountIDs["A"], AgentID: fixture.agent.ID,
		Enabled: true, ExpectedVersion: disabledBinding.Version, Reason: "合成验收重新启用绑定",
	})
	if err != nil {
		t.Fatalf("re-enable synthetic binding: %v", err)
	}
	fixture.bindings["A"] = *enabledBinding
	var configAudits []model.SupplyChainConfigAudit
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Order("id ASC").Find(&configAudits).Error; err != nil {
		t.Fatal(err)
	}
	configActions := map[string]bool{}
	for _, audit := range configAudits {
		if audit.ActorUserID != admin.ID || strings.TrimSpace(audit.Reason) == "" {
			t.Fatalf("config audit must bind actor and reason, got %+v", audit)
		}
		configActions[audit.Action] = true
	}
	for _, action := range []string{"create_agent", "update_agent", "create_binding", "update_binding"} {
		if !configActions[action] {
			t.Fatalf("config audit missing action %s in %+v", action, configAudits)
		}
	}

	accountIDs := make([]string, 0, len(scAcceptanceAccountKeys))
	for _, key := range scAcceptanceAccountKeys {
		accountIDs = append(accountIDs, fixture.accountIDs[key])
	}
	grantRequest := service.SupplyChainScopeGrantRequest{
		TenantID: fixture.tenantID, AgentID: fixture.agent.ID, GroupID: fixture.group.GroupID, AccountIDs: accountIDs,
		Reason: "合成验收尝试授权", Version: 1, GroupVersion: fixture.group.Version,
	}
	if _, err := scopeService.Grant(fixture.ctx, zhang.ID, grantRequest); !errors.Is(err, service.ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("non-admin scope grant must be forbidden, got %v", err)
	}
	if _, err := groupService.Replace(fixture.ctx, zhang.ID, service.SupplyChainAccountGroupReplaceRequest{
		TenantID: fixture.tenantID, GroupID: fixture.group.GroupID,
		ChannelAccountIDs: accountIDs, ExpectedVersion: fixture.group.Version,
		EmployeeUserIDs: []uint{admin.ID, fixture.users["both"].ID}, Reason: "合成验收非管理员改组",
	}); !errors.Is(err, service.ErrSupplyChainAccountGroupAdminForbidden) {
		t.Fatalf("non-admin group change must be forbidden, got %v", err)
	}
	if _, err := configService.UpdateAgent(fixture.ctx, zhang.ID, service.SupplyChainAgentUpdateRequest{
		TenantID: fixture.tenantID, AgentID: fixture.agent.ID, Name: fixture.agent.Name,
		Status: model.SupplyChainStatusActive, ExpectedVersion: fixture.agent.Version, Reason: "合成验收非管理员改定义",
	}); !errors.Is(err, service.ErrSupplyChainConfigAdminForbidden) {
		t.Fatalf("non-admin config update must be forbidden, got %v", err)
	}
	if fixture.currentGroup().Version != fixture.group.Version || fixture.countRows(&model.SupplyChainMatchScopeAuthorization{}) != 0 ||
		fixture.countRows(&model.SupplyChainMatchScopeAuditEvent{}) != 0 {
		t.Fatal("rejected non-admin requests must not change persisted group or scope rows")
	}

	crossTenantCtx := tenant.WithTenantID(context.Background(), fixture.otherTenant)
	if _, err := scopeService.Grant(crossTenantCtx, admin.ID, grantRequest); !errors.Is(err, service.ErrSupplyChainMatchTenantScopeMismatch) {
		t.Fatalf("cross-tenant context grant must be rejected, got %v", err)
	}
	if _, err := scopeService.Grant(fixture.ctx, otherAdmin.ID, grantRequest); !errors.Is(err, service.ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("foreign tenant admin grant must be forbidden, got %v", err)
	}
	if _, err := scopeService.Grant(tenant.WithSystemScope(fixture.ctx), admin.ID, grantRequest); !errors.Is(err, service.ErrSupplyChainMatchSystemScopeForbidden) {
		t.Fatalf("system scope grant must be forbidden, got %v", err)
	}
	missingAgent := grantRequest
	missingAgent.AgentID = 0
	if _, err := scopeService.Grant(fixture.ctx, admin.ID, missingAgent); !errors.Is(err, service.ErrSupplyChainScopeAgentRequired) {
		t.Fatalf("missing grant agent must be rejected, got %v", err)
	}
	unknownAgent := grantRequest
	unknownAgent.AgentID = 999999
	if _, err := scopeService.Grant(fixture.ctx, admin.ID, unknownAgent); !errors.Is(err, service.ErrSupplyChainScopeAgentNotFound) {
		t.Fatalf("unknown grant agent must be rejected, got %v", err)
	}
	foreignAccount := grantRequest
	foreignAccount.AccountIDs = append(append([]string(nil), accountIDs...), fixture.otherAccountID)
	if _, err := scopeService.Grant(fixture.ctx, admin.ID, foreignAccount); !errors.Is(err, service.ErrSupplyChainMatchAccountInvalid) {
		t.Fatalf("foreign tenant account must be rejected, got %v", err)
	}
	missingReason := grantRequest
	missingReason.Reason = " "
	if _, err := scopeService.Grant(fixture.ctx, admin.ID, missingReason); !errors.Is(err, service.ErrSupplyChainScopeReasonRequired) {
		t.Fatalf("missing grant reason must be rejected, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainMatchScopeAuthorization{}) != 0 || fixture.countRows(&model.SupplyChainMatchScopeAuditEvent{}) != 0 {
		t.Fatal("denied grant variants must leave no scope or audit rows")
	}

	scope := fixture.grantSixAccountScope()
	if scope.TenantID != fixture.tenantID || scope.AgentID != fixture.agent.ID || scope.GrantedByUserID != admin.ID ||
		scope.GrantedToGroupID != fixture.group.GroupID || scope.GroupVersion != fixture.group.Version ||
		scope.Version != 1 || scope.Status != model.SupplyChainStatusActive ||
		scope.ExplicitAccountIDsJSON != "[]" ||
		!scAcceptanceSameStringSet(scope.AccountIDsJSON, accountIDs) {
		t.Fatalf("granted scope binding is incorrect: %+v", scope)
	}
	grantAudit := fixture.scopeAudit
	if grantAudit.TenantID != fixture.tenantID || grantAudit.AuthorizationID != scope.ID ||
		grantAudit.AgentID != fixture.agent.ID || grantAudit.ExplicitAccountIDsJSON != "[]" ||
		grantAudit.GroupID != fixture.group.GroupID || !scAcceptanceSameStringSet(grantAudit.AccountIDsJSON, accountIDs) ||
		grantAudit.ActorUserID != admin.ID || grantAudit.Action != "grant" ||
		grantAudit.Reason != "合成验收授予六账号撮合范围" || grantAudit.ScopeVersion != 1 ||
		grantAudit.GroupVersion != fixture.group.Version || grantAudit.AuditCorrelationID != scope.AuditCorrelationID {
		t.Fatalf("grant audit is incomplete: %+v", grantAudit)
	}
	if fixture.groupAudit.ActorUserID != admin.ID || fixture.groupAudit.Action != "members_replace" ||
		fixture.groupAudit.OldGroupVersion != 0 || fixture.groupAudit.NewGroupVersion != fixture.group.Version ||
		!scAcceptanceSameStringSet(fixture.groupAudit.AccountIDsJSON, accountIDs) {
		t.Fatalf("group audit is incomplete: %+v", fixture.groupAudit)
	}
	var snapshots []model.SupplyChainAccountGroupSnapshot
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND group_id = ? AND group_version = ?", fixture.tenantID, fixture.group.GroupID, fixture.group.Version).
		Find(&snapshots).Error; err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != len(scAcceptanceAccountKeys)*4*3 {
		t.Fatalf("expected six accounts x four members x three channel identities snapshots, got %d", len(snapshots))
	}
	for _, snapshot := range snapshots {
		accountKey := scAcceptanceFindAccountKey(fixture, snapshot.ChannelAccountID)
		userKey := scAcceptanceFindUserKey(fixture, snapshot.EmployeeUserID)
		if accountKey == "" || userKey == "" || snapshot.ChannelIdentity != fixture.employeeIdentityForChannel(userKey, snapshot.IdentitySource) ||
			(snapshot.IdentitySource != "wecom" && snapshot.IdentitySource != "feishu" && snapshot.IdentitySource != "telegram") {
			t.Fatalf("snapshot identity mismatch: %+v", snapshot)
		}
	}
	listed, err := scopeService.List(fixture.ctx, admin.ID, fixture.tenantID, 0)
	if err != nil || len(listed) != 1 || listed[0].ID != scope.ID {
		t.Fatalf("admin scope list mismatch: %+v err=%v", listed, err)
	}
	if _, err := scopeService.List(fixture.ctx, zhang.ID, fixture.tenantID, 0); !errors.Is(err, service.ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("non-admin list must be forbidden, got %v", err)
	}

	if _, err := scopeService.Revoke(fixture.ctx, zhang.ID, fixture.tenantID, scope.ID, "合成验收撤销", scope.Version); !errors.Is(err, service.ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("non-admin revoke must be forbidden, got %v", err)
	}
	if _, err := scopeService.Revoke(fixture.ctx, otherAdmin.ID, fixture.tenantID, scope.ID, "合成验收跨租户撤销", scope.Version); !errors.Is(err, service.ErrSupplyChainScopeAdminForbidden) {
		t.Fatalf("foreign admin revoke must be forbidden, got %v", err)
	}
	if _, err := scopeService.Revoke(crossTenantCtx, admin.ID, fixture.tenantID, scope.ID, "合成验收跨租户上下文", scope.Version); !errors.Is(err, service.ErrSupplyChainMatchTenantScopeMismatch) {
		t.Fatalf("cross-tenant revoke context must be rejected, got %v", err)
	}
	if _, err := scopeService.Revoke(fixture.ctx, admin.ID, fixture.tenantID, scope.ID, "", scope.Version); !errors.Is(err, service.ErrSupplyChainScopeReasonRequired) {
		t.Fatalf("revoke without reason must be rejected, got %v", err)
	}
	if _, err := scopeService.Revoke(fixture.ctx, admin.ID, fixture.tenantID, scope.ID, "合成验收错版本", scope.Version+7); !errors.Is(err, service.ErrSupplyChainScopeVersionConflict) {
		t.Fatalf("stale revoke version must conflict, got %v", err)
	}
	revoked, err := scopeService.Revoke(fixture.ctx, admin.ID, fixture.tenantID, scope.ID, "合成验收撤销六账号授权", scope.Version)
	if err != nil {
		t.Fatalf("admin revoke failed: %v", err)
	}
	if revoked.Status != model.SupplyChainStatusRevoked || revoked.Version != scope.Version+1 ||
		!scAcceptanceSameStringSet(revoked.AccountIDsJSON, accountIDs) ||
		revoked.GrantedToGroupID != scope.GrantedToGroupID {
		t.Fatalf("revoked scope state mismatch: %+v", revoked)
	}
	var revokeAudit model.SupplyChainMatchScopeAuditEvent
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND authorization_id = ? AND action = ?", fixture.tenantID, scope.ID, "revoke").
		Order("occurred_at DESC").First(&revokeAudit).Error; err != nil {
		t.Fatal(err)
	}
	if revokeAudit.TenantID != fixture.tenantID || revokeAudit.AuthorizationID != scope.ID ||
		revokeAudit.ActorUserID != admin.ID || revokeAudit.Action != "revoke" ||
		revokeAudit.Reason != "合成验收撤销六账号授权" || revokeAudit.ScopeVersion != scope.Version+1 ||
		revokeAudit.GroupVersion != fixture.group.Version || revokeAudit.AuditCorrelationID != scope.AuditCorrelationID {
		t.Fatalf("revoke audit is incomplete: %+v", revokeAudit)
	}
	if revokeAudit.GroupID != scope.GrantedToGroupID || !scAcceptanceSameStringSet(revokeAudit.AccountIDsJSON, accountIDs) {
		t.Errorf("revoke audit must preserve authorized group and account set: got GroupID=%q AccountIDsJSON=%q", revokeAudit.GroupID, revokeAudit.AccountIDsJSON)
	}
	if _, err := scopeService.Revoke(fixture.ctx, admin.ID, fixture.tenantID, scope.ID, "合成验收重复撤销", scope.Version); !errors.Is(err, service.ErrSupplyChainScopeVersionConflict) {
		t.Fatalf("stale revoke after revocation must conflict, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainMatchScopeAuditEvent{}) != 2 {
		t.Fatalf("expected grant and revoke audits only, got %d", fixture.countRows(&model.SupplyChainMatchScopeAuditEvent{}))
	}

	scopeRepository := repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db)
	reader, ok := scopeRepository.(scAcceptancePersistedScopeReader)
	if !ok {
		t.Fatal("scope repository must implement persisted scope reader")
	}
	verifier := service.NewSupplyChainPersistedMatchScopeVerifier(reader, func() time.Time { return time.Now().UTC() })
	if err := verifier.VerifyMatchScope(fixture.ctx, service.SupplyChainMatchScopeRequest{
		TenantID: fixture.tenantID, ActorUserID: admin.ID, AuthorizationID: scope.ID,
		Version: scope.Version, ChannelAccountIDs: accountIDs,
	}); !errors.Is(err, service.ErrSupplyChainMatchScopeDenied) {
		t.Fatalf("revoked scope must be denied, got %v", err)
	}
	publicationRepository := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(fixture.db)
	revokedWrite := fixture.publicationWriteFor("A", "scaccept-notification-revoked",
		"scaccept-material-revoked",
		scAcceptancePairID(fixture.tenantID, fixture.items["buyerAd"].Item.ID, 1, fixture.items["sellerAd"].Item.ID, 1),
		[]string{"both"})
	if _, err := publicationRepository.PublishSupplyChainNotification(fixture.ctx, revokedWrite); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
		t.Fatalf("revoked scope publication must conflict, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainMatchPair{}) != 0 || fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 0 ||
		fixture.countRows(&model.SupplyChainNotificationEvent{}) != 0 || fixture.countRows(&model.SupplyChainNotificationRecipient{}) != 0 ||
		fixture.countRows(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("revoked scope publication must not persist pair, contribution, notification or outbox rows")
	}
}

func scAcceptanceContainsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestSCAcceptancePersonalScopeQueryAndAssistantIsolation(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	fixture.seedAcceptanceFacts()
	fixture.runSingleMatchTask("buyerAd", map[string]bool{fixture.items["sellerVenueE"].Item.ID: true}, nil)
	published := fixture.publishAcceptanceNotifications()
	pairAd := published.pairID

	zhang := fixture.users["zhang"]
	li := fixture.users["li"]
	both := fixture.users["both"]
	admin := fixture.users["admin"]
	zhangAccounts := []string{fixture.accountIDs["A"], fixture.accountIDs["B"], fixture.accountIDs["C"]}
	liAccounts := []string{fixture.accountIDs["D"], fixture.accountIDs["E"], fixture.accountIDs["F"]}
	bothAccounts := []string{
		fixture.accountIDs["A"], fixture.accountIDs["B"], fixture.accountIDs["C"],
		fixture.accountIDs["D"], fixture.accountIDs["E"], fixture.accountIDs["F"],
	}
	adminAccounts := []string{scAcceptanceAdminOwn}
	adminScope := fixture.personalScope(nil, []string{"adminOwn"})
	adminScope.Accounts[scAcceptanceAdminOwn] = true
	scopes := map[uint]scAcceptancePersonalScope{
		zhang.ID: fixture.personalScope([]string{"A", "B", "C"}, []string{"jia"}),
		li.ID:    fixture.personalScope([]string{"D", "E", "F"}, []string{"yi", "ding", "wu"}),
		both.ID:  fixture.personalScope([]string{"A", "B", "C", "D", "E", "F"}, []string{"jia", "yi", "ding", "wu"}),
		admin.ID: adminScope,
	}
	buyerAdID := fixture.items["buyerAd"].Item.ID
	sellerTutorID := fixture.items["sellerTutor"].Item.ID
	sellerAdID := fixture.items["sellerAd"].Item.ID
	buyerTutorID := fixture.items["buyerTutor"].Item.ID
	sellerVenueEID := fixture.items["sellerVenueE"].Item.ID
	pairTutor := scAcceptancePairID(fixture.tenantID, buyerTutorID, 1, sellerTutorID, 1)

	zhangHidden := []string{
		sellerAdID, buyerTutorID, sellerVenueEID, fixture.items["t2BuyerAd"].Item.ID,
		fixture.customers["yi"].ID, fixture.customers["ding"].ID, fixture.customers["wu"].ID,
		fixture.customers["t2Jia"].ID, "报价人民币7000元每项目", "预算人民币200元每小时",
		"短视频直播场地租赁", "预算人民币9000元每项目", "跨租户投流需求", pairAd, pairTutor,
		"合成卖方乙", "合成买方丁", "合成卖方戊",
	}
	for _, surface := range []string{
		service.SupplyChainQuerySurfaceSearch, service.SupplyChainQuerySurfaceCustomer360,
		service.SupplyChainQuerySurfaceChat, service.SupplyChainQuerySurfaceAssistant,
	} {
		projection := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, zhang.ID, zhangAccounts, surface, nil, scAcceptanceDefaultPagination(), false)
		if projection.Status != service.SupplyChainQueryStatusMatched || projection.Buyer.TotalItems != 1 ||
			projection.Seller.TotalItems != 1 || projection.Buyer.Items[0].ItemID != buyerAdID ||
			projection.Seller.Items[0].ItemID != sellerTutorID {
			t.Fatalf("zhang %s must see only A/B/C items, got %+v", surface, projection)
		}
		buyerAd := scAcceptanceProjectedItemByID(projection, buyerAdID)
		if buyerAd == nil || len(buyerAd.Evidence) != 2 || buyerAd.VisibleMatchCount != 0 || len(buyerAd.Matches) != 0 {
			t.Fatalf("zhang %s visible buyer item and evidence mismatch: %+v", surface, buyerAd)
		}
		sellerTutor := scAcceptanceProjectedItemByID(projection, sellerTutorID)
		if sellerTutor == nil || len(sellerTutor.Evidence) != 1 || sellerTutor.VisibleMatchCount != 0 {
			t.Fatalf("zhang %s visible seller item mismatch: %+v", surface, sellerTutor)
		}
		rendered := scAcceptanceProjectionText(projection)
		scAcceptanceAssertTextExcludes(t, "zhang "+surface+" projection", rendered, zhangHidden...)
	}

	zhangTargetCustomer := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, zhang.ID, zhangAccounts,
		service.SupplyChainQuerySurfaceCustomer360, &service.SupplyChainQueryTarget{CustomerID: fixture.customers["jia"].ID},
		scAcceptanceDefaultPagination(), false)
	if zhangTargetCustomer.Status != service.SupplyChainQueryStatusMatched || zhangTargetCustomer.Buyer.TotalItems != 1 ||
		zhangTargetCustomer.Seller.TotalItems != 1 {
		t.Fatalf("zhang visible customer target mismatch: %+v", zhangTargetCustomer)
	}
	zhangHiddenCustomerTarget := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, zhang.ID, zhangAccounts,
		service.SupplyChainQuerySurfaceCustomer360, &service.SupplyChainQueryTarget{CustomerID: fixture.customers["ding"].ID},
		scAcceptanceDefaultPagination(), false)
	if zhangHiddenCustomerTarget.Status != service.SupplyChainQueryStatusRestricted ||
		zhangHiddenCustomerTarget.Buyer.TotalItems != 0 || zhangHiddenCustomerTarget.Seller.TotalItems != 0 {
		t.Fatalf("zhang hidden customer target must be restricted: %+v", zhangHiddenCustomerTarget)
	}
	scAcceptanceAssertTextExcludes(t, "zhang hidden customer target", scAcceptanceProjectionText(zhangHiddenCustomerTarget),
		buyerTutorID, fixture.customers["ding"].ID, "合成买方丁", "英语家教需求")

	zhangVisibleSourceTarget := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, zhang.ID, zhangAccounts,
		service.SupplyChainQuerySurfaceChat,
		&service.SupplyChainQueryTarget{
			SessionID: fixture.hubs["buyerAd"].ConversationID,
			MessageID: scAcceptanceHubMessageID(fixture.hubs["buyerAd"]),
		}, scAcceptanceDefaultPagination(), false)
	if zhangVisibleSourceTarget.Buyer.TotalItems != 1 || zhangVisibleSourceTarget.Buyer.Items[0].ItemID != buyerAdID {
		t.Fatalf("zhang visible chat source target mismatch: %+v", zhangVisibleSourceTarget)
	}
	zhangHiddenSourceTarget := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, zhang.ID, zhangAccounts,
		service.SupplyChainQuerySurfaceChat,
		&service.SupplyChainQueryTarget{
			SessionID: fixture.hubs["sellerAd"].ConversationID,
			MessageID: scAcceptanceHubMessageID(fixture.hubs["sellerAd"]),
		}, scAcceptanceDefaultPagination(), false)
	if zhangHiddenSourceTarget.Status != service.SupplyChainQueryStatusRestricted {
		t.Fatalf("zhang hidden chat source target must be restricted: %+v", zhangHiddenSourceTarget)
	}
	scAcceptanceAssertTextExcludes(t, "zhang hidden source target", scAcceptanceProjectionText(zhangHiddenSourceTarget),
		sellerAdID, fixture.customers["yi"].ID, "报价人民币7000元每项目", pairAd)

	liHidden := []string{
		buyerAdID, sellerTutorID, fixture.items["t2BuyerAd"].Item.ID,
		fixture.customers["jia"].ID, fixture.customers["t2Jia"].ID,
		"预算上限还是8000元每项目", "报价人民币180元每小时",
		"预算人民币9000元每项目", "跨租户投流需求", "合成买方甲", pairAd, pairTutor,
	}
	for _, surface := range []string{
		service.SupplyChainQuerySurfaceSearch, service.SupplyChainQuerySurfaceCustomer360,
		service.SupplyChainQuerySurfaceChat, service.SupplyChainQuerySurfaceAssistant,
	} {
		projection := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, li.ID, liAccounts, surface, nil, scAcceptanceDefaultPagination(), false)
		if projection.Status != service.SupplyChainQueryStatusMatched || projection.Buyer.TotalItems != 1 ||
			projection.Seller.TotalItems != 2 || projection.Buyer.Items[0].ItemID != buyerTutorID {
			t.Fatalf("li %s must see only D/E/F items, got %+v", surface, projection)
		}
		for _, item := range append(append([]service.SupplyChainQueryProjectedItem{}, projection.Buyer.Items...), projection.Seller.Items...) {
			if item.VisibleMatchCount != 0 || len(item.Matches) != 0 {
				t.Fatalf("li %s must not infer hidden matches: %+v", surface, item)
			}
		}
		scAcceptanceAssertTextExcludes(t, "li "+surface+" projection", scAcceptanceProjectionText(projection), liHidden...)
	}
	liHiddenTarget := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, li.ID, liAccounts,
		service.SupplyChainQuerySurfaceCustomer360, &service.SupplyChainQueryTarget{CustomerID: fixture.customers["jia"].ID},
		scAcceptanceDefaultPagination(), false)
	if liHiddenTarget.Status != service.SupplyChainQueryStatusRestricted || liHiddenTarget.Buyer.TotalItems != 0 ||
		liHiddenTarget.Seller.TotalItems != 0 {
		t.Fatalf("li hidden customer target must be restricted: %+v", liHiddenTarget)
	}
	scAcceptanceAssertTextExcludes(t, "li hidden customer target", scAcceptanceProjectionText(liHiddenTarget),
		buyerAdID, fixture.customers["jia"].ID, "合成买方甲", "预算上限还是8000元每项目")

	bothProjection := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, both.ID, bothAccounts,
		service.SupplyChainQuerySurfaceSearch, nil, scAcceptanceDefaultPagination(), false)
	if bothProjection.Buyer.TotalItems != 2 || bothProjection.Seller.TotalItems != 3 {
		t.Fatalf("both-side viewer must see all tenant items: %+v", bothProjection)
	}
	bothBuyerAd := scAcceptanceProjectedItemByID(bothProjection, buyerAdID)
	bothSellerAd := scAcceptanceProjectedItemByID(bothProjection, sellerAdID)
	if bothBuyerAd == nil || bothBuyerAd.VisibleMatchCount != 1 || len(bothBuyerAd.Matches) != 1 ||
		bothBuyerAd.Matches[0].PairID != pairAd || bothBuyerAd.Matches[0].Counterpart.ItemID != sellerAdID ||
		bothBuyerAd.Matches[0].Counterpart.CustomerID != fixture.customers["yi"].ID || len(bothBuyerAd.Matches[0].Counterpart.Evidence) != 1 {
		t.Fatalf("both-side buyer match projection mismatch: %+v", bothBuyerAd)
	}
	if bothSellerAd == nil || bothSellerAd.VisibleMatchCount != 1 || bothSellerAd.Matches[0].Counterpart.ItemID != buyerAdID {
		t.Fatalf("both-side seller match projection mismatch: %+v", bothSellerAd)
	}

	adminProjection := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, admin.ID, adminAccounts,
		service.SupplyChainQuerySurfaceSearch, nil, scAcceptanceDefaultPagination(), false)
	if adminProjection.Status != service.SupplyChainQueryStatusNoVisibleMatch ||
		adminProjection.Buyer.TotalItems != 0 || adminProjection.Seller.TotalItems != 0 {
		t.Fatalf("admin grant must not expand personal reads: %+v", adminProjection)
	}
	adminTarget := fixture.queryView(fixture.ctx, fixture.tenantID, scopes, admin.ID, adminAccounts,
		service.SupplyChainQuerySurfaceCustomer360, &service.SupplyChainQueryTarget{ItemID: buyerAdID},
		scAcceptanceDefaultPagination(), false)
	if adminTarget.Status != service.SupplyChainQueryStatusRestricted {
		t.Fatalf("admin target without object read must be restricted: %+v", adminTarget)
	}
	adminHidden := []string{buyerAdID, sellerAdID, buyerTutorID, sellerTutorID, sellerVenueEID,
		fixture.customers["jia"].ID, fixture.customers["yi"].ID, pairAd, pairTutor,
		"合成买方甲", "报价人民币7000元每项目", "预算人民币8000元每项目"}
	scAcceptanceAssertTextExcludes(t, "admin projection", scAcceptanceProjectionText(adminProjection), adminHidden...)
	scAcceptanceAssertTextExcludes(t, "admin target", scAcceptanceProjectionText(adminTarget), adminHidden...)

	bothSourceScopes := map[uint]scAcceptancePersonalScope{
		both.ID: fixture.personalScope([]string{"A", "B", "C", "D", "E", "F"}, []string{"jia", "yi", "ding", "wu"}),
	}
	revokedSource := fixture.sourceKey("buyerAdBudget")
	bothSourceScopes[both.ID].Sources[revokedSource] = false
	bothSourceScopes[both.ID].StaleSources[revokedSource] = true
	revokedProjection := fixture.queryView(fixture.ctx, fixture.tenantID, bothSourceScopes, both.ID, bothAccounts,
		service.SupplyChainQuerySurfaceCustomer360, &service.SupplyChainQueryTarget{ItemID: buyerAdID},
		scAcceptanceDefaultPagination(), false)
	revokedBuyerAd := scAcceptanceProjectedItemByID(revokedProjection, buyerAdID)
	if revokedBuyerAd == nil || len(revokedBuyerAd.Evidence) != 1 || !revokedBuyerAd.SourceRestricted ||
		revokedBuyerAd.Evidence[0].Excerpt != fixture.items["buyerAd"].Evidence[0].QuoteReference {
		t.Fatalf("revoked source must hide only affected evidence: %+v", revokedBuyerAd)
	}
	scAcceptanceAssertTextExcludes(t, "revoked source projection", scAcceptanceProjectionText(revokedProjection),
		"预算上限还是8000元每项目", fixture.hubs["buyerAdBudget"].ConversationID)
	revokedSourceTarget := fixture.queryView(fixture.ctx, fixture.tenantID, bothSourceScopes, both.ID, bothAccounts,
		service.SupplyChainQuerySurfaceChat,
		&service.SupplyChainQueryTarget{
			SessionID: fixture.hubs["buyerAdBudget"].ConversationID,
			MessageID: scAcceptanceHubMessageID(fixture.hubs["buyerAdBudget"]),
		}, scAcceptanceDefaultPagination(), false)
	if revokedSourceTarget.Status != service.SupplyChainQueryStatusRestricted {
		t.Fatalf("revoked source link must be restricted: %+v", revokedSourceTarget)
	}
	scAcceptanceAssertTextExcludes(t, "revoked source target", scAcceptanceProjectionText(revokedSourceTarget),
		"预算上限还是8000元每项目", buyerAdID, fixture.customers["jia"].ID)

	recalledAt := time.Now().UTC()
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.hubs["buyerAdBudget"].ID).
		Updates(map[string]any{"recalled_at": recalledAt, "recall_error": "合成验收撤回"}).Error; err != nil {
		t.Fatal(err)
	}

	beforeCounts := []int64{
		fixture.countRows(&model.SupplyChainItem{}), fixture.countRows(&model.SupplyChainItemRevision{}),
		fixture.countRows(&model.SupplyChainItemEvidence{}), fixture.countRows(&model.SupplyChainMatchPair{}),
		fixture.countRows(&model.SupplyChainRecommendationContribution{}), fixture.countRows(&model.SupplyChainNotificationEvent{}),
		fixture.countRows(&model.SupplyChainNotificationRecipient{}), fixture.countRows(&model.SupplyChainOutboxDelivery{}),
		fixture.countRows(&model.SupplyChainEmployeeAction{}),
	}
	sourceAuthorizer := fixture.assistantSourceAuthorizer(map[string][]string{
		"zhang": {"A", "B", "C"}, "li": {"D", "E", "F"},
		"both": {"A", "B", "C", "D", "E", "F"},
	})
	toolset := service.NewSupplyChainAssistantToolsetWithSourceAuthorizer(repository.NewSupplyChainAssistantStoreWithDB(fixture.db), sourceAuthorizer)
	zhangScope := fixture.assistantScope("zhang", "A", "B", "C")
	zhangItems, err := toolset.Execute(fixture.ctx, zhangScope, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainItems})
	if err != nil {
		t.Fatalf("zhang assistant items failed: %v", err)
	}
	zhangItemsText := fmt.Sprintf("%+v", zhangItems)
	scAcceptanceAssertTextContains(t, "zhang assistant items", zhangItemsText, buyerAdID, sellerTutorID, "上海美业抖音信息流投放", "报价人民币180元每小时")
	scAcceptanceAssertTextExcludes(t, "zhang assistant items", zhangItemsText, zhangHidden...)
	scAcceptanceAssertTextExcludes(t, "zhang assistant recalled source", zhangItemsText, "预算上限还是8000元每项目")
	zhangMatches, err := toolset.Execute(fixture.ctx, zhangScope, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainMatches})
	if err != nil {
		t.Fatalf("zhang assistant matches failed: %v", err)
	}
	if len(zhangMatches) != 0 {
		t.Fatalf("zhang must not observe hidden matches: %+v", zhangMatches)
	}
	if _, err := toolset.Execute(fixture.ctx, zhangScope, service.CRMAssistantToolCall{
		Name: service.CRMAssistantToolSupplyChainMatches, CustomerID: fixture.customers["ding"].ID,
	}); !errors.Is(err, service.ErrAssistantForbidden) {
		t.Fatalf("forged hidden customer query must be forbidden, got %v", err)
	}

	liScope := fixture.assistantScope("li", "D", "E", "F")
	liItems, err := toolset.Execute(fixture.ctx, liScope, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainItems})
	if err != nil {
		t.Fatalf("li assistant items failed: %v", err)
	}
	liItemsText := fmt.Sprintf("%+v", liItems)
	scAcceptanceAssertTextContains(t, "li assistant items", liItemsText, buyerTutorID, sellerAdID, sellerVenueEID,
		"报价人民币7000元每项目", "预算人民币200元每小时")
	scAcceptanceAssertTextExcludes(t, "li assistant items", liItemsText, liHidden...)
	liMatches, err := toolset.Execute(fixture.ctx, liScope, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainMatches})
	if err != nil || len(liMatches) != 0 {
		t.Fatalf("li must not observe hidden matches: evidence=%+v err=%v", liMatches, err)
	}

	bothScope := fixture.assistantScope("both", "A", "B", "C", "D", "E", "F")
	bothItems, err := toolset.Execute(fixture.ctx, bothScope, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainItems})
	if err != nil {
		t.Fatalf("both assistant items failed: %v", err)
	}
	bothItemsText := fmt.Sprintf("%+v", bothItems)
	scAcceptanceAssertTextContains(t, "both assistant items", bothItemsText, buyerAdID, sellerAdID, buyerTutorID, sellerTutorID, sellerVenueEID)
	scAcceptanceAssertTextExcludes(t, "both assistant recalled source", bothItemsText, "预算上限还是8000元每项目")
	bothMatches, err := toolset.Execute(fixture.ctx, bothScope, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainMatches})
	if err != nil {
		t.Fatalf("both assistant matches failed: %v", err)
	}
	bothMatchesText := fmt.Sprintf("%+v", bothMatches)
	scAcceptanceAssertTextContains(t, "both assistant matches", bothMatchesText, pairAd,
		buyerAdID, sellerAdID, "合成买方甲", "合成卖方乙")

	adminScopeAssistant := fixture.assistantScope("admin", "adminOwn")
	adminEvidence, adminErr := toolset.Execute(fixture.ctx, adminScopeAssistant, service.CRMAssistantToolCall{Name: service.CRMAssistantToolSupplyChainItems})
	adminAssistantText := fmt.Sprintf("%+v %v", adminEvidence, adminErr)
	scAcceptanceAssertTextExcludes(t, "admin assistant", adminAssistantText, adminHidden...)

	afterCounts := []int64{
		fixture.countRows(&model.SupplyChainItem{}), fixture.countRows(&model.SupplyChainItemRevision{}),
		fixture.countRows(&model.SupplyChainItemEvidence{}), fixture.countRows(&model.SupplyChainMatchPair{}),
		fixture.countRows(&model.SupplyChainRecommendationContribution{}), fixture.countRows(&model.SupplyChainNotificationEvent{}),
		fixture.countRows(&model.SupplyChainNotificationRecipient{}), fixture.countRows(&model.SupplyChainOutboxDelivery{}),
		fixture.countRows(&model.SupplyChainEmployeeAction{}),
	}
	for index := range beforeCounts {
		if beforeCounts[index] != afterCounts[index] {
			t.Fatalf("read-only query/assistant changed row count at index %d: before=%d after=%d", index, beforeCounts[index], afterCounts[index])
		}
	}

	t2SourceKey := fixture.sourceKey("t2BuyerAd")
	t2Scope := scAcceptancePersonalScope{
		Accounts:     map[string]bool{fixture.otherAccountID: true},
		Customers:    map[string]bool{fixture.customers["t2Jia"].ID: true},
		Sources:      map[scAcceptanceSourceKey]bool{t2SourceKey: true},
		StaleSources: map[scAcceptanceSourceKey]bool{},
	}
	scopesTwo := map[uint]scAcceptancePersonalScope{fixture.users["otherAdmin"].ID: t2Scope}
	t2Projection := fixture.queryView(fixture.ctxTwo, fixture.otherTenant, scopesTwo, fixture.users["otherAdmin"].ID,
		[]string{fixture.otherAccountID}, service.SupplyChainQuerySurfaceSearch, nil, scAcceptanceDefaultPagination(), false)
	if t2Projection.Status != service.SupplyChainQueryStatusMatched || t2Projection.Buyer.TotalItems != 1 ||
		t2Projection.Buyer.Items[0].ItemID != fixture.items["t2BuyerAd"].Item.ID {
		t.Fatalf("tenant two projection mismatch: %+v", t2Projection)
	}
	t2Text := scAcceptanceProjectionText(t2Projection)
	scAcceptanceAssertTextContains(t, "tenant two projection", t2Text,
		fixture.items["t2BuyerAd"].Item.ID, fixture.customers["t2Jia"].ID, "跨租户投流需求", "预算人民币9000元每项目")
	scAcceptanceAssertTextExcludes(t, "tenant two projection", t2Text,
		buyerAdID, sellerAdID, fixture.customers["jia"].ID, pairAd, pairTutor, "预算上限还是8000元每项目")
	if fixture.scope.TenantID != fixture.tenantID {
		t.Fatalf("scope tenant mismatch: %+v", fixture.scope)
	}
}

func TestSCAcceptanceUnverifiedDeliveryLeavesCategoryMismatchPending(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	fixture.seedAcceptanceFacts()
	denied := map[string]bool{fixture.items["sellerVenueE"].Item.ID: true}
	_, result := fixture.runSingleMatchTask("buyerAd", denied, nil)
	if len(result.Triggers) != 1 || result.Triggers[0].PendingCount != 1 || len(result.Pairs) != 2 {
		t.Fatalf("expected one exact and one pending pair: %+v", result)
	}
	for _, pair := range result.Pairs {
		if pair.SellerItemID == fixture.items["sellerTutor"].Item.ID {
			if pair.FitClass != "pending" || pair.ContributionCreated != 0 ||
				!strings.Contains(pair.QualificationJSON, service.SupplyChainMatchReasonCategoryMismatch) {
				t.Fatalf("category mismatch must await confirmation: %+v", pair)
			}
			return
		}
	}
	t.Fatal("missing pending tutor candidate")
}

func TestSCAcceptanceCrossAccountBidirectionalMatchingAndPreRankFiltering(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	scope := fixture.grantSixAccountScope()
	fixture.seedMatchingFacts()
	deniedItem := fixture.items["sellerVenueE"].Item.ID
	buyerAdID := fixture.items["buyerAd"].Item.ID
	sellerAdID := fixture.items["sellerAd"].Item.ID
	sellerTutorID := fixture.items["sellerTutor"].Item.ID
	pairAd := scAcceptancePairID(fixture.tenantID, buyerAdID, 1, sellerAdID, 1)
	authorizer, firstResult := fixture.runSingleMatchTask("buyerAd", map[string]bool{deniedItem: true}, nil)

	if firstResult.Status != service.SupplyChainMatchRunStatusMatched || len(firstResult.Pairs) != 1 {
		t.Fatalf("cross-account buyer trigger must match across personal scopes: %+v", firstResult)
	}
	firstPair := firstResult.Pairs[0]
	if firstPair.PairID != pairAd || firstPair.BuyerItemID != buyerAdID || firstPair.SellerItemID != sellerAdID ||
		firstPair.BuyerCustomerID != fixture.customers["jia"].ID || firstPair.SellerCustomerID != fixture.customers["yi"].ID ||
		firstPair.FitClass != "exact" || firstPair.PairStatus != "pending" ||
		!firstPair.Created || firstPair.Updated || firstPair.ContributionCreated != 0 ||
		firstPair.MatchScopeID != scope.ID || firstPair.MatchScopeVersion != scope.Version {
		t.Fatalf("unexpected first cross-group pair result: %+v", firstPair)
	}
	if len(firstResult.Triggers) != 1 {
		t.Fatalf("buyer trigger must produce one result group: %+v", firstResult.Triggers)
	}
	trigger := firstResult.Triggers[0]
	if trigger.QualifiedCount != 1 || trigger.ExcludedCount < 1 || trigger.FilteredCount < 1 {
		t.Fatalf("candidate counts must preserve qualified/excluded/filtered states: %+v", trigger)
	}
	skippedDenied := false
	for _, skipped := range firstResult.SkippedCandidates {
		if skipped.CandidateItemID == deniedItem && skipped.ReasonCode == service.SupplyChainMatchRunFailureItemAuthorizationDenied {
			skippedDenied = true
		}
	}
	if !skippedDenied {
		t.Fatalf("denied candidate must be filtered before ranking, skipped=%+v", firstResult.SkippedCandidates)
	}
	deliveryMismatch := false
	for _, candidate := range trigger.Candidates {
		if candidate.SellerItemID == deniedItem || candidate.BuyerItemID == deniedItem {
			t.Fatalf("denied candidate must not reach evaluated candidates: %+v", trigger.Candidates)
		}
		if candidate.SellerItemID == sellerTutorID {
			if candidate.Status != service.SupplyChainMatchCandidateStatusExcluded || candidate.Evaluation == nil {
				t.Fatalf("incompatible delivery must be excluded: %+v", candidate)
			}
			for _, reason := range candidate.Evaluation.Reasons {
				if reason.Code == service.SupplyChainMatchReasonDeliveryModeMismatch {
					deliveryMismatch = true
				}
			}
		}
	}
	if !deliveryMismatch {
		t.Fatal("missing delivery conflict between onsite demand and online tutor")
	}
	deniedRequestSeen := false
	for _, request := range authorizer.itemRequests {
		if request.ItemID == deniedItem {
			deniedRequestSeen = true
			if request.TenantID != fixture.tenantID || request.ScopeID != scope.ID ||
				request.ScopeVersion != scope.Version || request.GroupID != scope.GrantedToGroupID ||
				request.GroupVersion != scope.GroupVersion {
				t.Fatalf("authorization request must carry current scope context: %+v", request)
			}
		}
	}
	if !deniedRequestSeen {
		t.Fatal("authorizer must be consulted for candidate before ranking")
	}

	_, reverseResult := fixture.runSingleMatchTask("sellerAd", map[string]bool{deniedItem: true}, nil)
	if reverseResult.Status != service.SupplyChainMatchRunStatusMatched || len(reverseResult.Pairs) != 1 ||
		reverseResult.Pairs[0].PairID != pairAd || reverseResult.Pairs[0].Created ||
		!reverseResult.Pairs[0].Updated || reverseResult.Pairs[0].ContributionCreated != 0 {
		t.Fatalf("reverse trigger must deduplicate canonical pair and contribution: %+v", reverseResult)
	}
	_, repeated := fixture.runSingleMatchTask("buyerAd", map[string]bool{deniedItem: true}, nil)
	if repeated.Status != service.SupplyChainMatchRunStatusMatched || len(repeated.Pairs) != 1 ||
		repeated.Pairs[0].PairID != pairAd || repeated.Pairs[0].Created ||
		repeated.Pairs[0].ContributionCreated != 0 {
		t.Fatalf("repeated task must not duplicate pair or contribution: %+v", repeated)
	}
	if fixture.countRows(&model.SupplyChainMatchPair{}) != 1 || fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 0 {
		t.Fatalf("match run must persist pair without premature contributions: pairs=%d contributions=%d",
			fixture.countRows(&model.SupplyChainMatchPair{}), fixture.countRows(&model.SupplyChainRecommendationContribution{}))
	}

	scopeRepository := repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db)
	reader, ok := scopeRepository.(scAcceptancePersistedScopeReader)
	if !ok {
		t.Fatal("scope repository must implement persisted scope reader")
	}
	verifier := service.NewSupplyChainPersistedMatchScopeVerifier(reader, func() time.Time { return time.Now().UTC() })
	participation := &scAcceptanceCandidateParticipation{}
	candidateService := service.NewSupplyChainCandidateScopeService(participation, verifier, nil)
	actorScope := service.SupplyChainCandidateActorScope{
		TenantID: fixture.tenantID, ActorUserID: fixture.users["admin"].ID,
		Authorization: scope, GroupID: scope.GrantedToGroupID, GroupVersion: scope.GroupVersion,
	}
	candidates := []service.SupplyChainCandidate{
		{
			ID: "scaccept-candidate-allowed",
			Buyer: service.SupplyChainCandidateItem{
				TenantID: fixture.tenantID, ItemID: buyerAdID, SourceAccountID: fixture.accountIDs["A"],
			},
			Seller: service.SupplyChainCandidateItem{
				TenantID: fixture.tenantID, ItemID: sellerAdID, SourceAccountID: fixture.accountIDs["D"],
			},
		},
		{
			ID: "scaccept-candidate-foreign",
			Buyer: service.SupplyChainCandidateItem{
				TenantID: fixture.tenantID, ItemID: buyerAdID, SourceAccountID: fixture.accountIDs["A"],
			},
			Seller: service.SupplyChainCandidateItem{
				TenantID: fixture.tenantID, ItemID: fixture.items["t2BuyerAd"].Item.ID, SourceAccountID: fixture.otherAccountID,
			},
		},
	}
	allowed, err := candidateService.FilterAllowed(fixture.ctx, actorScope, candidates)
	if err != nil || len(allowed) != 1 || allowed[0].ID != "scaccept-candidate-allowed" {
		t.Fatalf("candidate scope filter must keep only authorized accounts: allowed=%+v err=%v", allowed, err)
	}
	if len(participation.calls) != 2 {
		t.Fatalf("foreign candidate must be filtered before participation, calls=%+v", participation.calls)
	}
	for _, request := range participation.calls {
		if request.ScopeID != scope.ID || request.ScopeVersion != scope.Version ||
			request.GroupID != scope.GrantedToGroupID || request.GroupVersion != scope.GroupVersion {
			t.Fatalf("participation request must bind current scope/group versions: %+v", request)
		}
	}
	forgedAccountsJSON, _ := json.Marshal([]string{
		fixture.accountIDs["A"], fixture.accountIDs["B"], fixture.accountIDs["C"],
		fixture.accountIDs["D"], fixture.accountIDs["E"], fixture.accountIDs["F"], fixture.otherAccountID,
	})
	forgedScope := actorScope
	forgedAuthorization := scope
	forgedAuthorization.AccountIDsJSON = string(forgedAccountsJSON)
	forgedScope.Authorization = forgedAuthorization
	if _, err := candidateService.FilterAllowed(fixture.ctx, forgedScope, candidates); !errors.Is(err, service.ErrSupplyChainCandidateScopeDenied) {
		t.Fatalf("forged widened account set must be denied, got %v", err)
	}
	versionForged := actorScope
	versionForged.Authorization = scope
	versionForged.Authorization.Version = scope.Version + 1
	if _, err := candidateService.FilterAllowed(fixture.ctx, versionForged, candidates); !errors.Is(err, service.ErrSupplyChainCandidateScopeDenied) {
		t.Fatalf("forged authorization version must be denied, got %v", err)
	}
	groupForged := actorScope
	groupForged.GroupVersion = scope.GroupVersion + 1
	if _, err := candidateService.FilterAllowed(fixture.ctx, groupForged, candidates); !errors.Is(err, service.ErrSupplyChainCandidateScopeDenied) {
		t.Fatalf("forged group version must be denied, got %v", err)
	}
	if _, err := candidateService.FilterAllowed(fixture.ctxTwo, actorScope, candidates); !errors.Is(err, service.ErrSupplyChainCandidateScopeDenied) {
		t.Fatalf("cross-tenant candidate context must be denied, got %v", err)
	}
	if _, err := candidateService.FilterAllowed(tenant.WithSystemScope(fixture.ctx), actorScope, candidates); !errors.Is(err, service.ErrSupplyChainCandidateScopeDenied) {
		t.Fatalf("system scope candidate filter must be denied, got %v", err)
	}
}

func TestSCAcceptanceMultipleCanonicalPairsWithinOneAuthorizedScope(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	fixture.seedMatchingFacts()
	deniedItems := map[string]bool{fixture.items["sellerVenueE"].Item.ID: true}
	_, first := fixture.runSingleMatchTask("buyerAd", deniedItems, nil)
	if first.Status != service.SupplyChainMatchRunStatusMatched || len(first.Pairs) != 1 {
		t.Fatalf("first canonical pair trigger failed: %+v", first)
	}
	buyerTutorID := fixture.items["buyerTutor"].Item.ID
	sellerTutorID := fixture.items["sellerTutor"].Item.ID
	expectedPair := scAcceptancePairID(fixture.tenantID, buyerTutorID, 1, sellerTutorID, 1)
	_, second := fixture.runSingleMatchTask("buyerTutor", deniedItems, nil)
	if second.Status != service.SupplyChainMatchRunStatusMatched || len(second.Pairs) != 1 ||
		second.Pairs[0].PairID != expectedPair || !second.Pairs[0].Created ||
		second.Pairs[0].ContributionCreated != 0 {
		t.Fatalf("same authorized scope must persist multiple canonical pairs: second=%+v expectedPair=%s",
			second, expectedPair)
	}
	if fixture.countRows(&model.SupplyChainMatchPair{}) != 2 ||
		fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 0 {
		t.Fatalf("two canonical pairs must persist without premature contributions, got pairs=%d contributions=%d",
			fixture.countRows(&model.SupplyChainMatchPair{}), fixture.countRows(&model.SupplyChainRecommendationContribution{}))
	}
}

func TestSCAcceptanceCrossAccountEvidenceRestrictsNotificationDetails(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	fixture.seedAcceptanceFacts()
	published := fixture.publishAcceptanceNotifications()
	for _, event := range []repository.SupplyChainNotificationPublicationResult{*published.buyerResult, *published.sellerResult} {
		recipient, ok := scAcceptanceFindPublicationRecipient(event.Notifications[0].Recipients, fixture.users["both"].ID)
		if !ok || recipient.Projection.Kind != repository.SupplyChainNotificationPublicationViewSafeTask ||
			recipient.Projection.Buyer != nil || recipient.Projection.Seller != nil {
			t.Fatalf("cross-account budget evidence must restrict details even for a shared owner: %+v", recipient)
		}
	}
}

func TestSCAcceptanceNotificationPublicationProjectionDispatchAndUnknown(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	fixture.seedFactsWithBudgetSource("A")
	published := fixture.publishAcceptanceNotifications()
	if published.pairID != scAcceptancePairID(fixture.tenantID, fixture.items["buyerAd"].Item.ID, 1, fixture.items["sellerAd"].Item.ID, 1) {
		t.Fatalf("published pair ID mismatch: %s", published.pairID)
	}
	if published.buyerResult.Pair.ID != published.pairID || published.buyerResult.Pair.Status != "notified" ||
		len(published.buyerResult.Contributions) != 2 || len(published.sellerResult.Contributions) != 2 {
		t.Fatalf("publication pair/contribution state mismatch: buyer=%+v seller=%+v", published.buyerResult, published.sellerResult)
	}
	if len(published.buyerResult.Notifications) != 1 || len(published.sellerResult.Notifications) != 1 {
		t.Fatalf("expected one notification per account side, got buyer=%d seller=%d",
			len(published.buyerResult.Notifications), len(published.sellerResult.Notifications))
	}
	buyerNotification := published.buyerResult.Notifications[0]
	sellerNotification := published.sellerResult.Notifications[0]
	if buyerNotification.Event.ID != "scaccept-notification-buyer-ad" ||
		buyerNotification.Event.ChannelAccountID != fixture.accountIDs["A"] ||
		buyerNotification.Event.GroupVersion != fixture.group.Version ||
		buyerNotification.Event.ViewLevel != "safe_task" || buyerNotification.Event.TemplateVersion != 1 ||
		buyerNotification.Event.Status != "pending" {
		t.Fatalf("buyer notification event snapshot mismatch: %+v", buyerNotification.Event)
	}
	if sellerNotification.Event.ID != "scaccept-notification-seller-ad" ||
		sellerNotification.Event.ChannelAccountID != fixture.accountIDs["D"] ||
		sellerNotification.Event.GroupVersion != fixture.group.Version || sellerNotification.Event.Status != "pending" {
		t.Fatalf("seller notification event snapshot mismatch: %+v", sellerNotification.Event)
	}
	bothRecipient, ok := scAcceptanceFindPublicationRecipient(buyerNotification.Recipients, fixture.users["both"].ID)
	if !ok || bothRecipient.Projection.Kind != repository.SupplyChainNotificationPublicationViewFull ||
		bothRecipient.Projection.Buyer == nil || bothRecipient.Projection.Seller == nil ||
		bothRecipient.Projection.Buyer.CustomerID != fixture.customers["jia"].ID ||
		bothRecipient.Projection.Seller.CustomerID != fixture.customers["yi"].ID ||
		bothRecipient.Outbox.Status != "pending" || bothRecipient.Outbox.AttemptCount != 0 ||
		bothRecipient.Outbox.IdempotencyKey == "" {
		t.Fatalf("both-side recipient must get full authorized projection: %+v", bothRecipient)
	}
	for _, userKey := range []string{"sideA", "sideD", "admin"} {
		recipient, exists := scAcceptanceFindPublicationRecipient(buyerNotification.Recipients, fixture.users[userKey].ID)
		if !exists || recipient.Projection.Kind != repository.SupplyChainNotificationPublicationViewSafeTask ||
			recipient.Projection.Buyer != nil || recipient.Projection.Seller != nil ||
			recipient.Projection.Task != "有一条新的供需线索待处理" {
			t.Fatalf("%s must receive only generic safe task projection: %+v", userKey, recipient)
		}
		encoded, err := json.Marshal(recipient.Projection)
		if err != nil {
			t.Fatal(err)
		}
		for _, hidden := range []string{
			fixture.customers["jia"].ID, fixture.customers["yi"].ID,
			fixture.items["buyerAd"].Item.ID, fixture.items["sellerAd"].Item.ID,
			"合成买方甲", "合成卖方乙", "预算人民币8000元每项目", "报价人民币7000元每项目",
		} {
			if strings.Contains(string(encoded), hidden) {
				t.Fatalf("safe task projection leaked %q: %s", hidden, encoded)
			}
		}
	}
	sellerBoth, ok := scAcceptanceFindPublicationRecipient(sellerNotification.Recipients, fixture.users["both"].ID)
	if !ok || sellerBoth.Projection.Kind != repository.SupplyChainNotificationPublicationViewFull {
		t.Fatalf("seller event both-side recipient mismatch: %+v", sellerBoth)
	}
	if fixture.countRows(&model.SupplyChainMatchPair{}) != 1 || fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 2 ||
		fixture.countRows(&model.SupplyChainNotificationEvent{}) != 2 || fixture.countRows(&model.SupplyChainNotificationRecipient{}) != 8 ||
		fixture.countRows(&model.SupplyChainOutboxDelivery{}) != 8 {
		t.Fatalf("unexpected publication row counts pair=%d contribution=%d notification=%d recipient=%d outbox=%d",
			fixture.countRows(&model.SupplyChainMatchPair{}), fixture.countRows(&model.SupplyChainRecommendationContribution{}),
			fixture.countRows(&model.SupplyChainNotificationEvent{}), fixture.countRows(&model.SupplyChainNotificationRecipient{}),
			fixture.countRows(&model.SupplyChainOutboxDelivery{}))
	}
	publicationRepository := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(fixture.db)
	if _, err := publicationRepository.PublishSupplyChainNotification(fixture.ctx, published.buyerWrite); err != nil {
		t.Fatalf("idempotent publication retry failed: %v", err)
	}
	if fixture.countRows(&model.SupplyChainMatchPair{}) != 1 || fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 2 ||
		fixture.countRows(&model.SupplyChainNotificationEvent{}) != 2 || fixture.countRows(&model.SupplyChainNotificationRecipient{}) != 8 ||
		fixture.countRows(&model.SupplyChainOutboxDelivery{}) != 8 {
		t.Fatal("idempotent publication retry must not create new pair/contribution/notification/recipient/outbox rows")
	}
	extraMemberWrite := fixture.publicationWriteFor("A", "scaccept-notification-buyer-ad",
		"scaccept-material-event-ad-1", published.pairID, []string{"both"})
	extraRecipient := fixture.publicationRecipient("nonMember", "A")
	extraMemberWrite.Notifications[0].Recipients = append(extraMemberWrite.Notifications[0].Recipients, extraRecipient)
	if _, err := publicationRepository.PublishSupplyChainNotification(fixture.ctx, extraMemberWrite); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
		t.Fatalf("recipient outside frozen group snapshot must conflict, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainNotificationRecipient{}) != 8 || fixture.countRows(&model.SupplyChainOutboxDelivery{}) != 8 {
		t.Fatal("rejected extra recipient must not persist rows")
	}

	buyerSummary, sellerSummary := fixture.notificationSummaries()
	buyerBaseline := fixture.notificationBaseline(published.buyerResult.Notifications[0].Event.ID)
	memberships := []service.SupplyChainNotificationGroupMembershipProof{{
		GroupID: buyerBaseline.BuyerGroupID, Version: buyerBaseline.BuyerGroupVersion, Current: true,
	}}
	registry := fixture.templateRegistry(service.SupplyChainNotificationChannelWeCom, service.SupplyChainNotificationChannelFeishu)
	dispatchInput := service.SupplyChainNotificationDispatchInput{
		NotificationID: buyerNotification.Event.ID,
		Baseline:       buyerBaseline,
		Buyer:          buyerSummary,
		Seller:         sellerSummary,
		Channels: []service.SupplyChainNotificationDispatchChannel{{
			Channel: service.SupplyChainNotificationChannelWeCom, TemplateVersion: 1,
			DetailLink: "/supply-chain/leads/" + buyerNotification.Event.ID,
		}},
		Templates: registry,
		Recipients: []service.SupplyChainNotificationDispatchRecipient{
			fixture.dispatchRecipient("employee-both", "both", "A", service.SupplyChainNotificationChannelWeCom,
				buyerBaseline, buyerSummary, sellerSummary,
				[]bool{true, true}, []bool{true}, memberships, true),
			fixture.dispatchRecipient("employee-side-a", "sideA", "A", service.SupplyChainNotificationChannelWeCom,
				buyerBaseline, buyerSummary, sellerSummary,
				[]bool{true, true}, []bool{false}, memberships, true),
			fixture.dispatchRecipient("employee-side-d", "sideD", "A", service.SupplyChainNotificationChannelWeCom,
				buyerBaseline, buyerSummary, sellerSummary,
				[]bool{false, false}, []bool{true}, memberships, true),
			fixture.dispatchRecipient("employee-admin", "admin", "A", service.SupplyChainNotificationChannelWeCom,
				buyerBaseline, buyerSummary, sellerSummary,
				[]bool{false, false}, []bool{false}, memberships, true),
		},
	}
	dispatch := service.PlanSupplyChainNotificationDispatch(dispatchInput)
	if len(dispatch.Rejections) != 0 || len(dispatch.Outbox) != 4 || len(dispatch.Recipients) != 4 {
		t.Fatalf("fully authorized dispatch plan failed: %+v", dispatch)
	}
	repeatedDispatch := service.PlanSupplyChainNotificationDispatch(dispatchInput)
	if !reflect.DeepEqual(dispatch, repeatedDispatch) {
		t.Fatal("dispatch planning must be deterministic")
	}
	bothDispatch, ok := scAcceptanceFindRecipientDispatch(dispatch.Recipients, "employee-both")
	if !ok || bothDispatch.AuthorizationRejected || bothDispatch.ViewKind != service.SupplyChainNotificationFullView ||
		bothDispatch.View == nil || bothDispatch.View.Buyer == nil || bothDispatch.View.Seller == nil ||
		bothDispatch.View.Buyer.CustomerName != fixture.customers["jia"].Name ||
		bothDispatch.View.Seller.CustomerName != fixture.customers["yi"].Name ||
		len(bothDispatch.View.Buyer.Sources) != 2 || len(bothDispatch.View.Seller.Sources) != 1 {
		t.Fatalf("both-side dispatch view must include both authorized summaries and all sources: %+v", bothDispatch)
	}
	bothChannel, ok := scAcceptanceFindChannelResult(bothDispatch.Channels, service.SupplyChainNotificationChannelWeCom)
	if !ok || bothChannel.Status != service.SupplyChainNotificationDispatchStatusPlanned ||
		bothChannel.Outbox == nil || bothChannel.IdempotencyKey != service.SupplyChainNotificationIdempotencyKey(
		fixture.tenantID, buyerBaseline.EventID, "employee-both", service.SupplyChainNotificationChannelWeCom) ||
		bothChannel.ChannelIdentity != fixture.users["both"].WeComUserID ||
		!strings.Contains(bothChannel.Outbox.Notification.Body, "/supply-chain/leads/"+buyerNotification.Event.ID) ||
		bothChannel.Outbox.ViewKind != service.SupplyChainNotificationFullView {
		t.Fatalf("both-side dispatch channel/outbox mismatch: %+v", bothChannel)
	}
	for _, recipientID := range []string{"employee-side-a", "employee-side-d", "employee-admin"} {
		recipientDispatch, exists := scAcceptanceFindRecipientDispatch(dispatch.Recipients, recipientID)
		if !exists || recipientDispatch.AuthorizationRejected ||
			recipientDispatch.ViewKind != service.SupplyChainNotificationSafeTaskView ||
			recipientDispatch.View == nil || recipientDispatch.View.Buyer != nil ||
			recipientDispatch.View.Seller != nil || recipientDispatch.View.MatchExists != nil ||
			recipientDispatch.View.MatchCount != nil {
			t.Fatalf("%s must receive only safe task view: %+v", recipientID, recipientDispatch)
		}
		for _, channelResult := range recipientDispatch.Channels {
			if channelResult.Outbox == nil {
				t.Fatalf("%s expected planned safe-task outbox: %+v", recipientID, channelResult)
			}
			body := channelResult.Outbox.Notification.Title + " " + channelResult.Outbox.Notification.Body
			scAcceptanceAssertTextExcludes(t, "safe-task outbox "+recipientID, body,
				fixture.customers["jia"].Name, fixture.customers["yi"].Name,
				"预算人民币8000元每项目", "报价人民币7000元每项目",
				fixture.customers["jia"].ID, fixture.customers["yi"].ID,
				fixture.items["buyerAd"].Item.ID, fixture.items["sellerAd"].Item.ID)
		}
	}

	sellerBaseline := fixture.notificationBaseline(published.sellerResult.Notifications[0].Event.ID)
	sellerMemberships := []service.SupplyChainNotificationGroupMembershipProof{{
		GroupID: sellerBaseline.BuyerGroupID, Version: sellerBaseline.BuyerGroupVersion, Current: true,
	}}
	sellerDispatchInput := service.SupplyChainNotificationDispatchInput{
		NotificationID: sellerNotification.Event.ID,
		Baseline:       sellerBaseline,
		Buyer:          buyerSummary,
		Seller:         sellerSummary,
		Channels: []service.SupplyChainNotificationDispatchChannel{{
			Channel: service.SupplyChainNotificationChannelFeishu, TemplateVersion: 1,
			DetailLink: "/supply-chain/leads/" + sellerNotification.Event.ID,
		}},
		Templates: registry,
		Recipients: []service.SupplyChainNotificationDispatchRecipient{
			fixture.dispatchRecipient("employee-both", "both", "D", service.SupplyChainNotificationChannelFeishu,
				sellerBaseline, buyerSummary, sellerSummary, []bool{true, true}, []bool{true}, sellerMemberships, true),
			fixture.dispatchRecipient("employee-side-a", "sideA", "D", service.SupplyChainNotificationChannelFeishu,
				sellerBaseline, buyerSummary, sellerSummary, []bool{true, true}, []bool{false}, sellerMemberships, true),
			fixture.dispatchRecipient("employee-side-d", "sideD", "D", service.SupplyChainNotificationChannelFeishu,
				sellerBaseline, buyerSummary, sellerSummary, []bool{false, false}, []bool{true}, sellerMemberships, true),
		},
	}
	sellerDispatch := service.PlanSupplyChainNotificationDispatch(sellerDispatchInput)
	if len(sellerDispatch.Rejections) != 0 || len(sellerDispatch.Outbox) != 3 {
		t.Fatalf("seller dispatch plan mismatch: %+v", sellerDispatch)
	}
	sellerBothDispatch, ok := scAcceptanceFindRecipientDispatch(sellerDispatch.Recipients, "employee-both")
	if !ok || sellerBothDispatch.ViewKind != service.SupplyChainNotificationFullView || sellerBothDispatch.View == nil ||
		sellerBothDispatch.View.Seller == nil || sellerBothDispatch.View.Seller.CustomerName != fixture.customers["yi"].Name {
		t.Fatalf("seller both-side dispatch mismatch: %+v", sellerBothDispatch)
	}
	sellerSideA, ok := scAcceptanceFindRecipientDispatch(sellerDispatch.Recipients, "employee-side-a")
	if !ok || sellerSideA.ViewKind != service.SupplyChainNotificationSafeTaskView || sellerSideA.View == nil ||
		sellerSideA.View.Buyer != nil || sellerSideA.View.Seller != nil {
		t.Fatalf("seller single-side dispatch must degrade to safe task: %+v", sellerSideA)
	}

	projectionInput := service.SupplyChainNotificationProjectionInput{
		Baseline: service.SupplyChainNotificationBaseline{
			TenantID: fixture.tenantID, EventID: "scaccept-event-two-groups",
			BuyerGroupID: "scaccept-group-buyer", BuyerGroupVersion: 3,
			SellerGroupID: "scaccept-group-seller", SellerGroupVersion: 5,
		},
		Buyer: buyerSummary, Seller: sellerSummary,
	}
	buyerFullProof := scAcceptanceVisibilityForSummary(buyerSummary, []bool{true, true})
	sellerFullProof := scAcceptanceVisibilityForSummary(sellerSummary, []bool{true})
	projectionInput.Recipients = []service.SupplyChainNotificationRecipientProof{
		{
			TenantID: fixture.tenantID, RecipientID: "employee-both-groups",
			GroupMemberships: []service.SupplyChainNotificationGroupMembershipProof{
				{GroupID: "scaccept-group-buyer", Version: 3, Current: true},
				{GroupID: "scaccept-group-seller", Version: 5, Current: true},
			},
			Buyer: buyerFullProof, Seller: sellerFullProof,
		},
		{
			TenantID: fixture.tenantID, RecipientID: "employee-buyer-group-only",
			GroupMemberships: []service.SupplyChainNotificationGroupMembershipProof{
				{GroupID: "scaccept-group-buyer", Version: 3, Current: true},
			},
			Buyer: buyerFullProof, Seller: sellerFullProof,
		},
		{
			TenantID: fixture.tenantID, RecipientID: "employee-seller-group-only",
			GroupMemberships: []service.SupplyChainNotificationGroupMembershipProof{
				{GroupID: "scaccept-group-seller", Version: 5, Current: true},
			},
			Buyer: buyerFullProof, Seller: sellerFullProof,
		},
		{
			TenantID: fixture.tenantID, RecipientID: "employee-both-groups-missing-source",
			GroupMemberships: []service.SupplyChainNotificationGroupMembershipProof{
				{GroupID: "scaccept-group-buyer", Version: 3, Current: true},
				{GroupID: "scaccept-group-seller", Version: 5, Current: true},
			},
			Buyer: scAcceptanceVisibilityForSummary(buyerSummary, []bool{true, false}), Seller: sellerFullProof,
		},
	}
	views, err := service.ProjectSupplyChainNotification(projectionInput)
	if err != nil || len(views) != 4 {
		t.Fatalf("two-group notification projection failed: views=%+v err=%v", views, err)
	}
	if views[0].Kind != service.SupplyChainNotificationFullView || views[0].Buyer == nil || views[0].Seller == nil {
		t.Fatalf("both-group recipient with both object/source permissions must get full view: %+v", views[0])
	}
	for _, view := range views[1:] {
		if view.Kind != service.SupplyChainNotificationSafeTaskView || view.Buyer != nil || view.Seller != nil ||
			view.MatchExists != nil || view.MatchCount != nil || view.Task != "有一条新的供需线索待处理" {
			t.Fatalf("missing group or source permission must yield generic safe task: %+v", view)
		}
	}
	missingSourceInput := projectionInput
	missingSourceInput.Recipients = []service.SupplyChainNotificationRecipientProof{{
		TenantID: fixture.tenantID, RecipientID: "employee-unproven-source-shape",
		GroupMemberships: projectionInput.Recipients[0].GroupMemberships,
		Buyer:            buyerFullProof, Seller: sellerFullProof,
	}}
	missingSourceInput.Recipients[0].Seller.Sources = append(missingSourceInput.Recipients[0].Seller.Sources,
		service.SupplyChainNotificationSourceVisibilityProof{SessionID: "extra", MessageID: "extra", Visible: true})
	if badViews, badErr := service.ProjectSupplyChainNotification(missingSourceInput); badErr != nil || len(badViews) != 1 ||
		badViews[0].Kind != service.SupplyChainNotificationSafeTaskView || badViews[0].Buyer != nil || badViews[0].Seller != nil ||
		badViews[0].Task != "有一条新的供需线索待处理" {
		t.Fatalf("mismatched per-source proof shape must fail closed to generic safe task: views=%+v err=%v", badViews, badErr)
	}

	staleMembershipInput := dispatchInput
	staleMembershipInput.Recipients = []service.SupplyChainNotificationDispatchRecipient{dispatchInput.Recipients[0]}
	staleMembershipInput.Recipients[0].Proof.GroupMemberships = []service.SupplyChainNotificationGroupMembershipProof{{
		GroupID: buyerBaseline.BuyerGroupID, Version: buyerBaseline.BuyerGroupVersion, Current: false,
	}}
	staleResult := service.PlanSupplyChainNotificationDispatch(staleMembershipInput)
	if len(staleResult.Outbox) != 0 || len(staleResult.Rejections) != 1 ||
		staleResult.Rejections[0].Reason != service.SupplyChainNotificationDispatchReasonGroupMembershipNotCurrent ||
		len(staleResult.Recipients) != 1 || !staleResult.Recipients[0].AuthorizationRejected ||
		staleResult.Recipients[0].View != nil || len(staleResult.Recipients[0].Channels) != 0 {
		t.Fatalf("stale group membership must block dispatch: %+v", staleResult)
	}
	missingIdentityInput := dispatchInput
	missingIdentityInput.Recipients = []service.SupplyChainNotificationDispatchRecipient{dispatchInput.Recipients[0]}
	missingIdentityInput.Recipients[0].ChannelIdentities = nil
	missingIdentityResult := service.PlanSupplyChainNotificationDispatch(missingIdentityInput)
	if len(missingIdentityResult.Outbox) != 0 || len(missingIdentityResult.Recipients) != 1 ||
		len(missingIdentityResult.Recipients[0].Channels) != 1 ||
		missingIdentityResult.Recipients[0].Channels[0].Status != service.SupplyChainNotificationDispatchStatusRejected ||
		missingIdentityResult.Recipients[0].Channels[0].Reason != service.SupplyChainNotificationDispatchReasonChannelIdentityMissing ||
		len(missingIdentityResult.Rejections) != 1 ||
		missingIdentityResult.Rejections[0].Reason != service.SupplyChainNotificationDispatchReasonChannelIdentityMissing {
		t.Fatalf("missing current channel identity must block dispatch: %+v", missingIdentityResult)
	}
	existingUnknownInput := dispatchInput
	existingUnknownInput.Recipients = []service.SupplyChainNotificationDispatchRecipient{dispatchInput.Recipients[0]}
	existingUnknownKey := service.SupplyChainNotificationIdempotencyKey(
		fixture.tenantID, buyerBaseline.EventID, "employee-both", service.SupplyChainNotificationChannelWeCom)
	existingUnknownInput.ExistingDeliveries = []service.SupplyChainNotificationDispatchExistingDelivery{{
		TenantID: fixture.tenantID, RecipientID: "employee-both",
		Channel: service.SupplyChainNotificationChannelWeCom, IdempotencyKey: existingUnknownKey,
		Delivery: service.SupplyChainDeliveryRecord{
			State: service.SupplyChainDeliveryUnknown, Attempts: 1,
			LastAttemptKey: "scaccept-existing-attempt", FailureCode: service.SupplyChainDeliveryFailureUnknown,
		},
	}}
	existingUnknownResult := service.PlanSupplyChainNotificationDispatch(existingUnknownInput)
	if len(existingUnknownResult.Outbox) != 0 || len(existingUnknownResult.Recipients) != 1 ||
		len(existingUnknownResult.Recipients[0].Channels) != 1 ||
		existingUnknownResult.Recipients[0].Channels[0].Status != service.SupplyChainNotificationDispatchStatusManualReconciliation ||
		existingUnknownResult.Recipients[0].Channels[0].Reason != service.SupplyChainNotificationDispatchReasonDeliveryOutcomeUnknown ||
		existingUnknownResult.Recipients[0].Channels[0].Outbox != nil || len(existingUnknownResult.Rejections) != 1 {
		t.Fatalf("unknown existing delivery must require manual reconciliation and not auto-replay: %+v", existingUnknownResult)
	}

	unknownRecipient := buyerNotification.Recipients[0]
	unknownRecipientID := unknownRecipient.Recipient.ID
	if unknownRecipientID == 0 {
		t.Fatal("publication recipient ID missing")
	}
	outboxService := service.NewSupplyChainOutboxDeliveryService(repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(fixture.db))
	backoff := service.SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: 5 * time.Minute}
	now := time.Now().UTC()
	unknownDelivery, unknownHistory, err := outboxService.RecordOutcome(fixture.ctx, service.SupplyChainOutboxOutcomeRequest{
		TenantID: fixture.tenantID, DeliveryID: unknownRecipient.Outbox.ID,
		Outcome: service.SupplyChainDeliveryOutcomeUnknown, AttemptKey: "scaccept-unknown-attempt",
		Now: now, MaxAttempts: 3, Backoff: backoff,
		ActorUserID: fixture.users["admin"].ID, Reason: "合成验收未知回执",
	})
	if err != nil {
		t.Fatalf("record unknown delivery outcome: %v", err)
	}
	if unknownDelivery.Status != "unknown" || unknownDelivery.AttemptCount != 1 ||
		unknownDelivery.LastAttemptKey != "scaccept-unknown-attempt" ||
		unknownDelivery.FailureCode != service.SupplyChainDeliveryFailureUnknown ||
		unknownHistory.Outcome != "unknown" || unknownHistory.PreviousStatus != "pending" ||
		unknownHistory.NextStatus != "unknown" ||
		unknownHistory.AuditAction != service.SupplyChainDeliveryAuditManualReconciliation ||
		unknownHistory.Attempts != 1 {
		t.Fatalf("unknown delivery transition mismatch: delivery=%+v history=%+v", unknownDelivery, unknownHistory)
	}
	outboxRowsBefore := fixture.countRows(&model.SupplyChainOutboxDelivery{})
	replayDelivery, replayHistory, err := outboxService.RecordOutcome(fixture.ctx, service.SupplyChainOutboxOutcomeRequest{
		TenantID: fixture.tenantID, DeliveryID: unknownRecipient.Outbox.ID,
		Outcome: service.SupplyChainDeliveryOutcomeAccepted, AttemptKey: "scaccept-replay-attempt",
		Now: now.Add(time.Minute), MaxAttempts: 3, Backoff: backoff,
		ActorUserID: fixture.users["admin"].ID, Reason: "合成验收未知后不得自动重放",
	})
	if err != nil {
		t.Fatalf("record post-unknown outcome: %v", err)
	}
	if replayDelivery.Status != "unknown" || replayDelivery.AttemptCount != 1 ||
		replayDelivery.LastAttemptKey != "scaccept-unknown-attempt" ||
		replayHistory.PreviousStatus != "unknown" || replayHistory.NextStatus != "unknown" ||
		replayHistory.AuditAction != service.SupplyChainDeliveryAuditManualReconciliation ||
		replayHistory.Attempts != 1 || fixture.countRows(&model.SupplyChainOutboxDelivery{}) != outboxRowsBefore {
		t.Fatalf("unknown delivery must not auto-replay: delivery=%+v history=%+v", replayDelivery, replayHistory)
	}
	transition, err := service.EvaluateSupplyChainDeliveryTransition(service.SupplyChainDeliveryTransitionInput{
		Current: service.SupplyChainDeliveryRecord{
			State: service.SupplyChainDeliveryUnknown, Attempts: 1,
			LastAttemptKey: "scaccept-unknown-attempt", FailureCode: service.SupplyChainDeliveryFailureUnknown,
		},
		Now: now, Outcome: service.SupplyChainDeliveryOutcomeAccepted,
		AttemptKey: "scaccept-direct-replay", MaxAttempts: 3, Backoff: backoff,
	})
	if err != nil || transition.NextState != service.SupplyChainDeliveryUnknown || transition.RetryAllowed ||
		transition.Duplicate || transition.AuditAction != service.SupplyChainDeliveryAuditManualReconciliation {
		t.Fatalf("unknown state transition must stay manual reconciliation: %+v err=%v", transition, err)
	}
}

func TestSCAcceptanceEmployeeActionsAndReadonlyTrace(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	fixture.seedAcceptanceFacts()
	published := fixture.publishAcceptanceNotifications()
	fixture.seedMatchTask("buyerAd", "A", "buyerAd", "buyerAd", "scaccept-event-buyer-ad")
	buyerEvent := published.buyerResult.Notifications[0].Event
	both := fixture.users["both"]
	zhang := fixture.users["zhang"]
	li := fixture.users["li"]
	observer := fixture.users["observer"]
	admin := fixture.users["admin"]
	evidenceID := fixture.items["buyerAd"].Evidence[0].ID
	evidenceAuthorizer := &scAcceptanceEmployeeEvidenceAuthorizer{allowed: map[string]bool{evidenceID: true}}
	actionService := fixture.employeeActionService(evidenceAuthorizer)
	actionSpecs := []struct {
		action, before, after, reason, evidence string
	}{
		{"opened", "", "", "合成验收打开通知", ""},
		{"read", "", "", "合成验收标记已读", ""},
		{"claimed", "unhandled", "claimed", "合成验收认领", ""},
		{"qualified", "claimed", "qualified", "合成验收核实", evidenceID},
		{"contacted", "qualified", "contacted", "合成验收联系", ""},
		{"resolved", "contacted", "resolved", "合成验收解决", ""},
		{"reopened", "resolved", "reopened", "合成验收重开", ""},
		{"dismissed", "reopened", "dismissed", "合成验收忽略", ""},
		{"evidence_accessed", "", "", "合成验证据核权", evidenceID},
	}
	seenActionIDs := map[string]bool{}
	for _, spec := range actionSpecs {
		action, err := actionService.RecordSupplyChainEmployeeAction(fixture.ctx, service.SupplyChainEmployeeActionRequest{
			TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: both.ID,
			Action: spec.action, CustomerID: fixture.customers["jia"].ID, EvidenceID: spec.evidence,
			BeforeState: spec.before, AfterState: spec.after, Reason: spec.reason,
		})
		if err != nil {
			t.Fatalf("record employee action %s: %v", spec.action, err)
		}
		if action.ID == "" || seenActionIDs[action.ID] || action.TenantID != fixture.tenantID ||
			action.NotificationID != buyerEvent.ID || action.ActorUserID != both.ID ||
			action.Action != spec.action || action.PairID != published.pairID ||
			action.CustomerID != fixture.customers["jia"].ID || action.EvidenceID != spec.evidence ||
			action.BeforeState != spec.before || action.AfterState != spec.after || action.Reason != spec.reason {
			t.Fatalf("employee action row mismatch: %+v", action)
		}
		seenActionIDs[action.ID] = true
	}
	if evidenceAuthorizer.calls != 1 {
		t.Fatalf("evidence access must be reauthorized exactly once, calls=%d", evidenceAuthorizer.calls)
	}
	actionCount := fixture.countRows(&model.SupplyChainEmployeeAction{})
	if _, err := actionService.RecordSupplyChainEmployeeAction(fixture.ctx, service.SupplyChainEmployeeActionRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: both.ID,
		Action: "dismissed", CustomerID: fixture.customers["jia"].ID, Reason: " ",
	}); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("dismiss without reason must be rejected, got %v", err)
	}
	deniedAuthorizer := &scAcceptanceEmployeeEvidenceAuthorizer{allowed: map[string]bool{evidenceID: false}}
	deniedService := fixture.employeeActionService(deniedAuthorizer)
	if _, err := deniedService.RecordSupplyChainEmployeeAction(fixture.ctx, service.SupplyChainEmployeeActionRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: both.ID,
		Action: "evidence_accessed", CustomerID: fixture.customers["jia"].ID,
		EvidenceID: evidenceID, Reason: "合成验收拒绝来源访问",
	}); !errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) {
		t.Fatalf("denied evidence access must fail closed, got %v", err)
	}
	nilAuthorizerService := service.NewSupplyChainEmployeeActionService(
		repository.NewSupplyChainEmployeeActionRepositoryWithDB(fixture.db), nil)
	if _, err := nilAuthorizerService.RecordSupplyChainEmployeeAction(fixture.ctx, service.SupplyChainEmployeeActionRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: both.ID,
		Action: "evidence_accessed", CustomerID: fixture.customers["jia"].ID,
		EvidenceID: evidenceID, Reason: "合成验收无作者器",
	}); !errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) {
		t.Fatalf("missing authorizer must fail closed, got %v", err)
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(fixture.ctx, service.SupplyChainEmployeeActionRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: zhang.ID,
		Action: "opened", CustomerID: fixture.customers["jia"].ID, Reason: "合成验收非收件人",
	}); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("non-recipient employee action must be rejected, got %v", err)
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(fixture.ctx, service.SupplyChainEmployeeActionRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: both.ID,
		Action: "opened", CustomerID: fixture.customers["wu"].ID, Reason: "合成验收错误客户",
	}); !errors.Is(err, service.ErrSupplyChainEmployeeActionInvalid) {
		t.Fatalf("unrelated customer action must be rejected, got %v", err)
	}
	if _, err := actionService.RecordSupplyChainEmployeeAction(fixture.ctxTwo, service.SupplyChainEmployeeActionRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID, ActorUserID: both.ID,
		Action: "opened", CustomerID: fixture.customers["jia"].ID, Reason: "合成验收跨租户动作",
	}); !errors.Is(err, service.ErrSupplyChainEmployeeActionUnavailable) {
		t.Fatalf("cross-tenant employee action must fail closed, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainEmployeeAction{}) != actionCount {
		t.Fatal("rejected employee actions must not persist rows")
	}
	var storedEvent model.SupplyChainNotificationEvent
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, buyerEvent.ID).First(&storedEvent).Error; err != nil {
		t.Fatal(err)
	}
	if storedEvent.Status != "pending" || fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 2 ||
		fixture.countRows(&model.SupplyChainMatchPair{}) != 1 {
		t.Fatal("employee actions must not alter notification state, contribution, or pair rows")
	}

	outboxService := service.NewSupplyChainOutboxDeliveryService(repository.NewSupplyChainOutboxDeliveryRepositoryWithDB(fixture.db))
	backoff := service.SupplyChainDeliveryBackoff{BaseDelay: time.Minute, Multiplier: 2, MaxDelay: 5 * time.Minute}
	now := time.Now().UTC()
	bothRecipient, ok := scAcceptanceFindPublicationRecipient(published.buyerResult.Notifications[0].Recipients, both.ID)
	if !ok {
		t.Fatal("both employee recipient missing")
	}
	sentDelivery, sentHistory, err := outboxService.RecordOutcome(fixture.ctx, service.SupplyChainOutboxOutcomeRequest{
		TenantID: fixture.tenantID, DeliveryID: bothRecipient.Outbox.ID,
		Outcome: service.SupplyChainDeliveryOutcomeAccepted, AttemptKey: "scaccept-sent-attempt",
		Now: now, MaxAttempts: 3, Backoff: backoff,
		ActorUserID: admin.ID, Reason: "合成验收派发回执",
	})
	if err != nil || sentDelivery.Status != "sent" || sentDelivery.AttemptCount != 1 ||
		sentHistory.Outcome != "accepted" || sentHistory.AuditAction != service.SupplyChainDeliveryAuditSent {
		t.Fatalf("record sent outcome mismatch: delivery=%+v history=%+v err=%v", sentDelivery, sentHistory, err)
	}

	task := fixture.tasks["buyerAd"]
	eventID := task.EventID
	fixture.create(fixture.ctx, &model.SupplyChainTraceEvent{
		ID: "scaccept-trace-event-buyer-ad", TenantID: fixture.tenantID,
		CorrelationID: eventID, TaskID: task.ID, Node: "extract", State: "completed",
		ElapsedMS: 25, CreatedAt: fixture.now,
	})
	hub := fixture.hubs["buyerAd"]
	fixture.create(fixture.ctx, &model.MessageTrace{
		TenantID: fixture.tenantID, TraceID: hub.TraceID, ConversationID: hub.ConversationID,
		AccountID: hub.AccountID, Channel: "wechat", Node: "supply_chain_extract", NodeOrder: 1,
		Direction: "inbound", MsgID: hub.MsgID, Input: "SECRET_TRACE_INPUT_SCACCEPT",
		Output: "SECRET_TRACE_OUTPUT_SCACCEPT", Expected: "SECRET_TRACE_EXPECTED_SCACCEPT",
		Status: "ok", Abnormal: "SECRET_TRACE_ABNORMAL_SCACCEPT", Error: "SECRET_TRACE_ERROR_SCACCEPT",
		DurationMs: 15, CreatedAt: fixture.now,
	})
	fixture.create(fixture.ctx, &model.OperationLog{
		TenantID: fixture.tenantID, UserID: observer.ID, Username: "SECRET_OP_USERNAME_SCACCEPT",
		Action: "scaccept_trace_review", Module: "supply_chain", Resource: "task", ResourceID: task.ID,
		Detail: "SECRET_OP_DETAIL_SCACCEPT", IP: "SECRET_OP_IP_SCACCEPT", UserAgent: "SECRET_OP_UA_SCACCEPT",
	})

	beforeOutbox := make(map[uint64]model.SupplyChainOutboxDelivery)
	var outboxRows []model.SupplyChainOutboxDelivery
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&outboxRows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range outboxRows {
		beforeOutbox[row.ID] = row
	}
	beforeActions := fixture.countRows(&model.SupplyChainEmployeeAction{})
	beforeContributions := fixture.countRows(&model.SupplyChainRecommendationContribution{})
	traceService := service.NewSupplyChainReadonlyTraceService(
		repository.NewSupplyChainReadonlyTraceRepositoryWithDB(fixture.db),
		repository.NewSupplyChainTraceRoleAuthorizerWithDB(fixture.db),
	)
	if _, err := traceService.GetSupplyChainReadonlyTrace(fixture.ctx, observer.ID, service.SupplyChainReadonlyTraceRequest{
		TenantID: fixture.tenantID, EventID: eventID,
	}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceForbidden) {
		t.Fatalf("non-admin trace observer must be denied, got %v", err)
	}
	traceResult, err := traceService.GetSupplyChainReadonlyTrace(fixture.ctx, admin.ID, service.SupplyChainReadonlyTraceRequest{
		TenantID: fixture.tenantID, EventID: eventID,
	})
	if err != nil {
		t.Fatalf("admin trace query failed: %v", err)
	}
	if traceResult.TenantID != fixture.tenantID || traceResult.Anchor.EventID != eventID || len(traceResult.Tasks) == 0 {
		t.Fatalf("trace anchor/task mismatch: %+v", traceResult)
	}
	foundTask := false
	for _, tracedTask := range traceResult.Tasks {
		if tracedTask.ID == task.ID && tracedTask.AuthorizationID == fixture.scope.ID &&
			tracedTask.AuthorizationVersion == fixture.scope.Version &&
			tracedTask.AccountGroupID == fixture.scope.GrantedToGroupID &&
			tracedTask.AccountGroupVersion == fixture.scope.GroupVersion {
			foundTask = true
		}
	}
	if !foundTask {
		t.Fatalf("trace must include frozen task authorization versions: %+v", traceResult.Tasks)
	}
	foundBuyerItem := false
	foundSellerItem := false
	for _, tracedItem := range traceResult.Items {
		if tracedItem.ID == fixture.items["buyerAd"].Item.ID {
			foundBuyerItem = true
		}
		if tracedItem.ID == fixture.items["sellerAd"].Item.ID {
			foundSellerItem = true
		}
	}
	if !foundBuyerItem || !foundSellerItem {
		t.Fatalf("trace must link both pair items: buyer=%v seller=%v items=%+v", foundBuyerItem, foundSellerItem, traceResult.Items)
	}
	if len(traceResult.Pairs) != 1 || traceResult.Pairs[0].ID != published.pairID {
		t.Fatalf("trace pair mismatch: %+v", traceResult.Pairs)
	}
	tracedBuyerNotification := false
	for _, notification := range traceResult.Notifications {
		if notification.ID == buyerEvent.ID {
			tracedBuyerNotification = true
			if len(notification.Recipients) != 4 || len(notification.Deliveries) != 4 || len(notification.History) < 1 {
				t.Fatalf("trace buyer notification recipient/delivery chain mismatch: %+v", notification)
			}
		}
	}
	if !tracedBuyerNotification {
		t.Fatalf("trace notification/recipient/delivery chain missing buyer event: %+v", traceResult.Notifications)
	}
	if len(traceResult.GroupMembers) == 0 || len(traceResult.EmployeeActions) < len(actionSpecs) {
		t.Fatalf("trace must include group members and employee actions: members=%d actions=%d",
			len(traceResult.GroupMembers), len(traceResult.EmployeeActions))
	}
	if len(traceResult.TraceEvents) == 0 || traceResult.TraceEvents[0].CorrelationID != eventID ||
		len(traceResult.MessageTraces) == 0 || traceResult.MessageTraces[0].MsgID != hub.MsgID {
		t.Fatalf("trace must include message trace and trace event: events=%+v traces=%+v",
			traceResult.TraceEvents, traceResult.MessageTraces)
	}
	categories := map[string]bool{}
	for _, audit := range traceResult.Audits {
		categories[audit.Category] = true
	}
	for _, category := range []string{"scope", "group", "config", "operation"} {
		if !categories[category] {
			t.Fatalf("trace audits missing category %s: %+v", category, categories)
		}
	}
	actionTypes := map[string]bool{}
	for _, action := range traceResult.EmployeeActions {
		actionTypes[action.Action] = true
	}
	for _, action := range []string{"opened", "read", "claimed", "qualified", "contacted", "resolved", "reopened", "dismissed", "evidence_accessed"} {
		if !actionTypes[action] {
			t.Fatalf("trace employee actions missing %s: %+v", action, traceResult.EmployeeActions)
		}
	}
	var firstOutboxKey string
	for _, row := range outboxRows {
		if row.IdempotencyKey != "" {
			firstOutboxKey = row.IdempotencyKey
			break
		}
	}
	traceText := fmt.Sprintf("%+v", *traceResult)
	scAcceptanceAssertTextExcludes(t, "readonly trace", traceText,
		"预算人民币8000元每项目", "预算上限还是8000元每项目", "报价人民币7000元每项目",
		"跨租户投流需求", "预算人民币9000元每项目",
		fixture.items["t2BuyerAd"].Item.ID, fixture.customers["t2Jia"].ID,
		"scaccept-wecom-both", "scaccept-feishu-both", "scaccept-telegram-both",
		firstOutboxKey, "SECRET_OP_USERNAME_SCACCEPT", "SECRET_OP_DETAIL_SCACCEPT",
		"SECRET_OP_IP_SCACCEPT", "SECRET_OP_UA_SCACCEPT",
		"SECRET_TRACE_INPUT_SCACCEPT", "SECRET_TRACE_OUTPUT_SCACCEPT",
		"SECRET_TRACE_EXPECTED_SCACCEPT", "SECRET_TRACE_ABNORMAL_SCACCEPT", "SECRET_TRACE_ERROR_SCACCEPT",
		"合成验收授予六账号撮合范围", "合成验收撤销六账号授权")

	afterOutboxRows := make([]model.SupplyChainOutboxDelivery, 0, len(beforeOutbox))
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&afterOutboxRows).Error; err != nil {
		t.Fatal(err)
	}
	if len(afterOutboxRows) != len(beforeOutbox) {
		t.Fatal("readonly trace query must not change outbox row count")
	}
	for _, after := range afterOutboxRows {
		before, exists := beforeOutbox[after.ID]
		if !exists || before.Status != after.Status || before.AttemptCount != after.AttemptCount ||
			before.LastAttemptKey != after.LastAttemptKey || (before.LastAttemptAt == nil) != (after.LastAttemptAt == nil) {
			t.Fatalf("readonly trace query mutated outbox row %d: before=%+v after=%+v", after.ID, before, after)
		}
	}
	if fixture.countRows(&model.SupplyChainEmployeeAction{}) != beforeActions ||
		fixture.countRows(&model.SupplyChainRecommendationContribution{}) != beforeContributions {
		t.Fatal("readonly trace query must not create employee actions or contributions")
	}

	if _, err := traceService.GetSupplyChainReadonlyTrace(fixture.ctx, zhang.ID, service.SupplyChainReadonlyTraceRequest{TenantID: fixture.tenantID, EventID: eventID}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceForbidden) {
		t.Fatalf("ordinary employee trace access must be forbidden, got %v", err)
	}
	if _, err := traceService.GetSupplyChainReadonlyTrace(fixture.ctx, li.ID, service.SupplyChainReadonlyTraceRequest{TenantID: fixture.tenantID, EventID: eventID}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceForbidden) {
		t.Fatalf("ordinary employee trace access must be forbidden, got %v", err)
	}
	if _, err := traceService.GetSupplyChainReadonlyTrace(fixture.ctxTwo, observer.ID, service.SupplyChainReadonlyTraceRequest{TenantID: fixture.tenantID, EventID: eventID}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceUnauthorized) {
		t.Fatalf("cross-tenant trace request must be unauthorized, got %v", err)
	}
	if _, err := traceService.GetSupplyChainReadonlyTrace(tenant.WithSystemScope(fixture.ctx), observer.ID, service.SupplyChainReadonlyTraceRequest{TenantID: fixture.tenantID, EventID: eventID}); !errors.Is(err, service.ErrSupplyChainReadonlyTraceUnauthorized) {
		t.Fatalf("system-scope trace request must be unauthorized, got %v", err)
	}
	if adminTrace, err := traceService.GetSupplyChainReadonlyTrace(fixture.ctx, admin.ID, service.SupplyChainReadonlyTraceRequest{
		TenantID: fixture.tenantID, NotificationID: buyerEvent.ID,
	}); err != nil || adminTrace == nil || len(adminTrace.Notifications) == 0 {
		t.Fatalf("admin notification-anchor trace mismatch: %+v err=%v", adminTrace, err)
	} else {
		foundBuyerTrace := false
		for _, notification := range adminTrace.Notifications {
			if notification.ID == buyerEvent.ID {
				foundBuyerTrace = true
			}
		}
		if !foundBuyerTrace {
			t.Fatalf("notification anchor trace missing buyer event: %+v", adminTrace.Notifications)
		}
	}
}

func TestSCAcceptanceGroupAndScopeVersionChangesRequireExplicitRegrant(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	oldScope := fixture.grantSixAccountScope()
	fixture.seedMatchingFacts()
	deniedItem := fixture.items["sellerVenueE"].Item.ID
	_, initialRun := fixture.runSingleMatchTask("buyerAd", map[string]bool{deniedItem: true}, nil)
	if initialRun.Status != service.SupplyChainMatchRunStatusMatched ||
		fixture.countRows(&model.SupplyChainMatchPair{}) != 1 ||
		fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 0 {
		t.Fatalf("initial matching setup failed: %+v", initialRun)
	}
	accountG := model.ChannelAccount{
		TenantID: fixture.tenantID, ChannelID: fixture.channels["wecom"].ID,
		Name: "合成渠道账号G", Type: "dm", Status: 1,
		IdentifyCode: "scaccept-identify-G", DataScope: "{}", OwnerUserIDs: model.JSONStrings{},
	}
	fixture.create(fixture.ctx, &accountG)
	fixture.accounts["G"] = accountG
	fixture.accountIDs["G"] = strconv.FormatUint(uint64(accountG.ID), 10)
	configService := service.NewSupplyChainConfigService(repository.NewSupplyChainConfigRepositoryWithDB(fixture.db))
	admin := fixture.users["admin"]
	bindingG, err := configService.UpdateBinding(fixture.ctx, admin.ID, service.SupplyChainBindingUpdateRequest{
		TenantID: fixture.tenantID, ChannelAccountID: fixture.accountIDs["G"], AgentID: fixture.agent.ID,
		Enabled: false, ExpectedVersion: 0, Reason: "合成验收新增账号G禁用绑定",
	})
	if err != nil {
		t.Fatalf("create synthetic binding G: %v", err)
	}
	agentGroupID := repository.SupplyChainAgentAutoGroupID(fixture.tenantID, fixture.agent.ID)
	if bindingG.AccountGroupID != agentGroupID || bindingG.AccountGroupVersion != 1 || bindingG.Enabled {
		t.Fatalf("new binding G must start disabled in the agent group: %+v", bindingG)
	}
	groupService := service.NewSupplyChainAccountGroupService(repository.NewSupplyChainAccountGroupRepositoryWithDB(fixture.db))
	accountIDs := make([]string, 0, len(scAcceptanceAccountKeys)+1)
	for _, key := range scAcceptanceAccountKeys {
		accountIDs = append(accountIDs, fixture.accountIDs[key])
	}
	accountIDs = append(accountIDs, fixture.accountIDs["G"])
	updatedGroup, err := groupService.Replace(fixture.ctx, admin.ID, service.SupplyChainAccountGroupReplaceRequest{
		TenantID: fixture.tenantID, GroupID: fixture.group.GroupID,
		ChannelAccountIDs: accountIDs, ExpectedVersion: fixture.group.Version,
		EmployeeUserIDs: []uint{
			fixture.users["admin"].ID, fixture.users["both"].ID,
			fixture.users["sideA"].ID, fixture.users["sideD"].ID,
		},
		Reason: "合成验收新增账号G到通知组",
	})
	if err != nil {
		t.Fatalf("add synthetic account G to group: %v", err)
	}
	if updatedGroup.Version != fixture.group.Version+1 {
		t.Fatalf("group version must increment on member change: before=%d after=%d", fixture.group.Version, updatedGroup.Version)
	}
	fixture.group = *updatedGroup
	var latestGroupAudit model.SupplyChainAccountGroupAudit
	latestGroupAuditMatch := false
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.group.GroupID).
		Order("id DESC").First(&latestGroupAudit).Error; err != nil {
		t.Fatal(err)
	}
	latestGroupAuditMatch = latestGroupAudit.ActorUserID == admin.ID && latestGroupAudit.Action == "members_replace" &&
		latestGroupAudit.OldGroupVersion == 1 && latestGroupAudit.NewGroupVersion == 2 &&
		scAcceptanceSameStringSet(latestGroupAudit.AccountIDsJSON, accountIDs) &&
		latestGroupAudit.Reason == "合成验收新增账号G到通知组"
	if !latestGroupAuditMatch {
		t.Fatalf("group member change audit mismatch: %+v", latestGroupAudit)
	}
	var newAccountSnapshots []model.SupplyChainAccountGroupSnapshot
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ?",
			fixture.tenantID, fixture.accountIDs["G"], fixture.group.GroupID, fixture.group.Version).
		Find(&newAccountSnapshots).Error; err != nil {
		t.Fatal(err)
	}
	if len(newAccountSnapshots) != 4*3 {
		t.Fatalf("new account G must get snapshots for all current members and configured channel identities, got %d", len(newAccountSnapshots))
	}
	scopeRepository := repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db)
	reader, ok := scopeRepository.(scAcceptancePersistedScopeReader)
	if !ok {
		t.Fatal("scope repository must implement persisted scope reader")
	}
	verifier := service.NewSupplyChainPersistedMatchScopeVerifier(reader, func() time.Time { return time.Now().UTC() })
	oldAccounts := accountIDs[:len(scAcceptanceAccountKeys)]
	if err := verifier.VerifyMatchScope(fixture.ctx, service.SupplyChainMatchScopeRequest{
		TenantID: fixture.tenantID, ActorUserID: admin.ID, AuthorizationID: oldScope.ID,
		Version: oldScope.Version, ChannelAccountIDs: oldAccounts,
	}); !errors.Is(err, service.ErrSupplyChainMatchScopeDenied) {
		t.Fatalf("old scope must be denied after group version change, got %v", err)
	}
	oldRuntimeAuthorizer := &scAcceptanceMatchAccessAuthorizer{
		tenantID: fixture.tenantID, scopeID: oldScope.ID, scopeVersion: oldScope.Version,
		groupID: oldScope.GrantedToGroupID, groupVersion: oldScope.GroupVersion,
	}
	oldRuntime := fixture.matchRuntime(oldRuntimeAuthorizer)
	oldResult, err := oldRuntime.RunTaskMatch(fixture.ctx, fixture.tenantID, fixture.tasks["buyerAd"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldResult.Status != service.SupplyChainMatchRunStatusPermissionDenied ||
		oldResult.FailureCode != service.SupplyChainMatchRunFailureScopeDenied ||
		oldResult.InvalidatedPairCount != 0 {
		t.Fatalf("old-scope task must be denied and invalidate old pairs: %+v", oldResult)
	}
	var invalidatedPairs []model.SupplyChainMatchPair
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ?", fixture.tenantID).Find(&invalidatedPairs).Error; err != nil {
		t.Fatal(err)
	}
	if len(invalidatedPairs) != 1 {
		t.Fatalf("expected one persisted old pair, got %+v", invalidatedPairs)
	}
	for _, pair := range invalidatedPairs {
		if pair.Status != "invalidated" || pair.InvalidatedAt == nil {
			t.Fatalf("old pair must be invalidated after group version change: %+v", pair)
		}
	}
	publicationRepository := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(fixture.db)
	stalePublication := fixture.publicationWriteFor("A", "scaccept-notification-stale",
		"scaccept-material-stale", scAcceptancePairID(fixture.tenantID, fixture.items["buyerAd"].Item.ID, 1, fixture.items["sellerAd"].Item.ID, 1),
		[]string{"both"})
	if _, err := publicationRepository.PublishSupplyChainNotification(fixture.ctx, stalePublication); !errors.Is(err, repository.ErrSupplyChainNotificationPublicationConflict) {
		t.Fatalf("stale scope/group publication must conflict, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainNotificationEvent{}) != 0 || fixture.countRows(&model.SupplyChainOutboxDelivery{}) != 0 {
		t.Fatal("stale publication must not persist notifications or outbox rows")
	}

	currentBindingG := fixture.currentBinding("G")
	enabledBindingG, err := configService.UpdateBinding(fixture.ctx, admin.ID, service.SupplyChainBindingUpdateRequest{
		TenantID: fixture.tenantID, ChannelAccountID: fixture.accountIDs["G"], AgentID: fixture.agent.ID,
		Enabled: true, ExpectedVersion: currentBindingG.Version, Reason: "合成验收启用账号G绑定",
	})
	if err != nil {
		t.Fatalf("enable synthetic binding G: %v", err)
	}
	fixture.bindings["G"] = *enabledBindingG
	if !enabledBindingG.Enabled || enabledBindingG.AccountGroupID != agentGroupID ||
		enabledBindingG.Version != currentBindingG.Version+1 {
		t.Fatalf("binding G must be explicitly enabled in the agent group: %+v", enabledBindingG)
	}
	scopeService := service.NewSupplyChainScopeAdminService(scopeRepository, repository.NewChannelAccountRepositoryWithDB(fixture.db))
	newScope, err := scopeService.Grant(fixture.ctx, admin.ID, service.SupplyChainScopeGrantRequest{
		TenantID: fixture.tenantID, AgentID: fixture.agent.ID, GroupID: fixture.group.GroupID, AccountIDs: accountIDs,
		Reason: "合成验收显式授权含账号G", Version: 1, GroupVersion: fixture.group.Version,
	})
	if err != nil {
		t.Fatalf("explicit new scope grant with account G failed: %v", err)
	}
	if newScope.ID == oldScope.ID || newScope.GrantedToGroupID != agentGroupID ||
		newScope.GroupVersion != enabledBindingG.AccountGroupVersion || newScope.Status != model.SupplyChainStatusActive ||
		newScope.Version != 1 || !scAcceptanceSameStringSet(newScope.AccountIDsJSON, accountIDs) {
		t.Fatalf("new scope grant mismatch: %+v", newScope)
	}
	fixture.scope = *newScope
	if err := verifier.VerifyMatchScope(fixture.ctx, service.SupplyChainMatchScopeRequest{
		TenantID: fixture.tenantID, ActorUserID: admin.ID, AuthorizationID: newScope.ID,
		Version: newScope.Version, ChannelAccountIDs: accountIDs,
	}); err != nil {
		t.Fatalf("new explicit scope must verify: %v", err)
	}
	if err := verifier.VerifyMatchScope(fixture.ctx, service.SupplyChainMatchScopeRequest{
		TenantID: fixture.tenantID, ActorUserID: admin.ID, AuthorizationID: newScope.ID,
		Version: newScope.Version, ChannelAccountIDs: oldAccounts,
	}); !errors.Is(err, service.ErrSupplyChainMatchScopeDenied) {
		t.Fatalf("new scope requested with old six accounts must be denied, got %v", err)
	}
	oldResultAfterNewGrant, err := oldRuntime.RunTaskMatch(fixture.ctx, fixture.tenantID, fixture.tasks["buyerAd"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldResultAfterNewGrant.Status != service.SupplyChainMatchRunStatusPermissionDenied ||
		oldResultAfterNewGrant.FailureCode != service.SupplyChainMatchRunFailureScopeDenied {
		t.Fatalf("old task must not revive after new grant: %+v", oldResultAfterNewGrant)
	}

	fixture.createCustomer(fixture.tenantID, fixture.ctx, "g", "scaccept-customer-g", "合成卖方庚", fixture.accountIDs["G"], "美业")
	fixture.createMessage("sellerTutorG", "G", "scaccept-conv-seller-g", fixture.customers["g"].ID, fixture.customers["g"].Name,
		"承接上海美业抖音信息流投放，仅限上海线下投放，报价人民币7000元每项目。")
	fixture.createItem(fixture.ctx, fixture.tenantID, "sellerTutorG", model.SupplyChainRoleSeller,
		"g", fixture.accountIDs["G"],
		model.SupplyChainItemRevision{
			Title: "账号G投流承接", ProductServiceType: "抖音信息流投放",
			Description:          "承接上海美业抖音信息流投放",
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_only"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"7000","max_amount":"7000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
			TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{{Key: "sellerTutorG", HubKey: "sellerTutorG", Field: "price", Quote: "报价人民币7000元每项目"}},
	)
	fixture.createItem(fixture.ctx, fixture.tenantID, "buyerAdNew", model.SupplyChainRoleBuyer,
		"jia", fixture.accountIDs["A"],
		model.SupplyChainItemRevision{
			Title: "抖音信息流投放新需求", ProductServiceType: "抖音信息流投放",
			Description:          "上海美业抖音信息流投放新需求",
			SpecificationsJSON:   `{"region":"上海美业"}`,
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_required"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
			TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{{Key: "buyerAdNew", HubKey: "buyerAd", Field: "title", Quote: "上海美业抖音信息流投放"}},
	)
	fixture.addDeliveryEvidence("buyerAdNew", "buyerAdBudget", "上海线下投放")
	fixture.addDeliveryEvidence("sellerTutorG", "sellerTutorG", "上海线下投放")
	newTask := model.SupplyChainTask{
		ID: "scaccept-task-new-scope", TenantID: fixture.tenantID,
		EventID:         "scaccept-event-buyer-ad-new-scope",
		SystemMessageID: uint64(fixture.hubs["buyerAd"].ID), ChannelAccountID: fixture.accountIDs["A"],
		AgentID: fixture.agent.ID, ConfigurationVersion: fixture.agent.Version,
		AuthorizationID: newScope.ID, AuthorizationVersion: newScope.Version,
		AccountGroupID: newScope.GrantedToGroupID, AccountGroupVersion: newScope.GroupVersion,
		Status: model.SupplyChainStatusRunning,
	}
	fixture.create(fixture.ctx, &newTask)
	fixture.create(fixture.ctx, &model.SupplyChainTaskItem{
		TenantID: fixture.tenantID, TaskID: newTask.ID, Ordinal: 1, ItemID: fixture.items["buyerAdNew"].Item.ID,
	})
	newAuthorizer := &scAcceptanceMatchAccessAuthorizer{
		tenantID: fixture.tenantID, scopeID: newScope.ID, scopeVersion: newScope.Version,
		groupID: newScope.GrantedToGroupID, groupVersion: newScope.GroupVersion,
		deniedItems: map[string]bool{
			deniedItem: true, fixture.items["sellerAd"].Item.ID: true,
		},
	}
	newRuntime := fixture.matchRuntime(newAuthorizer)
	newRunResult, err := newRuntime.RunTaskMatch(fixture.ctx, fixture.tenantID, newTask.ID)
	if err != nil {
		t.Fatal(err)
	}
	if newRunResult.Status != service.SupplyChainMatchRunStatusMatched {
		t.Fatalf("new scope task with account G must match: %+v", newRunResult)
	}
	foundNewG := false
	for _, pair := range newRunResult.Pairs {
		if pair.SellerItemID == fixture.items["sellerTutorG"].Item.ID {
			foundNewG = true
			if !pair.Created || pair.ContributionCreated != 0 || pair.SellerSourceAccountID != fixture.accountIDs["G"] {
				t.Fatalf("new account G pair contribution mismatch: %+v", pair)
			}
		}
	}
	if !foundNewG || len(newRunResult.Pairs) != 1 {
		t.Fatalf("explicitly granted account G must participate in matching: %+v", newRunResult.Pairs)
	}
	if fixture.countRows(&model.SupplyChainRecommendationContribution{}) != 0 {
		t.Fatalf("match-only runs must not create contributions, got %d",
			fixture.countRows(&model.SupplyChainRecommendationContribution{}))
	}
}

func TestSCAcceptanceMultiItemSingleMessageDraftPersistence(t *testing.T) {
	fixture := scAcceptanceNewBaseFixture(t)
	fixture.grantSixAccountScope()
	content := "合成验收：需要上海美业抖音信息流投放，预算人民币8000元每项目；还需要20条短视频剪辑，预算人民币3000元每批。"
	sender := fixture.customers["jia"]
	if sender.ID == "" {
		fixture.createCustomer(fixture.tenantID, fixture.ctx, "jia", "scaccept-customer-jia", "合成买方甲", fixture.accountIDs["A"], "美业")
		sender = fixture.customers["jia"]
	}
	hub := fixture.createMessage("multiItem", "A", "scaccept-conv-multi", sender.ID, sender.Name, content)
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, hub.ID).
		Model(&model.MessageHub{}).Updates(map[string]any{
		"content": content, "sender_id": sender.ID, "sender_name": sender.Name,
	}).Error; err != nil {
		t.Fatal(err)
	}
	hub.Content, hub.SenderID, hub.SenderName = content, sender.ID, sender.Name
	leaseUntil := fixture.now.Add(time.Hour)
	task := model.SupplyChainTask{
		ID: "scaccept-task-multi", TenantID: fixture.tenantID, EventID: "scaccept-event-multi",
		SystemMessageID: uint64(hub.ID), ChannelAccountID: fixture.accountIDs["A"],
		AgentID: fixture.agent.ID, AgentVersion: fixture.agent.Version, ConfigurationVersion: fixture.bindings["A"].Version,
		AuthorizationID: fixture.scope.ID, AuthorizationVersion: fixture.scope.Version,
		AccountGroupID: fixture.scope.GrantedToGroupID, AccountGroupVersion: fixture.scope.GroupVersion,
		Status: model.SupplyChainStatusRunning, Attempts: 1,
		LeaseToken: "scaccept-lease-multi", LeaseUntil: &leaseUntil,
	}
	fixture.create(fixture.ctx, &task)

	buyerDraftOne, err := service.NormalizeSupplyChainBuyerDraft(service.SupplyChainBuyerDraftInput{
		Role: model.SupplyChainRoleBuyer,
		SupplyChainDraftFields: service.SupplyChainDraftFields{
			Title: "抖音信息流投放", ProductServiceType: "抖音信息流投放",
			Description: "上海美业抖音信息流投放", Price: "预算人民币8000元每项目",
			Evidence: []service.SupplyChainFieldEvidenceDraft{
				{Field: "title", Quote: "抖音信息流投放"},
				{Field: "product_service_type", Quote: "抖音信息流投放"},
				{Field: "description", Quote: "上海美业抖音信息流投放"},
				{Field: "price", Quote: "预算人民币8000元每项目"},
			},
		},
	}, hub)
	if err != nil {
		t.Fatalf("normalize first buyer draft: %v", err)
	}
	buyerDraftTwo, err := service.NormalizeSupplyChainBuyerDraft(service.SupplyChainBuyerDraftInput{
		Role: model.SupplyChainRoleBuyer,
		SupplyChainDraftFields: service.SupplyChainDraftFields{
			Title: "短视频剪辑", ProductServiceType: "短视频剪辑",
			Description: "20条短视频剪辑", Price: "预算人民币3000元每批",
			Evidence: []service.SupplyChainFieldEvidenceDraft{
				{Field: "title", Quote: "短视频剪辑"},
				{Field: "product_service_type", Quote: "短视频剪辑"},
				{Field: "description", Quote: "20条短视频剪辑"},
				{Field: "price", Quote: "预算人民币3000元每批"},
			},
		},
	}, hub)
	if err != nil {
		t.Fatalf("normalize second buyer draft: %v", err)
	}
	sellerDraft, err := service.NormalizeSupplyChainSellerDraft(service.SupplyChainSellerDraftInput{
		Role: model.SupplyChainRoleSeller,
		SupplyChainDraftFields: service.SupplyChainDraftFields{
			Title: "短视频剪辑", ProductServiceType: "短视频剪辑", Description: "短视频剪辑",
			Evidence: []service.SupplyChainFieldEvidenceDraft{
				{Field: "title", Quote: "短视频剪辑"},
				{Field: "product_service_type", Quote: "短视频剪辑"},
				{Field: "description", Quote: "短视频剪辑"},
			},
		},
	}, hub)
	if err != nil {
		t.Fatalf("normalize seller draft: %v", err)
	}
	for index, draft := range []*service.SupplyChainNormalizedDraft{&buyerDraftOne, &buyerDraftTwo, &sellerDraft} {
		draft.TaskID, draft.Ordinal, draft.ModelVersion = task.ID, uint(index+1), "synthetic-model-v1"
		draft.LeaseToken = task.LeaseToken
		draft.LeaseCheckedAt = leaseUntil.Add(-time.Minute)
		draft.AgentID = task.AgentID
		draft.AgentVersion = task.AgentVersion
		draft.ConfigurationVersion = task.ConfigurationVersion
		draft.AuthorizationID = task.AuthorizationID
		draft.AuthorizationVersion = task.AuthorizationVersion
		draft.AccountGroupID = task.AccountGroupID
		draft.AccountGroupVersion = task.AccountGroupVersion
	}

	authorizer := &scAcceptanceDraftSourceAuthorizer{database: fixture.db}
	writer := repository.NewSupplyChainDraftRepositoryWithDB(fixture.db)
	persistence := service.NewSupplyChainDraftPersistenceService(authorizer, writer)
	itemOne, err := persistence.PersistNormalizedDraft(fixture.ctx, fixture.tenantID, buyerDraftOne)
	if err != nil {
		t.Fatalf("persist first draft: %v", err)
	}
	itemTwo, err := persistence.PersistNormalizedDraft(fixture.ctx, fixture.tenantID, buyerDraftTwo)
	if err != nil {
		t.Fatalf("persist second draft: %v", err)
	}
	itemThree, err := persistence.PersistNormalizedDraft(fixture.ctx, fixture.tenantID, sellerDraft)
	if err != nil {
		t.Fatalf("persist seller draft: %v", err)
	}
	if itemOne.ID == itemTwo.ID || itemOne.ID == itemThree.ID || itemTwo.ID == itemThree.ID {
		t.Fatalf("each draft ordinal must create an independent item: %s %s %s", itemOne.ID, itemTwo.ID, itemThree.ID)
	}
	for index, item := range []*model.SupplyChainItem{itemOne, itemTwo, itemThree} {
		if item.TenantID != fixture.tenantID || item.CurrentRevision != 1 || item.Status != "review_required" ||
			item.SourceAccountID != fixture.accountIDs["A"] || item.CustomerID != sender.ID {
			t.Fatalf("draft item %d mismatch: %+v", index, item)
		}
	}
	if itemOne.Role != model.SupplyChainRoleBuyer || itemTwo.Role != model.SupplyChainRoleBuyer ||
		itemThree.Role != model.SupplyChainRoleSeller {
		t.Fatalf("draft roles mismatch: %s %s %s", itemOne.Role, itemTwo.Role, itemThree.Role)
	}
	if fixture.countRows(&model.SupplyChainItem{}) != 3 || fixture.countRows(&model.SupplyChainItemRevision{}) != 3 ||
		fixture.countRows(&model.SupplyChainItemEvidence{}) != 11 ||
		fixture.countRows(&model.SupplyChainTaskItem{}) != 3 {
		t.Fatalf("multi-item single-message row counts mismatch items=%d revisions=%d evidence=%d taskItems=%d",
			fixture.countRows(&model.SupplyChainItem{}), fixture.countRows(&model.SupplyChainItemRevision{}),
			fixture.countRows(&model.SupplyChainItemEvidence{}), fixture.countRows(&model.SupplyChainTaskItem{}))
	}
	var taskItems []model.SupplyChainTaskItem
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND task_id = ?", fixture.tenantID, task.ID).
		Order("ordinal ASC").Find(&taskItems).Error; err != nil {
		t.Fatal(err)
	}
	if len(taskItems) != 3 || taskItems[0].Ordinal != 1 || taskItems[0].ItemID != itemOne.ID ||
		taskItems[1].Ordinal != 2 || taskItems[1].ItemID != itemTwo.ID ||
		taskItems[2].Ordinal != 3 || taskItems[2].ItemID != itemThree.ID {
		t.Fatalf("task-item mapping mismatch: %+v", taskItems)
	}
	var evidenceRows []model.SupplyChainItemEvidence
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND item_id IN ?",
		fixture.tenantID, []string{itemOne.ID, itemTwo.ID, itemThree.ID}).Order("id ASC").Find(&evidenceRows).Error; err != nil {
		t.Fatal(err)
	}
	for _, evidence := range evidenceRows {
		if evidence.SourceType != "system_message" || evidence.ChannelAccountID != fixture.accountIDs["A"] ||
			evidence.ConversationID != hub.ConversationID || evidence.SystemMessageID != uint64(hub.ID) ||
			evidence.ExternalEventID != "" || evidence.AuthorID != sender.ID ||
			!strings.Contains(content, evidence.QuoteReference) {
			t.Fatalf("evidence must bind exact source message and literal quote: %+v", evidence)
		}
	}
	var revisions []model.SupplyChainItemRevision
	if err := fixture.db.WithContext(fixture.ctx).Where("tenant_id = ? AND item_id IN ?",
		fixture.tenantID, []string{itemOne.ID, itemTwo.ID, itemThree.ID}).Order("id ASC").Find(&revisions).Error; err != nil {
		t.Fatal(err)
	}
	for _, revision := range revisions {
		if revision.ExtractionTaskID != task.ID || revision.ModelVersion != "synthetic-model-v1" {
			t.Fatalf("revision must freeze extraction task and model version: %+v", revision)
		}
	}
	retried, err := persistence.PersistNormalizedDraft(fixture.ctx, fixture.tenantID, buyerDraftOne)
	if err != nil {
		t.Fatalf("retry first draft: %v", err)
	}
	if retried.ID != itemOne.ID || fixture.countRows(&model.SupplyChainItem{}) != 3 ||
		fixture.countRows(&model.SupplyChainItemRevision{}) != 3 ||
		fixture.countRows(&model.SupplyChainItemEvidence{}) != 11 ||
		fixture.countRows(&model.SupplyChainTaskItem{}) != 3 {
		t.Fatalf("retry must reuse stable item without new rows: retried=%+v counts=%d/%d/%d/%d",
			retried, fixture.countRows(&model.SupplyChainItem{}), fixture.countRows(&model.SupplyChainItemRevision{}),
			fixture.countRows(&model.SupplyChainItemEvidence{}), fixture.countRows(&model.SupplyChainTaskItem{}))
	}
	badDraft := buyerDraftOne
	badDraft.Ordinal = 4
	badDraft.Evidence = append([]service.SupplyChainNormalizedFieldEvidence(nil), buyerDraftOne.Evidence...)
	badDraft.Evidence[0].Quote = "伪造原话不在来源消息"
	if _, err := persistence.PersistNormalizedDraft(fixture.ctx, fixture.tenantID, badDraft); !errors.Is(err, service.ErrSupplyChainDraftPersistenceDenied) {
		t.Fatalf("fabricated evidence quote must be rejected, got %v", err)
	}
	if fixture.countRows(&model.SupplyChainItem{}) != 3 || fixture.countRows(&model.SupplyChainTaskItem{}) != 3 {
		t.Fatal("rejected draft must not persist item or task mapping")
	}
}

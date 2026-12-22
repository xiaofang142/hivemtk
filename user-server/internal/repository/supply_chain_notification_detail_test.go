package repository_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

type supplyChainNotificationDetailFixture struct {
	database            *gorm.DB
	ctx                 context.Context
	tenantID            uint
	buyerEmployeeID     uint
	sellerEmployeeID    uint
	bothEmployeeID      uint
	buyerAccountID      string
	sellerAccountID     string
	buyerGroupID        string
	buyerGroupVersion   uint
	sellerGroupID       string
	sellerGroupVersion  uint
	buyerCustomerID     string
	sellerCustomerID    string
	buyerItemID         string
	sellerItemID        string
	scopeID             string
	scopeVersion        uint
	pairID              string
	buyerNotificationID string
	bothRecipientID     uint64
	buyerRecipientID    uint64
	buyerAccountRowID   uint
	sellerAccountRowID  uint
}

func newSupplyChainNotificationDetailFixture(t *testing.T) *supplyChainNotificationDetailFixture {
	t.Helper()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	const tenantID uint = 93
	ctx := tenant.OnlyTenant(context.Background(), tenantID)
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.Customer{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.MessageHub{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if err := migrations.NewSupplyChainMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(ctx); err != nil {
		t.Fatal(err)
	}
	mustCreate := func(value any) {
		t.Helper()
		if err := database.WithContext(ctx).Create(value).Error; err != nil {
			t.Fatalf("create fixture %T: %v", value, err)
		}
	}
	buyerEmployee := model.SystemUser{TenantID: tenantID, Username: "detail-buyer-employee-93", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "wecom-buyer-93"}
	sellerEmployee := model.SystemUser{TenantID: tenantID, Username: "detail-seller-employee-93", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "wecom-seller-93"}
	bothEmployee := model.SystemUser{TenantID: tenantID, Username: "detail-both-employee-93", Password: "test-password", Role: model.SystemUserRoleUser, Status: 1, Enabled: true, WeComUserID: "wecom-both-93"}
	for _, employee := range []*model.SystemUser{&buyerEmployee, &sellerEmployee, &bothEmployee} {
		mustCreate(employee)
	}
	channel := model.Channel{TenantID: tenantID, Name: "企业微信", Code: "wecom", Enabled: true}
	mustCreate(&channel)
	buyerAccount := model.ChannelAccount{TenantID: tenantID, ChannelID: channel.ID, Name: "买方渠道账号", IdentifyCode: "detail-buyer-account-93", DataScope: "{}", Status: 1}
	sellerAccount := model.ChannelAccount{TenantID: tenantID, ChannelID: channel.ID, Name: "卖方渠道账号", IdentifyCode: "detail-seller-account-93", DataScope: "{}", Status: 1}
	mustCreate(&buyerAccount)
	mustCreate(&sellerAccount)
	buyerAccountID := strconv.FormatUint(uint64(buyerAccount.ID), 10)
	sellerAccountID := strconv.FormatUint(uint64(sellerAccount.ID), 10)
	buyerCustomer := model.Customer{TenantID: tenantID, ID: "detail-customer-buyer-93", UnifiedID: "detail:buyer:93", Name: "买方甲", SourceAccountID: buyerAccountID}
	sellerCustomer := model.Customer{TenantID: tenantID, ID: "detail-customer-seller-93", UnifiedID: "detail:seller:93", Name: "卖方乙", SourceAccountID: sellerAccountID}
	mustCreate(&buyerCustomer)
	mustCreate(&sellerCustomer)
	agent := model.SupplyChainAgent{TenantID: tenantID, Name: "detail-agent-93", Status: model.SupplyChainStatusActive, Version: 1}
	mustCreate(&agent)
	buyerGroupID := "detail-group-buyer-93"
	sellerGroupID := "detail-group-seller-93"
	buyerGroupVersion := uint(3)
	sellerGroupVersion := uint(5)
	buyerGroup := model.SupplyChainAccountNotificationGroup{TenantID: tenantID, GroupID: buyerGroupID, Version: buyerGroupVersion, CreatedBy: buyerEmployee.ID}
	sellerGroup := model.SupplyChainAccountNotificationGroup{TenantID: tenantID, GroupID: sellerGroupID, Version: sellerGroupVersion, CreatedBy: sellerEmployee.ID}
	mustCreate(&buyerGroup)
	mustCreate(&sellerGroup)
	buyerBinding := model.SupplyChainAccountBinding{TenantID: tenantID, ChannelAccountID: buyerAccountID, AgentID: agent.ID, AccountGroupID: buyerGroupID, AccountGroupVersion: buyerGroupVersion, Enabled: true, Version: 2}
	sellerBinding := model.SupplyChainAccountBinding{TenantID: tenantID, ChannelAccountID: sellerAccountID, AgentID: agent.ID, AccountGroupID: sellerGroupID, AccountGroupVersion: sellerGroupVersion, Enabled: true, Version: 4}
	mustCreate(&buyerBinding)
	mustCreate(&sellerBinding)
	buyerAssignment := model.SupplyChainAccountGroupAssignment{TenantID: tenantID, ChannelAccountID: buyerAccountID, GroupID: buyerGroupID, GroupVersion: buyerGroupVersion}
	sellerAssignment := model.SupplyChainAccountGroupAssignment{TenantID: tenantID, ChannelAccountID: sellerAccountID, GroupID: sellerGroupID, GroupVersion: sellerGroupVersion}
	mustCreate(&buyerAssignment)
	mustCreate(&sellerAssignment)
	snapshots := []model.SupplyChainAccountGroupSnapshot{
		{TenantID: tenantID, ChannelAccountID: buyerAccountID, GroupID: buyerGroupID, GroupVersion: buyerGroupVersion, EmployeeUserID: buyerEmployee.ID, ChannelIdentity: "wecom-buyer-93", IdentitySource: "wecom"},
		{TenantID: tenantID, ChannelAccountID: buyerAccountID, GroupID: buyerGroupID, GroupVersion: buyerGroupVersion, EmployeeUserID: bothEmployee.ID, ChannelIdentity: "wecom-both-93", IdentitySource: "wecom"},
		{TenantID: tenantID, ChannelAccountID: sellerAccountID, GroupID: sellerGroupID, GroupVersion: sellerGroupVersion, EmployeeUserID: sellerEmployee.ID, ChannelIdentity: "wecom-seller-93", IdentitySource: "wecom"},
		{TenantID: tenantID, ChannelAccountID: sellerAccountID, GroupID: sellerGroupID, GroupVersion: sellerGroupVersion, EmployeeUserID: bothEmployee.ID, ChannelIdentity: "wecom-both-93", IdentitySource: "wecom"},
	}
	for index := range snapshots {
		mustCreate(&snapshots[index])
	}
	buyerItemID := "detail-buyer-item-93"
	sellerItemID := "detail-seller-item-93"
	buyerItem := model.SupplyChainItem{ID: buyerItemID, TenantID: tenantID, CustomerID: buyerCustomer.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: buyerAccountID, PrincipalType: "unknown", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	sellerItem := model.SupplyChainItem{ID: sellerItemID, TenantID: tenantID, CustomerID: sellerCustomer.ID, Role: model.SupplyChainRoleSeller, SourceAccountID: sellerAccountID, PrincipalType: "unknown", Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	mustCreate(&buyerItem)
	mustCreate(&sellerItem)
	buyerRevision := model.SupplyChainItemRevision{TenantID: tenantID, ItemID: buyerItemID, Revision: 1, Title: "抖音投流", ProductServiceType: "投流", Description: "上海美业抖音投流", SpecificationsJSON: `{"region":"上海美业"}`, PriceJSON: `{"raw":"预算8000元/项目"}`, TimeWindowJSON: `{"raw":"12月21日上海"}`, LocationRemoteJSON: `{"raw":"上海"}`, QuantityDeliveryJSON: `{}`, ConstraintsJSON: `{}`}
	sellerRevision := model.SupplyChainItemRevision{TenantID: tenantID, ItemID: sellerItemID, Revision: 1, Title: "投流报价", ProductServiceType: "投流", Description: "上海美业投放报价", SpecificationsJSON: `{"region":"上海美业"}`, PriceJSON: `{"raw":"报价7000元/项目"}`, TimeWindowJSON: `{"raw":"12月20日上海"}`, LocationRemoteJSON: `{"raw":"上海"}`, QuantityDeliveryJSON: `{}`, ConstraintsJSON: `{}`}
	mustCreate(&buyerRevision)
	mustCreate(&sellerRevision)
	occurred := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	evidenceRows := []model.SupplyChainItemEvidence{
		{ID: "detail-evidence-buyer-1-93", TenantID: tenantID, ItemID: buyerItemID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: buyerAccountID, ConversationID: "detail-session-buyer-93", SystemMessageID: 501, ExternalEventID: "hub:501", AuthorID: "detail-author-buyer-93", SupportedField: "title", QuoteReference: "买方原话一", ContentHash: "detail-hash-buyer-1-93", OccurredAt: occurred},
		{ID: "detail-evidence-buyer-2-93", TenantID: tenantID, ItemID: buyerItemID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: buyerAccountID, ConversationID: "detail-session-buyer-93", SystemMessageID: 502, ExternalEventID: "hub:502", AuthorID: "detail-author-buyer-93", SupportedField: "price", QuoteReference: "买方补充", ContentHash: "detail-hash-buyer-2-93", OccurredAt: occurred.Add(time.Minute)},
		{ID: "detail-evidence-seller-1-93", TenantID: tenantID, ItemID: sellerItemID, ItemRevision: 1, SourceType: "system_message", ChannelAccountID: sellerAccountID, ConversationID: "detail-session-seller-93", SystemMessageID: 503, ExternalEventID: "hub:503", AuthorID: "detail-author-seller-93", SupportedField: "title", QuoteReference: "卖方原话", ContentHash: "detail-hash-seller-1-93", OccurredAt: occurred},
	}
	for index := range evidenceRows {
		mustCreate(&evidenceRows[index])
	}
	hubNames := map[uint]string{501: "买方本人", 502: "买方本人", 503: "卖方本人"}
	for hubID, hubName := range hubNames {
		mustCreate(&model.MessageHub{
			ID: hubID, TenantID: tenantID, Platform: "wecom", MsgID: fmt.Sprintf("detail-hub-%d-93", hubID),
			Direction: "inbound", AccountID: buyerAccountID, Status: "received", MsgType: "text",
			ConversationID: fmt.Sprintf("detail-hub-conv-%d-93", hubID), SenderName: hubName, SentAt: occurred,
		})
	}
	effective := time.Now().UTC().Add(-time.Hour)
	expires := time.Now().UTC().Add(time.Hour)
	scopeID := "detail-scope-93"
	scopeVersion := uint(1)
	scope := model.SupplyChainMatchScopeAuthorization{
		ID: scopeID, TenantID: tenantID, GrantedByUserID: buyerEmployee.ID,
		GrantedToGroupID: buyerGroupID, GroupVersion: buyerGroupVersion,
		AccountIDsJSON: `["` + buyerAccountID + `","` + sellerAccountID + `"]`,
		Version:        scopeVersion, Status: model.SupplyChainStatusActive,
		EffectiveAt: &effective, ExpiresAt: &expires,
	}
	mustCreate(&scope)
	pairID := "detail-pair-93"
	pair := model.SupplyChainMatchPair{
		ID: pairID, TenantID: tenantID,
		BuyerItemID: buyerItemID, BuyerRevision: 1,
		SellerItemID: sellerItemID, SellerRevision: 1,
		MatchScopeID: &scopeID, MatchScopeVersion: &scopeVersion,
		FitClass: "fit", QualificationJSON: `{"hard":"pass"}`, PriceReason: "预算内", Status: "notified",
	}
	mustCreate(&pair)
	buyerNotificationID := "detail-notification-buyer-93"
	event := model.SupplyChainNotificationEvent{
		ID: buyerNotificationID, TenantID: tenantID, PairID: pairID,
		ChannelAccountID: buyerAccountID, Channel: "wecom", GroupVersion: buyerGroupVersion,
		ViewLevel: "safe_task", TemplateVersion: 1, Status: "pending",
	}
	mustCreate(&event)
	bothRecipient := model.SupplyChainNotificationRecipient{TenantID: tenantID, NotificationID: buyerNotificationID, EmployeeUserID: bothEmployee.ID, ChannelIdentity: "wecom-both-93", IdentityVersion: 1}
	buyerRecipient := model.SupplyChainNotificationRecipient{TenantID: tenantID, NotificationID: buyerNotificationID, EmployeeUserID: buyerEmployee.ID, ChannelIdentity: "wecom-buyer-93", IdentityVersion: 1}
	mustCreate(&bothRecipient)
	mustCreate(&buyerRecipient)
	outbox := model.SupplyChainOutboxDelivery{TenantID: tenantID, RecipientID: bothRecipient.ID, IdempotencyKey: "detail-outbox-93", Status: "pending"}
	mustCreate(&outbox)
	return &supplyChainNotificationDetailFixture{
		database: database, ctx: ctx, tenantID: tenantID,
		buyerEmployeeID: buyerEmployee.ID, sellerEmployeeID: sellerEmployee.ID, bothEmployeeID: bothEmployee.ID,
		buyerAccountID: buyerAccountID, sellerAccountID: sellerAccountID,
		buyerGroupID: buyerGroupID, buyerGroupVersion: buyerGroupVersion,
		sellerGroupID: sellerGroupID, sellerGroupVersion: sellerGroupVersion,
		buyerCustomerID: buyerCustomer.ID, sellerCustomerID: sellerCustomer.ID,
		buyerItemID: buyerItemID, sellerItemID: sellerItemID,
		scopeID: scopeID, scopeVersion: scopeVersion, pairID: pairID,
		buyerNotificationID: buyerNotificationID,
		bothRecipientID:     bothRecipient.ID, buyerRecipientID: buyerRecipient.ID,
		buyerAccountRowID: buyerAccount.ID, sellerAccountRowID: sellerAccount.ID,
	}
}

func (fixture *supplyChainNotificationDetailFixture) query(recipientID uint64, employeeUserID uint) repository.SupplyChainNotificationDetailQuery {
	return repository.SupplyChainNotificationDetailQuery{
		TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID,
		RecipientID: recipientID, EmployeeUserID: employeeUserID,
	}
}

func TestSupplyChainNotificationDetailRepositoryLoadsCurrentSidesAndBindsRecipient(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
	record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
	if err != nil {
		t.Fatalf("load detail: %v", err)
	}
	if record == nil {
		t.Fatal("expected detail record")
	}
	if record.TenantID != fixture.tenantID || record.EventID != fixture.buyerNotificationID ||
		record.RecipientID != fixture.bothRecipientID || record.EmployeeUserID != fixture.bothEmployeeID {
		t.Fatalf("unexpected record identity: %+v", record)
	}
	if record.EventStatus != "pending" || record.EventViewLevel != "safe_task" || record.TemplateVersion != 1 ||
		record.GroupVersion != uint64(fixture.buyerGroupVersion) || record.PairID != fixture.pairID || record.PairStatus != "notified" ||
		record.FitClass != "fit" || record.QualificationJSON != `{"hard": "pass"}` || record.PriceReason != "预算内" ||
		record.MatchScopeID != fixture.scopeID || record.MatchScopeVersion != uint64(fixture.scopeVersion) ||
		record.MatchExists == nil || !*record.MatchExists || record.MatchCount == nil || *record.MatchCount != 1 {
		t.Fatalf("unexpected event or pair metadata: %+v", record)
	}
	buyer := record.Buyer
	if buyer.TenantID != fixture.tenantID || buyer.CustomerID != fixture.buyerCustomerID || buyer.CustomerName != "买方甲" ||
		buyer.Channel != "wecom" || buyer.AccountID != fixture.buyerAccountID || buyer.AccountName != "买方渠道账号" ||
		buyer.Role != model.SupplyChainRoleBuyer || buyer.ItemID != fixture.buyerItemID || buyer.ItemName != "抖音投流" ||
		buyer.Specification != "上海美业" || buyer.Price != "预算8000元/项目" || !strings.Contains(buyer.TimeLocation, "12月21日上海") ||
		buyer.ItemStatus != model.SupplyChainStatusActive || buyer.Historical ||
		buyer.GroupID != fixture.buyerGroupID || buyer.GroupVersion != uint64(fixture.buyerGroupVersion) || !buyer.CurrentMember ||
		len(buyer.Sources) != 2 {
		t.Fatalf("unexpected buyer side: %+v", buyer)
	}
	if buyer.Sources[0].EvidenceID != "detail-evidence-buyer-1-93" || buyer.Sources[0].AccountID != fixture.buyerAccountID ||
		buyer.Sources[0].SourceType != "system_message" || buyer.Sources[0].SessionID != "detail-session-buyer-93" ||
		buyer.Sources[0].MessageID != "501" || buyer.Sources[0].ExternalEventID != "hub:501" ||
		buyer.Sources[0].AuthorID != "detail-author-buyer-93" || buyer.Sources[0].AuthorName != "买方本人" ||
		buyer.Sources[0].Excerpt != "买方原话一" || buyer.Sources[0].ContentHash != "detail-hash-buyer-1-93" ||
		buyer.Sources[0].SupportedField != "title" || buyer.Sources[0].OccurredAt.IsZero() ||
		buyer.Sources[1].MessageID != "502" || buyer.Sources[1].AuthorName != "买方本人" ||
		buyer.Sources[1].Excerpt != "买方补充" {
		t.Fatalf("unexpected buyer sources: %+v", buyer.Sources)
	}
	seller := record.Seller
	if seller.CustomerID != fixture.sellerCustomerID || seller.CustomerName != "卖方乙" || seller.Channel != "wecom" ||
		seller.AccountID != fixture.sellerAccountID || seller.AccountName != "卖方渠道账号" || seller.Role != model.SupplyChainRoleSeller ||
		seller.ItemID != fixture.sellerItemID || seller.ItemName != "投流报价" || seller.Specification != "上海美业" ||
		seller.Price != "报价7000元/项目" || seller.ItemStatus != model.SupplyChainStatusActive || seller.Historical ||
		seller.GroupID != fixture.sellerGroupID || seller.GroupVersion != uint64(fixture.sellerGroupVersion) ||
		!seller.CurrentMember || len(seller.Sources) != 1 || seller.Sources[0].MessageID != "503" ||
		seller.Sources[0].AuthorName != "卖方本人" ||
		seller.Sources[0].Excerpt != "卖方原话" || seller.Sources[0].ContentHash != "detail-hash-seller-1-93" ||
		seller.Sources[0].AuthorID != "detail-author-seller-93" || seller.Sources[0].OccurredAt.IsZero() {
		t.Fatalf("unexpected seller side: %+v", seller)
	}
	buyerOnly, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.buyerRecipientID, fixture.buyerEmployeeID))
	if err != nil {
		t.Fatalf("load single-side detail: %v", err)
	}
	if buyerOnly == nil || !buyerOnly.Buyer.CurrentMember || buyerOnly.Seller.CurrentMember {
		t.Fatalf("single-side membership snapshot is wrong: %+v", buyerOnly)
	}
}

func TestSupplyChainNotificationDetailRepositoryRejectsOtherEmployeeCrossTenantAndMissing(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
	forbiddenCases := []struct {
		name  string
		ctx   context.Context
		query repository.SupplyChainNotificationDetailQuery
	}{
		{"other employee", fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.sellerEmployeeID)},
		{"other recipient", fixture.ctx, fixture.query(fixture.bothRecipientID+9999, fixture.bothEmployeeID)},
		{"missing notification", fixture.ctx, repository.SupplyChainNotificationDetailQuery{TenantID: fixture.tenantID, NotificationID: "missing-notification", RecipientID: fixture.bothRecipientID, EmployeeUserID: fixture.bothEmployeeID}},
		{"cross tenant", tenant.OnlyTenant(context.Background(), fixture.tenantID+1), repository.SupplyChainNotificationDetailQuery{TenantID: fixture.tenantID + 1, NotificationID: fixture.buyerNotificationID, RecipientID: fixture.bothRecipientID, EmployeeUserID: fixture.bothEmployeeID}},
	}
	for _, testCase := range forbiddenCases {
		t.Run(testCase.name, func(t *testing.T) {
			record, err := repo.LoadSupplyChainNotificationDetail(testCase.ctx, testCase.query)
			if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
				t.Fatalf("expected uniform forbidden denial, got record=%+v err=%v", record, err)
			}
		})
	}
	unavailableCases := []struct {
		name  string
		ctx   context.Context
		query repository.SupplyChainNotificationDetailQuery
	}{
		{"missing context", context.Background(), fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID)},
		{"system scope", tenant.WithSystemScope(fixture.ctx), fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID)},
		{"context tenant mismatch", tenant.OnlyTenant(context.Background(), fixture.tenantID+1), fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID)},
		{"missing recipient id", fixture.ctx, repository.SupplyChainNotificationDetailQuery{TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, EmployeeUserID: fixture.bothEmployeeID}},
		{"missing employee id", fixture.ctx, repository.SupplyChainNotificationDetailQuery{TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, RecipientID: fixture.bothRecipientID}},
	}
	for _, testCase := range unavailableCases {
		t.Run(testCase.name, func(t *testing.T) {
			record, err := repo.LoadSupplyChainNotificationDetail(testCase.ctx, testCase.query)
			if !errors.Is(err, repository.ErrSupplyChainNotificationDetailUnavailable) || record != nil {
				t.Fatalf("expected unavailable rejection, got record=%+v err=%v", record, err)
			}
		})
	}
	nilRepo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(nil)
	if _, err := nilRepo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID)); !errors.Is(err, repository.ErrSupplyChainNotificationDetailUnavailable) {
		t.Fatalf("nil repository must fail closed, got %v", err)
	}
}

func TestSupplyChainNotificationDetailRepositoryRejectsStaleGroupVersionAndMemberChange(t *testing.T) {
	t.Run("group version change", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		nextVersion := fixture.buyerGroupVersion + 1
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountNotificationGroup{}).
			Where("tenant_id = ? AND group_id = ?", fixture.tenantID, fixture.buyerGroupID).
			Update("version", nextVersion).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountGroupAssignment{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("group_version", nextVersion).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("account_group_version", nextVersion).Error; err != nil {
			t.Fatal(err)
		}
		nextSnapshot := model.SupplyChainAccountGroupSnapshot{TenantID: fixture.tenantID, ChannelAccountID: fixture.buyerAccountID, GroupID: fixture.buyerGroupID, GroupVersion: nextVersion, EmployeeUserID: fixture.bothEmployeeID, ChannelIdentity: "wecom-both-93", IdentitySource: "wecom"}
		if err := fixture.database.WithContext(fixture.ctx).Create(&nextSnapshot).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("stale notification group version must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("event side member snapshot removed", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).
			Where("tenant_id = ? AND channel_account_id = ? AND group_id = ? AND group_version = ? AND employee_user_id = ?",
				fixture.tenantID, fixture.buyerAccountID, fixture.buyerGroupID, fixture.buyerGroupVersion, fixture.bothEmployeeID).
			Delete(&model.SupplyChainAccountGroupSnapshot{}).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("removed member snapshot must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("group binding disabled", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainAccountBinding{}).
			Where("tenant_id = ? AND channel_account_id = ?", fixture.tenantID, fixture.buyerAccountID).
			Update("enabled", false).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("disabled binding must reject, got record=%+v err=%v", record, err)
		}
	})
}

func TestSupplyChainNotificationDetailRepositoryRejectsInvalidatedPairAndRevokedScope(t *testing.T) {
	t.Run("invalidated pair", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		now := time.Now().UTC()
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchPair{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID).
			Updates(map[string]any{"status": "invalidated", "invalidated_at": now}).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("invalidated pair must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("rejected pair", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchPair{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID).
			Update("status", "rejected").Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("rejected pair must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("revoked scope status", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
			Update("status", model.SupplyChainStatusRevoked).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("revoked scope must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("scope version changed", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
			Update("version", gorm.Expr("version + 1")).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("scope version change must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("expired scope", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		expired := time.Now().UTC().Add(-time.Minute)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainMatchScopeAuthorization{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.scopeID).
			Update("expires_at", expired).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("expired scope must reject, got record=%+v err=%v", record, err)
		}
	})
}

func TestSupplyChainNotificationDetailRepositoryLoadsHistoricalRevisionsAndRejectsUnprovableSource(t *testing.T) {
	t.Run("stale item revision is readable as historical", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItemID).
			Update("current_revision", 2).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if err != nil || record == nil {
			t.Fatalf("historical revision must be readable, got record=%+v err=%v", record, err)
		}
		if !record.Seller.Historical || record.Seller.ItemStatus != model.SupplyChainStatusActive || record.Buyer.Historical {
			t.Fatalf("historical revision metadata is wrong: %+v", record.Seller)
		}
	})
	t.Run("inactive item is readable as historical", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerItemID).
			Update("status", "paused").Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if err != nil || record == nil {
			t.Fatalf("inactive historical item must be readable, got record=%+v err=%v", record, err)
		}
		if !record.Buyer.Historical || record.Buyer.ItemStatus != "paused" {
			t.Fatalf("inactive item status metadata is wrong: %+v", record.Buyer)
		}
	})
	t.Run("historical revision without price is readable", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.sellerItemID).
			Updates(map[string]any{"status": "archived", "current_revision": 2}).Error; err != nil {
			t.Fatal(err)
		}
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItemRevision{}).
			Where("tenant_id = ? AND item_id = ? AND revision = ?", fixture.tenantID, fixture.sellerItemID, 1).
			Update("price_json", `{"raw":""}`).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if err != nil || record == nil {
			t.Fatalf("historical revision without price must be readable, got record=%+v err=%v", record, err)
		}
		if record.Seller.Price != "" || record.Seller.ItemStatus != "archived" || !record.Seller.Historical {
			t.Fatalf("historical empty-price side metadata is wrong: %+v", record.Seller)
		}
	})
	t.Run("missing evidence source", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).
			Where("tenant_id = ? AND item_id = ? AND item_revision = ?", fixture.tenantID, fixture.sellerItemID, 1).
			Delete(&model.SupplyChainItemEvidence{}).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("side without current source must reject, got record=%+v err=%v", record, err)
		}
	})
	t.Run("manual evidence is readable with real evidence identity and no system message", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItemEvidence{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, "detail-evidence-seller-1-93").
			Updates(map[string]any{
				"source_type": "manual", "channel_account_id": "", "conversation_id": "",
				"system_message_id": 0, "external_event_id": "", "author_id": "manual-author",
				"supported_field": "description", "quote_reference": "人工录入卖方报价",
				"content_hash": strings.Repeat("a", 64),
			}).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if err != nil || record == nil || len(record.Seller.Sources) != 1 {
			t.Fatalf("valid manual evidence must be readable, got record=%+v err=%v", record, err)
		}
		source := record.Seller.Sources[0]
		if source.SourceType != "manual" || source.EvidenceID != "detail-evidence-seller-1-93" ||
			source.SessionID != "" || source.MessageID != "" || source.ExternalEventID != "" ||
			source.AccountID != fixture.sellerAccountID || source.Excerpt != "人工录入卖方报价" {
			t.Fatalf("manual evidence source identity wrong: %+v", source)
		}
	})
	t.Run("manual evidence with forged system message id is rejected", func(t *testing.T) {
		fixture := newSupplyChainNotificationDetailFixture(t)
		if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItemEvidence{}).
			Where("tenant_id = ? AND id = ?", fixture.tenantID, "detail-evidence-seller-1-93").
			Updates(map[string]any{
				"source_type": "manual", "channel_account_id": "", "conversation_id": "",
				"system_message_id": 987654, "external_event_id": "", "author_id": "manual-author",
				"supported_field": "description", "quote_reference": "人工录入卖方报价",
				"content_hash": strings.Repeat("a", 64),
			}).Error; err != nil {
			t.Fatal(err)
		}
		repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) || record != nil {
			t.Fatalf("forged manual evidence must reject, got record=%+v err=%v", record, err)
		}
	})
}

func TestSupplyChainNotificationDetailRepositoryVisibleRevisionMetadata(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerItemID).
		Updates(map[string]any{"current_revision": 2, "substantive_revision": 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Revision: 2,
		Title: "非实质修订", ProductServiceType: "投流", Description: "非实质修订", PriceJSON: `{"raw":"8900"}`,
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: `{}`, LocationRemoteJSON: `{}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
	record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
	if err != nil || record == nil {
		t.Fatalf("non-substantive revision detail must load, record=%+v err=%v", record, err)
	}
	if record.Buyer.Historical || record.Seller.Historical || record.Buyer.Price != "预算8000元/项目" {
		t.Fatalf("non-substantive revision must stay current on visible revision one: %+v", record.Buyer)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerItemID).
		Updates(map[string]any{"current_revision": 3, "substantive_revision": 3}).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Create(&model.SupplyChainItemRevision{
		TenantID: fixture.tenantID, ItemID: fixture.buyerItemID, Revision: 3,
		Title: "实质修订", ProductServiceType: "投流", Description: "实质修订", PriceJSON: `{"raw":"9100"}`,
		SpecificationsJSON: `{}`, QuantityDeliveryJSON: `{}`, LocationRemoteJSON: `{}`, TimeWindowJSON: `{}`, ConstraintsJSON: `{}`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	record, err = repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
	if err != nil || record == nil {
		t.Fatalf("substantive revision historical detail must load, record=%+v err=%v", record, err)
	}
	if !record.Buyer.Historical || record.Seller.Historical || record.Buyer.Price != "预算8000元/项目" {
		t.Fatalf("substantive revision must mark old pair revision historical: %+v", record.Buyer)
	}
}

func TestSupplyChainNotificationDetailRepositoryReadIsReadOnly(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	repo := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database)
	snapshot := func() string {
		t.Helper()
		queries := []struct {
			name  string
			model any
		}{
			{"events", &model.SupplyChainNotificationEvent{}},
			{"recipients", &model.SupplyChainNotificationRecipient{}},
			{"outbox", &model.SupplyChainOutboxDelivery{}},
			{"actions", &model.SupplyChainEmployeeAction{}},
			{"pairs", &model.SupplyChainMatchPair{}},
			{"items", &model.SupplyChainItem{}},
			{"evidence", &model.SupplyChainItemEvidence{}},
			{"trace", &model.SupplyChainTraceEvent{}},
			{"group_audits", &model.SupplyChainAccountGroupAudit{}},
		}
		values := make([]string, 0, len(queries))
		for _, query := range queries {
			var count int64
			if err := fixture.database.WithContext(fixture.ctx).Model(query.model).Where("tenant_id = ?", fixture.tenantID).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			values = append(values, fmt.Sprintf("%s=%d", query.name, count))
		}
		var event model.SupplyChainNotificationEvent
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerNotificationID).First(&event).Error; err != nil {
			t.Fatal(err)
		}
		var pair model.SupplyChainMatchPair
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.pairID).First(&pair).Error; err != nil {
			t.Fatal(err)
		}
		var item model.SupplyChainItem
		if err := fixture.database.WithContext(fixture.ctx).Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerItemID).First(&item).Error; err != nil {
			t.Fatal(err)
		}
		values = append(values, fmt.Sprintf("event_status=%s", event.Status), fmt.Sprintf("pair_status=%s", pair.Status), fmt.Sprintf("item_status=%s", item.Status))
		return strings.Join(values, "|")
	}
	before := snapshot()
	for index := 0; index < 2; index++ {
		record, err := repo.LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
		if err != nil || record == nil {
			t.Fatalf("read detail %d: record=%+v err=%v", index, record, err)
		}
	}
	after := snapshot()
	if before != after {
		t.Fatalf("detail read changed persisted state: before=%s after=%s", before, after)
	}
}

func TestSupplyChainNotificationDetailRepositoryResolvesMergedCustomerCanonically(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	primary := model.Customer{TenantID: fixture.tenantID, ID: "detail-merged-primary-93", UnifiedID: "detail:merged:primary:93", Name: "合并主客户", SourceAccountID: fixture.buyerAccountID}
	if err := fixture.database.WithContext(fixture.ctx).Create(&primary).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
		UpdateColumn("merged_into_id", primary.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
		Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	record, err := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database).
		LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
	if err != nil {
		t.Fatalf("load merged customer detail: %v", err)
	}
	if record.Buyer.CustomerID != primary.ID || record.Buyer.CustomerName != primary.Name {
		t.Fatalf("merged buyer customer must resolve canonical, got %+v", record.Buyer)
	}
	if record.Seller.CustomerID != fixture.sellerCustomerID || record.Seller.CustomerName != "卖方乙" {
		t.Fatalf("seller must remain canonical, got %+v", record.Seller)
	}
}

func TestSupplyChainNotificationDetailRepositoryRejectsDeletedCustomer(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	if err := fixture.database.WithContext(fixture.ctx).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
		Delete(&model.Customer{}).Error; err != nil {
		t.Fatal(err)
	}
	_, err := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database).
		LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
	if !errors.Is(err, repository.ErrSupplyChainNotificationDetailForbidden) {
		t.Fatalf("deleted customer detail must be forbidden, got %v", err)
	}
}

func TestSupplyChainNotificationDetailRepositoryLoadsPersistedEmployeeStateAndTimelineForLegacyCustomerAlias(t *testing.T) {
	fixture := newSupplyChainNotificationDetailFixture(t)
	rawCustomerID := "detail-legacy-buyer-93"
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.SupplyChainItem{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerItemID).
		UpdateColumn("customer_id", rawCustomerID).Error; err != nil {
		t.Fatal(err)
	}
	if err := fixture.database.WithContext(fixture.ctx).Model(&model.Customer{}).
		Where("tenant_id = ? AND id = ?", fixture.tenantID, fixture.buyerCustomerID).
		UpdateColumn("unified_id", "detail:"+rawCustomerID).Error; err != nil {
		t.Fatal(err)
	}
	occurred := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	actions := []model.SupplyChainEmployeeAction{
		{ID: "detail-action-open", TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, ActorUserID: fixture.bothEmployeeID, Action: "opened", PairID: fixture.pairID, CustomerID: fixture.buyerCustomerID, OccurredAt: occurred},
		{ID: "detail-action-read", TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, ActorUserID: fixture.bothEmployeeID, Action: "read", PairID: fixture.pairID, CustomerID: fixture.buyerCustomerID, OccurredAt: occurred.Add(time.Minute)},
		{ID: "detail-action-claim", TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, ActorUserID: fixture.bothEmployeeID, Action: "claimed", PairID: fixture.pairID, CustomerID: fixture.buyerCustomerID, BeforeState: "unhandled", AfterState: "claimed", OccurredAt: occurred.Add(2 * time.Minute)},
		{ID: "detail-action-contact", TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, ActorUserID: fixture.bothEmployeeID, Action: "contacted", PairID: fixture.pairID, CustomerID: rawCustomerID, BeforeState: "claimed", AfterState: "contacted", Reason: "已电话联系", OccurredAt: occurred.Add(3 * time.Minute)},
		{ID: "detail-action-other-actor", TenantID: fixture.tenantID, NotificationID: fixture.buyerNotificationID, ActorUserID: fixture.buyerEmployeeID, Action: "dismissed", PairID: fixture.pairID, CustomerID: fixture.buyerCustomerID, BeforeState: "contacted", AfterState: "dismissed", Reason: "其他员工", OccurredAt: occurred.Add(4 * time.Minute)},
	}
	for index := range actions {
		if err := fixture.database.WithContext(fixture.ctx).Create(&actions[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	record, err := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database).
		LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.bothRecipientID, fixture.bothEmployeeID))
	if err != nil {
		t.Fatalf("load persisted detail: %v", err)
	}
	if record.Buyer.CustomerID != fixture.buyerCustomerID {
		t.Fatalf("legacy item customer must resolve canonical, got %+v", record.Buyer)
	}
	if record.EmployeeState != "dismissed" || !record.NotificationRead {
		t.Fatalf("persisted state/read wrong: state=%q read=%v", record.EmployeeState, record.NotificationRead)
	}
	if len(record.EmployeeTimeline) != 4 {
		t.Fatalf("viewer timeline should have 4 actions, got %+v", record.EmployeeTimeline)
	}
	if record.EmployeeTimeline[0].ID != "detail-action-open" || record.EmployeeTimeline[1].ID != "detail-action-read" ||
		record.EmployeeTimeline[2].ID != "detail-action-claim" || record.EmployeeTimeline[3].ID != "detail-action-contact" ||
		record.EmployeeTimeline[3].Reason != "已电话联系" || record.EmployeeTimeline[3].AfterState != "contacted" {
		t.Fatalf("timeline ordering/content wrong: %+v", record.EmployeeTimeline)
	}
	otherRecord, err := repository.NewSupplyChainNotificationDetailRepositoryWithDB(fixture.database).
		LoadSupplyChainNotificationDetail(fixture.ctx, fixture.query(fixture.buyerRecipientID, fixture.buyerEmployeeID))
	if err != nil {
		t.Fatalf("load other recipient detail: %v", err)
	}
	if otherRecord.NotificationRead || len(otherRecord.EmployeeTimeline) != 1 || otherRecord.EmployeeTimeline[0].ID != "detail-action-other-actor" {
		t.Fatalf("other employee should only see own read/timeline: read=%v timeline=%+v", otherRecord.NotificationRead, otherRecord.EmployeeTimeline)
	}
}

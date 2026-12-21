package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func xcrmMergeFixture(t *testing.T, extra ...any) (*gorm.DB, context.Context, *model.Customer, *model.Customer) {
	t.Helper()
	models := []any{
		&model.Customer{}, &model.CustomerMerge{}, &model.OperationLog{}, &model.CustomerEvent{}, &model.CustomerChannel{},
		&model.CustomerSession{}, &model.CustomerDoNotContact{}, &model.CSATSurvey{}, &model.Clue{}, &model.ScriptExposureLog{},
		&model.ContactConsentIdentityLink{}, &model.CustomerCompanyRelation{}, &model.Contact{}, &model.Supplier{}, &model.ServiceProvider{},
		&model.CustomerTagAssignment{}, &model.UserTag{}, &model.FollowupRecord{}, &model.FollowUpReminder{}, &model.Opportunity{},
	}
	database := testutil.NewTestDB(t, append(models, extra...)...)
	ctx := WithOperator(tenant.WithTenantID(context.Background(), 1), Operator{UserID: 9, Username: "登录员工"})
	primary := &model.Customer{ID: "keep", UnifiedID: "one-a", Name: "甲", SourceAccountID: "11", Tags: `["vip"]`}
	secondary := &model.Customer{ID: "from", UnifiedID: "one-b", Name: "乙", SourceAccountID: "22", Phone: "13801111111", Tags: `["vip","import"]`}
	for _, row := range []any{
		primary, secondary,
		&model.CustomerCompanyRelation{CustomerID: primary.ID, CompanyID: 1, IsPrimary: true},
		&model.CustomerCompanyRelation{CustomerID: secondary.ID, CompanyID: 1},
		&model.CustomerCompanyRelation{CustomerID: secondary.ID, CompanyID: 2, IsPrimary: true},
		&model.Contact{CustomerID: secondary.ID, Name: "联系人"},
		&model.Supplier{CustomerID: secondary.ID, Name: "供应商"},
		&model.ServiceProvider{CustomerID: secondary.ID, Name: "服务商"},
		&model.CustomerTagAssignment{CustomerID: primary.ID, Tag: "vip", Source: "manual"},
		&model.CustomerTagAssignment{CustomerID: secondary.ID, Tag: "vip", Source: "profile"},
		&model.CustomerTagAssignment{CustomerID: secondary.ID, Tag: "import", Source: "import"},
		&model.UserTag{UserID: primary.ID, TagName: "vip"},
		&model.UserTag{UserID: secondary.ID, TagName: "VIP"},
		&model.UserTag{UserID: secondary.ID, TagName: "partner"},
		&model.FollowupRecord{CustomerID: secondary.ID, RecordID: "record", Content: "跟进内容"},
		&model.FollowUpReminder{CustomerID: secondary.ID, ID: "reminder", OneID: secondary.UnifiedID},
		&model.Opportunity{CustomerID: secondary.ID, ID: "opp_1", Code: "O1", OneID: secondary.UnifiedID},
		&model.Clue{CustomerID: secondary.ID, OneID: secondary.UnifiedID},
		&model.CustomerSession{SessionID: "sess", OneID: secondary.UnifiedID},
		&model.CustomerSession{TenantID: 2, SessionID: "other-tenant", OneID: secondary.UnifiedID},
		&model.CustomerChannel{OneID: primary.UnifiedID, Channel: "wecom", AccountID: "11"},
		&model.CustomerChannel{OneID: secondary.UnifiedID, Channel: "wecom", AccountID: "11"},
		&model.CustomerChannel{OneID: secondary.UnifiedID, Channel: "wecom", AccountID: "22"},
	} {
		require.NoError(t, database.WithContext(ctx).Create(row).Error)
	}
	return database, ctx, primary, secondary
}

func TestXCRM10MergeKeepsBothOriginsAndMovesRelationsOnce(t *testing.T) {
	database, ctx, primary, secondary := xcrmMergeFixture(t)
	svc := NewCustomerDedupeService()
	scope := CustomerDataScope{UserID: 9, AllAccounts: true}
	for range 2 {
		merged, err := svc.Merge(ctx, scope, primary.ID, secondary.ID, "伪造", "同一人", "manual")
		require.NoError(t, err)
		require.Equal(t, primary.ID, merged.ID)
		require.Equal(t, secondary.Phone, merged.Phone)
		require.NotNil(t, merged.CompanyID)
		require.Equal(t, int64(1), *merged.CompanyID)
		origins, err := repository.CRMCustomerOrigins(ctx, merged)
		require.NoError(t, err)
		require.Len(t, origins, 2)
		require.Empty(t, origins[0].Phone)
		require.Equal(t, "22", origins[1].SourceAccountID)
	}
	var old model.Customer
	require.NoError(t, database.Unscoped().First(&old, "id = ?", secondary.ID).Error)
	require.True(t, old.DeletedAt.Valid)
	require.Equal(t, primary.ID, old.MergedIntoID)
	for _, row := range []any{&model.Contact{}, &model.Supplier{}, &model.ServiceProvider{}} {
		var count int64
		require.NoError(t, database.Model(row).Where("customer_id = ? AND channel_account_id = 22", primary.ID).Count(&count).Error)
		require.Equal(t, int64(1), count)
	}
	for _, row := range []any{&model.FollowupRecord{}, &model.FollowUpReminder{}, &model.Clue{}} {
		var count int64
		require.NoError(t, database.Model(row).Where("customer_id = ? AND source_account_id = '22'", primary.ID).Count(&count).Error)
		require.Equal(t, int64(1), count)
	}
	var companies []model.CustomerCompanyRelation
	require.NoError(t, database.Where("customer_id = ? AND deleted_at IS NULL", primary.ID).Order("company_id").Find(&companies).Error)
	require.Len(t, companies, 2)
	require.True(t, companies[0].IsPrimary)
	require.False(t, companies[1].IsPrimary)
	require.Equal(t, "22", companies[1].SourceAccountID)
	var tags []model.CustomerTagAssignment
	require.NoError(t, database.Where("customer_id = ?", primary.ID).Order("tag").Find(&tags).Error)
	require.Len(t, tags, 2)
	require.Contains(t, tags[1].Sources, "manual")
	require.Contains(t, tags[1].Sources, "ai_profile")
	var manual []string
	require.NoError(t, database.Model(&model.UserTag{}).Where("user_id = ?", primary.ID).Order("tag_name").Pluck("tag_name", &manual).Error)
	require.Equal(t, []string{"partner", "vip"}, manual)
	var opportunity model.Opportunity
	require.NoError(t, database.First(&opportunity).Error)
	require.Equal(t, primary.ID, opportunity.CustomerID)
	require.Equal(t, secondary.UnifiedID, opportunity.OneID)
	var channels []model.CustomerChannel
	require.NoError(t, database.Where("one_id = ?", primary.UnifiedID).Find(&channels).Error)
	require.Len(t, channels, 2)
	var other model.CustomerSession
	require.NoError(t, database.Where("tenant_id = 2").First(&other).Error)
	require.Equal(t, secondary.UnifiedID, other.OneID)
	audit, err := svc.ListMergeAudit(ctx, scope, secondary.ID)
	require.NoError(t, err)
	require.Len(t, audit, 1)
	require.Equal(t, primary.ID, audit[0].PrimaryID)
	require.Equal(t, "登录员工", audit[0].OperatorName)
	var snapshot MergeImpactSnapshot
	require.NoError(t, json.Unmarshal([]byte(audit[0].OriginalValues), &snapshot))
	require.Equal(t, int64(1), snapshot.Relations.Sessions)
	require.Len(t, snapshot.Relations.CRM.Companies, 3)
	require.Len(t, snapshot.Relations.CRM.Tags, 3)
	require.Equal(t, int64(1), snapshot.Relations.CRM.Counts["opportunities"])
	limited := CustomerDataScope{UserID: 9, RestrictedAccounts: true, AccountIDs: []string{"11"}, AccountRules: []CustomerAccountRule{{AccountID: "11", Role: "writer"}}}
	visible, err := svc.permission.GetByIDScoped(ctx, limited, primary.ID)
	require.NoError(t, err)
	require.Empty(t, visible.Phone)
	require.True(t, visible.CRMProjected)
	require.False(t, svc.canMergeCustomer(ctx, scope, visible))
	_, err = svc.Merge(ctx, limited, primary.ID, secondary.ID, "", "", "")
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	_, err = svc.ListMergeAudit(ctx, limited, secondary.ID)
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	audit, err = svc.ListMergeAudit(ctx, limited, primary.ID)
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	require.Empty(t, audit)
	third := &model.Customer{ID: "third", UnifiedID: "one-c", SourceAccountID: "11"}
	require.NoError(t, database.Create(third).Error)
	_, err = svc.Merge(ctx, limited, primary.ID, third.ID, "", "", "")
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
}

func TestXCRM10AccountAliasKeepsInheritedAndExplicitAssignments(t *testing.T) {
	database, ctx, primary, secondary := xcrmMergeFixture(t, &model.Channel{}, &model.ChannelAccount{})
	require.NoError(t, database.Create(&model.Channel{ID: 908, Code: "xcrm-alias", Name: "CRM", Type: "web"}).Error)
	require.NoError(t, database.Create(&model.ChannelAccount{ID: 908, ChannelID: 908, IdentifyCode: "xcrm-test-account", DataScope: "{}"}).Error)
	require.NoError(t, database.Model(secondary).Update("source_account_id", "xcrm-test-account").Error)
	account := uint(11)
	require.NoError(t, database.Create(&model.Contact{Name: "已绑定", CustomerID: secondary.ID, ChannelAccountID: &account}).Error)
	_, err := NewCustomerDedupeService().Merge(ctx, CustomerDataScope{UserID: 9, AllAccounts: true}, primary.ID, secondary.ID, "", "", "")
	require.NoError(t, err)
	var accounts []uint
	require.NoError(t, database.Model(&model.Contact{}).Where("customer_id = ?", primary.ID).Order("channel_account_id").Pluck("channel_account_id", &accounts).Error)
	require.Equal(t, []uint{11, 908}, accounts)
}

func TestXCRM10ReadOnlyLinkedAccountPreventsReassignment(t *testing.T) {
	database, ctx, primary, secondary := xcrmMergeFixture(t)
	account := uint(33)
	linked := &model.Contact{CustomerID: secondary.ID, Name: "受限档案", ChannelAccountID: &account}
	require.NoError(t, database.Create(linked).Error)
	scope := CustomerDataScope{
		UserID: 9, RestrictedAccounts: true, AccountIDs: []string{"11", "22", "33"},
		AccountRules: []CustomerAccountRule{{AccountID: "11", Role: "writer"}, {AccountID: "22", Role: "writer"}, {AccountID: "33", Role: "viewer"}},
	}
	svc := NewCustomerDedupeService()
	_, err := svc.Merge(ctx, scope, primary.ID, secondary.ID, "", "", "")
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	var unchanged model.Contact
	require.NoError(t, database.First(&unchanged, linked.ID).Error)
	require.Equal(t, secondary.ID, unchanged.CustomerID)
	scope.AccountRules[2].Role = "writer"
	_, err = svc.Merge(ctx, scope, primary.ID, secondary.ID, "", "", "")
	require.NoError(t, err)
	require.NoError(t, database.First(&unchanged, linked.ID).Error)
	require.Equal(t, primary.ID, unchanged.CustomerID)
	require.Equal(t, account, *unchanged.ChannelAccountID)
}

func TestXCRM10OldNumberReachesLatestMasterWithoutRewritingHistory(t *testing.T) {
	database, ctx, primary, secondary := xcrmMergeFixture(t)
	master := &model.Customer{ID: "final", UnifiedID: "one-c", SourceAccountID: "33"}
	require.NoError(t, database.Create(master).Error)
	svc := NewCustomerDedupeService()
	scope := CustomerDataScope{UserID: 9, AllAccounts: true}
	_, err := svc.Merge(ctx, scope, primary.ID, secondary.ID, "", "", "")
	require.NoError(t, err)
	merged, err := svc.Merge(ctx, scope, master.ID, primary.ID, "", "", "")
	require.NoError(t, err)
	origins, err := repository.CRMCustomerOrigins(ctx, merged)
	require.NoError(t, err)
	require.Len(t, origins, 3)
	old, err := repository.FindCRMMergeCustomer(ctx, secondary.ID)
	require.NoError(t, err)
	require.Equal(t, master.ID, old.MergedIntoID)
	rows, err := svc.ListMergeAudit(ctx, scope, secondary.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, master.ID, rows[0].PrimaryID)
	require.Equal(t, primary.ID, rows[1].PrimaryID)
	require.Equal(t, secondary.ID, rows[1].SecondaryID)
}

func TestXCRM10LateRelationFailureRestoresEveryOwner(t *testing.T) {
	database, ctx, primary, secondary := xcrmMergeFixture(t)
	fault := errors.New("商机改挂失败")
	require.NoError(t, database.Callback().Update().Before("gorm:update").Register("xcrm:opportunity", func(tx *gorm.DB) {
		if tx.Statement.Table == "opportunities" {
			tx.AddError(fault)
		}
	}))
	defer database.Callback().Update().Remove("xcrm:opportunity")
	_, err := NewCustomerDedupeService().Merge(ctx, CustomerDataScope{UserID: 9, AllAccounts: true}, primary.ID, secondary.ID, "", "", "")
	require.ErrorIs(t, err, fault)
	for _, row := range []any{&model.CustomerCompanyRelation{}, &model.Contact{}, &model.Supplier{}, &model.ServiceProvider{}, &model.CustomerTagAssignment{}, &model.FollowupRecord{}, &model.FollowUpReminder{}, &model.Clue{}, &model.Opportunity{}} {
		var count int64
		require.NoError(t, database.Model(row).Where("customer_id = ?", secondary.ID).Count(&count).Error)
		require.Positive(t, count, "关联应回到原客户 %T", row)
	}
	var unchanged model.Customer
	require.NoError(t, database.First(&unchanged, "id = ?", primary.ID).Error)
	require.Equal(t, "[]", unchanged.CRMOrigins)
	require.Empty(t, unchanged.Phone)
}

func TestXCRM11MergeSyncsSupplyChainProjectionsAndProfile(t *testing.T) {
	database, ctx, primary, secondary := xcrmMergeFixture(t,
		&model.SupplyChainItem{},
		&model.SupplyChainItemProjection{},
		&model.SupplyChainCustomerProfileProjection{},
		&model.SupplyChainProjectionEvent{},
	)
	items := []model.SupplyChainItem{
		{ID: "merge-sc-item-primary", TenantID: 1, CustomerID: primary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: primary.SourceAccountID, Status: model.SupplyChainStatusActive, CurrentRevision: 1},
		{ID: "merge-sc-item-secondary", TenantID: 1, CustomerID: secondary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: secondary.SourceAccountID, Status: model.SupplyChainStatusActive, CurrentRevision: 1},
	}
	for index := range items {
		require.NoError(t, database.WithContext(ctx).Create(&items[index]).Error)
	}
	projections := []model.SupplyChainItemProjection{
		{TenantID: 1, ItemID: items[0].ID, Revision: 1, CustomerID: primary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: items[0].SourceAccountID, Status: model.SupplyChainStatusActive, KeywordText: "primary"},
		{TenantID: 1, ItemID: items[1].ID, Revision: 1, CustomerID: secondary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: items[1].SourceAccountID, Status: model.SupplyChainStatusActive, KeywordText: "secondary"},
	}
	require.NoError(t, database.WithContext(ctx).Create(&projections).Error)
	require.NoError(t, database.WithContext(ctx).Create(&model.SupplyChainCustomerProfileProjection{
		TenantID: 1, CustomerID: secondary.ID, ItemCount: 1, BuyerCount: 1, ActiveCount: 1, SummaryJSON: "{}",
	}).Error)
	svc := NewCustomerDedupeService()
	merged, err := svc.Merge(ctx, CustomerDataScope{UserID: 9, AllAccounts: true}, primary.ID, secondary.ID, "合并操作员", "同一人", "manual")
	require.NoError(t, err)
	require.Equal(t, primary.ID, merged.ID)
	var storedItems []model.SupplyChainItem
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ? AND id IN ?", 1, []string{items[0].ID, items[1].ID}).Order("id ASC").Find(&storedItems).Error)
	require.Len(t, storedItems, 2)
	customerByItem := map[string]string{}
	for _, item := range storedItems {
		customerByItem[item.ID] = item.CustomerID
	}
	require.Equal(t, primary.ID, customerByItem[items[0].ID])
	require.Equal(t, secondary.ID, customerByItem[items[1].ID])
	var storedProjections []model.SupplyChainItemProjection
	require.NoError(t, database.WithContext(ctx).Where("tenant_id = ?", 1).Order("item_id ASC").Find(&storedProjections).Error)
	require.Len(t, storedProjections, 2)
	for _, projection := range storedProjections {
		require.Equal(t, primary.ID, projection.CustomerID)
	}
	var secondaryProfiles int64
	require.NoError(t, database.WithContext(ctx).Model(&model.SupplyChainCustomerProfileProjection{}).
		Where("tenant_id = ? AND customer_id = ?", 1, secondary.ID).Count(&secondaryProfiles).Error)
	require.Equal(t, int64(0), secondaryProfiles)
	var pendingEvent model.SupplyChainProjectionEvent
	require.NoError(t, database.WithContext(ctx).
		Where("tenant_id = ? AND kind = ? AND aggregate_id = ? AND status = ?", 1, "customer_profile", primary.ID, "pending").
		First(&pendingEvent).Error)
	require.Greater(t, pendingEvent.AggregateRevision, uint(0))
	projectionRepository := repository.NewSupplyChainProjectionRepositoryWithDB(database)
	report, err := projectionRepository.ProcessPendingSupplyChainProjectionEvents(ctx, 1, time.Now().UTC(), 10)
	require.NoError(t, err)
	require.Equal(t, 1, report.Processed)
	require.Equal(t, 1, report.Succeeded)
	var primaryProfile model.SupplyChainCustomerProfileProjection
	require.NoError(t, database.WithContext(ctx).
		Where("tenant_id = ? AND customer_id = ?", 1, primary.ID).First(&primaryProfile).Error)
	require.Equal(t, uint(2), primaryProfile.ItemCount)
	require.Equal(t, uint(2), primaryProfile.BuyerCount)
	require.Equal(t, uint(2), primaryProfile.ActiveCount)
}

func TestXCRM11DeleteInvalidatesSupplyChainProjections(t *testing.T) {
	database, ctx, primary, _ := xcrmMergeFixture(t,
		&model.SupplyChainItem{},
		&model.SupplyChainItemProjection{},
		&model.SupplyChainCustomerProfileProjection{},
		&model.SupplyChainProjectionEvent{},
	)
	item := model.SupplyChainItem{ID: "delete-sc-item", TenantID: 1, CustomerID: primary.ID, Role: model.SupplyChainRoleBuyer, SourceAccountID: primary.SourceAccountID, Status: model.SupplyChainStatusActive, CurrentRevision: 1}
	require.NoError(t, database.WithContext(ctx).Create(&item).Error)
	require.NoError(t, database.WithContext(ctx).Create(&model.SupplyChainItemProjection{
		TenantID: 1, ItemID: item.ID, Revision: 1, CustomerID: primary.ID, Role: model.SupplyChainRoleBuyer,
		SourceAccountID: item.SourceAccountID, Status: model.SupplyChainStatusActive, KeywordText: "delete",
	}).Error)
	require.NoError(t, database.WithContext(ctx).Create(&model.SupplyChainCustomerProfileProjection{
		TenantID: 1, CustomerID: primary.ID, ItemCount: 1, BuyerCount: 1, ActiveCount: 1, SummaryJSON: "{}",
	}).Error)
	crmService := &CRMCustomerService{
		permission: NewCustomerPermissionService(),
		customers:  repository.NewCustomerRepository(),
	}
	require.NoError(t, crmService.Delete(ctx, CustomerDataScope{UserID: 9, AllAccounts: true}, primary.ID))
	var projectionCount, profileCount int64
	require.NoError(t, database.WithContext(ctx).Model(&model.SupplyChainItemProjection{}).
		Where("tenant_id = ? AND item_id = ?", 1, item.ID).Count(&projectionCount).Error)
	require.Equal(t, int64(0), projectionCount)
	require.NoError(t, database.WithContext(ctx).Model(&model.SupplyChainCustomerProfileProjection{}).
		Where("tenant_id = ? AND customer_id = ?", 1, primary.ID).Count(&profileCount).Error)
	require.Equal(t, int64(0), profileCount)
}

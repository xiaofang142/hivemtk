package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestXCRM08CustomerTagSourcesSurviveRefresh(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.CustomerSession{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	customers := repository.NewCustomerRepository()
	assignments := repository.NewCustomerTagAssignmentRepository()
	customer := &model.Customer{TenantID: 18, SourceAccountID: "41", Tags: `[]`}
	require.NoError(t, customers.Create(ctx, customer))
	manual := NewUserTagService()
	_, err := manual.AddUserTag(ctx, customer.ID, "海外仓")
	require.NoError(t, err)
	profile := &CustomerProfileService{custRepo: customers, assignmentRepo: assignments}
	require.NoError(t, profile.persistTags(ctx, customer, []customerProfileTag{{Tag: "海外仓", Category: "behavioral", Confidence: 0.7}}))
	for range 2 {
		require.NoError(t, assignments.Upsert(ctx, &model.CustomerTagAssignment{
			CustomerID: customer.ID, TenantID: customer.TenantID, Tag: "海外仓", Category: "import", Source: "import", Confidence: 1,
		}))
	}
	merged, profileTags, manualTags, err := NewCustomer360Service(nil).CustomerTagSourcesByKey(ctx, customer.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"海外仓"}, merged)
	require.Equal(t, merged, manualTags)
	require.Equal(t, merged, profileTags)
	_, err = manual.RemoveUserTag(ctx, customer.ID, "海外仓")
	require.NoError(t, err)
	_, profileTags, manualTags, err = NewCustomer360Service(nil).CustomerTagSourcesByKey(ctx, customer.ID)
	require.NoError(t, err)
	require.Empty(t, manualTags)
	require.Equal(t, merged, profileTags)
	ids, total, err := assignments.ListCustomerIDsByTag(ctx, "海外仓", 10)
	require.NoError(t, err)
	require.Equal(t, int64(1), total)
	require.Equal(t, []string{customer.ID}, ids)
}

func TestXCRM08ImportedTagsAreIndependentOfProfile(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.CustomerSession{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	customer := &model.Customer{TenantID: 18, SourceAccountID: "41", Tags: `[]`}
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, customer))
	require.NoError(t, repository.NewCustomerTagAssignmentRepository().Upsert(ctx, &model.CustomerTagAssignment{
		CustomerID: customer.ID, TenantID: customer.TenantID, Tag: "进口", Category: "import", Source: "import", Confidence: 1,
	}))
	merged, profileTags, manualTags, err := NewCustomer360Service(nil).CustomerTagSourcesByKey(ctx, customer.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"进口"}, merged)
	require.Empty(t, profileTags, "导入标签不能冒充画像建议")
	require.Empty(t, manualTags)
}

func TestXCRM08NormalizeLegacyCustomerTags(t *testing.T) {
	require.Equal(t, []string{"海外仓", "VIP"}, parseCustomerTags(" 海外仓，VIP,  , 海外仓 ,vip"))
	require.Equal(t, []string{"仓,配", "A"}, parseCustomerTags(`["仓,配"," A ","a",""]`))
	require.Empty(t, parseCustomerTags(`null`))
}

func TestXCRM08RejectMissingTenant(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	_, _, _, err := NewCustomer360Service(nil).CustomerTagSourcesByKey(context.Background(), strings.TrimSpace(" 客户 "))
	if !errors.Is(err, errCustomer360TenantRequired) {
		t.Fatalf("缺租户时应拒绝读取标签，实际错误为 %v", err)
	}
}

func TestXCRM08RevokeSourcesAndFilterUntilLastRemoval(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	customers := repository.NewCustomerRepository()
	assignments := repository.NewCustomerTagAssignmentRepository()
	customer := &model.Customer{TenantID: 18, SourceAccountID: "41", Tags: `[]`, UnifiedID: "visitor:41:crm"}
	require.NoError(t, customers.Create(ctx, customer))
	view := NewCustomer360Service(nil)
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"41"}, WriteAccountIDs: []string{"41"}}
	_, err := view.ChangeCustomerTags(ctx, scope, customer.UnifiedID, "add", "manual", []string{" VIP "})
	require.NoError(t, err)
	profile := &CustomerProfileService{custRepo: customers, assignmentRepo: assignments}
	for _, confidence := range []float64{0.83, 0.25} {
		require.NoError(t, profile.persistTags(ctx, customer, []customerProfileTag{{Tag: "vip", Confidence: confidence}}))
	}
	require.NoError(t, assignments.Upsert(ctx, &model.CustomerTagAssignment{CustomerID: customer.ID, Tag: "Vip", Source: "import", Confidence: 1}))
	rows, err := assignments.ListByCustomerID(ctx, customer.ID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Sources, 3)
	require.Equal(t, 0.83, rows[0].Sources[customerProfileSource].Confidence)
	assertMatches := func(want int64) {
		t.Helper()
		ids, total, err := assignments.ListCustomerIDsByTag(ctx, "vip", 10)
		require.NoError(t, err)
		require.Equal(t, want, total)
		require.Len(t, ids, int(want))
		matches, total, err := repository.NewCRMCustomerRepository().ListScoped(ctx, repository.CustomerScopeFilter{Tag: "VIP", RestrictedAccounts: true, SourceAccountIDs: []string{"41"}})
		require.NoError(t, err)
		require.Equal(t, want, total)
		require.Len(t, matches, int(want))
	}
	assertMatches(1)
	result, err := view.ChangeCustomerTags(ctx, scope, customer.ID, "remove", "profile", []string{"vip"})
	require.NoError(t, err)
	require.Empty(t, result.ProfileTags)
	require.Equal(t, []string{"VIP"}, result.ManualTags)
	require.Equal(t, result.ManualTags, result.ImportTags)
	assertMatches(1)
	result, err = view.ChangeCustomerTags(ctx, scope, customer.ID, "replace", "", []string{})
	require.NoError(t, err)
	require.Empty(t, result.ManualTags)
	require.Equal(t, []string{"VIP"}, result.Tags)
	assertMatches(1)
	_, err = view.ChangeCustomerTags(ctx, scope, customer.ID, "remove", "import", []string{"VIP"})
	require.NoError(t, err)
	result, err = view.CustomerTagsScoped(ctx, scope, customer.ID)
	require.NoError(t, err)
	require.Empty(t, result.Tags)
	assertMatches(0)
}

func TestXCRM08ScopeAndRedactedChangeAudit(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.OperationLog{})
	ctx := WithOperator(tenant.OnlyTenant(t.Context(), 18), Operator{UserID: 7, Username: "logged-in"})
	customer := &model.Customer{TenantID: 18, SourceAccountID: "41", Tags: `[]`}
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, customer))
	view := NewCustomer360Service(nil)
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"41"}, AccountRules: []CustomerAccountRule{{AccountID: "41", Role: "viewer"}}}
	_, err := view.ChangeCustomerTags(ctx, scope, customer.ID, "add", "", []string{"不应写入"})
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	scope.AccountRules[0].Role = "editor"
	result, err := view.ChangeCustomerTags(ctx, scope, customer.ID, "add", "", []string{"隐私标签"})
	require.NoError(t, err)
	require.Equal(t, []string{"隐私标签"}, result.Tags)
	scope.AccountIDs = []string{"99"}
	_, err = view.CustomerTagsScoped(ctx, scope, customer.ID)
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	_, err = view.ChangeCustomerTags(ctx, scope, customer.ID, "remove", "", []string{"隐私标签"})
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	var entries []model.OperationLog
	require.NoError(t, database.WithContext(ctx).Where("resource_id = ? AND action = ?", customer.ID, "customer_tags").Order("id").Find(&entries).Error)
	require.Len(t, entries, 3)
	for _, entry := range entries {
		require.Equal(t, uint(7), entry.UserID)
		require.Equal(t, "logged-in", entry.Username)
		require.NotContains(t, entry.Detail, "隐私标签")
		require.NotContains(t, entry.Detail, "不应写入")
		require.Contains(t, entry.Detail, "source=manual")
	}
	require.Contains(t, entries[0].Detail, `"success":false`)
	require.Contains(t, entries[1].Detail, `"success":true`)
	require.Contains(t, entries[2].Detail, `"success":false`)
}

func TestXCRM08LegacyTagsAndAssignmentsShareTransaction(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	customers := repository.NewCustomerRepository()
	customer := &model.Customer{TenantID: 18, Tags: `旧标签, 已导入`}
	require.NoError(t, customers.Create(ctx, customer))
	legacy := repository.NewUserTagRepository()
	require.NoError(t, legacy.AddTag(ctx, customer.ID, "人工"))
	assignments := repository.NewCustomerTagAssignmentRepository()
	require.NoError(t, assignments.Create(ctx, &model.CustomerTagAssignment{CustomerID: customer.ID, Tag: "已导入", Source: "import"}))
	rollback := errors.New("模拟保存客户失败")
	err := customers.WithTransaction(ctx, func(tx context.Context) error {
		if err := SyncCRMManualTags(tx, customer, `["替换"]`); err != nil {
			return err
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	manual, err := NewUserTagService().GetUserTags(ctx, customer.ID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"旧标签", "人工"}, manual)
	require.NoError(t, SyncCRMManualTags(ctx, customer, `["人工","仓,配"]`))
	manual, err = NewUserTagService().GetUserTags(ctx, customer.ID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"人工", "仓,配"}, manual)
	stored, err := customers.GetByID(ctx, customer.ID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"人工", "仓,配", "已导入"}, model.GetCustomerTags(stored))
	other := tenant.OnlyTenant(t.Context(), 19)
	require.Error(t, SyncCRMManualTags(other, customer, "[]"))
	_, total, err := assignments.ListCustomerIDsByTag(other, "人工", 10)
	require.NoError(t, err)
	require.Zero(t, total)
}

func TestXCRM08CompanyResourcesHaveSeparateTags(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Company{}, &model.Contact{}, &model.Supplier{}, &model.ServiceProvider{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	company := &model.Company{TenantID: 18, Name: "贸易公司", Tags: `["公司标签"]`}
	require.NoError(t, database.WithContext(ctx).Create(company).Error)
	customer := &model.Customer{TenantID: 18, CompanyID: &company.ID, Tags: `[]`}
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, customer))
	resources := NewCRMCustomerService()
	scope := CustomerDataScope{UserID: 7, AllAccounts: true}
	in := CRMEntitySave{Name: "同一家公司", CustomerID: customer.ID}
	_, err := resources.CreateSupplier(ctx, scope, in)
	require.NoError(t, err)
	_, err = resources.CreateContact(ctx, scope, in)
	require.NoError(t, err)
	in.Tags = ` ["仓,配", "VIP", "vip"] `
	provider, err := resources.CreateServiceProvider(ctx, scope, in)
	require.NoError(t, err)
	require.Equal(t, `["仓,配","VIP"]`, provider.Tags)
	for _, kind := range []int{CRMEntityContact, CRMEntitySupplier, CRMEntityServiceProvider} {
		_, total, err := resources.ListEntitiesFiltered(ctx, scope, kind, customer.ID, 1, 10, "", "仓,配", "")
		require.NoError(t, err)
		if kind == CRMEntityServiceProvider {
			require.Equal(t, int64(1), total)
		} else {
			require.Zero(t, total)
		}
	}
	var stored model.Company
	require.NoError(t, database.WithContext(ctx).First(&stored, company.ID).Error)
	require.Equal(t, `["公司标签"]`, stored.Tags)
}

func TestXCRM08MergedCustomerUsesVisibleTagsOnly(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	primary := &model.Customer{ID: "primary", TenantID: 18, SourceAccountID: "41", Tags: `["主档"]`}
	secondary := &model.Customer{ID: "secondary", TenantID: 18, SourceAccountID: "42", Tags: `["可见"]`}
	require.NoError(t, repository.SaveCRMOrigins(ctx, primary, secondary))
	primary.Tags = `["主档","可见"]`
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, primary))
	assignments := repository.NewCustomerTagAssignmentRepository()
	require.NoError(t, assignments.Create(ctx, &model.CustomerTagAssignment{CustomerID: primary.ID, Tag: "主档", Source: customerProfileSource}))
	scope := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"42"}, WriteAccountIDs: []string{"42"}}
	view := NewCustomer360Service(nil)
	result, err := view.CustomerTagsScoped(ctx, scope, primary.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"可见"}, result.Tags)
	require.Empty(t, result.ProfileTags)
	_, err = view.ChangeCustomerTags(ctx, scope, primary.ID, "replace", "", []string{})
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
}

func TestXCRM08LegacyUserTagReplacementRollsBack(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.UserTag{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	manual := NewUserTagService()
	_, err := manual.AddUserTag(ctx, "old-session", "VIP")
	require.NoError(t, err)
	rollback := errors.New("撤销旧会话标签替换")
	err = repository.NewCustomerRepository().WithTransaction(ctx, func(tx context.Context) error {
		if _, err := manual.ReplaceUserTags(tx, "old-session", []string{"客户"}); err != nil {
			return err
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	remaining, err := manual.GetUserTags(ctx, "old-session")
	require.NoError(t, err)
	require.Equal(t, []string{"VIP"}, remaining)
	remaining, err = manual.RemoveUserTag(ctx, "old-session", "vip")
	require.NoError(t, err)
	require.Empty(t, remaining)
}

func TestXCRM08RuleRemovalPreservesManualSource(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{}, &model.CustomerTagAssignment{}, &model.UserTag{}, &model.CustomerTag{}, &model.CustomerEvent{})
	ctx := tenant.OnlyTenant(t.Context(), 18)
	customer := &model.Customer{TenantID: 18}
	require.NoError(t, repository.NewCustomerRepository().Create(ctx, customer))
	require.NoError(t, NewCustomerService().AddTags(ctx, customer.ID, []string{"VIP"}))
	assignments := repository.NewCustomerTagAssignmentRepository()
	require.NoError(t, assignments.Upsert(ctx, &model.CustomerTagAssignment{CustomerID: customer.ID, Tag: "vip", Source: "auto"}))
	worker := NewAutoTagger()
	require.NoError(t, worker.CreateAutoTag(ctx, "vip", "behavioral", map[string]any{
		"type": "simple", "field": "rfm_score", "operator": "gte", "value": 9000,
		"remove_condition": map[string]any{"type": "event_absent", "event": "purchase", "days": 30},
	}))
	require.NoError(t, worker.EvaluateAndTag(ctx, customer.ID))
	stored, err := assignments.GetByCustomerAndTag(ctx, customer.ID, "vip")
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Len(t, stored.Sources, 1)
	require.Contains(t, stored.Sources, "manual")
	require.NoError(t, NewCustomerService().RemoveTags(ctx, customer.ID, []string{"vip"}))
	_, count, err := assignments.ListCustomerIDsByTag(ctx, "VIP", 10)
	require.NoError(t, err)
	require.Zero(t, count)
}

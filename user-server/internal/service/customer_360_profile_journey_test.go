package service

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type customer360JourneyCustomers struct {
	repository.CustomerRepository
	rows map[string]*model.Customer
}

func (r *customer360JourneyCustomers) GetByID(_ context.Context, id string) (*model.Customer, error) {
	return r.rows[id], nil
}

func (r *customer360JourneyCustomers) GetByUnifiedID(_ context.Context, id string) (*model.Customer, error) {
	for _, customer := range r.rows {
		if customer.UnifiedID == id {
			return customer, nil
		}
	}
	return nil, nil
}

type customer360JourneySessions struct {
	customer360SessionReader
	oneIDReads    int
	oneIDSessions map[string][]*model.CustomerSession
	batchOneIDs   []string
}

func (r *customer360JourneySessions) GetByUserID(context.Context, string) ([]*model.CustomerSession, error) {
	return nil, nil
}

func (r *customer360JourneySessions) GetByOneID(_ context.Context, oneID string) ([]*model.CustomerSession, error) {
	r.oneIDReads++
	return r.oneIDSessions[oneID], nil
}

func (r *customer360JourneySessions) ListCustomerPage(context.Context, int, int, string, *uint) ([]*model.CustomerSession, int64, error) {
	return nil, 0, nil
}

func (r *customer360JourneySessions) ListByOneIDsBatch(_ context.Context, oneIDs []string) (map[string][]*model.CustomerSession, error) {
	r.batchOneIDs = append([]string{}, oneIDs...)
	return r.oneIDSessions, nil
}

type customer360JourneyCRMCustomers struct {
	repository.CRMCustomerRepository
	list func(context.Context, repository.CustomerScopeFilter) ([]*model.Customer, int64, error)
}

func (r *customer360JourneyCRMCustomers) ListScoped(ctx context.Context, filter repository.CustomerScopeFilter) ([]*model.Customer, int64, error) {
	return r.list(ctx, filter)
}

type customer360JourneyPermissions struct {
	*CustomerPermissionService
	scope CustomerDataScope
	err   error
}

func (p *customer360JourneyPermissions) Resolve(_ context.Context, userID uint) (CustomerDataScope, error) {
	if userID != p.scope.UserID {
		return CustomerDataScope{RestrictedAccounts: true}, ErrCRMCustomerForbidden
	}
	return p.scope, p.err
}

type customer360JourneyTags struct {
	repository.CustomerTagAssignmentRepository
	reads int
}

func (r *customer360JourneyTags) ListByCustomerID(_ context.Context, customerID string) ([]*model.CustomerTagAssignment, error) {
	r.reads++
	return []*model.CustomerTagAssignment{
		{CustomerID: customerID, Tag: "关注全女健身房", Confidence: 0.9},
		{CustomerID: customerID, Tag: "分享日常行程", Confidence: 0.8},
	}, nil
}

type customer360JourneyEvents struct {
	repository.CustomerEventRepository
}

func (r *customer360JourneyEvents) GetByCustomerID(context.Context, string, int) ([]*model.CustomerEvent, error) {
	return []*model.CustomerEvent{}, nil
}

func customer360JourneyFixture() (*Customer360Service, *model.Customer, *customer360JourneyPermissions) {
	customer := &model.Customer{
		ID: "97bf216e-f7a9-4680-8fda-50396e54e843", TenantID: 18,
		UnifiedID: "douyin:profile-customer", Name: "wuli金宝", SourceChannel: "douyin",
		SourceAccountID: "62001", Industry: "健身", Tags: `["关注全女健身房","分享日常行程"]`,
	}
	permission := &customer360JourneyPermissions{
		CustomerPermissionService: &CustomerPermissionService{},
		scope: CustomerDataScope{
			UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"62001", "62002"},
			AccountRules: []CustomerAccountRule{
				{AccountID: "62001", Industries: []string{"健身"}, Role: "viewer"},
				{AccountID: "62002", Industries: []string{"教育"}, Role: "viewer"},
			},
		},
	}
	service := &Customer360Service{
		customerRepo: &customer360JourneyCustomers{rows: map[string]*model.Customer{customer.ID: customer}},
		sessionRepo:  &customer360JourneySessions{},
		tagRepo:      &customer360JourneyTags{},
		eventRepo:    &customer360JourneyEvents{},
		permission:   permission,
	}
	return service, customer, permission
}

func TestCustomer360ProfileJourney_CustomerUUIDLoadsWithoutSessions(t *testing.T) {
	service, customer, _ := customer360JourneyFixture()
	dto, err := service.GetCustomer360(tenant.WithTenantID(context.Background(), 18), customer.ID, SessionScope{Role: "staff", UserID: 7})
	if err != nil {
		t.Fatalf("画像已完成的客户应能按 UUID 读取，实际错误：%v", err)
	}
	if dto.BasicInfo.UserID != customer.ID || dto.BasicInfo.UserName != customer.Name {
		t.Fatalf("应保留客户档案主键与姓名，实际：%+v", dto.BasicInfo)
	}
	if !reflect.DeepEqual(dto.UserProfile.Tags, []string{"关注全女健身房", "分享日常行程"}) {
		t.Fatalf("应返回已落库画像标签，实际：%+v", dto.UserProfile)
	}
}

func TestCustomer360ProfileJourney_NoSessionsKeepsPersistedTags(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	dto, err := service.GetCustomer360ByCustomerIDScoped(tenant.WithTenantID(context.Background(), 18), permission.scope, customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dto.UserProfile.Tags, []string{"关注全女健身房", "分享日常行程"}) {
		t.Fatalf("无会话客户仍应读取已落库画像，实际：%+v", dto.UserProfile)
	}
}

func TestCustomer360ProfileJourney_ForbiddenUUIDDoesNotReadAssociations(t *testing.T) {
	service, customer, _ := customer360JourneyFixture()
	customer.Industry = "教育"
	_, err := service.GetCustomer360(tenant.WithTenantID(context.Background(), 18), customer.ID, SessionScope{Role: "staff", UserID: 7})
	if !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("账号与行业交叉组合应被拒绝，实际错误：%v", err)
	}
	if service.sessionRepo.(*customer360JourneySessions).oneIDReads != 0 || service.tagRepo.(*customer360JourneyTags).reads != 0 {
		t.Fatal("越权客户不应加载关联会话或画像标签")
	}
}

func TestCustomer360ProfileJourney_VisibleUUIDPassesTagAndEventGuard(t *testing.T) {
	service, customer, _ := customer360JourneyFixture()
	ctx := tenant.WithTenantID(context.Background(), 18)
	if err := service.EnsureCustomerVisibleByKey(ctx, customer.ID, SessionScope{Role: "staff", UserID: 7}); err != nil {
		t.Fatalf("CRM 授权客户即使无会话也应通过标签权限检查，实际：%v", err)
	}
	events, err := service.GetCustomerEvents(ctx, customer.ID, 50)
	if err != nil || len(events) != 0 {
		t.Fatalf("已存在客户无事件时应返回空集合，实际：%v / %v", events, err)
	}
}

func TestCustomer360ProfileJourney_SearchListsCustomerRecordsWithCRMFilter(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	var called bool
	permission.customers = &customer360JourneyCRMCustomers{list: func(ctx context.Context, filter repository.CustomerScopeFilter) ([]*model.Customer, int64, error) {
		called = true
		if tenant.WriteTenantID(ctx) != 18 || filter.Keyword != "wuli金宝" || filter.Page != 1 || filter.PageSize != 20 {
			t.Fatalf("列表应保留租户、搜索词与分页，实际：%+v", filter)
		}
		if !filter.RestrictedAccounts || !reflect.DeepEqual(filter.AccountRules, []repository.CustomerAccountScopeRule{
			{SourceAccountIDs: []string{"62001"}, Industries: []string{"健身"}},
			{SourceAccountIDs: []string{"62002"}, Industries: []string{"教育"}},
		}) {
			t.Fatalf("列表应保留 CRM 账号与行业配对，实际：%+v", filter)
		}
		return []*model.Customer{customer}, 1, nil
	}}
	rows, total, err := service.GetCustomerListScoped(tenant.WithTenantID(context.Background(), 18), 1, 20, map[string]string{"keyword": "  wuli金宝  "}, 7)
	if err != nil || !called || total != 1 || rows[customer.ID] == nil {
		t.Fatalf("只有画像无会话的客户应可搜索，实际 rows=%v total=%d err=%v queriedCustomers=%v", rows, total, err, called)
	}
	if rows[customer.ID].BasicInfo.UserName != customer.Name {
		t.Fatalf("搜索结果应使用客户档案姓名，实际：%+v", rows[customer.ID].BasicInfo)
	}
}

func TestCustomer360ProfileJourney_PostFilterCountsCustomerRecords(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	permission.customers = &customer360JourneyCRMCustomers{list: func(_ context.Context, filter repository.CustomerScopeFilter) ([]*model.Customer, int64, error) {
		if filter.Page != 1 || filter.PageSize != 100 {
			t.Fatalf("聚合筛选应分批扫描候选客户，实际：%+v", filter)
		}
		other := *customer
		other.ID = "other-customer"
		other.SourceChannel = "wechat"
		return []*model.Customer{customer, &other}, 2, nil
	}}
	rows, total, err := service.GetCustomerListScoped(tenant.WithTenantID(context.Background(), 18), 1, 1, map[string]string{"source_channel": "douyin"}, 7)
	if err != nil || total != 1 || len(rows) != 1 || rows[customer.ID] == nil {
		t.Fatalf("筛选总数应包含无会话客户，实际 rows=%v total=%d err=%v", rows, total, err)
	}
}

func TestCustomer360ProfileJourney_PermissionFailureDoesNotFallBack(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	permission.err = errors.New("permission unavailable")
	ctx := tenant.WithTenantID(context.Background(), 18)
	if _, _, err := service.GetCustomerListScoped(ctx, 1, 20, nil, 7); !errors.Is(err, permission.err) {
		t.Fatalf("列表权限解析失败应拒绝读取，实际：%v", err)
	}
	if _, err := service.GetCustomer360(ctx, customer.ID, SessionScope{Role: "admin", UserID: 7}); !errors.Is(err, permission.err) {
		t.Fatalf("角色标记为 admin 时也不能绕过 UUID 的权限解析失败，实际：%v", err)
	}
}

func TestCustomer360ProfileJourney_RecordTagsRemainWhenAssignmentsAreEmpty(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	service.tagRepo = nil
	dto, err := service.GetCustomer360ByCustomerIDScoped(tenant.WithTenantID(context.Background(), 18), permission.scope, customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dto.UserProfile.Tags, []string{"关注全女健身房", "分享日常行程"}) {
		t.Fatalf("画像分配表为空时应保留客户档案标签，实际：%+v", dto.UserProfile)
	}
}

func TestCustomer360ProfileJourney_ListKeepsRecordIdentityWithSessions(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	permission.customers = &customer360JourneyCRMCustomers{list: func(context.Context, repository.CustomerScopeFilter) ([]*model.Customer, int64, error) {
		return []*model.Customer{customer}, 1, nil
	}}
	sessions := service.sessionRepo.(*customer360JourneySessions)
	sessions.oneIDSessions = map[string][]*model.CustomerSession{
		customer.UnifiedID: {{UserID: "platform-user", UserName: "会话昵称", MessageCount: 8, GroupCode: "douyin"}},
	}
	rows, total, err := service.GetCustomerListScoped(tenant.WithTenantID(context.Background(), 18), 1, 20, nil, 7)
	if err != nil || total != 1 || rows[customer.ID] == nil {
		t.Fatalf("有关联会话时也应按客户档案主键返回，实际：%v / %d / %v", rows, total, err)
	}
	if rows[customer.ID].BasicInfo.UserName != customer.Name || rows[customer.ID].SessionStats.TotalMessages != 8 {
		t.Fatalf("应保留档案姓名并聚合会话消息数，实际：%+v", rows[customer.ID])
	}
	if !reflect.DeepEqual(sessions.batchOneIDs, []string{customer.UnifiedID}) {
		t.Fatalf("应按完整 OneID 批量取会话，实际：%v", sessions.batchOneIDs)
	}
}

func TestCustomer360ProfileJourney_InvalidTenantCannotRead(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	for _, ctx := range []context.Context{nil, context.Background(), tenant.WithSystemScope(tenant.WithTenantID(context.Background(), 18))} {
		service, customer, _ := customer360JourneyFixture()
		if _, _, err := service.GetCustomerListScoped(ctx, 1, 20, nil, 7); !errors.Is(err, errCustomer360TenantRequired) {
			t.Fatalf("缺少有效租户的列表查询应被拒绝，实际：%v", err)
		}
		if _, err := service.GetCustomer360(ctx, customer.ID, SessionScope{Role: "admin", UserID: 7}); !errors.Is(err, errCustomer360TenantRequired) {
			t.Fatalf("缺少有效租户的 UUID 查询应被拒绝，实际：%v", err)
		}
	}
}

func TestCustomer360ProfileJourney_AdminListStillUsesCustomerRecords(t *testing.T) {
	service, customer, permission := customer360JourneyFixture()
	permission.scope = CustomerDataScope{UserID: 7, AllAccounts: true}
	permission.customers = &customer360JourneyCRMCustomers{list: func(_ context.Context, filter repository.CustomerScopeFilter) ([]*model.Customer, int64, error) {
		if filter.RestrictedAccounts || len(filter.AccountRules) != 0 {
			t.Fatalf("管理员应保持全量客户范围，实际：%+v", filter)
		}
		return []*model.Customer{customer}, 1, nil
	}}
	rows, total, err := service.GetCustomerListScoped(tenant.WithTenantID(context.Background(), 18), 1, 20, nil, 7)
	if err != nil || total != 1 || rows[customer.ID] == nil {
		t.Fatalf("管理员应能列出无会话画像客户，实际：%v / %d / %v", rows, total, err)
	}
}

func TestCustomer360ProfileJourney_ZeroAuthorizationReturnsEmpty(t *testing.T) {
	service, _, permission := customer360JourneyFixture()
	permission.scope = CustomerDataScope{UserID: 7, RestrictedAccounts: true}
	rows, total, err := service.GetCustomerListScoped(tenant.WithTenantID(context.Background(), 18), 1, 20, nil, 7)
	if err != nil || total != 0 || len(rows) != 0 {
		t.Fatalf("无账号授权时应返回空客户列表，实际：%v / %d / %v", rows, total, err)
	}
}

func TestCustomer360ProfileJourney_UnknownCustomerStillReturnsNotFound(t *testing.T) {
	service, _, _ := customer360JourneyFixture()
	_, err := service.GetCustomer360(tenant.WithTenantID(context.Background(), 18), "unknown-customer", SessionScope{Role: "staff", UserID: 7})
	if !errors.Is(err, ErrCustomerNotFound) {
		t.Fatalf("未知客户仍应返回不存在，实际：%v", err)
	}
}

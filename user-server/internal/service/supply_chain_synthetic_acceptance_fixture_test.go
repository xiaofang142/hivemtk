package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/migration/migrations"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"
)

const (
	scAcceptanceTenantOne uint = 6181
	scAcceptanceTenantTwo uint = 6182
	scAcceptanceAdminOwn       = "scaccept-admin-own-account"
)

var scAcceptanceAccountKeys = []string{"A", "B", "C", "D", "E", "F"}

type scAcceptanceItem struct {
	Item     model.SupplyChainItem
	Revision model.SupplyChainItemRevision
	Evidence []model.SupplyChainItemEvidence
}

type scAcceptanceSourceKey struct {
	AccountID string
	SessionID string
	MessageID string
	AuthorID  string
}

type scAcceptancePersonalScope struct {
	Accounts     map[string]bool
	Customers    map[string]bool
	Sources      map[scAcceptanceSourceKey]bool
	StaleSources map[scAcceptanceSourceKey]bool
}

type scAcceptanceQueryProofProvider struct {
	tenantID uint
	scopes   map[uint]scAcceptancePersonalScope
}

func (provider *scAcceptanceQueryProofProvider) LoadSupplyChainQueryProofs(_ context.Context, request repository.SupplyChainQueryProofRequest) (repository.SupplyChainQueryProofSet, error) {
	scope, known := provider.scopes[request.ViewerUserID]
	set := repository.SupplyChainQueryProofSet{
		Tenant: repository.SupplyChainQueryTenantProof{
			TenantID: request.TenantID,
			Current:  provider.tenantID == request.TenantID && known,
		},
	}
	if !known || request.TenantID != provider.tenantID {
		return set, nil
	}
	for _, accountID := range request.AccountIDs {
		set.Accounts = append(set.Accounts, repository.SupplyChainQueryAccountProof{
			TenantID: request.TenantID, ViewerUserID: request.ViewerUserID,
			AccountID: accountID, Current: true, Allowed: scope.Accounts[accountID],
		})
	}
	for _, customerID := range request.CustomerIDs {
		set.Customers = append(set.Customers, repository.SupplyChainQueryCustomerProof{
			TenantID: request.TenantID, ViewerUserID: request.ViewerUserID,
			CustomerID: customerID, Current: true, Allowed: scope.Customers[customerID],
		})
	}
	for _, source := range request.Sources {
		key := scAcceptanceSourceKey{
			AccountID: source.AccountID, SessionID: source.SessionID,
			MessageID: source.MessageID, AuthorID: source.AuthorID,
		}
		current := !scope.StaleSources[key]
		set.Sources = append(set.Sources, repository.SupplyChainQuerySourceProof{
			TenantID: request.TenantID, ViewerUserID: request.ViewerUserID,
			AccountID: source.AccountID, SessionID: source.SessionID,
			MessageID: source.MessageID, AuthorID: source.AuthorID,
			Current: current, Allowed: current && scope.Sources[key],
		})
	}
	return set, nil
}

type scAcceptanceQueryInputProvider struct {
	tenantID     uint
	dataProvider *repository.SupplyChainQueryDataProvider
}

func (provider *scAcceptanceQueryInputProvider) LoadSupplyChainQueryInput(ctx context.Context, tenantID uint, request service.SupplyChainQueryRequest) (service.SupplyChainQueryInput, error) {
	if tenantID != provider.tenantID {
		return service.SupplyChainQueryInput{}, service.ErrSupplyChainQueryScopeInvalid
	}
	data, err := provider.dataProvider.LoadSupplyChainQueryData(ctx, tenantID, repository.SupplyChainQueryDataRequest{
		ViewerUserID: request.UserID, AccountIDs: request.AccountIDs,
		IncludeHistorical: request.IncludeHistorical,
	})
	if err != nil {
		return service.SupplyChainQueryInput{}, err
	}
	input := service.SupplyChainQueryInput{
		Surface: service.SupplyChainQuerySurfaceSearch,
		Viewer: service.SupplyChainQueryViewerScope{
			TenantID: tenantID, UserID: request.UserID,
			AccountIDs:        append([]string(nil), request.AccountIDs...),
			IncludeHistorical: request.IncludeHistorical,
		},
		Task: service.SupplyChainQueryTaskState{
			TenantID: data.Task.TenantID, Status: data.Task.Status,
		},
		Pagination:        service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 50, SellerPage: 1, SellerPageSize: 50},
		IncludeHistorical: request.IncludeHistorical,
	}
	input.Proofs.Tenant = service.SupplyChainQueryTenantPermissionProof{
		TenantID: data.Proofs.Tenant.TenantID, Current: data.Proofs.Tenant.Current,
	}
	for _, item := range data.Items {
		converted := service.SupplyChainQueryItem{
			TenantID: tenantID, ItemID: item.ItemID, CustomerID: item.CustomerID,
			CustomerName: item.CustomerName, Role: item.Role, SourceAccountID: item.SourceAccountID,
			Title: item.Title, Specification: item.Specification, Price: item.Price,
			Historical: item.Historical,
		}
		for _, evidence := range item.Evidence {
			converted.Evidence = append(converted.Evidence, service.SupplyChainQueryEvidence{
				TenantID: tenantID, SourceAccountID: evidence.SourceAccountID,
				SessionID: evidence.SessionID, MessageID: evidence.MessageID,
				AuthorID: evidence.AuthorID, Excerpt: evidence.Excerpt,
			})
		}
		input.Items = append(input.Items, converted)
	}
	for _, pair := range data.Pairs {
		input.Pairs = append(input.Pairs, service.SupplyChainQueryPair{
			TenantID: data.TenantID, PairID: pair.PairID,
			BuyerItemID: pair.BuyerItemID, SellerItemID: pair.SellerItemID,
		})
	}
	for _, proof := range data.Proofs.Accounts {
		input.Proofs.Accounts = append(input.Proofs.Accounts, service.SupplyChainQueryAccountPermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID,
			AccountID: proof.AccountID, Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	for _, proof := range data.Proofs.Customers {
		input.Proofs.Customers = append(input.Proofs.Customers, service.SupplyChainQueryCustomerPermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID,
			CustomerID: proof.CustomerID, Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	for _, proof := range data.Proofs.Sources {
		input.Proofs.Sources = append(input.Proofs.Sources, service.SupplyChainQuerySourcePermissionProof{
			TenantID: proof.TenantID, ViewerUserID: proof.ViewerUserID,
			AccountID: proof.AccountID, SessionID: proof.SessionID,
			MessageID: proof.MessageID, AuthorID: proof.AuthorID,
			Current: proof.Current, Allowed: proof.Allowed,
		})
	}
	return input, nil
}

type scAcceptanceAssistantSourceAuthorizer struct {
	tenantID       uint
	allowedAccount map[uint]map[string]bool
	calls          int
}

func (authorizer *scAcceptanceAssistantSourceAuthorizer) AuthorizeSupplyChainAssistantSource(_ context.Context, request service.SupplyChainAssistantSourceAuthorization) (bool, error) {
	authorizer.calls++
	if request.TenantID != authorizer.tenantID || request.ViewerUserID == 0 ||
		request.SessionID == "" || request.MessageID == "" || request.AuthorID == "" {
		return false, nil
	}
	return authorizer.allowedAccount[request.ViewerUserID][request.AccountID], nil
}

type scAcceptancePersistedScopeReader interface {
	FindScope(context.Context, uint, string, uint) (*model.SupplyChainMatchScopeAuthorization, error)
	FindBindings(context.Context, uint, []string) ([]model.SupplyChainAccountBinding, error)
	FindAssignments(context.Context, uint, []string) ([]model.SupplyChainAccountGroupAssignment, error)
	FindNotificationGroup(context.Context, uint, string) (*model.SupplyChainAccountNotificationGroup, error)
	FindAgent(context.Context, uint, uint64) (*model.SupplyChainAgent, error)
}

type scAcceptanceMatchAccessAuthorizer struct {
	tenantID       uint
	scopeID        string
	scopeVersion   uint
	groupID        string
	groupVersion   uint
	deniedItems    map[string]bool
	deniedSources  map[string]bool
	itemRequests   []service.SupplyChainMatchItemAuthorizationRequest
	sourceRequests []service.SupplyChainMatchSourceAuthorizationRequest
}

func (authorizer *scAcceptanceMatchAccessAuthorizer) AuthorizeSupplyChainMatchItem(_ context.Context, request service.SupplyChainMatchItemAuthorizationRequest) (bool, error) {
	authorizer.itemRequests = append(authorizer.itemRequests, request)
	if request.TenantID != authorizer.tenantID || request.ScopeID != authorizer.scopeID ||
		request.ScopeVersion != authorizer.scopeVersion || request.GroupID != authorizer.groupID ||
		request.GroupVersion != authorizer.groupVersion {
		return false, nil
	}
	return !authorizer.deniedItems[request.ItemID], nil
}

func (authorizer *scAcceptanceMatchAccessAuthorizer) AuthorizeSupplyChainMatchSource(_ context.Context, request service.SupplyChainMatchSourceAuthorizationRequest) (bool, error) {
	authorizer.sourceRequests = append(authorizer.sourceRequests, request)
	if request.TenantID != authorizer.tenantID || request.ScopeID != authorizer.scopeID ||
		request.ScopeVersion != authorizer.scopeVersion || request.GroupID != authorizer.groupID ||
		request.GroupVersion != authorizer.groupVersion {
		return false, nil
	}
	if authorizer.deniedItems[request.ItemID] {
		return false, nil
	}
	return !authorizer.deniedSources[request.EvidenceID], nil
}

type scAcceptanceCandidateParticipation struct {
	calls []service.SupplyChainCandidateParticipationRequest
}

func (participation *scAcceptanceCandidateParticipation) CanParticipate(_ context.Context, request service.SupplyChainCandidateParticipationRequest) (bool, error) {
	participation.calls = append(participation.calls, request)
	return true, nil
}

type scAcceptanceEmployeeEvidenceAuthorizer struct {
	allowed map[string]bool
	calls   int
}

func (authorizer *scAcceptanceEmployeeEvidenceAuthorizer) AuthorizeSupplyChainEmployeeEvidence(_ context.Context, _ uint, _ uint, evidenceID string) (bool, error) {
	authorizer.calls++
	return authorizer.allowed[evidenceID], nil
}

func (authorizer *scAcceptanceEmployeeEvidenceAuthorizer) AuthorizeSupplyChainEmployeeAction(_ context.Context, _ service.SupplyChainEmployeeActionAuthorizationRequest) (bool, error) {
	return true, nil
}

type scAcceptanceDraftSourceAuthorizer struct {
	database *gorm.DB
	calls    int
}

func (authorizer *scAcceptanceDraftSourceAuthorizer) ReauthorizeSupplyChainSource(ctx context.Context, tenantID uint, accountID string, systemMessageID uint64) (*model.MessageHub, error) {
	authorizer.calls++
	var hub model.MessageHub
	if err := authorizer.database.WithContext(ctx).
		Where("tenant_id = ? AND id = ? AND account_id = ? AND direction = ?", tenantID, systemMessageID, accountID, "inbound").
		First(&hub).Error; err != nil {
		return nil, err
	}
	return &hub, nil
}

type scAcceptanceFixture struct {
	t               *testing.T
	db              *gorm.DB
	ctx             context.Context
	ctxTwo          context.Context
	tenantID        uint
	otherTenant     uint
	now             time.Time
	channels        map[string]model.Channel
	accounts        map[string]model.ChannelAccount
	accountIDs      map[string]string
	otherAccount    model.ChannelAccount
	otherAccountID  string
	users           map[string]model.SystemUser
	agent           model.SupplyChainAgent
	bindings        map[string]model.SupplyChainAccountBinding
	group           model.SupplyChainAccountNotificationGroup
	groupAudit      model.SupplyChainAccountGroupAudit
	scope           model.SupplyChainMatchScopeAuthorization
	scopeAudit      model.SupplyChainMatchScopeAuditEvent
	customers       map[string]model.Customer
	hubs            map[string]model.MessageHub
	items           map[string]scAcceptanceItem
	evidenceSources map[string]scAcceptanceSourceKey
	evidenceHubKey  map[string]string
	tasks           map[string]model.SupplyChainTask
}

func scAcceptanceHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func scAcceptancePairID(tenantID uint, buyerItemID string, buyerRevision uint, sellerItemID string, sellerRevision uint) string {
	canonical, err := json.Marshal(struct {
		TenantID       uint
		BuyerItemID    string
		BuyerRevision  uint
		SellerItemID   string
		SellerRevision uint
	}{tenantID, buyerItemID, buyerRevision, sellerItemID, sellerRevision})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

func scAcceptanceNewBaseFixture(t *testing.T) *scAcceptanceFixture {
	t.Helper()
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(previousMode)
	})
	database := testutil.NewTestDB(t,
		&model.SystemUser{},
		&model.EmployeeNotifyPreference{},
		&model.Channel{},
		&model.ChannelAccount{},
		&model.Customer{},
		&model.MessageHub{},
		&model.MessageTrace{},
		&model.OperationLog{},
		&model.SupplyChainAgent{},
		&model.SupplyChainAgentRevision{},
		&model.SupplyChainAccountBinding{},
		&model.SupplyChainMatchScopeAuthorization{},
		&model.SupplyChainMatchScopeAuditEvent{},
		&model.SupplyChainItem{},
		&model.SupplyChainItemRevision{},
		&model.SupplyChainItemEvidence{},
		&model.SupplyChainKnowledgeFact{},
		&model.SupplyChainProjectionEvent{},
		&model.SupplyChainTask{},
		&model.SupplyChainTaskItem{},
		&model.SupplyChainMatchPair{},
		&model.SupplyChainRecommendationContribution{},
		&model.SupplyChainNotificationEvent{},
		&model.SupplyChainNotificationRecipient{},
		&model.SupplyChainOutboxDelivery{},
		&model.SupplyChainOutboxDeliveryHistory{},
		&model.SupplyChainEmployeeAction{},
		&model.SupplyChainTraceEvent{},
		&model.SupplyChainConfigAudit{},
		&model.SupplyChainAccountNotificationGroup{},
		&model.SupplyChainAccountGroupAssignment{},
		&model.SupplyChainAccountGroupSnapshot{},
		&model.SupplyChainAccountGroupAudit{},
	)
	if database == nil {
		t.Fatal("synthetic acceptance database unavailable")
	}
	fixture := &scAcceptanceFixture{
		t: t, db: database,
		tenantID: scAcceptanceTenantOne, otherTenant: scAcceptanceTenantTwo,
		now:             time.Now().UTC(),
		channels:        map[string]model.Channel{},
		accounts:        map[string]model.ChannelAccount{},
		accountIDs:      map[string]string{},
		users:           map[string]model.SystemUser{},
		bindings:        map[string]model.SupplyChainAccountBinding{},
		customers:       map[string]model.Customer{},
		hubs:            map[string]model.MessageHub{},
		items:           map[string]scAcceptanceItem{},
		evidenceSources: map[string]scAcceptanceSourceKey{},
		evidenceHubKey:  map[string]string{},
		tasks:           map[string]model.SupplyChainTask{},
	}
	fixture.ctx = tenant.WithTenantID(context.Background(), fixture.tenantID)
	fixture.ctxTwo = tenant.WithTenantID(context.Background(), fixture.otherTenant)
	if err := migrations.NewSupplyChainMigration(database).Up(fixture.ctx); err != nil {
		t.Fatalf("apply supply-chain migration: %v", err)
	}
	if err := migrations.NewSupplyChainAccountGroupsMigration(database).Up(fixture.ctx); err != nil {
		t.Fatalf("apply supply-chain account-group migration: %v", err)
	}
	fixture.seedChannelsAccountsUsers()
	fixture.seedConfiguration()
	return fixture
}

func (fixture *scAcceptanceFixture) create(ctx context.Context, value any) {
	fixture.t.Helper()
	if err := fixture.db.WithContext(ctx).Create(value).Error; err != nil {
		fixture.t.Fatalf("create synthetic acceptance row %T: %v", value, err)
	}
}

func (fixture *scAcceptanceFixture) seedChannelsAccountsUsers() {
	fixture.t.Helper()
	for _, spec := range []struct{ code, name string }{
		{"wecom", "合成企业微信渠道"},
		{"feishu", "合成飞书渠道"},
		{"telegram", "合成电报渠道"},
	} {
		channel := model.Channel{TenantID: fixture.tenantID, Name: spec.name, Code: spec.code, Type: "dm", Enabled: true}
		fixture.create(fixture.ctx, &channel)
		fixture.channels[spec.code] = channel
	}
	for _, spec := range []struct{ key, channel, name string }{
		{"A", "wecom", "合成渠道账号A"},
		{"B", "wecom", "合成渠道账号B"},
		{"C", "wecom", "合成渠道账号C"},
		{"D", "wecom", "合成渠道账号D"},
		{"E", "wecom", "合成渠道账号E"},
		{"F", "wecom", "合成渠道账号F"},
	} {
		account := model.ChannelAccount{
			TenantID: fixture.tenantID, ChannelID: fixture.channels[spec.channel].ID,
			Name: spec.name, Type: "dm", Status: 1,
			IdentifyCode: "scaccept-identify-" + spec.key,
			DataScope:    "{}", OwnerUserIDs: model.JSONStrings{},
		}
		fixture.create(fixture.ctx, &account)
		fixture.accounts[spec.key] = account
		fixture.accountIDs[spec.key] = strconv.FormatUint(uint64(account.ID), 10)
	}
	otherAccount := model.ChannelAccount{
		TenantID: fixture.otherTenant, ChannelID: fixture.channels["wecom"].ID,
		Name: "合成另一租户渠道账号", Type: "dm", Status: 1,
		IdentifyCode: "scaccept-identify-T2",
		DataScope:    "{}", OwnerUserIDs: model.JSONStrings{},
	}
	fixture.create(fixture.ctxTwo, &otherAccount)
	fixture.otherAccount = otherAccount
	fixture.otherAccountID = strconv.FormatUint(uint64(otherAccount.ID), 10)

	for _, spec := range []struct {
		key, tenantKey, username, role string
		tenantID                       uint
	}{
		{"admin", "T1", "scaccept-admin-u", model.SystemUserRoleAdmin, fixture.tenantID},
		{"zhang", "T1", "scaccept-zhang", model.SystemUserRoleUser, fixture.tenantID},
		{"li", "T1", "scaccept-li", model.SystemUserRoleUser, fixture.tenantID},
		{"both", "T1", "scaccept-both-employee", model.SystemUserRoleUser, fixture.tenantID},
		{"sideA", "T1", "scaccept-side-a", model.SystemUserRoleUser, fixture.tenantID},
		{"sideD", "T1", "scaccept-side-d", model.SystemUserRoleUser, fixture.tenantID},
		{"observer", "T1", "scaccept-trace-observer", repository.SupplyChainTraceObserverRole, fixture.tenantID},
		{"nonMember", "T1", "scaccept-non-member", model.SystemUserRoleUser, fixture.tenantID},
		{"otherAdmin", "T2", "scaccept-other-admin", model.SystemUserRoleAdmin, fixture.otherTenant},
	} {
		user := model.SystemUser{
			TenantID: spec.tenantID, Username: spec.username, Password: "test-password",
			Role: spec.role, Status: 1, Enabled: true,
			WeComUserID:    "scaccept-wecom-" + spec.key,
			FeishuOpenID:   "scaccept-feishu-" + spec.key,
			TelegramChatID: "scaccept-telegram-" + spec.key,
		}
		ctx := fixture.ctx
		if spec.tenantID == fixture.otherTenant {
			ctx = fixture.ctxTwo
		}
		fixture.create(ctx, &user)
		fixture.users[spec.key] = user
	}
}

func (fixture *scAcceptanceFixture) seedConfiguration() {
	fixture.t.Helper()
	configService := service.NewSupplyChainConfigService(repository.NewSupplyChainConfigRepositoryWithDB(fixture.db))
	admin := fixture.users["admin"]
	agent, err := configService.CreateAgent(fixture.ctx, admin.ID, service.SupplyChainAgentCreateRequest{
		TenantID: fixture.tenantID, Name: "合成供应链验收定义", Reason: "合成验收初始化定义",
	})
	if err != nil {
		fixture.t.Fatalf("create synthetic agent: %v", err)
	}
	fixture.agent = *agent
	for _, accountKey := range scAcceptanceAccountKeys {
		binding, bindingErr := configService.UpdateBinding(fixture.ctx, admin.ID, service.SupplyChainBindingUpdateRequest{
			TenantID: fixture.tenantID, ChannelAccountID: fixture.accountIDs[accountKey],
			AgentID: fixture.agent.ID, Enabled: false, ExpectedVersion: 0, Reason: "合成验收创建禁用绑定",
		})
		if bindingErr != nil {
			fixture.t.Fatalf("create synthetic binding %s: %v", accountKey, bindingErr)
		}
		fixture.bindings[accountKey] = *binding
	}
	updatedAgent, err := configService.UpdateAgent(fixture.ctx, admin.ID, service.SupplyChainAgentUpdateRequest{
		TenantID: fixture.tenantID, AgentID: fixture.agent.ID, Name: fixture.agent.Name,
		Status: model.SupplyChainStatusActive, ExpectedVersion: fixture.agent.Version,
		Reason: "合成验收启用智能体定义",
	})
	if err != nil {
		fixture.t.Fatalf("activate synthetic agent: %v", err)
	}
	fixture.agent = *updatedAgent
	accountIDs := make([]string, 0, len(scAcceptanceAccountKeys))
	accountNumericIDs := make([]uint, 0, len(scAcceptanceAccountKeys))
	ownerIDs := model.JSONStrings{
		strconv.FormatUint(uint64(fixture.users["admin"].ID), 10),
		strconv.FormatUint(uint64(fixture.users["both"].ID), 10),
		strconv.FormatUint(uint64(fixture.users["sideA"].ID), 10),
		strconv.FormatUint(uint64(fixture.users["sideD"].ID), 10),
	}
	for _, key := range scAcceptanceAccountKeys {
		accountIDs = append(accountIDs, fixture.accountIDs[key])
		accountNumericIDs = append(accountNumericIDs, fixture.accounts[key].ID)
	}
	if err := fixture.db.WithContext(fixture.ctx).Model(&model.ChannelAccount{}).
		Where("tenant_id = ? AND id IN ?", fixture.tenantID, accountNumericIDs).
		Update("owner_user_ids", ownerIDs).Error; err != nil {
		fixture.t.Fatalf("assign synthetic account owners: %v", err)
	}
	currentBindings, err := configService.ListBindings(fixture.ctx, fixture.tenantID, admin.ID)
	if err != nil {
		fixture.t.Fatalf("list synthetic bindings: %v", err)
	}
	for _, binding := range currentBindings {
		for _, key := range scAcceptanceAccountKeys {
			if binding.ChannelAccountID != fixture.accountIDs[key] {
				continue
			}
			enabled, enableErr := configService.UpdateBinding(fixture.ctx, admin.ID, service.SupplyChainBindingUpdateRequest{
				TenantID: fixture.tenantID, ChannelAccountID: binding.ChannelAccountID,
				AgentID: fixture.agent.ID, Enabled: true, ExpectedVersion: binding.Version,
				Reason: "合成验收启用渠道账号配置",
			})
			if enableErr != nil {
				fixture.t.Fatalf("enable synthetic binding %s: %v", key, enableErr)
			}
			fixture.bindings[key] = *enabled
		}
	}
	autoGroupID := repository.SupplyChainAgentAutoGroupID(fixture.tenantID, fixture.agent.ID)
	group, err := repository.NewSupplyChainAccountGroupRepositoryWithDB(fixture.db).FindGroup(fixture.ctx, fixture.tenantID, autoGroupID)
	if err != nil || group == nil {
		fixture.t.Fatalf("load synthetic agent notification group: %v", err)
	}
	fixture.group = *group
	memberUsers := []model.SystemUser{
		fixture.users["admin"], fixture.users["both"],
		fixture.users["sideA"], fixture.users["sideD"],
	}
	for _, accountID := range accountIDs {
		for _, member := range memberUsers {
			for _, identitySource := range []string{"wecom", "feishu", "telegram"} {
				fixture.create(fixture.ctx, &model.SupplyChainAccountGroupSnapshot{
					TenantID: fixture.tenantID, ChannelAccountID: accountID,
					GroupID: fixture.group.GroupID, GroupVersion: fixture.group.Version,
					EmployeeUserID:  member.ID,
					ChannelIdentity: fixture.employeeIdentityForChannel(scAcceptanceFindUserKey(fixture, member.ID), identitySource),
					IdentitySource:  identitySource,
				})
			}
		}
	}
	accountIDsJSON, err := json.Marshal(accountIDs)
	if err != nil {
		fixture.t.Fatal(err)
	}
	memberIDs := make([]uint, 0, len(memberUsers))
	for _, member := range memberUsers {
		memberIDs = append(memberIDs, member.ID)
	}
	newMemberIDsJSON, err := json.Marshal(memberIDs)
	if err != nil {
		fixture.t.Fatal(err)
	}
	groupAudit := model.SupplyChainAccountGroupAudit{
		TenantID: fixture.tenantID, GroupID: fixture.group.GroupID, ActorUserID: admin.ID,
		Action: "members_replace", Reason: "合成验收创建六账号通知组",
		AccountIDsJSON: string(accountIDsJSON), OldMemberIDsJSON: "[]", NewMemberIDsJSON: string(newMemberIDsJSON),
		OldGroupVersion: 0, NewGroupVersion: fixture.group.Version,
	}
	fixture.create(fixture.ctx, &groupAudit)
	fixture.groupAudit = groupAudit
}

func (fixture *scAcceptanceFixture) currentGroup() model.SupplyChainAccountNotificationGroup {
	fixture.t.Helper()
	group, err := repository.NewSupplyChainAccountGroupRepositoryWithDB(fixture.db).
		FindGroup(fixture.ctx, fixture.tenantID, fixture.group.GroupID)
	if err != nil || group == nil {
		fixture.t.Fatalf("load current synthetic group: %v", err)
	}
	return *group
}

func (fixture *scAcceptanceFixture) grantSixAccountScope() model.SupplyChainMatchScopeAuthorization {
	fixture.t.Helper()
	scopeService := service.NewSupplyChainScopeAdminService(
		repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db),
		repository.NewChannelAccountRepositoryWithDB(fixture.db),
	)
	accountIDs := make([]string, 0, len(scAcceptanceAccountKeys))
	for _, key := range scAcceptanceAccountKeys {
		accountIDs = append(accountIDs, fixture.accountIDs[key])
	}
	group := fixture.currentGroup()
	scope, err := scopeService.Grant(fixture.ctx, fixture.users["admin"].ID, service.SupplyChainScopeGrantRequest{
		TenantID: fixture.tenantID, AgentID: fixture.agent.ID, GroupID: group.GroupID, AccountIDs: accountIDs,
		Reason: "合成验收授予六账号撮合范围", Version: 1, GroupVersion: group.Version,
	})
	if err != nil {
		fixture.t.Fatalf("grant synthetic six-account scope: %v", err)
	}
	fixture.scope = *scope
	var audit model.SupplyChainMatchScopeAuditEvent
	if err := fixture.db.WithContext(fixture.ctx).
		Where("tenant_id = ? AND authorization_id = ? AND action = ?", fixture.tenantID, scope.ID, "grant").
		Order("occurred_at DESC").First(&audit).Error; err != nil {
		fixture.t.Fatalf("load synthetic scope grant audit: %v", err)
	}
	fixture.scopeAudit = audit
	return *scope
}

func (fixture *scAcceptanceFixture) createMessage(key, accountKey, conversationID, senderID, senderName, content string) model.MessageHub {
	fixture.t.Helper()
	occurred := fixture.now
	hub := model.MessageHub{
		TenantID: fixture.tenantID, Platform: "wechat", AccountID: fixture.accountIDs[accountKey],
		ConversationID: conversationID, MsgID: "scaccept-msg-" + key,
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: senderID, SenderName: senderName, Content: content,
		Visibility: "private", SentAt: fixture.now, OccurredAt: &occurred,
		TraceID: "scaccept-trace-" + key,
	}
	fixture.create(fixture.ctx, &hub)
	fixture.hubs[key] = hub
	return hub
}

func (fixture *scAcceptanceFixture) createCustomer(tenantID uint, ctx context.Context, key, id, name, sourceAccountID, industry string) model.Customer {
	fixture.t.Helper()
	customer := model.Customer{
		TenantID: tenantID, ID: id, UnifiedID: "scaccept-unified-" + key,
		Name: name, SourceAccountID: sourceAccountID, Industry: industry,
	}
	fixture.create(ctx, &customer)
	fixture.customers[key] = customer
	return customer
}

func (fixture *scAcceptanceFixture) createItem(
	ctx context.Context,
	tenantID uint,
	key, role, customerKey, sourceAccountID string,
	revision model.SupplyChainItemRevision,
	evidenceKeys []scAcceptanceEvidenceSeed,
) scAcceptanceItem {
	fixture.t.Helper()
	customer := fixture.customers[customerKey]
	itemID := "scaccept-item-" + key
	item := model.SupplyChainItem{
		ID: itemID, TenantID: tenantID, CustomerID: customer.ID, Role: role,
		SourceAccountID: sourceAccountID, PrincipalType: "self",
		Status: model.SupplyChainStatusActive, CurrentRevision: 1,
	}
	fixture.create(ctx, &item)
	revision.TenantID, revision.ItemID, revision.Revision = tenantID, itemID, 1
	if revision.SpecificationsJSON == "" {
		revision.SpecificationsJSON = "{}"
	}
	if revision.QuantityDeliveryJSON == "" {
		revision.QuantityDeliveryJSON = `{"min_quantity":"1","max_quantity":"1"}`
	}
	if revision.LocationRemoteJSON == "" {
		revision.LocationRemoteJSON = "{}"
	}
	if revision.PriceJSON == "" {
		revision.PriceJSON = "{}"
	}
	if revision.TimeWindowJSON == "" {
		revision.TimeWindowJSON = "{}"
	}
	if revision.ConstraintsJSON == "" {
		revision.ConstraintsJSON = "{}"
	}
	revision.ContentHash = scAcceptanceHash(fmt.Sprintf("%d|%s|%d|%s", tenantID, itemID, 1, revision.Title))
	fixture.create(ctx, &revision)
	evidenceRows := make([]model.SupplyChainItemEvidence, 0, len(evidenceKeys))
	for _, seed := range evidenceKeys {
		hub := fixture.hubs[seed.HubKey]
		evidence := model.SupplyChainItemEvidence{
			ID: "scaccept-evidence-" + seed.Key, TenantID: tenantID, ItemID: itemID, ItemRevision: 1,
			SourceType: "system_message", ChannelAccountID: hub.AccountID, ConversationID: hub.ConversationID,
			SystemMessageID: uint64(hub.ID), ExternalEventID: fmt.Sprintf("hub:%d", hub.ID),
			AuthorID: hub.SenderID, SupportedField: seed.Field, QuoteReference: seed.Quote,
			ContentHash: scAcceptanceHash(seed.Quote), OccurredAt: fixture.now,
		}
		fixture.create(ctx, &evidence)
		evidenceRows = append(evidenceRows, evidence)
		fixture.evidenceSources[seed.Key] = scAcceptanceSourceKey{
			AccountID: hub.AccountID, SessionID: hub.ConversationID,
			MessageID: strconv.FormatUint(uint64(hub.ID), 10), AuthorID: hub.SenderID,
		}
		fixture.evidenceHubKey[seed.Key] = seed.HubKey
	}
	stored := scAcceptanceItem{Item: item, Revision: revision, Evidence: evidenceRows}
	fixture.items[key] = stored
	return stored
}

type scAcceptanceEvidenceSeed struct {
	Key    string
	HubKey string
	Field  string
	Quote  string
}

func (fixture *scAcceptanceFixture) seedAcceptanceFacts() {
	fixture.t.Helper()
	fixture.seedFactsWithBudgetSource("B")
}

func (fixture *scAcceptanceFixture) seedMatchingFacts() {
	fixture.t.Helper()
	fixture.seedFactsWithBudgetSource("A")
	fixture.addDeliveryEvidence("buyerAd", "buyerAdBudget", "上海线下投放")
	fixture.addDeliveryEvidence("sellerAd", "sellerAd", "上海线下投放")
	fixture.addDeliveryEvidence("buyerTutor", "buyerTutor", "线上周日晚上")
	fixture.addDeliveryEvidence("sellerTutor", "sellerTutor", "线上英语家教")
}

func (fixture *scAcceptanceFixture) addDeliveryEvidence(itemKey, hubKey, quote string) {
	fixture.t.Helper()
	item := fixture.items[itemKey]
	hub := fixture.hubs[hubKey]
	if hub.AccountID != item.Item.SourceAccountID || !strings.Contains(hub.Content, quote) {
		fixture.t.Fatalf("delivery evidence for %s does not match source %s", itemKey, hubKey)
	}
	evidence := model.SupplyChainItemEvidence{
		ID: "scaccept-delivery-" + itemKey, TenantID: fixture.tenantID,
		ItemID: item.Item.ID, ItemRevision: item.Item.CurrentRevision,
		SourceType: "system_message", ChannelAccountID: hub.AccountID, ConversationID: hub.ConversationID,
		SystemMessageID: uint64(hub.ID), ExternalEventID: fmt.Sprintf("hub:%d", hub.ID), AuthorID: hub.SenderID,
		SupportedField: "location_remote", QuoteReference: quote, ContentHash: scAcceptanceHash(quote), OccurredAt: fixture.now,
	}
	fixture.create(fixture.ctx, &evidence)
	item.Evidence = append(item.Evidence, evidence)
	fixture.items[itemKey] = item
}

func (fixture *scAcceptanceFixture) seedFactsWithBudgetSource(budgetAccountKey string) {
	fixture.t.Helper()
	fixture.createCustomer(fixture.tenantID, fixture.ctx, "jia", "scaccept-customer-jia", "合成买方甲", fixture.accountIDs["A"], "美业")
	fixture.createCustomer(fixture.tenantID, fixture.ctx, "yi", "scaccept-customer-yi", "合成卖方乙", fixture.accountIDs["D"], "美业")
	fixture.createCustomer(fixture.tenantID, fixture.ctx, "ding", "scaccept-customer-ding", "合成买方丁", fixture.accountIDs["D"], "教育")
	fixture.createCustomer(fixture.tenantID, fixture.ctx, "wu", "scaccept-customer-wu", "合成卖方戊", fixture.accountIDs["E"], "本地生活")
	fixture.createCustomer(fixture.tenantID, fixture.ctx, "adminOwn", "scaccept-customer-admin-own", "管理员自有合成客户", scAcceptanceAdminOwn, "其他")
	createCustomerTwo := func() {
		customer := model.Customer{
			TenantID: fixture.otherTenant, ID: "scaccept-customer-t2-jia",
			UnifiedID: "scaccept-unified-t2-jia", Name: "合成买方甲",
			SourceAccountID: fixture.otherAccountID, Industry: "美业",
		}
		fixture.create(fixture.ctxTwo, &customer)
		fixture.customers["t2Jia"] = customer
	}
	createCustomerTwo()

	fixture.createMessage("buyerAd", "A", "scaccept-conv-buyer-ad", fixture.customers["jia"].ID, fixture.customers["jia"].Name,
		"我需要上海美业抖音信息流投放，预算人民币8000元每项目，12月21日开始。")
	fixture.createMessage("buyerAdBudget", budgetAccountKey, "scaccept-conv-buyer-ad-budget", fixture.customers["jia"].ID, fixture.customers["jia"].Name,
		"补充说明预算上限还是8000元每项目，要求上海线下投放。")
	fixture.createMessage("sellerAd", "D", "scaccept-conv-seller-ad", fixture.customers["yi"].ID, fixture.customers["yi"].Name,
		"我们承接上海美业抖音信息流投放，仅限上海线下投放，12月20日起有档期，报价人民币7000元每项目。")
	fixture.createMessage("buyerTutor", "D", "scaccept-conv-buyer-tutor", fixture.customers["ding"].ID, fixture.customers["ding"].Name,
		"孩子需要英语家教，线上周日晚上，预算人民币200元每小时。")
	fixture.createMessage("sellerTutor", "B", "scaccept-conv-seller-tutor", fixture.customers["jia"].ID, fixture.customers["jia"].Name,
		"我本人教线上英语家教，周日晚上有空，报价人民币180元每小时。")
	fixture.createMessage("sellerVenueE", "E", "scaccept-conv-seller-venue", fixture.customers["wu"].ID, fixture.customers["wu"].Name,
		"我可以提供短视频直播场地租赁，上海本地。")
	t2Occurred := fixture.now
	t2Hub := model.MessageHub{
		TenantID: fixture.otherTenant, Platform: "wechat", AccountID: fixture.otherAccountID,
		ConversationID: "scaccept-conv-t2", MsgID: "scaccept-msg-t2",
		Direction: "inbound", Status: "received", MsgType: "text",
		SenderID: fixture.customers["t2Jia"].ID, SenderName: fixture.customers["t2Jia"].Name,
		Content:    "我需要上海美业抖音信息流投放，预算人民币9000元每项目。",
		Visibility: "private", SentAt: fixture.now, OccurredAt: &t2Occurred,
		TraceID: "scaccept-trace-t2",
	}
	fixture.create(fixture.ctxTwo, &t2Hub)
	fixture.hubs["t2"] = t2Hub

	fixture.createItem(fixture.ctx, fixture.tenantID, "buyerAd", model.SupplyChainRoleBuyer,
		"jia", fixture.accountIDs["A"],
		model.SupplyChainItemRevision{
			Title: "抖音信息流投放", ProductServiceType: "抖音信息流投放",
			Description:          "上海美业抖音信息流投放需求",
			SpecificationsJSON:   `{"region":"上海美业"}`,
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_required"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"6000","max_amount":"8000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
			TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{
			{Key: "buyerAd", HubKey: "buyerAd", Field: "title", Quote: "上海美业抖音信息流投放"},
			{Key: "buyerAdBudget", HubKey: "buyerAdBudget", Field: "price", Quote: "预算上限还是8000元每项目"},
		},
	)
	fixture.createItem(fixture.ctx, fixture.tenantID, "sellerAd", model.SupplyChainRoleSeller,
		"yi", fixture.accountIDs["D"],
		model.SupplyChainItemRevision{
			Title: "抖音信息流投放承接", ProductServiceType: "抖音信息流投放",
			Description:          "承接上海美业抖音信息流投放",
			SpecificationsJSON:   `{"region":"上海美业"}`,
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_only"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"7000","max_amount":"7000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
			TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-27T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{
			{Key: "sellerAd", HubKey: "sellerAd", Field: "price", Quote: "报价人民币7000元每项目"},
		},
	)
	fixture.createItem(fixture.ctx, fixture.tenantID, "buyerTutor", model.SupplyChainRoleBuyer,
		"ding", fixture.accountIDs["D"],
		model.SupplyChainItemRevision{
			Title: "英语家教需求", ProductServiceType: "英语家教",
			Description:          "孩子需要线上英语家教",
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"remote_only"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"180","max_amount":"200","currency":"CNY","unit":"小时","billing_basis":"家教费"}`,
			TimeWindowJSON:       `{"start":"2026-12-26T00:00:00Z","end":"2026-12-31T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{
			{Key: "buyerTutor", HubKey: "buyerTutor", Field: "price", Quote: "预算人民币200元每小时"},
		},
	)
	fixture.createItem(fixture.ctx, fixture.tenantID, "sellerTutor", model.SupplyChainRoleSeller,
		"jia", fixture.accountIDs["B"],
		model.SupplyChainItemRevision{
			Title: "线上英语家教", ProductServiceType: "英语家教",
			Description:          "提供线上英语家教",
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"remote_only"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"180","max_amount":"180","currency":"CNY","unit":"小时","billing_basis":"家教费"}`,
			TimeWindowJSON:       `{"start":"2026-12-26T00:00:00Z","end":"2026-12-31T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{
			{Key: "sellerTutor", HubKey: "sellerTutor", Field: "price", Quote: "报价人民币180元每小时"},
		},
	)
	fixture.createItem(fixture.ctx, fixture.tenantID, "sellerVenueE", model.SupplyChainRoleSeller,
		"wu", fixture.accountIDs["E"],
		model.SupplyChainItemRevision{
			Title: "短视频直播场地", ProductServiceType: "直播场地",
			Description:        "提供上海短视频直播场地租赁",
			LocationRemoteJSON: `{"location":"上海","delivery_mode":"onsite_only"}`,
			PriceJSON:          `{"status":"quoted","min_amount":"500","max_amount":"500","currency":"CNY","unit":"天","billing_basis":"场地费"}`,
		},
		[]scAcceptanceEvidenceSeed{
			{Key: "sellerVenueE", HubKey: "sellerVenueE", Field: "title", Quote: "短视频直播场地租赁"},
		},
	)
	fixture.createItem(fixture.ctxTwo, fixture.otherTenant, "t2BuyerAd", model.SupplyChainRoleBuyer,
		"t2Jia", fixture.otherAccountID,
		model.SupplyChainItemRevision{
			Title: "跨租户投流需求", ProductServiceType: "抖音信息流投放",
			Description:          "跨租户同名客户投流需求",
			QuantityDeliveryJSON: `{"min_quantity":"1","max_quantity":"1"}`,
			LocationRemoteJSON:   `{"location":"上海","delivery_mode":"onsite_required"}`,
			PriceJSON:            `{"status":"quoted","min_amount":"7000","max_amount":"9000","currency":"CNY","unit":"项目","billing_basis":"服务费"}`,
			TimeWindowJSON:       `{"start":"2026-12-20T00:00:00Z","end":"2026-12-28T00:00:00Z"}`,
		},
		[]scAcceptanceEvidenceSeed{
			{Key: "t2BuyerAd", HubKey: "t2", Field: "price", Quote: "预算人民币9000元每项目"},
		},
	)
}

func (fixture *scAcceptanceFixture) personalScope(allowedAccountKeys, customerKeys []string) scAcceptancePersonalScope {
	scope := scAcceptancePersonalScope{
		Accounts: map[string]bool{}, Customers: map[string]bool{},
		Sources: map[scAcceptanceSourceKey]bool{}, StaleSources: map[scAcceptanceSourceKey]bool{},
	}
	for _, key := range allowedAccountKeys {
		scope.Accounts[fixture.accountIDs[key]] = true
	}
	for _, key := range customerKeys {
		scope.Customers[fixture.customers[key].ID] = true
	}
	for evidenceKey, source := range fixture.evidenceSources {
		_ = evidenceKey
		scope.Sources[source] = scope.Accounts[source.AccountID]
	}
	return scope
}

func (fixture *scAcceptanceFixture) sourceKey(evidenceKey string) scAcceptanceSourceKey {
	return fixture.evidenceSources[evidenceKey]
}

func (fixture *scAcceptanceFixture) queryProofProvider(tenantID uint, scopes map[uint]scAcceptancePersonalScope) *scAcceptanceQueryProofProvider {
	return &scAcceptanceQueryProofProvider{tenantID: tenantID, scopes: scopes}
}

func (fixture *scAcceptanceFixture) queryService(tenantID uint, scopes map[uint]scAcceptancePersonalScope) service.SupplyChainQueryService {
	dataProvider := repository.NewSupplyChainQueryDataProviderWithDB(fixture.db, fixture.queryProofProvider(tenantID, scopes))
	return service.NewSupplyChainQueryService(&scAcceptanceQueryInputProvider{tenantID: tenantID, dataProvider: dataProvider})
}

func (fixture *scAcceptanceFixture) queryView(
	ctx context.Context,
	tenantID uint,
	scopes map[uint]scAcceptancePersonalScope,
	userID uint,
	accountIDs []string,
	surface string,
	target *service.SupplyChainQueryTarget,
	pagination service.SupplyChainQueryPagination,
	includeHistorical bool,
) *service.SupplyChainQueryProjection {
	fixture.t.Helper()
	queryService := fixture.queryService(tenantID, scopes)
	projection, err := queryService.QuerySupplyChain(ctx, service.SupplyChainQueryRequest{
		TenantID: tenantID, UserID: userID, AccountIDs: append([]string(nil), accountIDs...),
		Surface: surface, Target: target, Pagination: pagination, IncludeHistorical: includeHistorical,
	})
	if err != nil {
		fixture.t.Fatalf("query supply-chain view: %v", err)
	}
	return projection
}

func scAcceptanceDefaultPagination() service.SupplyChainQueryPagination {
	return service.SupplyChainQueryPagination{BuyerPage: 1, BuyerPageSize: 50, SellerPage: 1, SellerPageSize: 50}
}

func scAcceptanceProjectionText(projection *service.SupplyChainQueryProjection) string {
	return fmt.Sprintf("%+v", *projection)
}

func scAcceptanceProjectedItemByID(projection *service.SupplyChainQueryProjection, itemID string) *service.SupplyChainQueryProjectedItem {
	items := append(append([]service.SupplyChainQueryProjectedItem{}, projection.Buyer.Items...), projection.Seller.Items...)
	for index := range items {
		if items[index].ItemID == itemID {
			return &items[index]
		}
	}
	return nil
}

func (fixture *scAcceptanceFixture) assistantScope(userKey string, accountKeys ...string) service.CRMAssistantScope {
	user := fixture.users[userKey]
	accounts := make([]string, 0, len(accountKeys))
	for _, key := range accountKeys {
		if key == "adminOwn" {
			accounts = append(accounts, scAcceptanceAdminOwn)
			continue
		}
		accounts = append(accounts, fixture.accountIDs[key])
	}
	return service.CRMAssistantScope{
		TenantID: fixture.tenantID, EmployeeID: user.ID, SessionID: "scaccept-session-" + userKey,
		CustomerDataScope: service.CustomerDataScope{
			UserID: user.ID, RestrictedAccounts: true, AccountIDs: accounts,
		},
	}
}

func (fixture *scAcceptanceFixture) assistantSourceAuthorizer(accountKeysByUser map[string][]string) *scAcceptanceAssistantSourceAuthorizer {
	authorizer := &scAcceptanceAssistantSourceAuthorizer{
		tenantID: fixture.tenantID, allowedAccount: map[uint]map[string]bool{},
	}
	for userKey, accountKeys := range accountKeysByUser {
		user := fixture.users[userKey]
		allowed := map[string]bool{}
		for _, key := range accountKeys {
			if key == "adminOwn" {
				allowed[scAcceptanceAdminOwn] = true
				continue
			}
			allowed[fixture.accountIDs[key]] = true
		}
		authorizer.allowedAccount[user.ID] = allowed
	}
	return authorizer
}

func (fixture *scAcceptanceFixture) seedMatchTask(key, accountKey, itemKey, hubKey, eventID string) model.SupplyChainTask {
	fixture.t.Helper()
	hub := fixture.hubs[hubKey]
	item := fixture.items[itemKey]
	task := model.SupplyChainTask{
		ID: "scaccept-task-" + key, TenantID: fixture.tenantID, EventID: eventID,
		SystemMessageID: uint64(hub.ID), ChannelAccountID: fixture.accountIDs[accountKey],
		AgentID: fixture.agent.ID, ConfigurationVersion: fixture.agent.Version,
		AuthorizationID: fixture.scope.ID, AuthorizationVersion: fixture.scope.Version,
		AccountGroupID: fixture.scope.GrantedToGroupID, AccountGroupVersion: fixture.scope.GroupVersion,
		Status: model.SupplyChainStatusRunning,
	}
	fixture.create(fixture.ctx, &task)
	taskItem := model.SupplyChainTaskItem{
		TenantID: fixture.tenantID, TaskID: task.ID, Ordinal: 1, ItemID: item.Item.ID,
	}
	fixture.create(fixture.ctx, &taskItem)
	fixture.tasks[key] = task
	return task
}

type scAcceptanceMatchRun struct {
	authorizer  *scAcceptanceMatchAccessAuthorizer
	buyerAd     *service.SupplyChainMatchRunResult
	buyerTutor  *service.SupplyChainMatchRunResult
	sellerAd    *service.SupplyChainMatchRunResult
	sellerTutor *service.SupplyChainMatchRunResult
}

func (fixture *scAcceptanceFixture) matchRuntime(authorizer service.SupplyChainMatchAccessAuthorizer) *service.SupplyChainMatchRuntimeService {
	fixture.t.Helper()
	scopeRepository := repository.NewSupplyChainScopeAdminRepositoryWithDB(fixture.db)
	reader, ok := scopeRepository.(scAcceptancePersistedScopeReader)
	if !ok {
		fixture.t.Fatal("scope repository does not implement persisted scope reader")
	}
	clock := func() time.Time { return time.Now().UTC() }
	verifier := service.NewSupplyChainPersistedMatchScopeVerifier(reader, clock)
	matchRepository := repository.NewSupplyChainMatchRunRepositoryWithDB(fixture.db)
	return service.NewSupplyChainMatchRuntimeService(matchRepository, matchRepository, verifier, authorizer, clock)
}

func (fixture *scAcceptanceFixture) seedMatchTasks() {
	fixture.t.Helper()
	fixture.seedMatchTask("buyerAd", "A", "buyerAd", "buyerAd", "scaccept-event-buyer-ad")
	fixture.seedMatchTask("buyerTutor", "D", "buyerTutor", "buyerTutor", "scaccept-event-buyer-tutor")
	fixture.seedMatchTask("sellerAd", "D", "sellerAd", "sellerAd", "scaccept-event-seller-ad")
	fixture.seedMatchTask("sellerTutor", "B", "sellerTutor", "sellerTutor", "scaccept-event-seller-tutor")
}

func (fixture *scAcceptanceFixture) runSingleMatchTask(taskKey string, deniedItems, deniedSources map[string]bool) (*scAcceptanceMatchAccessAuthorizer, *service.SupplyChainMatchRunResult) {
	fixture.t.Helper()
	if len(fixture.tasks) == 0 {
		fixture.seedMatchTasks()
	}
	authorizer := &scAcceptanceMatchAccessAuthorizer{
		tenantID: fixture.tenantID, scopeID: fixture.scope.ID, scopeVersion: fixture.scope.Version,
		groupID: fixture.scope.GrantedToGroupID, groupVersion: fixture.scope.GroupVersion,
		deniedItems: deniedItems, deniedSources: deniedSources,
	}
	runtimeService := fixture.matchRuntime(authorizer)
	result, err := runtimeService.RunTaskMatch(fixture.ctx, fixture.tenantID, fixture.tasks[taskKey].ID)
	if err != nil {
		fixture.t.Fatalf("run synthetic match task %s: %v", taskKey, err)
	}
	return authorizer, result
}

func (fixture *scAcceptanceFixture) runMatching(deniedItems, deniedSources map[string]bool) scAcceptanceMatchRun {
	fixture.t.Helper()
	if len(fixture.tasks) == 0 {
		fixture.seedMatchTasks()
	}
	authorizer := &scAcceptanceMatchAccessAuthorizer{
		tenantID: fixture.tenantID, scopeID: fixture.scope.ID, scopeVersion: fixture.scope.Version,
		groupID: fixture.scope.GrantedToGroupID, groupVersion: fixture.scope.GroupVersion,
		deniedItems: deniedItems, deniedSources: deniedSources,
	}
	runtimeService := fixture.matchRuntime(authorizer)
	run := func(taskKey string) *service.SupplyChainMatchRunResult {
		result, err := runtimeService.RunTaskMatch(fixture.ctx, fixture.tenantID, fixture.tasks[taskKey].ID)
		if err != nil {
			fixture.t.Fatalf("run synthetic match task %s: %v", taskKey, err)
		}
		return result
	}
	return scAcceptanceMatchRun{
		authorizer:  authorizer,
		buyerAd:     run("buyerAd"),
		buyerTutor:  run("buyerTutor"),
		sellerAd:    run("sellerAd"),
		sellerTutor: run("sellerTutor"),
	}
}

func (fixture *scAcceptanceFixture) employeeActionService(authorizer *scAcceptanceEmployeeEvidenceAuthorizer) service.SupplyChainEmployeeActionService {
	return service.NewSupplyChainEmployeeActionService(
		repository.NewSupplyChainEmployeeActionRepositoryWithDB(fixture.db),
		authorizer,
	)
}

func (fixture *scAcceptanceFixture) accountChannelCode(accountKey string) string {
	account := fixture.accounts[accountKey]
	for code, channel := range fixture.channels {
		if channel.ID == account.ChannelID {
			return code
		}
	}
	fixture.t.Fatalf("unknown synthetic channel for account %s", accountKey)
	return ""
}

func (fixture *scAcceptanceFixture) employeeChannelIdentity(userKey, accountKey string) string {
	return fixture.employeeIdentityForChannel(userKey, fixture.accountChannelCode(accountKey))
}

func (fixture *scAcceptanceFixture) employeeIdentityForChannel(userKey string, channelCode string) string {
	user := fixture.users[userKey]
	switch channelCode {
	case "wecom":
		return user.WeComUserID
	case "feishu":
		return user.FeishuOpenID
	case "telegram":
		return user.TelegramChatID
	default:
		fixture.t.Fatalf("unsupported synthetic channel code %s", channelCode)
		return ""
	}
}

func scAcceptanceJSONStrings(raw string) ([]string, error) {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, err
	}
	return values, nil
}

func scAcceptanceSameStringSet(raw string, expected []string) bool {
	actual, err := scAcceptanceJSONStrings(raw)
	if err != nil || len(actual) != len(expected) {
		return false
	}
	actualSorted := append([]string(nil), actual...)
	expectedSorted := append([]string(nil), expected...)
	sort.Strings(actualSorted)
	sort.Strings(expectedSorted)
	for index := range actualSorted {
		if actualSorted[index] != expectedSorted[index] {
			return false
		}
	}
	return true
}

func scAcceptanceAccountIDsSorted(values []string) []string {
	sorted := append([]string(nil), values...)
	sort.Strings(sorted)
	return sorted
}

func scAcceptanceHubMessageID(hub model.MessageHub) string {
	return strconv.FormatUint(uint64(hub.ID), 10)
}

type scAcceptancePublished struct {
	pairID       string
	buyerWrite   repository.SupplyChainNotificationPublicationWrite
	sellerWrite  repository.SupplyChainNotificationPublicationWrite
	buyerResult  *repository.SupplyChainNotificationPublicationResult
	sellerResult *repository.SupplyChainNotificationPublicationResult
}

func (fixture *scAcceptanceFixture) currentBinding(accountKey string) model.SupplyChainAccountBinding {
	fixture.t.Helper()
	binding, err := repository.NewSupplyChainConfigRepositoryWithDB(fixture.db).
		FindBinding(fixture.ctx, fixture.tenantID, fixture.accountIDs[accountKey])
	if err != nil || binding == nil {
		fixture.t.Fatalf("load current synthetic binding %s: %v", accountKey, err)
	}
	return *binding
}

func (fixture *scAcceptanceFixture) publicationVisibility(itemKey string, visible bool) repository.SupplyChainNotificationVisibilityProof {
	proof := repository.SupplyChainNotificationVisibilityProof{
		TenantID: fixture.tenantID, Current: true, Proven: true,
		Customer: visible, Item: visible,
	}
	for _, evidence := range fixture.items[itemKey].Evidence {
		messageID := ""
		if evidence.SystemMessageID > 0 {
			messageID = strconv.FormatUint(evidence.SystemMessageID, 10)
		}
		accountID := evidence.ChannelAccountID
		if strings.TrimSpace(accountID) == "" && evidence.SourceType == "manual" {
			accountID = fixture.items[itemKey].Item.SourceAccountID
		}
		proof.Sources = append(proof.Sources, repository.SupplyChainNotificationSourceVisibilityProof{
			EvidenceID: evidence.ID, AccountID: accountID, SourceType: evidence.SourceType,
			SessionID: evidence.ConversationID, MessageID: messageID,
			ExternalEventID: evidence.ExternalEventID, AuthorID: evidence.AuthorID,
			Visible: visible,
		})
	}
	return proof
}

func (fixture *scAcceptanceFixture) publicationRecipient(userKey, accountKey string) repository.SupplyChainNotificationRecipientWrite {
	buyerVisible, sellerVisible := false, false
	switch userKey {
	case "both":
		buyerVisible, sellerVisible = true, true
	case "sideA":
		buyerVisible = true
	case "sideD":
		sellerVisible = true
	}
	return repository.SupplyChainNotificationRecipientWrite{
		EmployeeUserID:   fixture.users[userKey].ID,
		ChannelIdentity:  fixture.employeeChannelIdentity(userKey, accountKey),
		IdentityVersion:  1,
		BuyerVisibility:  fixture.publicationVisibility("buyerAd", buyerVisible),
		SellerVisibility: fixture.publicationVisibility("sellerAd", sellerVisible),
	}
}

func (fixture *scAcceptanceFixture) publicationWriteFor(accountKey, notificationID, materialEventID, pairID string, recipientKeys []string) repository.SupplyChainNotificationPublicationWrite {
	fixture.t.Helper()
	buyerItem := fixture.items["buyerAd"].Item
	sellerItem := fixture.items["sellerAd"].Item
	bindingBuyer := fixture.currentBinding("A")
	bindingSeller := fixture.currentBinding("D")
	recipients := make([]repository.SupplyChainNotificationRecipientWrite, 0, len(recipientKeys))
	for _, userKey := range recipientKeys {
		recipients = append(recipients, fixture.publicationRecipient(userKey, accountKey))
	}
	return repository.SupplyChainNotificationPublicationWrite{
		TenantID: fixture.tenantID, PairID: pairID,
		BuyerItemID: buyerItem.ID, BuyerRevision: buyerItem.CurrentRevision,
		SellerItemID: sellerItem.ID, SellerRevision: sellerItem.CurrentRevision,
		MatchScopeID: fixture.scope.ID, MatchScopeVersion: fixture.scope.Version,
		MaterialEventID: materialEventID,
		BuyerProof: repository.SupplyChainNotificationSideProof{
			TenantID: fixture.tenantID, AccountID: fixture.accountIDs["A"],
			GroupID: bindingBuyer.AccountGroupID, GroupVersion: bindingBuyer.AccountGroupVersion,
			BindingVersion: bindingBuyer.Version, Current: true,
		},
		SellerProof: repository.SupplyChainNotificationSideProof{
			TenantID: fixture.tenantID, AccountID: fixture.accountIDs["D"],
			GroupID: bindingSeller.AccountGroupID, GroupVersion: bindingSeller.AccountGroupVersion,
			BindingVersion: bindingSeller.Version, Current: true,
		},
		Notifications: []repository.SupplyChainNotificationEventWrite{{
			NotificationID: notificationID, ChannelAccountID: fixture.accountIDs[accountKey],
			GroupID:         fixture.currentBinding(accountKey).AccountGroupID,
			GroupVersion:    fixture.currentBinding(accountKey).AccountGroupVersion,
			TemplateVersion: 1, Channel: fixture.accountChannelCode(accountKey),
			Recipients: recipients,
		}},
	}
}

func (fixture *scAcceptanceFixture) publishAcceptanceNotifications() scAcceptancePublished {
	fixture.t.Helper()
	fixture.seedAcceptanceFactsIfNeeded()
	pairID := scAcceptancePairID(
		fixture.tenantID,
		fixture.items["buyerAd"].Item.ID, fixture.items["buyerAd"].Item.CurrentRevision,
		fixture.items["sellerAd"].Item.ID, fixture.items["sellerAd"].Item.CurrentRevision,
	)
	buyerWrite := fixture.publicationWriteFor("A", "scaccept-notification-buyer-ad",
		"scaccept-material-event-ad-1", pairID, []string{"both", "sideA", "sideD", "admin"})
	sellerWrite := fixture.publicationWriteFor("D", "scaccept-notification-seller-ad",
		"scaccept-material-event-ad-1", pairID, []string{"both", "sideA", "sideD", "admin"})
	publicationRepository := repository.NewSupplyChainNotificationPublicationRepositoryWithDB(fixture.db)
	buyerResult, err := publicationRepository.PublishSupplyChainNotification(fixture.ctx, buyerWrite)
	if err != nil {
		fixture.t.Fatalf("publish synthetic buyer notification: %v", err)
	}
	sellerResult, err := publicationRepository.PublishSupplyChainNotification(fixture.ctx, sellerWrite)
	if err != nil {
		fixture.t.Fatalf("publish synthetic seller notification: %v", err)
	}
	return scAcceptancePublished{
		pairID: pairID, buyerWrite: buyerWrite, sellerWrite: sellerWrite,
		buyerResult: buyerResult, sellerResult: sellerResult,
	}
}

func (fixture *scAcceptanceFixture) seedAcceptanceFactsIfNeeded() {
	fixture.t.Helper()
	if len(fixture.items) == 0 {
		fixture.seedAcceptanceFacts()
	}
}

func (fixture *scAcceptanceFixture) notificationSummaries() (service.SupplyChainNotificationSideSummary, service.SupplyChainNotificationSideSummary) {
	fixture.t.Helper()
	fixture.seedAcceptanceFactsIfNeeded()
	buyerItem := fixture.items["buyerAd"]
	sellerItem := fixture.items["sellerAd"]
	hubBuyer := fixture.hubs["buyerAd"]
	hubBuyerBudget := fixture.hubs["buyerAdBudget"]
	hubSeller := fixture.hubs["sellerAd"]
	buyer := service.SupplyChainNotificationSideSummary{
		TenantID: fixture.tenantID, CustomerID: fixture.customers["jia"].ID,
		CustomerName: fixture.customers["jia"].Name, Channel: "wecom",
		AccountID: fixture.accountIDs["A"], AccountName: fixture.accounts["A"].Name,
		Role: model.SupplyChainRoleBuyer, ItemID: buyerItem.Item.ID,
		ItemName:      buyerItem.Revision.Title,
		Specification: buyerItem.Revision.ProductServiceType + " " + buyerItem.Revision.Description,
		Price:         "预算人民币8000元每项目", TimeLocation: "12月21日 上海",
		Sources: []service.SupplyChainNotificationSourceSummary{
			scAcceptanceSourceSummary(buyerItem.Evidence[0], hubBuyer, scAcceptanceHubMessageID(hubBuyer)),
			scAcceptanceSourceSummary(buyerItem.Evidence[1], hubBuyerBudget, scAcceptanceHubMessageID(hubBuyerBudget)),
		},
	}
	seller := service.SupplyChainNotificationSideSummary{
		TenantID: fixture.tenantID, CustomerID: fixture.customers["yi"].ID,
		CustomerName: fixture.customers["yi"].Name, Channel: "feishu",
		AccountID: fixture.accountIDs["D"], AccountName: fixture.accounts["D"].Name,
		Role: model.SupplyChainRoleSeller, ItemID: sellerItem.Item.ID,
		ItemName:      sellerItem.Revision.Title,
		Specification: sellerItem.Revision.ProductServiceType + " " + sellerItem.Revision.Description,
		Price:         "报价人民币7000元每项目", TimeLocation: "12月20日 上海",
		Sources: []service.SupplyChainNotificationSourceSummary{
			scAcceptanceSourceSummary(sellerItem.Evidence[0], hubSeller, scAcceptanceHubMessageID(hubSeller)),
		},
	}
	return buyer, seller
}

func scAcceptanceSourceSummary(evidence model.SupplyChainItemEvidence, hub model.MessageHub, messageID string) service.SupplyChainNotificationSourceSummary {
	accountID := evidence.ChannelAccountID
	if strings.TrimSpace(accountID) == "" && evidence.SourceType == "manual" {
		accountID = hub.AccountID
	}
	return service.SupplyChainNotificationSourceSummary{
		EvidenceID: evidence.ID, AccountID: accountID, SourceType: evidence.SourceType,
		SessionID: evidence.ConversationID, MessageID: messageID, ExternalEventID: evidence.ExternalEventID,
		AuthorID: evidence.AuthorID, OccurredAt: evidence.OccurredAt, ContentHash: evidence.ContentHash,
		SupportedField: evidence.SupportedField, Excerpt: evidence.QuoteReference,
	}
}

func scAcceptanceVisibilityForSummary(side service.SupplyChainNotificationSideSummary, visible []bool) service.SupplyChainNotificationObjectVisibilityProof {
	proof := service.SupplyChainNotificationObjectVisibilityProof{
		TenantID: side.TenantID, Proven: true,
		Sources: make([]service.SupplyChainNotificationSourceVisibilityProof, len(side.Sources)),
	}
	for index, source := range side.Sources {
		isVisible := index < len(visible) && visible[index]
		if isVisible {
			proof.Customer = true
			proof.Item = true
		}
		proof.Sources[index] = service.SupplyChainNotificationSourceVisibilityProof{
			EvidenceID: source.EvidenceID, AccountID: source.AccountID, SourceType: source.SourceType,
			SessionID: source.SessionID, MessageID: source.MessageID,
			ExternalEventID: source.ExternalEventID, AuthorID: source.AuthorID, Visible: isVisible,
		}
	}
	return proof
}

func (fixture *scAcceptanceFixture) notificationBaseline(eventID string) service.SupplyChainNotificationBaseline {
	group := fixture.currentGroup()
	return service.SupplyChainNotificationBaseline{
		TenantID: fixture.tenantID, EventID: eventID,
		BuyerGroupID: group.GroupID, BuyerGroupVersion: uint64(group.Version),
		SellerGroupID: group.GroupID, SellerGroupVersion: uint64(group.Version),
	}
}

func (fixture *scAcceptanceFixture) templateRegistry(channels ...service.SupplyChainNotificationTemplateChannel) *service.SupplyChainNotificationTemplateRegistry {
	fixture.t.Helper()
	registry := service.NewSupplyChainNotificationTemplateRegistry()
	for _, channel := range channels {
		template := service.SupplyChainNotificationTemplate{
			TenantID: fixture.tenantID, Channel: channel, Version: 1,
			Title: "有一条新的供需线索待处理",
			Body:  "请登录 {{ detail_url }} 查看并处理。",
			Variables: []service.SupplyChainNotificationVariableSchema{{
				Name:     service.SupplyChainNotificationDispatchVariableDetailURL,
				Type:     service.SupplyChainNotificationVariableTypeLink,
				Required: true, Sensitivity: service.SupplyChainNotificationSensitivityInternal,
				MinLength: 1, MaxLength: 256,
			}},
		}
		if err := registry.CreateVersion(template); err != nil {
			fixture.t.Fatalf("create synthetic notification template %s: %v", channel, err)
		}
		if err := registry.PublishVersion(fixture.tenantID, channel, 1); err != nil {
			fixture.t.Fatalf("publish synthetic notification template %s: %v", channel, err)
		}
	}
	return registry
}

func (fixture *scAcceptanceFixture) countRows(value any) int64 {
	fixture.t.Helper()
	var count int64
	if err := fixture.db.WithContext(fixture.ctx).Model(value).Count(&count).Error; err != nil {
		fixture.t.Fatalf("count synthetic acceptance rows %T: %v", value, err)
	}
	return count
}

func (fixture *scAcceptanceFixture) dispatchRecipient(
	recipientID, userKey, accountKey string,
	channel service.SupplyChainNotificationTemplateChannel,
	baseline service.SupplyChainNotificationBaseline,
	buyer, seller service.SupplyChainNotificationSideSummary,
	buyerVisible, sellerVisible []bool,
	memberships []service.SupplyChainNotificationGroupMembershipProof,
	includeIdentity bool,
) service.SupplyChainNotificationDispatchRecipient {
	var identities []service.SupplyChainNotificationDispatchRecipientChannelIdentity
	if includeIdentity {
		channelCode := "wecom"
		switch channel {
		case service.SupplyChainNotificationChannelFeishu:
			channelCode = "feishu"
		case service.SupplyChainNotificationChannelTelegram:
			channelCode = "telegram"
		}
		identities = []service.SupplyChainNotificationDispatchRecipientChannelIdentity{{
			Channel: channel, ChannelIdentity: fixture.employeeIdentityForChannel(userKey, channelCode),
			IdentityVersion: 1, Current: true,
		}}
	}
	return service.SupplyChainNotificationDispatchRecipient{
		Proof: service.SupplyChainNotificationRecipientProof{
			TenantID: fixture.tenantID, RecipientID: recipientID,
			GroupMemberships: memberships,
			Buyer:            scAcceptanceVisibilityForSummary(buyer, buyerVisible),
			Seller:           scAcceptanceVisibilityForSummary(seller, sellerVisible),
		},
		ChannelIdentities: identities,
	}
}

package service

import (
	"context"
	"strings"
	"testing"

	"hivemtk-user/internal/identity"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *Customer360Service) customerSourceMessages(ctx context.Context, customer *model.Customer) ([]model.MessageHub, error) {
	origin, err := s.verifiedMessageOrigin(ctx, customer)
	if err != nil || origin == nil {
		return nil, err
	}
	return s.hubRepo.ListRecentCustomerMessages(ctx, origin, 100)
}

func personalWechatInbound(accountID string) model.MessageHub {
	return model.MessageHub{
		TenantID: 7, GroupCode: "personal_wx", AccountID: accountID, ConversationID: "thread", MsgID: "origin",
		Direction: "inbound", SenderID: "同名甲", SenderName: "同名甲", MsgType: "text", Content: "咨询-" + accountID,
		Extra: model.JSONMap{"source_channel": "personal_wx"},
	}
}

func TestPersonalWechatIngressReplayKeepsTwoAccounts(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.MessageHub{}, &model.InboxConversation{}, &model.Customer{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	ingress := &InboxIngressService{
		hubRepo: repository.NewMessageHubRepositoryWithDB(database),
		inboxSvc: &InboxService{
			inboxRepo:    repository.NewInboxConversationRepositoryWithDB(database),
			customerRepo: repository.NewCustomerRepository(),
		},
	}
	for _, account := range []string{"101", "102", "101"} {
		event := companionPersistenceEvent("origin", account, 17)
		event.GroupCode, event.SenderID, event.SenderName = "personal_wx", "同名甲", "同名甲"
		require.NoError(t, ingress.persistMessage(ctx, event))
	}
	var messages []model.MessageHub
	var customers []model.Customer
	require.NoError(t, database.WithContext(ctx).Order("account_id").Find(&messages).Error)
	require.NoError(t, database.WithContext(ctx).Order("source_account_id").Find(&customers).Error)
	require.Len(t, messages, 2)
	require.Len(t, customers, 2)
	require.NotEqual(t, customers[0].UnifiedID, customers[1].UnifiedID)
	for index, account := range []string{"101", "102"} {
		require.Equal(t, account, messages[index].AccountID)
		require.Equal(t, account, customers[index].SourceAccountID)
		require.Equal(t, messages[index].MsgID, customers[index].SourceMessageID)
		require.Equal(t, messages[index].ConversationID, customers[index].SourceConversationID)
	}
}

func TestPersonalWechatReplayAndHistoryStayWithinSourceAccount(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.MessageHub{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	inbox := &InboxService{customerRepo: customers}
	profile := &CustomerProfileService{custRepo: customers}
	mining := &Service{custRepo: customers}
	archive := &ClueArchiveService{customers: customers}
	journey := &Customer360Service{hubRepo: repository.NewMessageHubRepository(), customerRepo: customers}
	first, second := personalWechatInbound("101"), personalWechatInbound("102")
	for _, message := range []*model.MessageHub{&first, &second} {
		require.NoError(t, database.WithContext(ctx).Create(message).Error)
		inbox.ensureCustomerFromHub(ctx, message)
	}
	inbox.ensureCustomerFromHub(ctx, &first)
	var records []model.Customer
	require.NoError(t, database.WithContext(ctx).Order("source_account_id").Find(&records).Error)
	require.Len(t, records, 2)
	require.NotEqual(t, records[0].UnifiedID, records[1].UnifiedID)
	for index, message := range []model.MessageHub{first, second} {
		customer := records[index]
		require.Equal(t, message.AccountID, customer.SourceAccountID)
		require.Equal(t, message.SenderID, customer.PersonalWXOpenID)
		require.NotContains(t, customer.UnifiedID, message.SenderID)
		require.LessOrEqual(t, len(customer.UnifiedID), 64)
		history, err := journey.customerSourceMessages(ctx, &customer)
		require.NoError(t, err)
		require.Len(t, history, 1)
		require.Equal(t, message.Content, history[0].Content)
		message.GroupCode = "wx_personal"
		profileCustomer, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
		require.NoError(t, err)
		require.Equal(t, customer.ID, profileCustomer.ID)
		message.GroupCode = "wechat_personal"
		leadCustomer, err := mining.resolveLeadCycleCustomer(ctx, repository.LeadAnalysisIdentity{
			GroupCode: message.GroupCode, AccountID: message.AccountID, CanonicalAccountID: 901,
		}, &message)
		require.NoError(t, err)
		require.Equal(t, customer.ID, leadCustomer.ID)
		linked, err := archive.linkCustomer(ctx, ArchiveClueInput{SourceAccountID: message.AccountID,
			SourceChannel: message.GroupCode, Identifiers: identity.Identifiers{PersonalWXOpenID: message.SenderID}}, nil)
		require.NoError(t, err)
		require.Equal(t, customer.ID, linked.customer.ID)
	}
	wrongSource := records[0]
	wrongSource.SourceAccountID = second.AccountID
	history, err := journey.customerSourceMessages(ctx, &wrongSource)
	require.NoError(t, err)
	require.Empty(t, history)
	first.TenantID = 8
	other, err := profile.resolveProfileCustomer(tenant.OnlyTenant(t.Context(), 8), 8, &first, 901)
	require.NoError(t, err)
	require.NotEqual(t, records[0].UnifiedID, other.UnifiedID)
}

func TestPersonalWechatLegacyCustomerRequiresConfirmedSource(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.MessageHub{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	inbox := &InboxService{customerRepo: customers}
	profile := &CustomerProfileService{custRepo: customers}
	journey := &Customer360Service{hubRepo: repository.NewMessageHubRepository(), customerRepo: customers}
	for _, scenario := range []struct {
		sender, channel, account, storedSender string
		reuse                                  bool
	}{
		{"同号", "wx_personal", "101", "同号", true},
		{"异号", "personal_wx", "102", "异号", false},
		{"缺账号", "personal_wx", "", "", false},
		{"缺渠道", "", "101", "", false},
		{"其他渠道", "wechat", "101", "", false},
		{"标识冲突", "personal_wx", "101", "他人", false},
	} {
		t.Run(scenario.sender, func(t *testing.T) {
			message := personalWechatInbound("101")
			message.SenderID, message.MsgID = scenario.sender, scenario.sender
			if scenario.reuse {
				message.GroupCode = scenario.channel
			}
			require.NoError(t, database.WithContext(ctx).Create(&message).Error)
			legacy := &model.Customer{TenantID: 7, UnifiedID: "personal_wx:" + scenario.sender, PersonalWXOpenID: scenario.storedSender,
				SourceChannel: scenario.channel, SourceAccountID: scenario.account, SourceConversationID: message.ConversationID, SourceMessageID: message.MsgID}
			require.NoError(t, customers.Create(ctx, legacy))
			inbox.ensureCustomerFromHub(ctx, &message)
			resolved, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
			require.NoError(t, err)
			stored, err := customers.GetByID(ctx, legacy.ID)
			require.NoError(t, err)
			history, err := journey.customerSourceMessages(ctx, stored)
			require.NoError(t, err)
			if scenario.reuse {
				require.Equal(t, legacy.ID, resolved.ID)
				require.NotNil(t, stored.LastTouchAt)
				require.Len(t, history, 1)
				return
			}
			assert.NotEqual(t, legacy.ID, resolved.ID)
			assert.Nil(t, stored.LastTouchAt)
			assert.Empty(t, stored.Name)
			assert.Empty(t, history)
		})
	}
}

func TestPersonalWechatCurrentKeyTakesPrecedenceOverLegacy(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.MessageHub{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	message := personalWechatInbound("101")
	require.NoError(t, database.WithContext(ctx).Create(&message).Error)
	profile := &CustomerProfileService{custRepo: customers}
	current, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	legacy := &model.Customer{TenantID: 7, UnifiedID: "personal_wx:" + message.SenderID,
		SourceChannel: message.GroupCode, SourceAccountID: message.AccountID,
		SourceConversationID: message.ConversationID, SourceMessageID: message.MsgID}
	require.NoError(t, customers.Create(ctx, legacy))
	resolved, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	require.Equal(t, current.ID, resolved.ID)
	journey := &Customer360Service{hubRepo: repository.NewMessageHubRepository(), customerRepo: customers}
	history, err := journey.customerSourceMessages(ctx, current)
	require.NoError(t, err)
	require.Len(t, history, 1)
	history, err = journey.customerSourceMessages(ctx, legacy)
	require.NoError(t, err)
	require.Empty(t, history)
}

func TestPersonalWechatSessionsAndTagsRequireMatchingAccount(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerSession{}, &model.CustomerTagAssignment{}, &model.UserTag{},
		&model.SessionMessage{}, &model.Order{}, &model.Clue{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	legacy := &model.Customer{TenantID: 7, UnifiedID: "personal_wx:同名甲", SourceChannel: "personal_wx", SourceAccountID: "101"}
	require.NoError(t, customers.Create(ctx, legacy))
	profile := &CustomerProfileService{custRepo: customers, assignmentRepo: repository.NewCustomerTagAssignmentRepository()}
	require.NoError(t, profile.persistTags(ctx, legacy, []customerProfileTag{{Tag: "账号101", Category: "behavioral", Confidence: 0.9}}))
	view := NewCustomer360Service(repository.NewClueRepositoryWithDB(database))
	view.companyRepo, view.aiTagger, view.rfmRepo, view.insightRepo = nil, nil, nil, nil
	tags, err := view.CustomerTagsByKey(ctx, "同名甲")
	require.NoError(t, err)
	assert.Empty(t, tags)
	second := &model.CustomerSession{TenantID: 7, SessionID: "session-102", GroupCode: "personal_wx", AccountID: "102", UserID: "同名甲", OneID: legacy.UnifiedID}
	require.NoError(t, database.WithContext(ctx).Create(second).Error)
	assert.Nil(t, view.resolveCustomerForSessions(ctx, []*model.CustomerSession{second}))
	tags, err = view.CustomerTagsByKey(ctx, second.UserID)
	require.NoError(t, err)
	assert.Empty(t, tags)
	message := personalWechatInbound("102")
	current, err := profile.resolveProfileCustomer(ctx, 7, &message, 902)
	require.NoError(t, err)
	require.NoError(t, profile.persistTags(ctx, current, []customerProfileTag{{Tag: "账号102", Category: "behavioral", Confidence: 0.9}}))
	resolved := view.resolveCustomerForSessions(ctx, []*model.CustomerSession{second})
	if assert.NotNil(t, resolved) {
		assert.Equal(t, current.ID, resolved.ID)
	}
	tags, err = view.CustomerTagsByKey(ctx, second.UserID)
	require.NoError(t, err)
	assert.Equal(t, []string{"账号102"}, tags)
	first := &model.CustomerSession{TenantID: 7, SessionID: "session-101", GroupCode: "wx_personal", AccountID: "101", UserID: second.UserID, OneID: legacy.UnifiedID}
	require.NoError(t, database.WithContext(ctx).Create(first).Error)
	assert.Nil(t, view.resolveCustomerForSessions(ctx, []*model.CustomerSession{first, second}))
	tags, err = view.CustomerTagsByKey(ctx, second.UserID)
	require.NoError(t, err)
	assert.Empty(t, tags)
	_, err = view.GetCustomer360(ctx, second.UserID, SessionScope{})
	assert.ErrorIs(t, err, ErrCustomerNotFound)
	records := []*model.Customer{legacy, current}
	batch, err := view.assembleCustomerRecordList(ctx, records)
	require.NoError(t, err)
	for _, customer := range records {
		tags, err = view.CustomerTagsByKey(ctx, customer.ID)
		require.NoError(t, err)
		assert.Equal(t, []string{"账号" + customer.SourceAccountID}, tags)
		sessions, err := view.resolveSessionsByKey(ctx, customer.ID)
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		assert.Equal(t, "session-"+customer.SourceAccountID, sessions[0].SessionID)
		detail := batch[customer.ID]
		require.NotNil(t, detail)
		require.Len(t, detail.SessionHistory, 1)
		assert.Equal(t, sessions[0].SessionID, detail.SessionHistory[0].SessionID)
		assert.Equal(t, int64(1), detail.SessionStats.TotalSessions)
		assert.Equal(t, tags, detail.UserProfile.Tags)
	}
	sessions, err := view.resolveSessionsByKey(ctx, second.UserID)
	require.NoError(t, err)
	assert.Empty(t, sessions)
}

func TestPersonalWechatRejectsUnverifiedMessageScope(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	inbox := &InboxService{customerRepo: customers}
	profile := &CustomerProfileService{custRepo: customers}
	mining := &Service{custRepo: customers}
	for _, account := range []string{"", "0", " default ", "UNKNOWN", strings.Repeat("甲", 65)} {
		message := personalWechatInbound(account)
		inbox.ensureCustomerFromHub(ctx, &message)
		_, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
		assert.Error(t, err, "账号 %q 不可用于建档", account)
	}
	message := personalWechatInbound("101")
	inbox.ensureCustomerFromHub(tenant.WithSystemScope(ctx), &message)
	inbox.ensureCustomerFromHub(t.Context(), &message)
	_, err := mining.resolveLeadCycleCustomer(ctx, repository.LeadAnalysisIdentity{CanonicalAccountID: 901, GroupCode: message.GroupCode, AccountID: "102"}, &message)
	assert.Error(t, err)
	message.TenantID = 8
	inbox.ensureCustomerFromHub(ctx, &message)
	_, err = profile.resolveProfileCustomer(ctx, 7, &message, 901)
	assert.Error(t, err)
	for _, tenantID := range []uint{7, 8} {
		var count int64
		require.NoError(t, database.WithContext(tenant.OnlyTenant(t.Context(), tenantID)).Model(&model.Customer{}).Count(&count).Error)
		assert.Zero(t, count)
	}
}

func TestPersonalWechatArchiveCannotReplaceOriginalAccount(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	clues := repository.NewClueRepositoryWithDB(database)
	clue := &model.Clue{TenantID: 7, SourceChannel: "personal_wx", SourceAccountID: "101", Status: "new"}
	require.NoError(t, clues.Create(ctx, clue))
	service := NewLeadClueArchiveService()
	input := LeadClueArchiveInput{ClueID: clue.ID, SourceAccountID: "102", Identifiers: identity.Identifiers{PersonalWXOpenID: "同名甲"}}
	_, err := service.Archive(ctx, input)
	assert.Error(t, err)
	stored, err := clues.GetByID(ctx, clue.ID)
	require.NoError(t, err)
	assert.Equal(t, "101", stored.SourceAccountID)
	assert.Empty(t, stored.CustomerID)
	input.SourceAccountID = ""
	input.SourceChannel = "qq"
	_, err = service.Archive(ctx, input)
	assert.Error(t, err)
	input.SourceChannel = ""
	result, err := service.Archive(ctx, input)
	require.NoError(t, err)
	stored, err = clues.GetByID(ctx, clue.ID)
	require.NoError(t, err)
	assert.JSONEq(t, `{"sender_id":"同名甲"}`, stored.UserInfo)
	_, err = service.Archive(ctx, LeadClueArchiveInput{ClueID: clue.ID, Identifiers: identity.Identifiers{PersonalWXOpenID: "另一位"}})
	assert.Error(t, err)
	message := personalWechatInbound("101")
	profile := &CustomerProfileService{custRepo: repository.NewCustomerRepository()}
	resolved, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	require.Equal(t, result.CustomerID, resolved.ID)
	message.AccountID = "102"
	other, err := profile.resolveProfileCustomer(ctx, 7, &message, 902)
	require.NoError(t, err)
	require.NotEqual(t, resolved.ID, other.ID)
	_, err = service.Archive(ctx, LeadClueArchiveInput{ClueID: clue.ID, CustomerID: other.ID})
	require.Error(t, err)
	other.Email = "other@example.com"
	require.NoError(t, profile.custRepo.Update(ctx, other))
	input.Identifiers.Email = other.Email
	_, err = service.Archive(ctx, input)
	require.Error(t, err)
	stored, err = clues.GetByID(ctx, clue.ID)
	require.NoError(t, err)
	require.Equal(t, resolved.ID, stored.CustomerID)
	require.Equal(t, resolved.UnifiedID, stored.OneID)
}

func TestPersonalWechatArchiveUsesStoredSender(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{}, &model.OperationLog{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	clues := repository.NewClueRepositoryWithDB(database)
	clue := &model.Clue{TenantID: 7, SourceChannel: "personal_wx", SourceAccountID: "101", Status: "new",
		Account: "lead:901:demand", UserInfo: `{"sender_id":"同名甲"}`}
	require.NoError(t, clues.Create(ctx, clue))
	service := NewLeadClueArchiveService()
	profile := &CustomerProfileService{custRepo: repository.NewCustomerRepository()}
	message := personalWechatInbound("101")
	correct, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	message.SenderID = "另一位"
	other, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	for _, input := range []LeadClueArchiveInput{
		{ClueID: clue.ID, CustomerID: other.ID},
		{ClueID: clue.ID, Identifiers: identity.Identifiers{PersonalWXOpenID: message.SenderID}},
		{ClueID: clue.ID, CustomerID: correct.ID, UserInfo: model.JSONPayload{"sender_id": message.SenderID}},
		{ClueID: clue.ID, CustomerID: correct.ID, UserInfo: model.JSONPayload{"sender_id": nil}},
		{ClueID: clue.ID, CustomerID: correct.ID, UserInfo: model.JSONPayload{"Sender_ID": message.SenderID}},
	} {
		_, err := service.Archive(ctx, input)
		assert.Error(t, err)
	}
	stored, err := clues.GetByID(ctx, clue.ID)
	require.NoError(t, err)
	assert.Empty(t, stored.CustomerID)
	assert.JSONEq(t, clue.UserInfo, stored.UserInfo)
	var audits int64
	require.NoError(t, database.WithContext(ctx).Model(&model.OperationLog{}).Count(&audits).Error)
	assert.Zero(t, audits)
	result, err := service.Archive(ctx, LeadClueArchiveInput{ClueID: clue.ID, Name: "同名甲"})
	require.NoError(t, err)
	require.Equal(t, correct.ID, result.CustomerID)
	legacy := &model.Clue{TenantID: 7, SourceChannel: "personal_wx", SourceAccountID: "101", Status: "new", Account: "wx_personal:同名甲"}
	require.NoError(t, clues.Create(ctx, legacy))
	result, err = service.Archive(ctx, LeadClueArchiveInput{ClueID: legacy.ID})
	require.NoError(t, err)
	require.Equal(t, correct.ID, result.CustomerID)
	legacy.UserInfo = `{"sender_id":"另一位"}`
	require.NoError(t, clues.UpdateByID(ctx, legacy.ID, map[string]any{"user_info": legacy.UserInfo}))
	_, err = service.Archive(ctx, LeadClueArchiveInput{ClueID: legacy.ID, CustomerID: correct.ID})
	require.Error(t, err)
	assert.Nil(t, personalWechatNotificationCustomer(ctx, profile.custRepo, legacy))
}

func TestPersonalWechatNotificationEnrichmentRequiresMatchingSource(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.Clue{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	legacy := &model.Customer{TenantID: 7, UnifiedID: "personal_wx:同名甲", SourceChannel: "personal_wx", SourceAccountID: "101"}
	require.NoError(t, customers.Create(ctx, legacy))
	clue := &model.Clue{TenantID: 7, Type: ClueTypeLeadMining, SourceChannel: "personal_wx", SourceAccountID: "102",
		Account: "personal_wx:同名甲", Name: "同名甲", OneID: legacy.UnifiedID}
	require.NoError(t, database.WithContext(ctx).Create(clue).Error)
	enrichLeadMiningClueCustomer(ctx, clue)
	clue.OneID = ""
	enrichLeadMiningClueCustomer(ctx, clue)
	assert.Empty(t, clue.OneID)
	stored, err := customers.GetByID(ctx, legacy.ID)
	require.NoError(t, err)
	assert.Nil(t, stored.LastTouchAt)

	profile := &CustomerProfileService{custRepo: customers}
	message := personalWechatInbound("102")
	current, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	clue.Account, clue.UserInfo = "lead:901:demand", `{"sender_id":"同名甲"}`
	clue.CustomerID = current.ID
	enrichLeadMiningClueCustomer(ctx, clue)
	assert.Equal(t, current.UnifiedID, clue.OneID)
	stored, err = customers.GetByID(ctx, current.ID)
	require.NoError(t, err)
	assert.NotNil(t, stored.LastTouchAt)

	notification := &model.Notification{Title: "发现新线索：同名甲"}
	guessed, err := findRecentLeadMiningClueForNotification(ctx, notification)
	require.NoError(t, err)
	assert.Nil(t, guessed)
	notification.Metadata = `{"clue_id":"` + clue.ID + `"}`
	exact, err := findRecentLeadMiningClueForNotification(ctx, notification)
	require.NoError(t, err)
	require.NotNil(t, exact)
	require.Equal(t, clue.ID, exact.ID)
}

func TestPersonalWechatLongSenderDoesNotCollideOnColumnBoundary(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	profile := &CustomerProfileService{custRepo: repository.NewCustomerRepository()}
	message := personalWechatInbound("101")
	message.SenderID = strings.Repeat("甲", 64) + "A"
	first, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	message.SenderID = strings.Repeat("甲", 64) + "B"
	second, err := profile.resolveProfileCustomer(ctx, 7, &message, 901)
	require.NoError(t, err)
	require.NotEqual(t, first.UnifiedID, second.UnifiedID)
	require.LessOrEqual(t, len(first.UnifiedID), 64)
}

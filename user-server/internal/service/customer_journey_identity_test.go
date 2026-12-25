//go:build integration

package service

import (
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCustomerJourneyIdentity_VisitorProfileAndArchivedLeadShareCustomer(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{}, &model.CustomerSession{}, &model.CustomerTagAssignment{}, &model.Clue{}, &model.LeadNotifyOutbox{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	visitor := &VisitorChatService{customerRepo: customers, sessionRepo: repository.NewCustomerSessionRepositoryWithDB(database)}
	session := &model.CustomerSession{
		TenantID: 7, GroupCode: model.PlatformWebEmbed, AccountID: "41", UserID: "demo", SessionID: "web-session",
	}
	previousSession := &model.CustomerSession{
		TenantID: 7, GroupCode: model.PlatformWebEmbed, AccountID: "41", UserID: "demo", SessionID: "web-session-previous",
	}
	require.NoError(t, visitor.sessionRepo.Create(ctx, previousSession))
	require.NoError(t, visitor.sessionRepo.Create(ctx, session))
	require.NoError(t, visitor.ensureVisitorCustomer(ctx, session, ""))
	original, err := customers.GetByUnifiedID(ctx, "visitor:41:demo")
	require.NoError(t, err)
	require.NotNil(t, original, "首次咨询应建立访客档案")
	history, err := visitor.sessionRepo.GetByOneID(ctx, original.UnifiedID)
	require.NoError(t, err)
	require.Len(t, history, 2, "客户 360 应能按档案身份读回当前及历史咨询")
	assert.ElementsMatch(t, []string{previousSession.SessionID, session.SessionID}, []string{history[0].SessionID, history[1].SessionID})

	message := &model.MessageHub{
		ID: 12, TenantID: 7, GroupCode: "web_embed", AccountID: "41", SenderID: "demo", SenderName: "采购经理",
		Direction: "inbound", ConversationID: session.SessionID, MsgID: "visitor:web-session:12", Content: "采购三十盒咖啡，请报价",
		Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel},
	}
	inbox := &InboxService{customerRepo: customers}
	inbox.ensureCustomerFromHub(ctx, message)
	profile := &CustomerProfileService{custRepo: customers, assignmentRepo: repository.NewCustomerTagAssignmentRepositoryWithDB(database)}
	profileCustomer, err := profile.resolveProfileCustomer(ctx, 7, message, 41)
	require.NoError(t, err)
	require.NotNil(t, profileCustomer)
	require.NoError(t, profile.persistTags(ctx, profileCustomer, []customerProfileTag{{Tag: "咖啡采购", Confidence: 0.9}}))

	mining := &Service{
		custRepo: customers, clueRepo: repository.NewClueRepositoryWithDB(database),
		notifier: &leadProcessNotifier{repo: repository.NewLeadNotifyRepository(database)},
	}
	identity := repository.LeadAnalysisIdentity{
		CanonicalAccountID: 41, GroupCode: message.GroupCode, Namespace: AccountNamespaceChannel,
		AccountID: message.AccountID, ConversationID: session.SessionID, Module: "lead",
	}
	require.NoError(t, mining.archiveLeadCycle(ctx, identity, "cycle-journey", leadCycleResult{
		Hub: *message,
		Context: &LeadJudgeContext{ChannelAccountID: 41, AccountID: message.AccountID, GroupCode: message.GroupCode,
			Evidence: NewLeadEvidenceSnapshot([]model.MessageHub{*message})},
		Judgement: &LeadJudgement{IsLead: true, IntentScore: 90, LeadRole: "demand", Summary: "采购咖啡",
			Reason: "客户明确要求报价", EvidenceMsgIDs: model.JSONStrings{message.MsgID}},
	}))
	var clue model.Clue
	require.NoError(t, database.WithContext(ctx).First(&clue).Error)
	var notification model.LeadNotifyOutbox
	require.NoError(t, database.WithContext(ctx).First(&notification).Error)
	stored, err := customers.GetByID(ctx, original.ID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	assert.Equal(t, "采购经理", stored.Name, "收件箱应补全原访客姓名")
	assert.Equal(t, original.ID, profileCustomer.ID, "画像应复用首次咨询的客户")
	assert.Contains(t, model.GetCustomerTags(stored), "咖啡采购", "画像标签应写入原访客档案")
	assert.Equal(t, original.ID, clue.CustomerID, "归档线索应关联原访客")
	assert.Equal(t, stored.UnifiedID, clue.OneID, "归档身份应与客户档案一致")
	assert.Equal(t, original.ID, notification.CustomerID, "通知应指向原访客")
	var count int64
	require.NoError(t, database.WithContext(ctx).Model(&model.Customer{}).Count(&count).Error)
	require.EqualValues(t, 1, count, "咨询、画像和归档后应只有一个客户")
}

func TestCustomerJourneyIdentity_LegacyWebAliasesKeepHistory(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	for _, scenario := range []struct {
		name       string
		legacyKey  string
		channel    string
		leadSource string
	}{
		{name: "旧嵌入式画像", legacyKey: "lm:web_embed:41:demo", channel: "web_embed", leadSource: "41"},
		{name: "旧网页画像经嵌入式入口返回", legacyKey: "lm:web:41:demo", channel: "web", leadSource: "41"},
		{name: "线索使用已解析的渠道账号别名", legacyKey: "visitor:41:demo", channel: "web_embed", leadSource: "cid_coffee"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.Customer{})
			ctx := tenant.OnlyTenant(t.Context(), 7)
			customers := repository.NewCustomerRepository()
			original := &model.Customer{
				TenantID: 7, UnifiedID: scenario.legacyKey, SourceChannel: scenario.channel,
				SourceAccountID: "41", Tags: `["历史采购"]`, SourceConversationID: "first-contact",
			}
			require.NoError(t, customers.Create(ctx, original))
			visitor := &VisitorChatService{customerRepo: customers}
			require.NoError(t, visitor.ensureVisitorCustomer(ctx, &model.CustomerSession{
				TenantID: 7, AccountID: "41", GroupCode: model.PlatformWebEmbed, SessionID: "return-visit",
				UserID: "demo", UserEmail: "buyer@example.test",
			}, ""))
			message := &model.MessageHub{TenantID: 7, GroupCode: "web_embed", AccountID: "41", Direction: "inbound",
				SenderID: "demo", SenderName: "回访客户", ConversationID: "return-visit"}
			inbox := &InboxService{customerRepo: customers}
			inbox.ensureCustomerFromHub(ctx, message)
			profile := &CustomerProfileService{custRepo: customers}
			profileCustomer, err := profile.resolveProfileCustomer(ctx, 7, message, 41)
			require.NoError(t, err)
			require.NotNil(t, profileCustomer)
			message.AccountID = scenario.leadSource
			identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 41, GroupCode: message.GroupCode,
				AccountID: message.AccountID, Namespace: AccountNamespaceChannel, ConversationID: message.ConversationID, Module: "lead"}
			mining := &Service{custRepo: customers}
			leadCustomer, err := mining.resolveLeadCycleCustomer(ctx, identity, message)
			require.NoError(t, err)
			require.NotNil(t, leadCustomer)
			stored, err := customers.GetByID(ctx, original.ID)
			require.NoError(t, err)
			require.NotNil(t, stored)
			assert.Equal(t, "buyer@example.test", stored.Email, "访客留资应补全旧档案")
			assert.Equal(t, "回访客户", stored.Name, "收件箱应补全旧档案")
			assert.Equal(t, "first-contact", stored.SourceConversationID, "回访应保留首次咨询来源")
			assert.Contains(t, model.GetCustomerTags(stored), "历史采购")
			assert.Equal(t, original.ID, profileCustomer.ID, "画像应复用旧档案")
			assert.Equal(t, original.ID, leadCustomer.ID, "线索应复用旧档案")
			var count int64
			require.NoError(t, database.WithContext(ctx).Model(&model.Customer{}).Count(&count).Error)
			require.EqualValues(t, 1, count, "兼容旧别名时不得重复建档")
		})
	}
}

func TestCustomerJourneyIdentity_SameVisitorStaysWithinTenantAndAccount(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{})
	customers := repository.NewCustomerRepository()
	inbox := &InboxService{customerRepo: customers}
	profile := &CustomerProfileService{custRepo: customers}
	mining := &Service{custRepo: customers}
	resolve := func(tenantID uint, accountID string, canonicalID uint) string {
		t.Helper()
		ctx := tenant.OnlyTenant(t.Context(), tenantID)
		message := &model.MessageHub{TenantID: tenantID, GroupCode: "web", AccountID: accountID,
			Direction: "inbound", SenderID: "demo", ConversationID: "common-session",
			Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel}}
		inbox.ensureCustomerFromHub(ctx, message)
		customer, err := customers.GetByUnifiedID(ctx, "visitor:"+accountID+":demo")
		require.NoError(t, err)
		require.NotNil(t, customer)
		require.Equal(t, tenantID, customer.TenantID)
		require.Equal(t, accountID, customer.SourceAccountID)
		profileCustomer, err := profile.resolveProfileCustomer(ctx, tenantID, message, canonicalID)
		require.NoError(t, err)
		require.NotNil(t, profileCustomer)
		leadCustomer, err := mining.resolveLeadCycleCustomer(ctx, repository.LeadAnalysisIdentity{
			CanonicalAccountID: canonicalID, GroupCode: "web", AccountID: accountID, Namespace: AccountNamespaceChannel,
		}, message)
		require.NoError(t, err)
		require.NotNil(t, leadCustomer)
		assert.Equal(t, customer.ID, profileCustomer.ID, "画像客户应属于租户 %d 账号 %s", tenantID, accountID)
		assert.Equal(t, customer.ID, leadCustomer.ID, "线索客户应属于租户 %d 账号 %s", tenantID, accountID)
		return customer.ID
	}
	first := resolve(7, "41", 41)
	require.NotEqual(t, first, resolve(7, "42", 42), "同租户不同账号应独立建档")
	require.NotEqual(t, first, resolve(8, "41", 41), "不同租户相同账号应独立建档")
}

func TestCustomerJourneyIdentity_LegacyKeyCannotOverrideConflictingAccount(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	testutil.NewTestDB(t, &model.Customer{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	customers := repository.NewCustomerRepository()
	other := &model.Customer{TenantID: 7, UnifiedID: "lm:web_embed:41:demo", SourceChannel: "web_embed", SourceAccountID: "42"}
	require.NoError(t, customers.Create(ctx, other))
	message := &model.MessageHub{TenantID: 7, GroupCode: "web_embed", AccountID: "41", Direction: "inbound",
		SenderID: "demo", SenderName: "当前账号访客", Extra: model.JSONMap{"account_namespace": AccountNamespaceChannel}}
	inbox := &InboxService{customerRepo: customers}
	inbox.ensureCustomerFromHub(ctx, message)
	stored, err := customers.GetByID(ctx, other.ID)
	require.NoError(t, err)
	require.NotNil(t, stored)
	require.Empty(t, stored.Name, "收件箱不得把本次咨询补入其他来源账号的档案")
	require.Nil(t, stored.LastTouchAt, "错误账号不得刷新旧档案的触达时间")
	profile := &CustomerProfileService{custRepo: customers}
	profileCustomer, profileErr := profile.resolveProfileCustomer(ctx, 7, message, 41)
	if profileErr == nil {
		require.NotNil(t, profileCustomer)
		assert.NotEqual(t, other.ID, profileCustomer.ID, "旧身份键命中时仍须检查画像所属账号")
	}
	mining := &Service{custRepo: customers}
	leadCustomer, leadErr := mining.resolveLeadCycleCustomer(ctx, repository.LeadAnalysisIdentity{
		CanonicalAccountID: 41, GroupCode: message.GroupCode, AccountID: message.AccountID, Namespace: AccountNamespaceChannel,
	}, message)
	if leadErr == nil {
		require.NotNil(t, leadCustomer)
		assert.NotEqual(t, other.ID, leadCustomer.ID, "旧身份键命中时仍须检查线索所属账号")
	}
}

func TestCustomerJourneyIdentity_ConflictingTenantCannotWriteVisitor(t *testing.T) {
	withTenantMode(t, tenant.ModeOn)
	database := testutil.NewTestDB(t, &model.Customer{})
	ctx := tenant.OnlyTenant(t.Context(), 7)
	message := &model.MessageHub{TenantID: 8, GroupCode: "web_embed", AccountID: "41", Direction: "inbound", SenderID: "demo"}
	inbox := &InboxService{customerRepo: repository.NewCustomerRepository()}
	inbox.ensureCustomerFromHub(ctx, message)
	for _, tenantID := range []uint{7, 8} {
		var count int64
		require.NoError(t, database.WithContext(tenant.OnlyTenant(t.Context(), tenantID)).Model(&model.Customer{}).Count(&count).Error)
		require.Zero(t, count, "消息租户和当前租户冲突时，租户 %d 不应新增访客", tenantID)
	}
}

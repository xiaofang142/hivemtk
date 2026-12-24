package service

import (
	"encoding/json"
	"net/url"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"

	"github.com/stretchr/testify/require"
)

func TestXCRMJointMergeReadsOnlyGrantedAccount(t *testing.T) {
	for _, keepAccount := range []string{"11", "22"} {
		t.Run(keepAccount, func(t *testing.T) {
			database, ctx, first, second := xcrmMergeFixture(t, &model.Company{}, &model.SessionMessage{}, &model.MessageHub{}, &model.Order{})
			for _, customer := range []*model.Customer{first, second} {
				account := customer.SourceAccountID
				customer.SourceChannel, customer.SourceConversationID, customer.SourceMessageID = "qq", "thread-"+account, "original-"+account
				customer.UnifiedID, customer.Industry = "qq:member-"+account, "logistics"
				require.NoError(t, database.WithContext(ctx).Save(customer).Error)
				require.NoError(t, database.WithContext(ctx).Create(&model.MessageHub{TenantID: 1, AccountID: account, GroupCode: "qq", ConversationID: customer.SourceConversationID, MsgID: customer.SourceMessageID, Direction: "inbound", SenderID: "member-" + account, Content: "需求-" + account, SentAt: time.Now().Add(-time.Hour), MsgType: "text"}).Error)
				require.NoError(t, database.WithContext(ctx).Create(&model.CustomerSession{SessionID: "session-" + account, GroupCode: "qq", AccountID: account, UserID: "member-" + account, OneID: customer.UnifiedID, MessageCount: 1}).Error)
				require.NoError(t, database.WithContext(ctx).Create(&model.SessionMessage{SessionID: "session-" + account, Content: "dialog-" + account, SenderType: "visitor", SenderID: "member-" + account, CreatedAt: time.Now()}).Error)
			}
			require.NoError(t, database.WithContext(ctx).Create(&model.Contact{CustomerID: first.ID, Name: "contact-11", ChannelAccountID: ptrUintCRM(11)}).Error)
			require.NoError(t, database.WithContext(ctx).Create(&model.FollowupRecord{CustomerID: first.ID, SourceAccountID: "11", RecordID: "call-11", Content: "note-11", OwnerID: 7}).Error)
			if keepAccount == "22" {
				first, second = second, first
			}
			writer := CustomerDataScope{UserID: 9, RestrictedAccounts: true, AccountIDs: []string{"11", "22"}, AccountRules: []CustomerAccountRule{{AccountID: "11", Role: "writer"}, {AccountID: "22", Role: "writer"}}}
			merges := NewCustomerDedupeService()
			merged, err := merges.Merge(ctx, writer, first.ID, second.ID, "client-name", "manual", "manual")
			require.NoError(t, err)
			reader := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"11"}, AccountRules: []CustomerAccountRule{{AccountID: "11", Role: "viewer", Industries: []string{"logistics"}}}}
			ctx = WithOperator(ctx, Operator{UserID: 7, Username: "staff"})
			profile := setupCustomer360Service(t, database)
			profile.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
			crm := NewCRM360Service()
			crm.SetProfileService(profile)
			view, err := crm.View(ctx, reader, merged.ID)
			require.NoError(t, err)
			require.Len(t, view.Contacts, 1)
			require.Equal(t, "contact-11", view.Contacts[0].Name)
			require.Len(t, view.Sources, 1)
			require.Equal(t, "original-11", view.Source.MessageID)
			public, err := json.Marshal(view)
			require.NoError(t, err)
			for _, hidden := range []string{"original-22", "dialog-22", "qq:member-22", "13801111111", "跟进内容"} {
				require.NotContains(t, string(public), hidden)
			}
			followups, total, err := NewFollowupRecordService().ListScoped(ctx, reader, merged.ID, "", 0, 1, 20)
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.Equal(t, "note-11", followups[0].Content)
			result, err := crm.CrossIndustrySearchWithEntities(ctx, 1, reader, "", "", []string{"customer", "contact"}, 1, 20)
			require.NoError(t, err)
			require.EqualValues(t, 2, result.Total)
			require.Len(t, result.CrossTab, 1)
			require.EqualValues(t, 2, result.CrossTab[0].Count)
			file, err := NewCustomerImportExportService().ExportCustomerFile(ctx, reader, url.Values{"format": {"csv"}, "fields": {"name,phone,source_account_id"}}, NewSeedOnlyDictionaryService())
			require.NoError(t, err)
			require.Equal(t, [][]string{{"name", "phone", "source_account_id"}, {"甲", "", "11"}}, xcrmReadCSV(t, file.FileContent))
			_, err = merges.ListMergeAudit(ctx, reader, merged.ID)
			require.ErrorIs(t, err, ErrCRMCustomerForbidden)
			page, err := profile.GetCustomerCommunications(ctx, merged.ID, reader, CustomerMessageQuery{SourceAccountID: "11"})
			require.NoError(t, err)
			require.Len(t, page.MessageHistory, 2)
			require.Equal(t, "dialog-11", page.MessageHistory[0].Content)
			require.Equal(t, "需求-11", page.MessageHistory[1].Content)
		})
	}
}

func TestXCRMJointWarehouseSearchAfterRevocation(t *testing.T) {
	ctx, database, records, _, scope := xcrmFollowupFixture(t, &model.ServiceProvider{}, &model.Supplier{}, &model.CustomerMerge{}, &model.MessageHub{}, &model.CustomerSession{}, &model.SessionMessage{}, &model.OperationLog{})
	require.NoError(t, database.WithContext(ctx).Model(&model.Customer{}).Where("id = ?", "a").Updates(map[string]any{"source_channel": "qq", "source_message_id": "msg-a", "source_conversation_id": "thread-a", "unified_id": "qq:member-a"}).Error)
	require.NoError(t, database.WithContext(ctx).Model(&model.Customer{}).Where("id = ?", "b").Updates(map[string]any{"name": "合作方", "industry": "shipping"}).Error)
	for _, row := range []any{
		&model.MessageHub{TenantID: 918, AccountID: "21", GroupCode: "qq", ConversationID: "thread-a", MsgID: "msg-a", Direction: "inbound", SenderID: "member-a", Content: "需要海外仓", SentAt: time.Now(), MsgType: "text"},
		&model.CustomerCompanyRelation{TenantID: 918, CompanyID: 2, CustomerID: "b", SourceAccountID: "22"},
		&model.Contact{TenantID: 918, Name: "对接人", CustomerID: "b", ChannelAccountID: ptrUintCRM(22)},
		&model.ServiceProvider{TenantID: 918, Name: "乙方", CustomerID: "b", ChannelAccountID: ptrUintCRM(22), Remark: "海外仓服务"},
	} {
		require.NoError(t, database.WithContext(ctx).Create(row).Error)
	}
	profile := setupCustomer360Service(t, database)
	profile.hubRepo = repository.NewMessageHubRepositoryWithDB(database)
	page, err := profile.GetCustomerCommunications(ctx, "a", scope, CustomerMessageQuery{LocateOrigin: true})
	require.NoError(t, err)
	require.Len(t, page.MessageHistory, 1)
	require.Equal(t, "需要海外仓", page.MessageHistory[0].Content)
	opportunities, err := CustomerOpportunities(ctx, scope, "a", false, 1, 20)
	require.NoError(t, err)
	require.Len(t, opportunities.List, 1)
	crm := NewCRM360Service()
	search := func(want int) {
		t.Helper()
		result, err := crm.CrossIndustrySearchWithEntities(ctx, 918, scope, "海外仓", "shipping", []string{"service_provider"}, 1, 20)
		require.NoError(t, err)
		require.True(t, result.PerType[0].Available)
		require.EqualValues(t, want, result.Total)
		require.Len(t, result.CrossTab, want)
		require.Len(t, result.Items, want)
	}
	search(0)
	scope.AccountIDs = append(scope.AccountIDs, "22")
	scope.AccountRules = append(scope.AccountRules, CustomerAccountRule{AccountID: "22", Role: "viewer", Industries: []string{"shipping"}})
	search(1)
	view, err := crm.View(ctx, scope, "b")
	require.NoError(t, err)
	require.Len(t, view.Contacts, 1)
	require.Len(t, view.Companies, 1)
	record := &model.FollowupRecord{CustomerID: "a", OwnerID: 7, Content: "核对仓储需求", OpportunityRef: opportunities.List[0].ID}
	require.NoError(t, records.CreateScoped(ctx, scope, record))
	scope.AccountIDs = scope.AccountIDs[:1]
	scope.AccountRules = scope.AccountRules[:1]
	search(0)
	_, err = crm.View(ctx, scope, "b")
	require.ErrorIs(t, err, ErrCRMCustomerForbidden)
	saved, err := records.GetScoped(ctx, scope, record.RecordID)
	require.NoError(t, err)
	require.Equal(t, "21", saved.SourceAccountID)
	require.Equal(t, "核对仓储需求", saved.Content)
	require.Nil(t, saved.ContactID)
	require.Nil(t, saved.CompanyID)
}

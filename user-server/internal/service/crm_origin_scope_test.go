package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func TestXCRM01TouchesFollowInboundEventTimes(t *testing.T) {
	setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	service := &Service{custRepo: repository.NewCustomerRepository()}
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: 91}
	start := time.Date(2026, 1, 2, 11, 0, 0, 0, time.UTC)
	hub := &model.MessageHub{TenantID: 1, Direction: "inbound", GroupCode: "sms", AccountID: "A", SenderID: "visitor", ConversationID: "conv-a", MsgID: "first", SentAt: start.Add(6 * time.Hour)}
	var customer *model.Customer
	for _, offset := range []time.Duration{time.Hour, 0, 2 * time.Hour, time.Hour} {
		occurred := start.Add(offset)
		hub.OccurredAt = &occurred
		var err error
		customer, err = service.resolveLeadCycleCustomer(ctx, identity, hub)
		if err != nil {
			t.Fatal(err)
		}
	}
	stored, err := service.custRepo.GetByID(ctx, customer.ID)
	if err != nil || stored.FirstTouchAt == nil || stored.LastTouchAt == nil || !stored.FirstTouchAt.Equal(start) || !stored.LastTouchAt.Equal(start.Add(2*time.Hour)) {
		t.Fatalf("inbound range %v to %v, %v", stored.FirstTouchAt, stored.LastTouchAt, err)
	}
}

func TestXCRM22ActorAndOutcome(t *testing.T) {
	setupMultiEntityDedupeDB(t)
	ctx := WithOperator(tenant.WithTenantID(context.Background(), 1), Operator{UserID: 7, Username: "actual"})
	RecordCRMAction(ctx, CustomerDataScope{UserID: 42, AccountIDs: []string{"A"}}, "export", "batch", "export-1", false, "rows=0")
	rows, count, err := NewOperationLogService().GetAll(ctx, 1, 10, map[string]any{"resource_id": "export-1", "user_id": "7"})
	if err != nil || count != 1 || len(rows) != 1 || rows[0].Username != "actual" || !strings.Contains(rows[0].Detail, `"success":false`) || !strings.Contains(rows[0].Detail, "rows=0") {
		t.Fatalf("trusted audit = %+v, %v", rows, err)
	}
}

func TestXCRM22ArchiveUsesLoggedInActorAndChecksResolvedCustomer(t *testing.T) {
	database, ctx, customer, other := xcrmMergeFixture(t)
	archive := NewClueArchiveService()
	scope := CustomerDataScope{UserID: 9, OperatorName: "登录员工", RestrictedAccounts: true, AccountIDs: []string{"11"}, AccountRules: []CustomerAccountRule{{AccountID: "11", Role: "viewer"}}}
	input := ArchiveClueInput{ClueID: "source", CustomerID: customer.ID, OwnerUserID: 53, Summary: "private-note", EvidenceJSON: "private-evidence"}
	if _, err := archive.ArchiveClueAndLinkCustomer(ctx, scope, input); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("viewer archive = %v", err)
	}
	scope.AccountRules[0].Role = "writer"
	input.CustomerID = ""
	input.Identifiers.Phone = other.Phone
	if _, err := archive.ArchiveClueAndLinkCustomer(ctx, scope, input); !errors.Is(err, ErrCRMCustomerForbidden) {
		t.Fatalf("foreign identity archive = %v", err)
	}
	input.CustomerID, input.Identifiers.Phone = customer.ID, ""
	if _, err := archive.ArchiveClueAndLinkCustomer(ctx, scope, input); err != nil {
		t.Fatal(err)
	}
	var logs []model.OperationLog
	if err := database.WithContext(ctx).Where("action = ?", "clue_archive_link_customer").Find(&logs).Error; err != nil {
		t.Fatal(err)
	}
	if len(logs) != 1 || logs[0].UserID != 9 || logs[0].Username != "登录员工" || strings.Contains(logs[0].Detail, "private-") || !strings.Contains(logs[0].Detail, `"owner_user_id":53`) {
		t.Fatalf("archive audit = %+v", logs)
	}
}

func TestXCRM01InboundPreservesAccountsAndMergedIdentity(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	customers := repository.NewCustomerRepository()
	inbox := &InboxService{customerRepo: customers}
	hub := &model.MessageHub{TenantID: 1, Direction: "inbound", GroupCode: "tiktok", AccountID: "A", SenderID: "one", SenderName: "original", ConversationID: "left", MsgID: "left-message", SentAt: time.Now().UTC().Truncate(time.Second)}
	inbox.ensureCustomerFromHub(ctx, hub)
	hub.AccountID, hub.SenderName, hub.ConversationID, hub.MsgID = "B", "second", "right", "right-message"
	inbox.ensureCustomerFromHub(ctx, hub)
	var stored model.Customer
	if err := database.First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	origins, err := repository.CRMCustomerOrigins(ctx, &stored)
	if err != nil || len(origins) != 2 || origins[0].SourceAccountID != "A" || origins[1].SourceAccountID != "B" || origins[1].SourceMessageID != hub.MsgID || origins[1].Name != "second" {
		t.Fatalf("wrong accounts %+v %v", origins, err)
	}
	primary := model.Customer{TenantID: 1, ID: "primary", UnifiedID: "another", SourceAccountID: "C"}
	if err := repository.SaveCRMOrigins(ctx, &primary, &stored); err != nil {
		t.Fatal(err)
	}
	if err := database.Create(&primary).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.Delete(&stored).Error; err != nil {
		t.Fatal(err)
	}
	hub.SentAt = hub.SentAt.Add(time.Hour)
	inbox.ensureCustomerFromHub(ctx, hub)
	reloaded, err := customers.GetByID(ctx, primary.ID)
	if err != nil || reloaded.LastTouchAt == nil || !reloaded.LastTouchAt.Equal(hub.SentAt) {
		t.Fatalf("secondary inbound did not update master: %+v %v", reloaded, err)
	}
}

func TestXCRM22LogObjectFilter(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	for _, id := range []string{"import-1", "import-2"} {
		if err := database.Create(&model.OperationLog{TenantID: 1, UserID: 7, Module: "crm", Action: "import", Resource: "batch", ResourceID: id}).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, count, err := NewOperationLogService().GetAll(ctx, 1, 10, map[string]any{"resource": "batch", "resource_id": "import-2"})
	if err != nil || count != 1 || len(rows) != 1 || rows[0].ResourceID != "import-2" {
		t.Fatalf("matching logs = %d, %v", count, err)
	}
}

func TestXCRM01ScopedOriginsInEitherMergeDirection(t *testing.T) {
	for _, primaryAccount := range []string{"A", "B"} {
		t.Run(primaryAccount, func(t *testing.T) {
			database := setupMultiEntityDedupeDB(t)
			ctx := tenant.WithTenantID(context.Background(), 1)
			permission := NewCustomerPermissionService()
			reader := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"A"}, AccountRules: []CustomerAccountRule{{AccountID: "A", Industries: []string{"logistics"}}}}
			first := model.Customer{ID: "a-record", TenantID: 1, UnifiedID: "first", Name: "Visible", SourceChannel: "wechat", SourceAccountID: "A", SourceMessageID: "msg-a", Industry: "logistics", Tags: `["warehouse"]`}
			second := model.Customer{ID: "b-record", TenantID: 1, UnifiedID: "second", Name: "Hidden", SourceAccountID: "B", SourceMessageID: "msg-b", Phone: "15500000002", Industry: "home"}
			origins := []model.Customer{first, second}
			master := first
			if primaryAccount == "B" {
				master = second
				origins[0], origins[1] = second, first
			}
			master.Phone = second.Phone
			if err := database.Create(&master).Error; err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(origins)
			if err != nil {
				t.Fatal(err)
			}
			if err := database.Model(&master).Update("crm_origins", string(encoded)).Error; err != nil {
				t.Fatal(err)
			}
			check := func(c *model.Customer) {
				t.Helper()
				public, err := json.Marshal(c)
				if err != nil || c.ID != master.ID || c.SourceAccountID != "A" || c.Name != first.Name || c.Phone != "" || c.SourceMessageID != "msg-a" || strings.Contains(string(public), "msg-b") {
					t.Fatalf("unexpected visible origin %s: %v", public, err)
				}
			}
			visible, err := permission.GetByIDScoped(ctx, reader, master.ID)
			if err != nil {
				t.Fatal(err)
			}
			check(visible)
			rows, total, err := permission.ListScoped(ctx, reader, repository.CustomerScopeFilter{Keyword: "Visible"})
			if err != nil || total != 1 || len(rows) != 1 {
				t.Fatalf("visible customers = %d, %v", total, err)
			}
			check(rows[0])
			if err := database.AutoMigrate(&model.SessionMessage{}, &model.Order{}, &model.CustomerCompanyRelation{}, &model.Company{}); err != nil {
				t.Fatal(err)
			}
			for _, account := range []string{"A", "B"} {
				if err := database.Create(&model.CustomerSession{TenantID: 1, AccountID: account, GroupCode: "wechat", SessionID: "session-" + account, OneID: master.UnifiedID, UserID: "user-" + account, LastMessage: "last-" + account, MessageCount: 7}).Error; err != nil {
					t.Fatal(err)
				}
				company := model.Company{TenantID: 1, Name: "company-" + account}
				if err := database.Create(&company).Error; err != nil {
					t.Fatal(err)
				}
				if err := database.Create(&model.CustomerCompanyRelation{TenantID: 1, CustomerID: master.ID, CompanyID: company.ID, SourceAccountID: account}).Error; err != nil {
					t.Fatal(err)
				}
			}
			profile := setupCustomer360Service(t, database)
			profile.companyRepo = repository.NewCompanyRepository()
			profile.permission = &customer360JourneyPermissions{CustomerPermissionService: permission, scope: reader}
			detail, err := profile.GetCustomer360ByCustomerIDScoped(ctx, reader, master.ID)
			if err != nil {
				t.Fatal(err)
			}
			list, count, err := profile.GetCustomerListScoped(ctx, 1, 20, nil, reader.UserID)
			if err != nil || count != 1 {
				t.Fatalf("360 list %d, %v", count, err)
			}
			for _, view := range []*Customer360DTO{detail, list[master.ID]} {
				if view == nil || view.BasicInfo.UserName != first.Name || view.BasicInfo.UserPhone != "" || view.SessionStats.TotalMessages != 7 || len(view.SessionHistory) != 1 || view.SessionHistory[0].SessionID != "session-A" || len(view.CompanyRelations) != 1 || view.CompanyRelations[0].CompanyName != "company-A" {
					t.Fatalf("unexpected 360 projection %+v", view)
				}
			}
			_, total, err = permission.ListScoped(ctx, reader, repository.CustomerScopeFilter{Keyword: second.Phone})
			if total != 0 || err != nil {
				t.Fatalf("hidden phone matched %d, %v", total, err)
			}
			reader.AccountIDs = nil
			if _, err := permission.GetByIDScoped(ctx, reader, master.ID); !errors.Is(err, ErrCRMCustomerForbidden) {
				t.Fatalf("revoked access = %v", err)
			}
		})
	}
}

func TestXCRM04EntityScopeUsesEachOriginalIndustry(t *testing.T) {
	ctx := tenant.WithTenantID(context.Background(), 1)
	primary := &model.Customer{TenantID: 1, ID: "one", SourceAccountID: "11", Industry: "logistics"}
	secondary := &model.Customer{TenantID: 1, ID: "two", SourceAccountID: "22", Industry: "home"}
	if err := repository.SaveCRMOrigins(ctx, primary, secondary); err != nil {
		t.Fatal(err)
	}
	reader := CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"11", "22"}, AccountRules: []CustomerAccountRule{{AccountID: "11", Industries: []string{"logistics"}}, {AccountID: "22", Industries: []string{"logistics"}}}}
	permission := NewCustomerPermissionService()
	visible, err := permission.visibleCustomerOrigin(ctx, reader, primary)
	if err != nil {
		t.Fatal(err)
	}
	filter := permission.EntityAccountFilter(reader, visible)
	if !filter.RestrictedAccounts || filter.AllowUnassigned || len(filter.AccountIDs) != 1 || filter.AccountIDs[0] != 11 {
		t.Fatalf("incorrect industry pair: %+v", filter)
	}
	reader.AccountRules[1].Industries = []string{"home"}
	filter = permission.EntityAccountFilter(reader, visible)
	if len(filter.AccountIDs) != 2 {
		t.Fatalf("missing visible source: %+v", filter)
	}
}

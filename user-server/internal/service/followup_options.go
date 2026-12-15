package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type FollowupChoice[T uint | int64 | string] struct {
	ID   T      `json:"id"`
	Name string `json:"name"`
}

type FollowupOptions struct {
	Accounts      []string                 `json:"accounts"`
	Owners        []FollowupChoice[uint]   `json:"owners"`
	Companies     []FollowupChoice[int64]  `json:"companies"`
	Contacts      []FollowupChoice[int64]  `json:"contacts"`
	Opportunities []FollowupChoice[string] `json:"opportunities"`
	Reminders     []*Reminder              `json:"reminders"`
}

func (s *FollowupRecordService) validateOwner(ctx context.Context, scope CustomerDataScope, owner uint) error {
	if owner == 0 || !followupOwnerAllowed(scope, owner) {
		return ErrFollowupForbidden
	}
	if owner == scope.UserID {
		return nil
	}
	owners, err := repository.FollowupOwners(ctx, owner)
	if err != nil {
		return err
	}
	if len(owners) != 1 {
		return ErrFollowupForbidden
	}
	return nil
}

func (s *FollowupRecordService) validateRecord(ctx context.Context, scope CustomerDataScope, record *model.FollowupRecord) error {
	if err := normalizeOpportunity(record); err != nil {
		return err
	}
	origins, err := s.origins(ctx, scope, record.CustomerID, true)
	if err != nil {
		return err
	}
	origin, ok := origins.match(record.SourceAccountID)
	if !ok {
		return ErrFollowupForbidden
	}
	record.SourceAccountID = origin.SourceAccountID
	if err := s.validateOwner(ctx, scope, record.OwnerID); err != nil {
		return err
	}
	if record.CompanyID != nil {
		choices, err := s.companyChoices(ctx, scope, record.CustomerID, origin.SourceAccountID, len(origins.all) == 1)
		if err != nil {
			return err
		}
		found := false
		for _, choice := range choices {
			if choice.ID == *record.CompanyID {
				found = true
				break
			}
		}
		if !found {
			return ErrFollowupForbidden
		}
	}
	if record.ContactID != nil {
		contact, err := s.contacts.GetByID(ctx, *record.ContactID)
		if err != nil || contact == nil || contact.TenantID != tenant.WriteTenantID(ctx) || contact.CustomerID != record.CustomerID || contact.DeletedAt != nil || !s.contactMatches(ctx, scope, origin.SourceAccountID, contact, len(origins.all) == 1) {
			return ErrFollowupForbidden
		}
	}
	if record.OpportunityRef != "" {
		opportunities, err := followupOpportunityChoices(ctx, scope, record.CustomerID, origin.SourceAccountID)
		if err != nil {
			return err
		}
		for _, opportunity := range opportunities {
			if opportunity.ID == record.OpportunityRef {
				return nil
			}
		}
		return ErrFollowupForbidden
	}
	return nil
}

func followupOpportunityChoices(ctx context.Context, scope CustomerDataScope, customerID, account string) ([]FollowupChoice[string], error) {
	choices := []FollowupChoice[string]{}
	for page := 1; ; page++ {
		result, err := CustomerOpportunities(ctx, scope, customerID, false, page, 100)
		if err != nil {
			return nil, err
		}
		for _, row := range result.List {
			if row.SourceAccountID == account {
				choices = append(choices, FollowupChoice[string]{ID: row.ID, Name: row.Code})
			}
		}
		if page*100 >= result.Total {
			return choices, nil
		}
	}
}

func (s *FollowupRecordService) contactMatches(ctx context.Context, scope CustomerDataScope, account string, contact *model.Contact, single bool) bool {
	if contact.ChannelAccountID == nil || *contact.ChannelAccountID == 0 {
		return single
	}
	id := fmt.Sprint(*contact.ChannelAccountID)
	if id == account {
		return true
	}
	for _, rule := range scope.AccountRules {
		if rule.AccountID == id && containsCRMString(rule.SourceAccountIDs, account) {
			return true
		}
	}
	if scope.AllAccounts {
		if reader, ok := s.permission.accountRepo.(repository.CRMAccountReferenceReader); ok {
			refs, err := reader.GetCRMSourceReferences(ctx, contact.TenantID, []uint{*contact.ChannelAccountID})
			return err == nil && containsCRMString(refs[*contact.ChannelAccountID], account)
		}
	}
	return false
}

func (s *FollowupRecordService) companyChoices(ctx context.Context, scope CustomerDataScope, customerID, account string, single bool) ([]FollowupChoice[int64], error) {
	relations, err := s.companies.ListRelationsByCustomer(ctx, customerID)
	if err != nil {
		return nil, err
	}
	choices := []FollowupChoice[int64]{}
	seen := make(map[int64]bool)
	for _, relation := range relations {
		if seen[relation.CompanyID] || relation.SourceAccountID != account && !(single && relation.SourceAccountID == "") {
			continue
		}
		company, err := s.companies.GetByID(ctx, relation.CompanyID)
		if err != nil {
			return nil, err
		}
		if company == nil || company.DeletedAt != nil || company.TenantID != tenant.WriteTenantID(ctx) {
			continue
		}
		if !scope.AllAccounts {
			if len(scope.Industries) > 0 && company.Industry != "" && !containsCRMString(scope.Industries, company.Industry) {
				continue
			}
			if (scope.OnlyOwned || scope.OwnerUserID != 0) && (company.OwnerUserID == nil || !followupOwnerAllowed(scope, *company.OwnerUserID)) {
				continue
			}
		}
		seen[company.ID] = true
		choices = append(choices, FollowupChoice[int64]{ID: company.ID, Name: company.Name})
	}
	return choices, nil
}

func (s *FollowupRecordService) Options(ctx context.Context, scope CustomerDataScope, customerID, account string) (FollowupOptions, error) {
	var options FollowupOptions
	origins, err := s.origins(ctx, scope, customerID, true)
	if err != nil {
		return options, err
	}
	options.Accounts = origins.accounts()
	if len(options.Accounts) == 0 {
		return options, nil
	}
	if account == "" {
		account = options.Accounts[0]
	}
	_, ok := origins.match(account)
	if !ok {
		return options, ErrFollowupForbidden
	}
	owners, err := repository.FollowupOwners(ctx, 0)
	if err != nil {
		return options, err
	}
	for _, owner := range owners {
		if !followupOwnerAllowed(scope, owner.ID) {
			continue
		}
		name := strings.TrimSpace(owner.RealName)
		if name == "" {
			name = owner.Username
		}
		options.Owners = append(options.Owners, FollowupChoice[uint]{ID: owner.ID, Name: name})
	}
	single := len(origins.all) == 1
	options.Companies, err = s.companyChoices(ctx, scope, customerID, account, single)
	if err != nil {
		return options, err
	}
	for page := 1; ; page++ {
		contacts, total, err := s.contacts.ListByCustomer(ctx, customerID, page, 100)
		if err != nil {
			return options, err
		}
		for _, contact := range contacts {
			if s.contactMatches(ctx, scope, account, contact, single) {
				options.Contacts = append(options.Contacts, FollowupChoice[int64]{ID: contact.ID, Name: contact.Name})
			}
		}
		if len(contacts) < 100 || int64(page*100) >= total {
			break
		}
	}
	options.Opportunities, err = followupOpportunityChoices(ctx, scope, customerID, account)
	if err != nil {
		return options, err
	}
	plans, err := repository.FollowupPlans(ctx, customerID, "")
	if err != nil {
		return options, err
	}
	admin := followupAdmin(scope, owners)
	for i := range plans {
		plan := &plans[i]
		if !admin && plan.OwnerID != fmt.Sprint(scope.UserID) {
			continue
		}
		if plan.SourceAccountID != account && !(single && plan.SourceAccountID == "") {
			continue
		}
		options.Reminders = append(options.Reminders, rowToReminder(plan))
	}
	return options, nil
}

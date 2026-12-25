package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/sourcechannel"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type CustomerOpportunity struct {
	ID              string  `json:"id"`
	Code            string  `json:"code"`
	CustomerID      string  `json:"customer_id,omitempty"`
	ClueID          string  `json:"clue_id,omitempty"`
	SourceAccountID string  `json:"source_account_id,omitempty"`
	MatchBasis      string  `json:"match_basis,omitempty"`
	Reason          string  `json:"reason,omitempty"`
	Stage           string  `json:"stage,omitempty"`
	Status          string  `json:"status,omitempty"`
	Amount          float64 `json:"amount,omitempty"`
	Currency        string  `json:"currency,omitempty"`
}

type CustomerOpportunityPage struct {
	List         []CustomerOpportunity `json:"list"`
	Total        int                   `json:"total"`
	Pending      []CustomerOpportunity `json:"pending"`
	PendingCount int                   `json:"pending_count"`
	Page         int                   `json:"page"`
	PageSize     int                   `json:"page_size"`
	CanReview    bool                  `json:"can_review"`
}

func customerCommercePage(page, size int) (int, int) {
	if size <= 0 || size > 100 {
		size = 50
	}
	if page < 1 || page > int(^uint(0)>>1)/size {
		page = 1
	}
	return page, size
}

func commerceOrigins(ctx context.Context, scope CustomerDataScope, customerID string) ([]model.Customer, error) {
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
		return nil, errCustomer360TenantRequired
	}
	if scope.UserID == 0 || (!scope.AllAccounts && !scope.RestrictedAccounts && len(scope.AccountRules) == 0) {
		return nil, ErrCRMCustomerForbidden
	}
	if strings.TrimSpace(customerID) == "" {
		return nil, ErrCustomerNotFound
	}
	row, err := repository.NewCRMCustomerRepository().GetByIDScoped(ctx, customerID)
	if err != nil {
		return nil, err
	}
	if row.MergedIntoID != "" {
		return nil, ErrCRMCustomerForbidden
	}
	origins, err := repository.CRMCustomerOrigins(ctx, row)
	if err != nil {
		return nil, err
	}
	permissions := &CustomerPermissionService{}
	for _, origin := range origins {
		if permissions.CanAccess(scope, &origin) {
			return origins, nil
		}
	}
	return nil, ErrCRMCustomerForbidden
}

type opportunityOrigin struct {
	masterID string
	origin   *model.Customer
}

type opportunityIdentities struct {
	customers map[string][]opportunityOrigin
	oneIDs    map[string][]opportunityOrigin
	origins   map[string][]model.Customer
	clues     map[string]model.Clue
}

func (index opportunityIdentities) add(masterID string, origins []model.Customer) {
	index.origins[masterID] = origins
	for i := range origins {
		origin := &origins[i]
		identity := opportunityOrigin{masterID: masterID, origin: origin}
		index.customers[origin.ID] = append(index.customers[origin.ID], identity)
		if origin.UnifiedID != "" {
			index.oneIDs[origin.UnifiedID] = append(index.oneIDs[origin.UnifiedID], identity)
		}
	}
}

func (index opportunityIdentities) resolve(row model.Opportunity, target string, scope CustomerDataScope) (CustomerOpportunity, bool) {
	result := CustomerOpportunity{ID: row.ID, Code: row.Code}
	clue, hasClue := index.clues[row.ClueID]
	if row.ClueID != "" && !hasClue {
		result.Reason = "missing_clue"
	}
	permissions := &CustomerPermissionService{}
	matched := false
	for _, key := range []struct {
		value   string
		matches []opportunityOrigin
	}{
		{row.CustomerID, index.customers[row.CustomerID]}, {row.OneID, index.oneIDs[row.OneID]},
		{clue.CustomerID, index.customers[clue.CustomerID]}, {clue.OneID, index.oneIDs[clue.OneID]},
	} {
		if key.value == "" {
			continue
		}
		if len(key.matches) == 0 {
			result.Reason = "unmatched_identity"
			continue
		}
		if target == "" {
			return result, false
		}
		for _, match := range key.matches {
			if match.masterID == target {
				matched = true
			} else {
				if !permissions.CanAccess(scope, match.origin) {
					return result, false
				}
				result.Reason = "identity_conflict"
			}
		}
	}
	if !matched {
		if result.Reason == "" {
			result.Reason = "missing_identity"
		}
		return result, target == ""
	}
	origins := index.origins[target]
	var source *model.Customer
	for i := range origins {
		origin := &origins[i]
		if clue.SourceAccountID != "" && origin.SourceAccountID != clue.SourceAccountID ||
			clue.SourceChannel != "" && !sourcechannel.Matches(origin.SourceChannel, clue.SourceChannel) {
			continue
		}
		if row.CustomerID != "" && row.CustomerID != target && row.CustomerID != origin.ID ||
			clue.CustomerID != "" && clue.CustomerID != target && clue.CustomerID != origin.ID ||
			row.OneID != "" && row.OneID != origin.UnifiedID ||
			clue.OneID != "" && clue.OneID != origin.UnifiedID && clue.OneID != origins[0].UnifiedID {
			continue
		}
		if !permissions.CanAccess(scope, origin) {
			return result, false
		}
		if source != nil {
			result.Reason = "source_conflict"
		}
		source = origin
	}
	if source == nil {
		if result.Reason == "" {
			result.Reason = "source_conflict"
		}
		return result, scope.AllAccounts
	}
	if result.Reason != "" {
		return result, true
	}
	result.CustomerID, result.ClueID = target, row.ClueID
	result.SourceAccountID = source.SourceAccountID
	result.Status, result.Stage, result.Currency, result.Amount = row.Status, row.Stage, row.Currency, row.Amount
	switch {
	case row.CustomerID != "":
		result.MatchBasis = "customer_id"
	case hasClue:
		result.MatchBasis = "clue_id"
	default:
		result.MatchBasis = "one_id"
	}
	return result, true
}

func CustomerOpportunities(ctx context.Context, scope CustomerDataScope, customerID string, unmatched bool, page, size int) (*CustomerOpportunityPage, error) {
	if _, ok := tenant.FromContext(ctx); !ok || tenant.IsSystemScope(ctx) {
		return nil, errCustomer360TenantRequired
	}
	if unmatched && (!scope.AllAccounts || scope.UserID == 0 || customerID != "") {
		return nil, ErrCRMCustomerForbidden
	}
	index := opportunityIdentities{
		customers: map[string][]opportunityOrigin{}, oneIDs: map[string][]opportunityOrigin{},
		origins: map[string][]model.Customer{}, clues: map[string]model.Clue{},
	}
	var customerIDs, oneIDs []string
	if !unmatched {
		origins, err := commerceOrigins(ctx, scope, customerID)
		if err != nil {
			return nil, err
		}
		for _, origin := range origins {
			customerIDs = append(customerIDs, origin.ID)
			if origin.UnifiedID != "" {
				oneIDs = append(oneIDs, origin.UnifiedID)
			}
		}
	}
	rows, clues, err := repository.CRMOpportunityCandidates(ctx, customerIDs, oneIDs, unmatched)
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 {
		customers, err := repository.CRMOpportunityCustomers(ctx, rows, clues)
		if err != nil {
			return nil, err
		}
		for i := range customers {
			origins, err := repository.CRMCustomerOrigins(ctx, &customers[i])
			if err != nil {
				return nil, err
			}
			index.add(customers[i].ID, origins)
		}
	}
	for _, clue := range clues {
		index.clues[clue.ID] = clue
	}
	page, size = customerCommercePage(page, size)
	result := &CustomerOpportunityPage{List: []CustomerOpportunity{}, Pending: []CustomerOpportunity{}, Page: page, PageSize: size, CanReview: scope.AllAccounts}
	for _, row := range rows {
		item, visible := index.resolve(row, customerID, scope)
		if !visible {
			continue
		}
		if item.Reason != "" {
			if result.PendingCount/size == page-1 {
				result.Pending = append(result.Pending, item)
			}
			result.PendingCount++
		} else {
			if result.Total/size == page-1 {
				result.List = append(result.List, item)
			}
			result.Total++
		}
	}
	return result, nil
}

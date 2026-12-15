package service

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

func (s *CompanyService) writableSource(ctx context.Context, scope CustomerDataScope, customer *model.Customer, accountID string) (string, error) {
	if customer == nil || customer.MergedIntoID != "" || !scope.AllAccounts && len(scope.AccountRules) == 0 && len(scope.AccountIDs) == 0 {
		return "", ErrCRMCustomerForbidden
	}
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		visible, err := s.permission.visibleCustomerOrigin(ctx, scope, customer)
		if err != nil {
			return "", err
		}
		accountID = visible.SourceAccountID
	}
	origins, err := repository.CRMCustomerOrigins(ctx, customer)
	if err != nil {
		return "", err
	}
	if accountID == "" && len(origins) > 1 {
		return "", ErrCRMCustomerForbidden
	}
	for i := range origins {
		origin := &origins[i]
		if origin.SourceAccountID == accountID && s.permission.AllowsWrite(scope, accountID, origin.Industry, custOwnerID(0, origin)) {
			return accountID, nil
		}
	}
	return "", ErrCRMCustomerForbidden
}

func (s *CompanyService) UpsertRelation(ctx context.Context, rel *model.CustomerCompanyRelation) error {
	return s.UpsertRelationScoped(ctx, CustomerDataScope{AllAccounts: true}, rel)
}

func (s *CompanyService) UpsertRelationScoped(ctx context.Context, scope CustomerDataScope, rel *model.CustomerCompanyRelation) error {
	if rel == nil || strings.TrimSpace(rel.CustomerID) == "" || rel.CompanyID <= 0 || utf8.RuneCountInString(rel.RelationType) > 32 {
		return ErrInvalidCompany
	}
	rel.RelationType = strings.TrimSpace(rel.RelationType)
	if rel.RelationType == "" {
		rel.RelationType = "primary"
	}
	return s.repo.WithCompanyCustomer(ctx, rel.CustomerID, func(txCtx context.Context, customer *model.Customer) error {
		accountID, err := s.writableSource(txCtx, scope, customer, rel.SourceAccountID)
		if err != nil {
			return err
		}
		if _, err := s.GetByIDScoped(txCtx, scope, rel.CompanyID); err != nil {
			return err
		}
		if !scope.AllAccounts {
			links, err := s.repo.ListRelationsByCustomer(txCtx, customer.ID)
			if err != nil {
				return err
			}
			for _, link := range links {
				target := link.CompanyID == rel.CompanyID && link.RelationType == rel.RelationType
				if !target && !(link.IsPrimary && rel.IsPrimary) {
					continue
				}
				if link.SourceAccountID == "" && customer.CRMOrigins != "" && customer.CRMOrigins != "[]" {
					return ErrCRMCustomerForbidden
				}
				if _, err := s.writableSource(txCtx, scope, customer, link.SourceAccountID); err != nil {
					return err
				}
				if !target {
					if _, err := s.GetByIDScoped(txCtx, scope, link.CompanyID); err != nil {
						return err
					}
				}
			}
		}
		rel.SourceAccountID = accountID
		if err := s.repo.UpsertRelation(txCtx, rel); errors.Is(err, repository.ErrCompanyRelationSource) {
			return ErrCRMCustomerForbidden
		} else {
			return err
		}
	})
}

func (s *CompanyService) DeleteRelationScoped(ctx context.Context, scope CustomerDataScope, customerID string, relationID int64) error {
	if strings.TrimSpace(customerID) == "" || relationID <= 0 {
		return ErrInvalidCompany
	}
	return s.repo.WithCompanyCustomer(ctx, customerID, func(txCtx context.Context, customer *model.Customer) error {
		filter := s.companyFilter(scope, "")
		filter.CustomerID = customerID
		links, err := s.repo.ListScopedRelations(txCtx, filter)
		if err != nil {
			return err
		}
		for _, link := range links {
			if link.ID != relationID {
				continue
			}
			if _, err := s.writableSource(txCtx, scope, customer, link.SourceAccountID); err != nil {
				return err
			}
			return s.repo.DeleteRelation(txCtx, customerID, relationID)
		}
		return ErrCRMCustomerForbidden
	})
}

func (s *CompanyService) ListRelationsByCustomer(ctx context.Context, customerID string) ([]*model.CustomerCompanyRelation, error) {
	return s.ListRelationsByCustomerScoped(ctx, CustomerDataScope{AllAccounts: true}, customerID)
}

func (s *CompanyService) ListRelationsByCompany(ctx context.Context, companyID int64) ([]*model.CustomerCompanyRelation, error) {
	return s.ListRelationsByCompanyScoped(ctx, CustomerDataScope{AllAccounts: true}, companyID)
}

func (s *CompanyService) ListRelationsByCustomerScoped(ctx context.Context, scope CustomerDataScope, customerID string) ([]*model.CustomerCompanyRelation, error) {
	if strings.TrimSpace(customerID) == "" {
		return nil, ErrInvalidCompany
	}
	if _, err := s.permission.GetByIDScoped(ctx, scope, customerID); err != nil {
		return nil, err
	}
	filter := s.companyFilter(scope, "")
	filter.CustomerID = customerID
	return s.repo.ListScopedRelations(ctx, filter)
}

func (s *CompanyService) ListRelationsByCompanyScoped(ctx context.Context, scope CustomerDataScope, companyID int64) ([]*model.CustomerCompanyRelation, error) {
	if _, err := s.GetByIDScoped(ctx, scope, companyID); err != nil {
		return nil, err
	}
	filter := s.companyFilter(scope, "")
	filter.ID = companyID
	return s.repo.ListScopedRelations(ctx, filter)
}

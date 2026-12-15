package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var ErrInvalidCompany = errors.New("公司或客户关系参数无效")

type CompanyService struct {
	repo       repository.CompanyRepository
	permission *CustomerPermissionService
	dictionary crmBusinessDictReader
}

type CompanyListFilter struct {
	Keyword         string
	Industry        string
	Tag             string
	CustomerID      string
	SourceAccountID string
	Page            int
	PageSize        int
}

type CompanyUpdate struct {
	Name        string  `json:"name"`
	Domain      *string `json:"domain"`
	Industry    *string `json:"industry"`
	Region      *string `json:"region"`
	Size        *string `json:"size"`
	Tags        *string `json:"tags"`
	Metadata    string  `json:"metadata"`
	OwnerUserID *uint   `json:"owner_user_id"`
}

func NewCompanyService(repo repository.CompanyRepository) *CompanyService {
	return &CompanyService{repo: repo, permission: NewCustomerPermissionService(), dictionary: NewCRMBusinessDictionaryService()}
}

func NewCompanyServiceDefault() *CompanyService {
	return NewCompanyService(repository.NewCompanyRepository())
}

func (s *CompanyService) Scope(ctx context.Context, userID uint) CustomerDataScope {
	scope, err := s.permission.Resolve(ctx, userID)
	if err != nil {
		return CustomerDataScope{UserID: userID, RestrictedAccounts: true}
	}
	return scope
}

func (s *CompanyService) companyFilter(scope CustomerDataScope, sourceAccountID string) repository.CompanyFilter {
	filter := repository.CompanyFilter{}
	if !scope.AllAccounts || sourceAccountID != "" {
		customers := repository.CustomerScopeFilter{ExcludeMerged: true, OwnerUserID: scope.OwnerUserID}
		if sourceAccountID != "" {
			customers.SourceAccountIDs = crmSearchAccountRefs(scope, sourceAccountID)
		}
		if !scope.AllAccounts && (s.permission == nil || len(scope.AccountIDs) == 0 && len(scope.AccountRules) == 0) {
			customers.DenyAll = true
		} else {
			customers = s.permission.ToFilter(scope, customers)
		}
		filter.Customers = &customers
		filter.OwnerUserID = customers.OwnerUserID
	}
	return filter
}

func (s *CompanyService) List(ctx context.Context, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	return s.repo.List(ctx, keyword, page, pageSize)
}

func (s *CompanyService) ListScoped(ctx context.Context, scope CustomerDataScope, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	return s.ListFiltered(ctx, scope, CompanyListFilter{Keyword: keyword, Page: page, PageSize: pageSize})
}

func (s *CompanyService) ListFiltered(ctx context.Context, scope CustomerDataScope, input CompanyListFilter) ([]*model.Company, int64, error) {
	filter := s.companyFilter(scope, strings.TrimSpace(input.SourceAccountID))
	filter.Keyword = strings.TrimSpace(input.Keyword)
	filter.Tag = strings.TrimSpace(input.Tag)
	filter.CustomerID = strings.TrimSpace(input.CustomerID)
	filter.Page, filter.PageSize = input.Page, input.PageSize
	industries, err := CRMIndustryFilterValues(ctx, s.dictionary, input.Industry)
	if err != nil {
		return nil, 0, err
	}
	filter.Industries = industries
	return s.repo.ListFiltered(ctx, filter)
}

func (s *CompanyService) GetByID(ctx context.Context, id int64) (*model.Company, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *CompanyService) GetByIDScoped(ctx context.Context, scope CustomerDataScope, id int64) (*model.Company, error) {
	if id <= 0 {
		return nil, ErrInvalidCompany
	}
	if scope.AllAccounts {
		return s.repo.GetByID(ctx, id)
	}
	filter := s.companyFilter(scope, "")
	filter.ID, filter.PageSize = id, 1
	companies, _, err := s.repo.ListFiltered(ctx, filter)
	if err != nil {
		return nil, err
	}
	if len(companies) == 0 {
		return nil, ErrCRMCustomerForbidden
	}
	return companies[0], nil
}

func (s *CompanyService) normalizeCompany(ctx context.Context, scope CustomerDataScope, company, previous *model.Company) error {
	if company == nil || strings.TrimSpace(company.Name) == "" {
		return ErrInvalidCompany
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || company.TenantID != 0 && company.TenantID != tid {
		return ErrCRMCustomerForbidden
	}
	company.TenantID = tid
	company.Name = strings.TrimSpace(company.Name)
	company.DeletedAt = nil
	if previous == nil {
		previous = &model.Company{}
		if scope.UserID > 0 {
			company.CreatedBy = &scope.UserID
			if company.OwnerUserID == nil || *company.OwnerUserID == 0 {
				company.OwnerUserID = &scope.UserID
			}
		}
	}
	if scope.UserID > 0 {
		company.UpdatedBy = &scope.UserID
	}
	if company.Metadata == "" {
		company.Metadata = "{}"
	}
	if !json.Valid([]byte(company.Metadata)) {
		return ErrInvalidCompany
	}
	industry, err := NormalizeCRMClassification(ctx, s.dictionary, CRMDictIndustry, company.Industry, previous.Industry)
	if err != nil {
		return err
	}
	company.Industry = industry
	company.Tags = model.NormalizeCRMTags(company.Tags)
	if !scope.AllAccounts {
		if company.OwnerUserID != nil && *company.OwnerUserID != scope.UserID && (previous.OwnerUserID == nil || *company.OwnerUserID != *previous.OwnerUserID) {
			return ErrCRMCustomerForbidden
		}
		if len(scope.Industries) > 0 && company.Industry != "" && !containsCRMString(scope.Industries, company.Industry) {
			return ErrCRMCustomerForbidden
		}
	}
	return nil
}

func (s *CompanyService) Create(ctx context.Context, company *model.Company) error {
	return s.CreateScoped(ctx, CustomerDataScope{AllAccounts: true}, company)
}

func (s *CompanyService) CreateScoped(ctx context.Context, scope CustomerDataScope, company *model.Company) error {
	return s.CreateLinked(ctx, scope, company, "", "")
}

func (s *CompanyService) CreateLinked(ctx context.Context, scope CustomerDataScope, company *model.Company, customerID, source string) error {
	customerID = strings.TrimSpace(customerID)
	if err := s.normalizeCompany(ctx, scope, company, nil); err != nil {
		return err
	}
	if customerID == "" {
		if !scope.AllAccounts {
			return ErrCRMCustomerForbidden
		}
		return s.repo.Create(ctx, company)
	}
	return s.repo.WithCompanyCustomer(ctx, customerID, func(txCtx context.Context, customer *model.Customer) error {
		accountID, err := s.writableSource(txCtx, scope, customer, source)
		if err != nil {
			return err
		}
		if err := s.repo.Create(txCtx, company); err != nil {
			return err
		}
		return s.repo.UpsertRelation(txCtx, &model.CustomerCompanyRelation{CustomerID: customerID, CompanyID: company.ID, SourceAccountID: accountID})
	})
}

func (s *CompanyService) UpdateScoped(ctx context.Context, scope CustomerDataScope, id int64, update CompanyUpdate) (*model.Company, error) {
	if id <= 0 || strings.TrimSpace(update.Name) == "" {
		return nil, ErrInvalidCompany
	}
	var updated *model.Company
	err := s.repo.WithCompanyForUpdate(ctx, id, func(txCtx context.Context, previous *model.Company) error {
		if err := s.checkCompanyWrite(txCtx, scope, previous, false); err != nil {
			return err
		}
		changes, err := s.companyChanges(txCtx, scope, previous, update)
		if err != nil {
			return err
		}
		updated, err = s.repo.Update(txCtx, id, changes)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *CompanyService) companyChanges(ctx context.Context, scope CustomerDataScope, previous *model.Company, update CompanyUpdate) (map[string]any, error) {
	company := *previous
	company.Name = update.Name
	if update.Industry != nil {
		company.Industry = *update.Industry
	}
	if update.Tags != nil {
		company.Tags = *update.Tags
	}
	if update.Metadata != "" {
		company.Metadata = update.Metadata
	}
	if update.OwnerUserID != nil {
		company.OwnerUserID = update.OwnerUserID
	}
	if err := s.normalizeCompany(ctx, scope, &company, previous); err != nil {
		return nil, err
	}
	changes := map[string]any{"name": company.Name}
	for column, value := range map[string]*string{"domain": update.Domain, "region": update.Region, "size": update.Size} {
		if value != nil {
			changes[column] = *value
		}
	}
	if update.Industry != nil {
		changes["industry"] = company.Industry
	}
	if update.Tags != nil {
		changes["tags"] = company.Tags
	}
	if update.Metadata != "" {
		changes["metadata"] = company.Metadata
	}
	if update.OwnerUserID != nil {
		changes["owner_user_id"] = *company.OwnerUserID
	}
	if scope.UserID > 0 {
		changes["updated_by"] = scope.UserID
	}
	return changes, nil
}

func (s *CompanyService) checkCompanyWrite(ctx context.Context, scope CustomerDataScope, company *model.Company, requireAllSources bool) error {
	if scope.AllAccounts {
		return nil
	}
	filter := s.companyFilter(scope, "")
	if filter.Customers.DenyAll || filter.OwnerUserID > 0 && (company.OwnerUserID == nil || *company.OwnerUserID != filter.OwnerUserID) {
		return ErrCRMCustomerForbidden
	}
	sources, err := s.repo.ListCompanySources(ctx, company.ID)
	if err != nil {
		return err
	}
	allowed := false
	for _, source := range sources {
		if source.CustomerID == "" || !s.permission.AllowsWrite(scope, source.SourceAccountID, source.Industry, source.OwnerUserID) {
			if requireAllSources {
				return ErrCRMCustomerForbidden
			}
			continue
		}
		allowed = true
	}
	if !allowed {
		return ErrCRMCustomerForbidden
	}
	return nil
}

func (s *CompanyService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func (s *CompanyService) DeleteScoped(ctx context.Context, scope CustomerDataScope, id int64) error {
	if id <= 0 {
		return ErrInvalidCompany
	}
	return s.repo.WithCompanyForUpdate(ctx, id, func(txCtx context.Context, company *model.Company) error {
		if err := s.checkCompanyWrite(txCtx, scope, company, true); err != nil {
			return err
		}
		return s.Delete(txCtx, id)
	})
}

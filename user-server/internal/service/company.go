package service

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type CompanyService struct {
	repo       repository.CompanyRepository
	permission *CustomerPermissionService
}

func NewCompanyService(repo repository.CompanyRepository) *CompanyService {
	return &CompanyService{repo: repo, permission: NewCustomerPermissionService()}
}

func NewCompanyServiceDefault() *CompanyService {
	return NewCompanyService(repository.NewCompanyRepository())
}

func (s *CompanyService) Create(ctx context.Context, c *model.Company) error {
	return s.CreateScoped(ctx, CustomerDataScope{AllAccounts: true}, c)
}

func (s *CompanyService) CreateScoped(ctx context.Context, scope CustomerDataScope, c *model.Company) error {
	if c == nil || strings.TrimSpace(c.Name) == "" {
		return errors.New("公司名称不能为空")
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		if t, ok := tenant.FromContext(ctx); ok {
			tid = t
		}
	}
	if tid > 0 {
		if c.TenantID != 0 && c.TenantID != tid {
			return ErrCRMCustomerForbidden
		}
		c.TenantID = tid
	}
	if !scope.AllAccounts {
		if c.Industry != "" && len(scope.Industries) > 0 && !containsCRMString(scope.Industries, c.Industry) {
			return ErrCRMCustomerForbidden
		}
		if c.OwnerUserID != nil {
			if scope.OnlyOwned && *c.OwnerUserID != scope.UserID {
				return ErrCRMCustomerForbidden
			}
			if scope.OwnerUserID > 0 && *c.OwnerUserID != scope.OwnerUserID {
				return ErrCRMCustomerForbidden
			}
		}
	}
	return s.repo.Create(ctx, c)
}

type CompanyUpdate struct {
	Name        string  `json:"name"`
	Domain      *string `json:"domain"`
	Industry    *string `json:"industry"`
	Region      *string `json:"region"`
	Size        *string `json:"size"`
	Metadata    string  `json:"metadata"`
	OwnerUserID *uint   `json:"owner_user_id"`
	Source      string  `json:"source"`
	SourceRef   string  `json:"source_ref"`
}

func (s *CompanyService) GetByID(ctx context.Context, id int64) (*model.Company, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *CompanyService) List(ctx context.Context, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	return s.repo.List(ctx, keyword, page, pageSize)
}

func (s *CompanyService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}

func (s *CompanyService) UpsertRelation(ctx context.Context, rel *model.CustomerCompanyRelation) error {
	if rel == nil || rel.CustomerID == "" || rel.CompanyID == 0 {
		return errors.New("客户公司关系参数无效")
	}
	if rel.RelationType == "" {
		rel.RelationType = "primary"
	}
	return s.repo.UpsertRelation(ctx, rel)
}

func (s *CompanyService) ListRelationsByCustomer(ctx context.Context, customerID string) ([]*model.CustomerCompanyRelation, error) {
	if strings.TrimSpace(customerID) == "" {
		return nil, errors.New("customer_id 不能为空")
	}
	return s.repo.ListRelationsByCustomer(ctx, customerID)
}

func (s *CompanyService) ListRelationsByCompany(ctx context.Context, companyID int64) ([]*model.CustomerCompanyRelation, error) {
	if companyID <= 0 {
		return nil, errors.New("company_id 无效")
	}
	return s.repo.ListRelationsByCompany(ctx, companyID)
}

func (s *CompanyService) companyFilter(scope CustomerDataScope) (*repository.CustomerScopeFilter, error) {
	if scope.AllAccounts {
		return nil, nil
	}
	if s.permission == nil {
		return nil, ErrCRMCustomerForbidden
	}
	filter := s.permission.ToFilter(scope, repository.CustomerScopeFilter{OwnerUserID: scope.OwnerUserID})
	return &filter, nil
}

func (s *CompanyService) ListScoped(ctx context.Context, scope CustomerDataScope, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	filter, err := s.companyFilter(scope)
	if err != nil {
		return nil, 0, err
	}
	return s.repo.ListScoped(ctx, filter, keyword, page, pageSize)
}

func (s *CompanyService) GetByIDScoped(ctx context.Context, scope CustomerDataScope, id int64) (*model.Company, error) {
	filter, err := s.companyFilter(scope)
	if err != nil {
		return nil, err
	}
	if filter != nil {
		visible, err := s.repo.IsVisible(ctx, *filter, id)
		if err != nil {
			return nil, err
		}
		if !visible {
			return nil, ErrCRMCustomerForbidden
		}
	}
	return s.repo.GetByID(ctx, id)
}

func (s *CompanyService) customerScoped(ctx context.Context, scope CustomerDataScope, customerID string) error {
	if scope.AllAccounts {
		return nil
	}
	if s.permission == nil {
		return ErrCRMCustomerForbidden
	}
	_, err := s.permission.GetByIDScoped(ctx, scope, customerID)
	return err
}

func (s *CompanyService) UpsertRelationScoped(ctx context.Context, scope CustomerDataScope, rel *model.CustomerCompanyRelation) error {
	if rel == nil || rel.CustomerID == "" || rel.CompanyID == 0 {
		return errors.New("客户公司关系参数无效")
	}
	if rel.RelationType == "" {
		rel.RelationType = "primary"
	}
	if err := s.customerScoped(ctx, scope, rel.CustomerID); err != nil {
		return err
	}
	if _, err := s.GetByIDScoped(ctx, scope, rel.CompanyID); err != nil {
		return err
	}
	return s.repo.UpsertRelation(ctx, rel)
}

func (s *CompanyService) ListRelationsByCustomerScoped(ctx context.Context, scope CustomerDataScope, customerID string) ([]*model.CustomerCompanyRelation, error) {
	if err := s.customerScoped(ctx, scope, customerID); err != nil {
		return nil, err
	}
	filter, err := s.companyFilter(scope)
	if err != nil {
		return nil, err
	}
	return s.repo.ListRelationsByCustomerScoped(ctx, filter, customerID)
}

func (s *CompanyService) ListRelationsByCompanyScoped(ctx context.Context, scope CustomerDataScope, companyID int64) ([]*model.CustomerCompanyRelation, error) {
	if _, err := s.GetByIDScoped(ctx, scope, companyID); err != nil {
		return nil, err
	}
	rels, err := s.repo.ListRelationsByCompany(ctx, companyID)
	if err != nil {
		return nil, err
	}
	out := make([]*model.CustomerCompanyRelation, 0, len(rels))
	for _, rel := range rels {
		if scope.AllAccounts || s.customerScoped(ctx, scope, rel.CustomerID) == nil {
			out = append(out, rel)
		}
	}
	return out, nil
}

func (s *CompanyService) Scope(ctx context.Context, userID uint) CustomerDataScope {
	if s.permission == nil {
		s.permission = NewCustomerPermissionService()
	}
	scope, _ := s.permission.Resolve(ctx, userID)
	return scope
}

func (s *CompanyService) UpdateScoped(ctx context.Context, scope CustomerDataScope, id int64, update CompanyUpdate) (*model.Company, error) {
	if id <= 0 || strings.TrimSpace(update.Name) == "" {
		return nil, errors.New("公司编号和名称不能为空")
	}
	if _, err := s.GetByIDScoped(ctx, scope, id); err != nil {
		return nil, err
	}
	changes := map[string]any{"name": update.Name}
	for column, value := range map[string]*string{
		"domain": update.Domain, "industry": update.Industry, "region": update.Region, "size": update.Size,
	} {
		if value != nil {
			changes[column] = *value
		}
	}
	if update.Metadata != "" {
		changes["metadata"] = update.Metadata
	}
	if update.Source != "" {
		changes["source"] = update.Source
	}
	if update.SourceRef != "" {
		changes["source_ref"] = update.SourceRef
	}
	if update.OwnerUserID != nil {
		changes["owner_user_id"] = *update.OwnerUserID
	}
	if scope.UserID > 0 {
		changes["updated_by"] = scope.UserID
	}
	return s.repo.Update(ctx, id, changes)
}

func (s *CompanyService) DeleteScoped(ctx context.Context, scope CustomerDataScope, id int64) error {
	if _, err := s.GetByIDScoped(ctx, scope, id); err != nil {
		return err
	}
	return s.Delete(ctx, id)
}

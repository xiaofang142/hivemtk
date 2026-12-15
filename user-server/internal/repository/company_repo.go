package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CompanyRepository interface {
	Create(ctx context.Context, company *model.Company) error
	Update(ctx context.Context, id int64, changes map[string]any) (*model.Company, error)
	GetByID(ctx context.Context, id int64) (*model.Company, error)
	List(ctx context.Context, keyword string, page, pageSize int) ([]*model.Company, int64, error)
	ListScoped(ctx context.Context, filter *CustomerScopeFilter, keyword string, page, pageSize int) ([]*model.Company, int64, error)
	IsVisible(ctx context.Context, filter CustomerScopeFilter, id int64) (bool, error)
	Delete(ctx context.Context, id int64) error
	UpsertRelation(ctx context.Context, rel *model.CustomerCompanyRelation) error
	ListRelationsByCustomer(ctx context.Context, customerID string) ([]*model.CustomerCompanyRelation, error)
	ListRelationsByCustomerScoped(ctx context.Context, filter *CustomerScopeFilter, customerID string) ([]*model.CustomerCompanyRelation, error)
	ListRelationsByCompany(ctx context.Context, companyID int64) ([]*model.CustomerCompanyRelation, error)
}

type companyRepository struct{}

func NewCompanyRepository() CompanyRepository { return &companyRepository{} }

func (r *companyRepository) db(ctx context.Context) *gorm.DB {
	return dbFromCtx(ctx)
}

func (r *companyRepository) Create(ctx context.Context, company *model.Company) error {
	if company == nil {
		return errors.New("company is nil")
	}
	if company.TenantID == 0 {
		company.TenantID = tenant.WriteTenantID(ctx)
	}
	return r.db(ctx).Create(company).Error
}

func (r *companyRepository) Update(ctx context.Context, id int64, changes map[string]any) (*model.Company, error) {
	var updated model.Company
	result := r.db(ctx).Model(&updated).Clauses(clause.Returning{}).
		Where("id = ? AND tenant_id = ?", id, tenant.WriteTenantID(ctx)).Updates(changes)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &updated, nil
}

func (r *companyRepository) GetByID(ctx context.Context, id int64) (*model.Company, error) {
	tid := tenant.WriteTenantID(ctx)
	var c model.Company
	err := r.db(ctx).Where("id = ? AND tenant_id = ?", id, tid).First(&c).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *companyRepository) List(ctx context.Context, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	return r.ListScoped(ctx, nil, keyword, page, pageSize)
}

func (r *companyRepository) visibleCompanies(ctx context.Context, filter *CustomerScopeFilter) *gorm.DB {
	tenantID := tenant.WriteTenantID(ctx)
	companies := r.db(ctx).Model(&model.Company{}).Where("tenant_id = ?", tenantID)
	if filter == nil {
		return companies
	}
	customers := r.db(ctx).Model(&model.Customer{}).Where("tenant_id = ?", tenantID)
	customerIDs := applyCustomerScope(customers, *filter).Select("id")
	companyIDs := r.db(ctx).Model(&model.CustomerCompanyRelation{}).
		Where("tenant_id = ? AND deleted_at IS NULL", tenantID).
		Where("customer_id IN (?)", customerIDs).Select("company_id")
	if filter.OwnerUserID > 0 {
		companies = companies.Where("owner_user_id = ?", filter.OwnerUserID)
	}
	return companies.Where("id IN (?)", companyIDs)
}

func (r *companyRepository) IsVisible(ctx context.Context, filter CustomerScopeFilter, id int64) (bool, error) {
	var count int64
	err := r.visibleCompanies(ctx, &filter).Where("id = ?", id).Count(&count).Error
	return count > 0, err
}

func (r *companyRepository) ListScoped(ctx context.Context, filter *CustomerScopeFilter, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	q := r.visibleCompanies(ctx, filter)
	if keyword != "" {
		like := "%" + keyword + "%"
		q = q.Where("name ILIKE ? OR domain ILIKE ? OR industry ILIKE ?", like, like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []*model.Company
	if err := q.Order("updated_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *companyRepository) Delete(ctx context.Context, id int64) error {
	tid := tenant.WriteTenantID(ctx)
	res := r.db(ctx).Where("id = ? AND tenant_id = ?", id, tid).Delete(&model.Company{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *companyRepository) UpsertRelation(ctx context.Context, rel *model.CustomerCompanyRelation) error {
	if rel == nil {
		return errors.New("relation is nil")
	}
	if rel.TenantID == 0 {
		rel.TenantID = tenant.WriteTenantID(ctx)
	}
	return r.db(ctx).Transaction(func(tx *gorm.DB) error {
		if rel.IsPrimary {
			if err := tx.Model(&model.CustomerCompanyRelation{}).
				Where("tenant_id = ? AND customer_id = ? AND is_primary = ? AND deleted_at IS NULL", rel.TenantID, rel.CustomerID, true).
				Updates(map[string]any{"is_primary": false}).Error; err != nil {
				return err
			}
			if err := tx.Model(&model.Customer{}).
				Where("tenant_id = ? AND id = ?", rel.TenantID, rel.CustomerID).
				Update("company_id", rel.CompanyID).Error; err != nil {
				return err
			}
		}
		var existing model.CustomerCompanyRelation
		err := tx.Where("tenant_id=? AND customer_id=? AND company_id=? AND relation_type=? AND deleted_at IS NULL",
			rel.TenantID, rel.CustomerID, rel.CompanyID, rel.RelationType).First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			row := &model.CustomerCompanyRelation{
				TenantID: rel.TenantID, CustomerID: rel.CustomerID, CompanyID: rel.CompanyID,
				RelationType: rel.RelationType, IsPrimary: rel.IsPrimary,
				Source: rel.Source, SourceRef: rel.SourceRef,
			}
			if createErr := tx.Create(row).Error; createErr != nil {
				if !isActiveCompanyRelationConflict(createErr) {
					return createErr
				}
				return tx.Model(&model.CustomerCompanyRelation{}).
					Where("tenant_id=? AND customer_id=? AND company_id=? AND relation_type=? AND deleted_at IS NULL",
						rel.TenantID, rel.CustomerID, rel.CompanyID, rel.RelationType).
					Updates(customerCompanyRelationUpdates(rel)).Error
			}
			rel.ID = row.ID
			return nil
		}
		if err != nil {
			return err
		}
		rel.ID = existing.ID
		return tx.Model(&model.CustomerCompanyRelation{}).
			Where("id = ?", existing.ID).Updates(customerCompanyRelationUpdates(rel)).Error
	})
}

func customerCompanyRelationUpdates(rel *model.CustomerCompanyRelation) map[string]any {
	return map[string]any{
		"is_primary": rel.IsPrimary,
		"source":     gorm.Expr("COALESCE(NULLIF(?, ''), source)", rel.Source),
		"source_ref": gorm.Expr("COALESCE(NULLIF(?, ''), source_ref)", rel.SourceRef),
		"updated_at": time.Now(),
	}
}

func isActiveCompanyRelationConflict(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "23505") && strings.Contains(msg, "uk_ccr_active")
}

func (r *companyRepository) ListRelationsByCustomer(ctx context.Context, customerID string) ([]*model.CustomerCompanyRelation, error) {
	return r.ListRelationsByCustomerScoped(ctx, nil, customerID)
}

func (r *companyRepository) ListRelationsByCustomerScoped(ctx context.Context, filter *CustomerScopeFilter, customerID string) ([]*model.CustomerCompanyRelation, error) {
	tid := tenant.WriteTenantID(ctx)
	var items []*model.CustomerCompanyRelation
	relations := r.db(ctx).Where("tenant_id = ? AND customer_id = ? AND deleted_at IS NULL", tid, customerID)
	if filter != nil {
		relations = relations.Where("company_id IN (?)", r.visibleCompanies(ctx, filter).Select("id"))
	}
	err := relations.Order("is_primary DESC, updated_at DESC").Find(&items).Error
	return items, err
}

func (r *companyRepository) ListRelationsByCompany(ctx context.Context, companyID int64) ([]*model.CustomerCompanyRelation, error) {
	tid := tenant.WriteTenantID(ctx)
	var items []*model.CustomerCompanyRelation
	err := r.db(ctx).Where("tenant_id = ? AND company_id = ? AND deleted_at IS NULL", tid, companyID).
		Order("is_primary DESC, updated_at DESC").Find(&items).Error
	return items, err
}

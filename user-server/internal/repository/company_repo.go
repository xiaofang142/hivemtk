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

type CompanyFilter struct {
	Keyword     string
	Tag         string
	Industries  []string
	ID          int64
	OwnerUserID uint
	Customers   *CustomerScopeFilter
	CustomerID  string
	Page        int
	PageSize    int
}

type CompanyRelationSource struct {
	RelationID      int64
	CustomerID      string
	SourceAccountID string
	Industry        string
	OwnerUserID     uint
}

var ErrCompanyRelationSource = errors.New("公司关系来源不匹配")

type CompanyRepository interface {
	Create(ctx context.Context, company *model.Company) error
	Update(ctx context.Context, id int64, changes map[string]any) (*model.Company, error)
	GetByID(ctx context.Context, id int64) (*model.Company, error)
	List(ctx context.Context, keyword string, page, pageSize int) ([]*model.Company, int64, error)
	ListFiltered(ctx context.Context, filter CompanyFilter) ([]*model.Company, int64, error)
	Delete(ctx context.Context, id int64) error
	UpsertRelation(ctx context.Context, rel *model.CustomerCompanyRelation) error
	DeleteRelation(ctx context.Context, customerID string, relationID int64) error
	ListScopedRelations(ctx context.Context, filter CompanyFilter) ([]*model.CustomerCompanyRelation, error)
	WithCompanyForUpdate(ctx context.Context, id int64, fn func(context.Context, *model.Company) error) error
	ListCompanySources(ctx context.Context, id int64) ([]CompanyRelationSource, error)
	WithCompanyCustomer(ctx context.Context, customerID string, fn func(context.Context, *model.Customer) error) error
	ListRelationsByCustomer(ctx context.Context, customerID string) ([]*model.CustomerCompanyRelation, error)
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
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || (company.TenantID != 0 && company.TenantID != tid) {
		return gorm.ErrRecordNotFound
	}
	company.TenantID = tid
	return r.db(ctx).Create(company).Error
}

func (r *companyRepository) Update(ctx context.Context, id int64, changes map[string]any) (*model.Company, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || id <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var updated model.Company
	result := r.db(ctx).Model(&updated).Clauses(clause.Returning{}).
		Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tid).
		Select("name", "domain", "industry", "region", "tags", "size", "metadata", "owner_user_id", "updated_by", "updated_at").Updates(changes)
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
	if tid == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	query := r.db(ctx).Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tid)
	if ctx.Value(txContextKey{}) != nil {
		query = query.Clauses(clause.Locking{Strength: "SHARE", Options: "NOWAIT"})
	}
	err := query.First(&c).Error
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *companyRepository) List(ctx context.Context, keyword string, page, pageSize int) ([]*model.Company, int64, error) {
	return r.ListFiltered(ctx, CompanyFilter{Keyword: keyword, Page: page, PageSize: pageSize})
}

func (r *companyRepository) WithCompanyForUpdate(ctx context.Context, id int64, fn func(context.Context, *model.Company) error) error {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || id <= 0 {
		return gorm.ErrRecordNotFound
	}
	return r.db(ctx).Transaction(func(tx *gorm.DB) error {
		var company model.Company
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND deleted_at IS NULL", tid, id).First(&company).Error; err != nil {
			return err
		}
		return fn(context.WithValue(ctx, txContextKey{}, tx), &company)
	})
}

const companySourceMatch = `JOIN (?) AS visible ON visible.id = links.customer_id AND
	((links.source_account_id <> '' AND links.source_account_id = visible.source_account_id) OR
	 (COALESCE(links.source_account_id, '') = '' AND visible.origin_order = 0))`

func (r *companyRepository) ListCompanySources(ctx context.Context, id int64) ([]CompanyRelationSource, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || id <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	sources := scopedCustomerSources(ctx, CustomerScopeFilter{ExcludeMerged: true}).
		Select("customers.id, customers.source_account_id, customers.industry, customers.owner_user_id, customers.origin_order")
	var rows []CompanyRelationSource
	err := r.db(ctx).Model(&model.CustomerCompanyRelation{}).Table("customer_company_relations AS links").
		Select("links.id AS relation_id, visible.id AS customer_id, visible.source_account_id, visible.industry, visible.owner_user_id").
		Joins("LEFT "+companySourceMatch, sources).
		Where("links.tenant_id = ? AND links.company_id = ? AND links.deleted_at IS NULL", tid, id).Find(&rows).Error
	return rows, err
}

func (r *companyRepository) scopedLinks(ctx context.Context, filter CompanyFilter) *gorm.DB {
	customers := CustomerScopeFilter{ExcludeMerged: true}
	if filter.Customers != nil {
		customers = *filter.Customers
	}
	customers.ExcludeMerged = true
	sources := scopedCustomerSources(ctx, customers).Select("customers.id, customers.source_account_id, customers.name, customers.origin_order")
	links := r.db(ctx).Model(&model.CustomerCompanyRelation{}).Table("customer_company_relations AS links").
		Joins(companySourceMatch, sources).
		Where("links.tenant_id = ? AND links.deleted_at IS NULL", tenant.WriteTenantID(ctx))
	if filter.CustomerID != "" {
		links = links.Where("links.customer_id = ?", filter.CustomerID)
	}
	if filter.ID > 0 {
		links = links.Where("links.company_id = ?", filter.ID)
	}
	return links
}

func (r *companyRepository) ListScopedRelations(ctx context.Context, filter CompanyFilter) ([]*model.CustomerCompanyRelation, error) {
	if tenant.WriteTenantID(ctx) == 0 || (filter.ID <= 0 && filter.CustomerID == "") {
		return nil, gorm.ErrRecordNotFound
	}
	links := r.scopedLinks(ctx, filter).
		Joins("JOIN companies ON companies.tenant_id = links.tenant_id AND companies.id = links.company_id AND companies.deleted_at IS NULL").
		Select("DISTINCT ON (links.id) links.*, visible.name AS customer_name, companies.name AS company_name").
		Order("links.id, visible.origin_order")
	if filter.OwnerUserID > 0 {
		links = links.Where("companies.owner_user_id = ?", filter.OwnerUserID)
	}
	var rows []*model.CustomerCompanyRelation
	err := r.db(ctx).Table("(?) AS customer_company_relations", links).
		Order("is_primary DESC, updated_at DESC, id DESC").Find(&rows).Error
	return rows, err
}

func (r *companyRepository) ListFiltered(ctx context.Context, filter CompanyFilter) ([]*model.Company, int64, error) {
	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return nil, 0, gorm.ErrRecordNotFound
	}
	q := r.db(ctx).Model(&model.Company{}).Where("tenant_id = ? AND deleted_at IS NULL", tid)
	if filter.ID > 0 {
		q = q.Where("id = ?", filter.ID)
	}
	if filter.OwnerUserID > 0 {
		q = q.Where("owner_user_id = ?", filter.OwnerUserID)
	}
	if filter.Customers != nil || filter.CustomerID != "" {
		q = q.Where("id IN (?)", r.scopedLinks(ctx, filter).Select("links.company_id"))
	}
	if filter.Keyword != "" {
		like := "%" + filter.Keyword + "%"
		q = q.Where("(name ILIKE ? OR domain ILIKE ? OR industry ILIKE ?)", like, like, like)
	}
	if len(filter.Industries) > 0 {
		q = q.Where("industry IN ?", filter.Industries)
	}
	if filter.Tag != "" {
		q = q.Where(`EXISTS (SELECT 1 FROM jsonb_array_elements_text(COALESCE(NULLIF(companies.tags, ''), '[]')::jsonb) AS label WHERE lower(label) = lower(?))`, filter.Tag)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 || int64(page-1) > (total-1)/int64(pageSize) {
		return []*model.Company{}, total, nil
	}
	if filter.ID > 0 && ctx.Value(txContextKey{}) != nil {
		q = q.Clauses(clause.Locking{Strength: "SHARE", Options: "NOWAIT"})
	}
	var items []*model.Company
	if err := q.Order("updated_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (r *companyRepository) Delete(ctx context.Context, id int64) error {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || id <= 0 {
		return gorm.ErrRecordNotFound
	}
	return r.db(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		result := tx.Model(&model.Company{}).Where("id = ? AND tenant_id = ? AND deleted_at IS NULL", id, tid).Update("deleted_at", now)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Model(&model.CustomerCompanyRelation{}).Where("tenant_id = ? AND company_id = ? AND deleted_at IS NULL", tid, id).
			Updates(map[string]any{"deleted_at": now, "is_primary": false}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.Customer{}).Where("tenant_id = ? AND company_id = ?", tid, id).Update("company_id", nil).Error; err != nil {
			return err
		}
		return tx.Model(&model.Customer{}).
			Where("tenant_id = ? AND crm_origins @> jsonb_build_array(jsonb_build_object('company_id', ?::bigint))", tid, id).
			Update("crm_origins", gorm.Expr(`(SELECT jsonb_agg(CASE WHEN snapshot->'company_id' = to_jsonb(?::bigint)
				THEN snapshot - 'company_id' ELSE snapshot END ORDER BY position)
				FROM jsonb_array_elements(customers.crm_origins) WITH ORDINALITY AS origin(snapshot, position))`, id)).Error
	})
}

type lockedCompanyCustomerKey struct{}

func (r *companyRepository) WithCompanyCustomer(ctx context.Context, customerID string, fn func(context.Context, *model.Customer) error) error {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || customerID == "" || tenant.IsSystemScope(ctx) {
		return gorm.ErrRecordNotFound
	}
	if customer, ok := ctx.Value(lockedCompanyCustomerKey{}).(*model.Customer); ok && customer.ID == customerID && customer.TenantID == tid {
		return fn(ctx, customer)
	}
	return NewCustomerRepository().WithTransaction(ctx, func(txCtx context.Context) error {
		customer, err := LockCRMCustomer(txCtx, customerID)
		if err != nil {
			return err
		}
		if customer.MergedIntoID != "" {
			return gorm.ErrRecordNotFound
		}
		return fn(context.WithValue(txCtx, lockedCompanyCustomerKey{}, customer), customer)
	})
}

func (r *companyRepository) UpsertRelation(ctx context.Context, rel *model.CustomerCompanyRelation) error {
	tid := tenant.WriteTenantID(ctx)
	if rel == nil || rel.CompanyID <= 0 || (rel.TenantID != 0 && rel.TenantID != tid) {
		return gorm.ErrRecordNotFound
	}
	rel.TenantID = tid
	rel.RelationType = strings.TrimSpace(rel.RelationType)
	if rel.RelationType == "" {
		rel.RelationType = "primary"
	}
	return r.WithCompanyCustomer(ctx, rel.CustomerID, func(txCtx context.Context, customer *model.Customer) error {
		tx := r.db(txCtx)
		if rel.SourceAccountID == "" {
			rel.SourceAccountID = customer.SourceAccountID
		}
		var existing model.CustomerCompanyRelation
		lookup := tx.Where("tenant_id = ? AND customer_id = ? AND company_id = ? AND relation_type = ? AND deleted_at IS NULL",
			tid, rel.CustomerID, rel.CompanyID, rel.RelationType).Limit(1).Find(&existing)
		if lookup.Error != nil {
			return lookup.Error
		}
		if existing.SourceAccountID != "" && existing.SourceAccountID != rel.SourceAccountID {
			return ErrCompanyRelationSource
		}
		if rel.IsPrimary {
			if err := tx.Model(&model.CustomerCompanyRelation{}).
				Where("tenant_id = ? AND customer_id = ? AND is_primary AND deleted_at IS NULL AND id <> ?", tid, rel.CustomerID, existing.ID).
				Update("is_primary", false).Error; err != nil {
				return err
			}
		}
		if existing.ID == 0 {
			existing = model.CustomerCompanyRelation{
				TenantID: rel.TenantID, CustomerID: rel.CustomerID, CompanyID: rel.CompanyID,
				RelationType: rel.RelationType, IsPrimary: rel.IsPrimary,
				Source: rel.Source, SourceRef: rel.SourceRef, SourceAccountID: rel.SourceAccountID,
			}
			if err := tx.Create(&existing).Error; err != nil {
				return err
			}
		} else if err := tx.Model(&existing).Where("tenant_id = ? AND deleted_at IS NULL", tid).
			Clauses(clause.Returning{}).Updates(customerCompanyRelationUpdates(rel)).Error; err != nil {
			return err
		}
		*rel = existing
		return r.syncPrimaryCompany(txCtx, customer)
	})
}

func customerCompanyRelationUpdates(rel *model.CustomerCompanyRelation) map[string]any {
	return map[string]any{
		"is_primary":        rel.IsPrimary,
		"source_account_id": rel.SourceAccountID,
		"source":            gorm.Expr("COALESCE(NULLIF(?, ''), source)", rel.Source),
		"source_ref":        gorm.Expr("COALESCE(NULLIF(?, ''), source_ref)", rel.SourceRef),
		"updated_at":        time.Now(),
	}
}

func (r *companyRepository) syncPrimaryCompany(ctx context.Context, customer *model.Customer) error {
	primary := r.db(ctx).Model(&model.CustomerCompanyRelation{}).Select("company_id").
		Where("tenant_id = ? AND customer_id = ? AND is_primary AND deleted_at IS NULL", customer.TenantID, customer.ID)
	changes := map[string]any{"company_id": primary}
	if customer.CRMOrigins != "" && customer.CRMOrigins != "[]" {
		changes["crm_origins"] = gorm.Expr(`(SELECT jsonb_agg(CASE WHEN active.company_id IS NULL THEN snapshot - 'company_id'
			ELSE jsonb_set(snapshot, '{company_id}', to_jsonb(active.company_id)) END ORDER BY position)
			FROM jsonb_array_elements(customers.crm_origins) WITH ORDINALITY AS origin(snapshot, position)
			LEFT JOIN customer_company_relations active ON active.tenant_id = customers.tenant_id AND active.customer_id = customers.id
			AND active.deleted_at IS NULL AND active.is_primary AND active.source_account_id = snapshot->>'source_account_id')`)
	}
	return r.db(ctx).Model(&model.Customer{}).Where("tenant_id = ? AND id = ?", customer.TenantID, customer.ID).
		Updates(changes).Error
}

func (r *companyRepository) DeleteRelation(ctx context.Context, customerID string, relationID int64) error {
	return r.WithCompanyCustomer(ctx, customerID, func(txCtx context.Context, customer *model.Customer) error {
		result := r.db(txCtx).Model(&model.CustomerCompanyRelation{}).
			Where("tenant_id = ? AND customer_id = ? AND id = ? AND deleted_at IS NULL", customer.TenantID, customerID, relationID).
			Updates(map[string]any{"deleted_at": time.Now(), "is_primary": false})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return r.syncPrimaryCompany(txCtx, customer)
	})
}

func (r *companyRepository) ListRelationsByCustomer(ctx context.Context, customerID string) ([]*model.CustomerCompanyRelation, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || customerID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var items []*model.CustomerCompanyRelation
	err := r.db(ctx).Where("tenant_id = ? AND customer_id = ? AND deleted_at IS NULL", tid, customerID).
		Order("is_primary DESC, updated_at DESC, id DESC").Find(&items).Error
	return items, err
}

func (r *companyRepository) ListRelationsByCompany(ctx context.Context, companyID int64) ([]*model.CustomerCompanyRelation, error) {
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 || companyID <= 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var items []*model.CustomerCompanyRelation
	err := r.db(ctx).Where("tenant_id = ? AND company_id = ? AND deleted_at IS NULL", tid, companyID).
		Order("is_primary DESC, updated_at DESC, id DESC").Find(&items).Error
	return items, err
}

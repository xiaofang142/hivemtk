package repository

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

type CRMCrossSearchItem struct {
	EntityType              string `json:"entity_type"`
	ID                      string `json:"id"`
	Name                    string `json:"name"`
	Phone                   string `json:"phone,omitempty"`
	Email                   string `json:"email,omitempty"`
	Industry                string `json:"industry,omitempty"`
	SourceChannel           string `json:"source_channel,omitempty"`
	SourceAccountID         string `json:"source_account_id,omitempty"`
	CustomerSourceAccountID string `json:"customer_source_account_id,omitempty"`
	OwnerUserID             string `json:"owner_user_id,omitempty"`
	CustomerID              string `json:"customer_id,omitempty"`
	CompanyID               *int64 `json:"company_id,omitempty"`
	SourceRef               string `json:"source_ref,omitempty"`
	Source                  string `json:"source,omitempty"`
	BusinessType            string `json:"business_type,omitempty"`
	RequirementCategory     string `json:"requirement_category,omitempty"`
	Tags                    string `json:"tags,omitempty"`
	Role                    string `json:"role,omitempty"`
	Remark                  string `json:"remark,omitempty"`
	Region                  string `json:"region,omitempty"`
	Domain                  string `json:"domain,omitempty"`
	RelationType            string `json:"relation_type,omitempty"`
	RelationID              int64  `json:"-"`
	IsPrimary               bool   `json:"-"`
}

type CRMIndustryAccountCount struct {
	Industry        string `json:"industry"`
	SourceAccountID string `json:"source_account_id"`
	Count           int64  `json:"count"`
}

type CRMCrossSearchFilter struct {
	EntityType         string
	CustomerID         string
	ResourceAccountIDs []string
	CustomerScopeFilter
}

type CRMCrossSearchRepository interface {
	ListScoped(ctx context.Context, f CRMCrossSearchFilter) ([]CRMCrossSearchItem, int64, error)
	CountIndustryAccount(ctx context.Context, f CRMCrossSearchFilter) ([]CRMIndustryAccountCount, error)
}

type crmCrossSearchRepository struct{}

func NewCRMCrossSearchRepository() CRMCrossSearchRepository { return &crmCrossSearchRepository{} }

var errCrossSearchQueryFailed = errors.New("跨账号检索查询失败，请稍后重试")

type crossSearchQueryError struct{ cause error }

func (e *crossSearchQueryError) Error() string { return errCrossSearchQueryFailed.Error() }
func (e *crossSearchQueryError) Unwrap() error { return e.cause }

func crossSearchQueryErr(err error) error {
	if err == nil {
		return nil
	}
	logger.Warnf("[CRMCrossSearch] 查询失败: %v", err)
	return &crossSearchQueryError{cause: err}
}

func normalizeCrossPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 500 {
		pageSize = 20
	}
	return page, pageSize
}

func crossSearchMatches(ctx context.Context, f CRMCrossSearchFilter, aggregate bool) (*gorm.DB, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return nil, errors.New("缺少检索租户")
	}
	base := f.CustomerScopeFilter
	base.ExcludeMerged = true
	if f.EntityType != "customer" {
		base.Keyword, base.Tag = "", ""
	}
	var sources *gorm.DB
	if f.EntityType == "customer" && !aggregate {
		sources = scopedCustomerRows(ctx, base)
	} else {
		sources = scopedCustomerSources(ctx, base)
	}
	if f.CustomerID != "" {
		sources = sources.Where("customers.id = ?", f.CustomerID)
	}
	query := dbFromCtx(ctx).Table("(?) AS c", sources).Where("c.tenant_id = ?", tid)
	const classification = `c.industry, c.source_channel, c.owner_user_id, c.business_type, c.requirement_category, `
	const shared = classification + `c.source_account_id, `
	const entity = `e.id, e.name, e.tags, c.id AS customer_id, c.origin_order, `
	pattern := "%" + f.Keyword + "%"
	switch f.EntityType {
	case "customer":
		query = query.Select(shared + `c.id, c.name, c.tags, c.phone, c.email, c.company_id, 0 AS origin_order`)
	case "company":
		query = query.Joins(`JOIN customer_company_relations rel ON rel.customer_id = c.id AND rel.tenant_id = c.tenant_id AND rel.deleted_at IS NULL
			AND ((rel.source_account_id <> '' AND rel.source_account_id = c.source_account_id) OR (COALESCE(rel.source_account_id,'') = '' AND c.origin_order = 0))`).
			Joins(`JOIN companies e ON e.id = rel.company_id AND e.tenant_id = c.tenant_id AND e.deleted_at IS NULL`).
			Select(shared + entity + `e.id AS company_id, e.region, e.domain, rel.relation_type, rel.source, rel.source_ref, rel.is_primary, rel.id AS relation_id`)
		if f.Keyword != "" {
			query = query.Where("e.name ILIKE ? OR e.domain ILIKE ? OR e.region ILIKE ?", pattern, pattern, pattern)
		}
		if f.CompanyID > 0 {
			query = query.Where("e.id = ?", f.CompanyID)
		}
	case "contact", "supplier", "service_provider":
		table := map[string]string{"contact": "contacts", "supplier": "suppliers", "service_provider": "service_providers"}[f.EntityType]
		query = query.Joins("JOIN " + table + " e ON e.customer_id = c.id AND e.tenant_id = c.tenant_id AND e.deleted_at IS NULL").
			Select(classification + entity + `e.role, e.remark, e.source, e.source_ref, c.company_id,
				c.source_account_id AS customer_source_account_id, COALESCE(e.channel_account_id::text, c.source_account_id) AS source_account_id`)
		conditions := []string{"(c.origin_order = 0 AND (e.channel_account_id IS NULL OR e.channel_account_id > 0))", "(e.channel_account_id > 0 AND e.channel_account_id::text = c.source_account_id)"}
		var bindings []any
		for _, rule := range f.AccountRules {
			if len(rule.SourceAccountIDs) > 1 {
				conditions = append(conditions, "(e.channel_account_id > 0 AND e.channel_account_id::text IN ? AND c.source_account_id IN ?)")
				bindings = append(bindings, rule.SourceAccountIDs, rule.SourceAccountIDs)
			}
		}
		query = query.Where(strings.Join(conditions, " OR "), bindings...)
		if f.Keyword != "" {
			query = query.Where("e.name ILIKE ? OR e.role ILIKE ? OR e.remark ILIKE ?", pattern, pattern, pattern)
		}
	default:
		return nil, errors.New("不支持的跨账号检索实体类型")
	}
	if f.EntityType != "customer" && f.Tag != "" {
		query = query.Where("EXISTS (SELECT 1 FROM jsonb_array_elements_text(COALESCE(NULLIF(e.tags, ''), '[]')::jsonb) AS label WHERE lower(label) = lower(?))", f.Tag)
	}
	matches := dbFromCtx(ctx).Table("(?) AS matches", query)
	if f.EntityType != "customer" && f.EntityType != "company" {
		accounts := f.ResourceAccountIDs
		if len(accounts) == 0 {
			accounts = base.SourceAccountIDs
		}
		matches = applyCustomerScope(matches, CustomerScopeFilter{
			RestrictedAccounts: base.RestrictedAccounts, SourceAccountIDs: accounts, AccountRules: base.AccountRules,
		})
	}
	return matches, nil
}

func (r *crmCrossSearchRepository) ListScoped(ctx context.Context, f CRMCrossSearchFilter) ([]CRMCrossSearchItem, int64, error) {
	matches, err := crossSearchMatches(ctx, f, false)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := matches.Session(&gorm.Session{}).Distinct("matches.id").Count(&total).Error; err != nil {
		return nil, 0, crossSearchQueryErr(err)
	}
	order := "matches.id DESC, matches.origin_order"
	if f.EntityType == "company" {
		order = "matches.id DESC, matches.is_primary DESC, matches.relation_id DESC, matches.origin_order"
	}
	page, pageSize := normalizeCrossPage(f.Page, f.PageSize)
	items := make([]CRMCrossSearchItem, 0, pageSize)
	err = matches.Select("DISTINCT ON (matches.id) matches.*").Order(order).Offset((page - 1) * pageSize).Limit(pageSize).Scan(&items).Error
	if err != nil {
		return nil, 0, crossSearchQueryErr(err)
	}
	for i := range items {
		items[i].EntityType = f.EntityType
	}
	return items, total, nil
}

func (r *crmCrossSearchRepository) CountIndustryAccount(ctx context.Context, f CRMCrossSearchFilter) ([]CRMIndustryAccountCount, error) {
	matches, err := crossSearchMatches(ctx, f, true)
	if err != nil {
		return nil, err
	}
	var counts []CRMIndustryAccountCount
	err = matches.Select("industry, source_account_id, COUNT(DISTINCT matches.id) AS count").
		Group("industry, source_account_id").Order("industry, source_account_id").Scan(&counts).Error
	return counts, crossSearchQueryErr(err)
}

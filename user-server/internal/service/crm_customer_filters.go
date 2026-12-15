package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var ErrCRMCustomerFilter = errors.New("客户筛选参数无效")

func NewCRMBusinessDictionaryService() *DictionaryService {
	return NewDictionaryService(repository.NewCRMDictionaryRepository())
}

func crmCustomerFilter(ctx context.Context, reader crmBusinessDictReader, filters map[string]string, page, pageSize int) (repository.CustomerScopeFilter, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	filter := repository.CustomerScopeFilter{
		Page: page, PageSize: min(pageSize, 100), ExcludeMerged: true,
		Keyword: strings.TrimSpace(filters["keyword"]), Tag: strings.TrimSpace(filters["tag"]),
	}
	if account := strings.TrimSpace(filters["source_account_id"]); account != "" {
		filter.SourceAccountIDs = []string{account}
	}
	if value := strings.TrimSpace(filters["owner_user_id"]); value != "" {
		owner, err := strconv.ParseUint(value, 10, 32)
		if err != nil || owner == 0 {
			return filter, ErrCRMCustomerFilter
		}
		filter.OwnerUserID = uint(owner)
	}
	if value := strings.TrimSpace(filters["company_id"]); value != "" {
		company, err := strconv.ParseInt(value, 10, 64)
		if err != nil || company <= 0 {
			return filter, ErrCRMCustomerFilter
		}
		filter.CompanyID = company
	}
	var err error
	filter.Industries, err = CRMIndustryFilterValues(ctx, reader, filters["industry"])
	if err != nil {
		return filter, err
	}
	for key, target := range map[string]*string{"business_type": &filter.BusinessType, "requirement_category": &filter.RequirementCategory} {
		value := strings.TrimSpace(filters[key])
		if value == "" {
			continue
		}
		item, err := crmClassificationItem(ctx, reader, "crm_"+key, value)
		if err != nil {
			return filter, err
		}
		*target = firstNonEmptyCRMValue(item.Code, value)
	}
	return filter, nil
}

func (s *CustomerPermissionService) customerListFilter(ctx context.Context, scope CustomerDataScope, reader crmBusinessDictReader, filters map[string]string, page, pageSize int) (repository.CustomerScopeFilter, error) {
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return repository.CustomerScopeFilter{}, ErrCRMCustomerForbidden
	}
	filter, err := crmCustomerFilter(ctx, reader, filters, page, pageSize)
	if err != nil || len(filter.SourceAccountIDs) == 0 {
		return filter, err
	}
	account := filter.SourceAccountIDs[0]
	if !scope.AllAccounts {
		filter.SourceAccountIDs = crmSearchAccountRefs(scope, account)
		return filter, nil
	}
	references, ok := s.accountRepo.(repository.CRMAccountReferenceReader)
	if !ok {
		return filter, nil
	}
	tenantID := tenant.WriteTenantID(ctx)
	id, err := strconv.ParseUint(account, 10, strconv.IntSize)
	if err != nil {
		matched, err := s.accountRepo.GetByIdentifyCode(ctx, account)
		if err != nil {
			return filter, err
		}
		if matched == nil || matched.TenantID != tenantID {
			return filter, nil
		}
		id = uint64(matched.ID)
	}
	aliases, err := references.GetCRMSourceReferences(ctx, tenantID, []uint{uint(id)})
	if err != nil {
		return filter, err
	}
	if containsCRMString(aliases[uint(id)], account) {
		filter.SourceAccountIDs = aliases[uint(id)]
	}
	return filter, nil
}

func (s *CRMCustomerService) ListFiltered(ctx context.Context, scope CustomerDataScope, filters map[string]string, page, pageSize int) ([]*model.Customer, int64, error) {
	filter, err := s.permission.customerListFilter(ctx, scope, s.dicts, filters, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	return s.permission.ListScoped(ctx, scope, filter)
}

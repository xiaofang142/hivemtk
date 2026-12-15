package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type CrossAccountSearchRow = repository.CrossAccountSearchRow

type CrossAccountSearchScope struct {
	AllAccounts            bool `json:"all_accounts"`
	Restricted             bool `json:"restricted"`
	AuthorizedAccountCount int  `json:"authorized_account_count"`
}

type CrossAccountPermissionResolver interface {
	Resolve(ctx context.Context, userID uint) (CustomerDataScope, error)
}

type CrossAccountSearchService struct {
	repo  repository.CrossAccountSearchRepository
	perm  CrossAccountPermissionResolver
	dicts crmBusinessDictReader
}

func NewCrossAccountSearchService() *CrossAccountSearchService {
	return NewCrossAccountSearchServiceWithDeps(repository.NewCrossAccountSearchRepository(), nil, NewCustomerPermissionService())
}

func NewCrossAccountSearchServiceWithRepo(repo repository.CrossAccountSearchRepository, scopeSvc *BusinessScopeService) *CrossAccountSearchService {
	return NewCrossAccountSearchServiceWithDeps(repo, scopeSvc, nil)
}

func NewCrossAccountSearchServiceWithDeps(repo repository.CrossAccountSearchRepository, scopeSvc *BusinessScopeService, perm CrossAccountPermissionResolver) *CrossAccountSearchService {
	if perm == nil {
		permission := NewCustomerPermissionService()
		if scopeSvc != nil {
			permission.scopeSvc = scopeSvc
		}
		perm = permission
	}
	return &CrossAccountSearchService{repo: repo, perm: perm, dicts: NewCRMBusinessDictionaryService()}
}

func (s *CrossAccountSearchService) SearchCustomers(ctx context.Context, tid uint, userID uint, keyword, industry string, page, pageSize int) ([]repository.CrossAccountSearchRow, int64, CrossAccountSearchScope, error) {
	scopeInfo := CrossAccountSearchScope{Restricted: true}
	if userID == 0 || tid == 0 {
		return []CrossAccountSearchRow{}, 0, scopeInfo, nil
	}
	current, ok := tenant.FromContext(ctx)
	if !ok || tid != current || tenant.IsSystemScope(ctx) || s.perm == nil || s.repo == nil {
		return nil, 0, scopeInfo, ErrCRMCustomerForbidden
	}
	scope, err := s.perm.Resolve(ctx, userID)
	if err != nil {
		return nil, 0, scopeInfo, err
	}
	if scope.UserID != userID {
		return nil, 0, scopeInfo, ErrCRMCustomerForbidden
	}
	scope.RestrictedAccounts = !scope.AllAccounts
	scopeInfo = CrossAccountSearchScope{AllAccounts: scope.AllAccounts, Restricted: scope.RestrictedAccounts, AuthorizedAccountCount: len(scope.AccountIDs)}
	if scope.RestrictedAccounts && len(scope.AccountIDs) == 0 {
		return []CrossAccountSearchRow{}, 0, scopeInfo, nil
	}
	base, err := crmCustomerFilter(ctx, s.dicts, map[string]string{"keyword": keyword, "industry": industry}, page, pageSize)
	if err != nil {
		return nil, 0, scopeInfo, err
	}
	filter := (&CustomerPermissionService{}).ToFilter(scope, base)
	rows, total, err := s.repo.SearchCustomersByScope(ctx, tid, filter)
	if err != nil {
		return nil, 0, scopeInfo, err
	}
	maskCrossAccountRows(rows)
	return rows, total, scopeInfo, nil
}

func maskCrossAccountRows(rows []repository.CrossAccountSearchRow) {
	for i := range rows {
		rows[i].Phone = maskPhone(rows[i].Phone)
		rows[i].Email = maskEmail(rows[i].Email)
	}
}

func maskPhone(phone string) string {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return ""
	}
	runes := []rune(phone)
	n := len(runes)
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	if n <= 7 {
		return string(runes[:1]) + strings.Repeat("*", n-2) + string(runes[n-1:])
	}
	return string(runes[:3]) + strings.Repeat("*", n-7) + string(runes[n-4:])
}

func maskEmail(email string) string {
	email = strings.TrimSpace(email)
	if email == "" {
		return ""
	}
	parts := strings.SplitN(email, "@", 2)
	local := []rune(parts[0])
	if len(local) == 0 {
		return "***@" + parts[1]
	}
	maskedLocal := string(local[:1]) + "***"
	if len(parts) == 1 {
		return maskedLocal
	}
	return maskedLocal + "@" + parts[1]
}

package service

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type BusinessAccountAuthService struct {
	repo     repository.BusinessAccountAuthRepository
	grants   repository.ChannelAccountGrantStore
	accounts repository.ChannelAccountRepository
	channels repository.ChannelRepository
	users    authorizationUserReader
}

func NewBusinessAccountAuthService() *BusinessAccountAuthService {
	return &BusinessAccountAuthService{
		repo: repository.NewBusinessAccountAuthRepository(), grants: repository.NewChannelAccountGrantStore(),
		accounts: repository.NewChannelAccountRepository(), channels: repository.NewChannelRepository(), users: repository.NewSystemUserRepository(),
	}
}

func (s *BusinessAccountAuthService) Upsert(ctx context.Context, a *model.BusinessAccountAuthorization) error {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || a == nil || a.ID < 0 || a.UserID == 0 {
		return ErrAccountAuthorizationInvalid
	}
	a.AccountID, a.Channel, a.Scope = strings.TrimSpace(a.AccountID), strings.TrimSpace(a.Channel), strings.ToLower(strings.TrimSpace(a.Scope))
	if a.AccountID == "" || a.Channel == "" || (a.Scope != "read" && a.Scope != "write" && a.Scope != "manage") {
		return ErrAccountAuthorizationInvalid
	}
	user, err := s.users.GetByID(ctx, a.UserID)
	if err != nil || user == nil || user.TenantID != tid {
		return ErrAccountAuthorizationTenantMismatch
	}
	account, err := s.grantAccount(ctx, tid, a.AccountID)
	if err != nil || account == nil || account.TenantID != tid {
		return ErrAccountAuthorizationTenantMismatch
	}
	channel, err := s.channels.GetByCode(ctx, a.Channel)
	if err != nil {
		return err
	}
	if channel == nil || channel.ID != account.ChannelID || (channel.TenantID != tid && channel.TenantID != repository.ChannelGlobalTenantID) {
		return ErrAccountAuthorizationTenantMismatch
	}
	a.TenantID, a.DeletedAt, a.GrantedBy = tid, nil, nil
	if actor := OperatorFromContext(ctx); actor.UserID != 0 {
		a.GrantedBy = &actor.UserID
	}
	if a.ID == 0 {
		a.AccountID = strconv.FormatUint(uint64(account.ID), 10)
	}
	return s.repo.Upsert(ctx, a)
}

func (s *BusinessAccountAuthService) grantAccount(ctx context.Context, tenantID uint, ref string) (*model.ChannelAccount, error) {
	id, err := strconv.ParseUint(ref, 10, strconv.IntSize)
	if err != nil {
		return s.accounts.GetByIdentifyCode(ctx, ref)
	}
	if id == 0 || strconv.FormatUint(id, 10) != ref {
		return nil, ErrAccountAuthorizationInvalid
	}
	return s.accounts.GetByID(ctx, tenantID, uint(id))
}

type AccountGrant struct {
	ID         int64     `json:"id"`
	UserID     uint      `json:"user_id"`
	Source     string    `json:"source"`
	Channel    string    `json:"channel"`
	AccountID  string    `json:"account_id"`
	Industries []string  `json:"industries"`
	OnlyOwned  bool      `json:"only_owned"`
	Scope      string    `json:"scope"`
	Invalid    bool      `json:"invalid"`
	CreatedAt  time.Time `json:"created_at"`
}

type AccountGrantList struct {
	List        []AccountGrant `json:"list"`
	Total       int            `json:"total"`
	AllAccounts bool           `json:"all_accounts"`
}

func channelGrantAccess(role string) (scope string, onlyOwned, valid bool) {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "viewer":
		return "read", false, true
	case "owner_viewer":
		return "read", true, true
	case "writer":
		return "write", false, true
	case "owner":
		return "write", true, true
	default:
		return "", false, false
	}
}

func (s *BusinessAccountAuthService) ListGrants(ctx context.Context, userID uint) (AccountGrantList, error) {
	result := AccountGrantList{}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) {
		return result, ErrAccountAuthorizationTenantMismatch
	}
	var business []model.BusinessAccountAuthorization
	var channel []model.ChannelAccountAuthorization
	var err error
	if userID != 0 {
		user, readErr := s.users.GetByID(ctx, userID)
		if readErr != nil || user == nil || user.TenantID != tid {
			return result, ErrAccountAuthorizationTenantMismatch
		}
		result.AllAccounts = user.Role == model.SystemUserRoleAdmin || user.DataScope == model.DataScopeAll
		business, err = s.repo.ListByUser(ctx, userID)
		if err == nil {
			channel, err = s.grants.ListByUser(ctx, userID)
		}
	} else {
		business, err = s.repo.ListByTenant(ctx)
		if err == nil {
			channel, err = s.grants.ListByTenant(ctx)
		}
	}
	if err != nil {
		return result, err
	}
	result.List = make([]AccountGrant, 0, len(business)+len(channel))
	for _, row := range business {
		scope := strings.ToLower(strings.TrimSpace(row.Scope))
		if scope == "" {
			scope = "write"
		}
		result.List = append(result.List, AccountGrant{
			ID: row.ID, Source: "business", UserID: row.UserID, AccountID: row.AccountID, Channel: row.Channel,
			Scope: scope, Industries: []string{}, CreatedAt: row.CreatedAt, Invalid: scope != "read" && scope != "write" && scope != "manage",
		})
	}
	for _, row := range channel {
		industries, valid := parseVisibleIndustries(row.VisibleIndustryScope)
		scope, onlyOwned, validRole := channelGrantAccess(row.Role)
		result.List = append(result.List, AccountGrant{
			ID: int64(row.ID), Source: "channel", UserID: row.UserID, AccountID: strconv.FormatUint(uint64(row.ChannelAccountID), 10),
			Industries: industries, OnlyOwned: onlyOwned, Scope: scope, Invalid: !valid || !validRole, CreatedAt: row.CreatedAt,
		})
	}
	sort.SliceStable(result.List, func(i, j int) bool {
		left, right := result.List[i], result.List[j]
		if left.UserID != right.UserID {
			return left.UserID < right.UserID
		}
		return left.AccountID < right.AccountID
	})
	result.Total = len(result.List)
	return result, nil
}

func (s *BusinessAccountAuthService) ListByUser(ctx context.Context, userID uint) ([]model.BusinessAccountAuthorization, error) {
	return s.repo.ListByUser(ctx, userID)
}
func (s *BusinessAccountAuthService) ListByTenant(ctx context.Context) ([]model.BusinessAccountAuthorization, error) {
	return s.repo.ListByTenant(ctx)
}
func (s *BusinessAccountAuthService) Delete(ctx context.Context, id int64) error {
	return s.repo.Delete(ctx, id)
}
func (s *BusinessAccountAuthService) IsAuthorized(ctx context.Context, userID uint, channel, accountID string) (bool, error) {
	return s.repo.IsAuthorized(ctx, userID, channel, accountID)
}

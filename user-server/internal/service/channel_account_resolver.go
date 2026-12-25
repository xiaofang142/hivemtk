package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/dbstate"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrChannelTenantUnresolved        = errors.New("渠道账号未归属任何租户")
	ErrChannelIdentityAmbiguous       = errors.New("渠道身份歧义，拒绝解析")
	ErrChannelIdentityUnresolved      = errors.New("渠道身份无法自证")
	ErrChannelIdentityInvalid         = errors.New("渠道身份主数据不一致")
	ErrChannelIdentityLegacyUnmatched = errors.New("渠道账号未命中新主数据")
)

type ResolvedChannelAccount struct {
	TenantID     uint
	AccountID    uint
	GroupCode    string
	IdentifyCode string
}

type ChannelIdentity struct {
	TenantID         uint
	ChannelAccountID uint
	ConversationType string
	SpeakerID        string
	Self             bool
	Role             string
	Evidence         string
}

type ChannelAccountResolver struct {
	accountRepo repository.ChannelAccountRepository
	groupRepo   repository.ChannelGroupRepository
	states      repository.ChannelGroupStateRepository
}

func NewChannelAccountResolver() *ChannelAccountResolver {
	return &ChannelAccountResolver{
		accountRepo: repository.NewChannelAccountRepository(),
		groupRepo:   repository.NewChannelGroupRepository(),
		states:      repository.NewChannelGroupStateRepository(),
	}
}

func NewChannelAccountResolverWithRepos(acc repository.ChannelAccountRepository, groups repository.ChannelGroupRepository) *ChannelAccountResolver {
	return &ChannelAccountResolver{accountRepo: acc, groupRepo: groups}
}

func NewChannelAccountResolverWithDeps(acc repository.ChannelAccountRepository, groups repository.ChannelGroupRepository, states repository.ChannelGroupStateRepository) *ChannelAccountResolver {
	return &ChannelAccountResolver{accountRepo: acc, groupRepo: groups, states: states}
}

func (r *ChannelAccountResolver) GroupEnabled(ctx context.Context, groupCode string) (bool, error) {
	normalized := channelgroup.Normalize(groupCode)
	if normalized == "" {
		return false, ErrChannelIdentityInvalid
	}
	if r == nil {
		return channelgroup.KnownGroupCode(normalized), nil
	}
	return channelGroupEffectiveEnabled(ctx, r.groupRepo, r.states, channelGroupStateTenantID(ctx), normalized)
}

func (r *ChannelAccountResolver) ResolveByIdentifyCode(ctx context.Context, code string) (*ResolvedChannelAccount, error) {
	return r.resolveByIdentifyCode(ctx, code)
}

func (r *ChannelAccountResolver) resolveByIdentifyCode(ctx context.Context, code string) (*ResolvedChannelAccount, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, ErrChannelIdentityUnresolved
	}
	if r == nil || r.accountRepo == nil || !r.accountRepo.Available() {
		return nil, repository.ErrChannelStoreUnavailable
	}
	acc, err := r.accountRepo.GetByIdentifyCode(ctx, code)
	if err != nil {
		if errors.Is(err, repository.ErrAmbiguousIdentifyCode) {
			return nil, ErrChannelIdentityAmbiguous
		}
		return nil, err
	}
	if acc == nil {
		return nil, ErrChannelIdentityUnresolved
	}
	return r.resolveAccountChannel(ctx, acc)
}

func (r *ChannelAccountResolver) resolveAccountChannel(ctx context.Context, acc *model.ChannelAccount) (*ResolvedChannelAccount, error) {
	if acc == nil || acc.ID == 0 || acc.TenantID == 0 {
		return nil, ErrChannelIdentityInvalid
	}
	if tid, bound := tenant.FromContext(ctx); bound && tid != 0 && tid != acc.TenantID && !tenant.IsSystemScope(ctx) {
		return nil, ErrChannelIdentityAmbiguous
	}
	groupCode := normalizeServiceGroupCode(acc.GroupCode)
	if groupCode == "" {
		return nil, ErrChannelIdentityInvalid
	}
	ok, err := r.GroupEnabled(ctx, groupCode)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrChannelIdentityInvalid
	}
	return &ResolvedChannelAccount{
		TenantID: acc.TenantID, AccountID: acc.ID, GroupCode: groupCode,
		IdentifyCode: acc.IdentifyCode,
	}, nil
}

func (r *ChannelAccountResolver) AccountPlatformMatches(ctx context.Context, tenantID uint, account *model.ChannelAccount, platform string) (bool, error) {
	if account == nil || account.TenantID != tenantID {
		return false, ErrChannelIdentityInvalid
	}
	groupCode := normalizeServiceGroupCode(account.GroupCode)
	if groupCode == "" {
		return false, nil
	}
	if tenant.IsSystemScope(ctx) {
		tenantID = 0
	}
	enabled, err := channelGroupEffectiveEnabled(ctx, r.groupRepo, r.states, tenantID, groupCode)
	if err != nil {
		return false, err
	}
	if !enabled {
		return false, nil
	}
	requested := strings.ToLower(strings.TrimSpace(platform))
	if requested == "" {
		return true, nil
	}
	if normalizeServiceGroupCode(requested) == groupCode || requested == groupCode {
		return true, nil
	}
	mapped, matched := channelgroup.ResolveLegacyChannelGroupCode(requested)
	return matched && mapped == groupCode, nil
}

func (r *ChannelAccountResolver) ResolveByAccountRef(ctx context.Context, platform, ref string) (*ResolvedChannelAccount, error) {
	ref = strings.TrimSpace(ref)
	if r == nil || r.accountRepo == nil || ref == "" {
		return nil, ErrChannelIdentityUnresolved
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return nil, ErrChannelTenantUnresolved
		}
		tid = tenant.DefaultTenantID
	}
	ctx = tenant.WithTenantID(ctx, tid)
	platform = strings.ToLower(strings.TrimSpace(platform))
	accountMatchesPlatform := func(resolved *ResolvedChannelAccount) bool {
		if platform == "" {
			return true
		}
		if resolved == nil {
			return false
		}
		if strings.EqualFold(resolved.GroupCode, platform) {
			return true
		}
		mapped, matched := channelgroup.ResolveLegacyChannelGroupCode(platform)
		return matched && strings.EqualFold(mapped, resolved.GroupCode)
	}
	resolved, identifyErr := r.resolveByIdentifyCode(ctx, ref)
	if identifyErr == nil {
		if !accountMatchesPlatform(resolved) {
			return nil, ErrChannelIdentityUnresolved
		}
		return resolved, nil
	}
	if !errors.Is(identifyErr, ErrChannelIdentityUnresolved) {
		return nil, identifyErr
	}

	if numericID, parseErr := strconv.ParseUint(ref, 10, 64); parseErr == nil && numericID > 0 {
		acc, getErr := r.accountRepo.GetByID(ctx, tid, uint(numericID))
		if getErr != nil {
			return nil, getErr
		}
		if acc == nil {
			return nil, ErrChannelIdentityLegacyUnmatched
		}
		if acc.ID != uint(numericID) {
			return nil, ErrChannelIdentityInvalid
		}
		out, matchErr := r.resolveAccountChannel(ctx, acc)
		if matchErr != nil {
			return nil, matchErr
		}
		if !accountMatchesPlatform(out) {
			return nil, ErrChannelIdentityUnresolved
		}
		return out, nil
	}

	rows, err := listChannelAccounts(ctx, r.accountRepo, repository.ChannelAccountListOptions{
		TenantID: tid, Keyword: ref, Limit: 50,
	})
	if err != nil {
		return nil, err
	}
	if len(rows) >= 50 {
		return nil, ErrChannelIdentityUnresolved
	}
	var identityMatches []*model.ChannelAccount
	for i := range rows {
		acc := &rows[i]
		if !strings.EqualFold(strings.TrimSpace(acc.Name), ref) &&
			!strings.EqualFold(strings.TrimSpace(acc.IdentifyCode), ref) {
			continue
		}
		identityMatches = append(identityMatches, acc)
	}
	if len(identityMatches) == 0 {
		return nil, ErrChannelIdentityLegacyUnmatched
	}
	var matches []*ResolvedChannelAccount
	for _, acc := range identityMatches {
		out, matchErr := r.resolveAccountChannel(ctx, acc)
		if matchErr != nil {
			return nil, matchErr
		}
		if accountMatchesPlatform(out) {
			matches = append(matches, out)
		}
	}
	if len(matches) == 0 {
		return nil, ErrChannelIdentityUnresolved
	}
	if len(matches) > 1 {
		return nil, ErrChannelIdentityAmbiguous
	}
	return matches[0], nil
}

func (r *ChannelAccountResolver) ResolveTenant(ctx context.Context, channel WebhookChannel, accountID string) (uint, error) {
	if r == nil {
		return 0, ErrChannelTenantUnresolved
	}
	if accountID != "" {
		resolved, err := r.ResolveByIdentifyCode(ctx, accountID)
		if err == nil && resolved != nil {
			if ctxTid, bound := tenant.FromContext(ctx); bound && ctxTid != 0 && ctxTid != resolved.TenantID {
				return 0, ErrChannelIdentityAmbiguous
			}
			if !channelGroupMatchesWebhookCode(channel, resolved.GroupCode) {
				return 0, ErrChannelIdentityAmbiguous
			}
			return resolved.TenantID, nil
		}
		if err != nil && !errors.Is(err, ErrChannelIdentityUnresolved) {
			return 0, err
		}
	}
	if tid, bound := tenant.FromContext(ctx); bound && tid != 0 {
		return tid, nil
	}
	return r.resolveTenantLegacy(ctx, channel, accountID)
}

func channelGroupMatchesWebhookCode(c WebhookChannel, groupCode string) bool {
	got := strings.ToLower(strings.TrimSpace(string(c)))
	want := strings.ToLower(strings.TrimSpace(groupCode))
	if got == "" || want == "" {
		return false
	}
	if got == want {
		return true
	}
	mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(got)
	return ok && strings.EqualFold(mapped, want)
}

func (r *ChannelAccountResolver) ResolveTrusted(ctx context.Context, identifyCode, platform, accountRef string) (*ResolvedChannelAccount, error) {
	if r == nil || r.accountRepo == nil || strings.TrimSpace(identifyCode) == "" {
		return nil, ErrChannelIdentityUnresolved
	}
	resolved, err := r.resolveByIdentifyCode(ctx, identifyCode)
	if err != nil {
		if errors.Is(err, repository.ErrAmbiguousIdentifyCode) {
			return nil, ErrChannelIdentityAmbiguous
		}
		return nil, err
	}
	if resolved == nil || resolved.TenantID == 0 || resolved.AccountID == 0 {
		return nil, ErrChannelIdentityUnresolved
	}
	if ctxTid, bound := tenant.FromContext(ctx); bound && ctxTid != 0 && ctxTid != resolved.TenantID {
		return nil, ErrChannelIdentityAmbiguous
	}
	if strings.TrimSpace(platform) != "" && !channelGroupMatchesWebhookCode(WebhookChannel(platform), resolved.GroupCode) {
		return nil, ErrChannelIdentityAmbiguous
	}
	if ref := strings.TrimSpace(accountRef); ref != "" {
		if id, parseErr := strconv.ParseUint(ref, 10, 64); parseErr == nil {
			if uint(id) != resolved.AccountID {
				return nil, ErrChannelIdentityAmbiguous
			}
		} else if ref != resolved.IdentifyCode {
			other, oerr := r.ResolveByAccountRef(tenant.WithTenantID(ctx, resolved.TenantID), platform, ref)
			if oerr != nil || other == nil || other.AccountID != resolved.AccountID {
				return nil, ErrChannelIdentityAmbiguous
			}
		}
	}
	enabled, err := r.GroupEnabled(ctx, resolved.GroupCode)
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, ErrChannelDisabled
	}
	acc, accErr := r.accountRepo.GetByID(ctx, resolved.TenantID, resolved.AccountID)
	if accErr != nil {
		return nil, accErr
	}
	if acc == nil || acc.Status != 1 {
		return nil, ErrChannelAccountDisabled
	}
	if acc.ID != resolved.AccountID || acc.TenantID != resolved.TenantID || normalizeServiceGroupCode(acc.GroupCode) != resolved.GroupCode {
		return nil, ErrChannelIdentityInvalid
	}
	return resolved, nil
}

func (r *ChannelAccountResolver) resolveTenantLegacy(ctx context.Context, channel WebhookChannel, accountID string) (uint, error) {
	gdb := dbstate.Get()
	if gdb == nil {
		return 0, fmt.Errorf("db 未初始化")
	}
	groupCode, hasGroup := webhookAccountGroupByChannel[channel]
	if hasGroup && accountID != "" {
		if id, err := strconv.ParseUint(accountID, 10, 32); err == nil && id > 0 {
			tid, err := tenant.SingleTenantByKey(ctx, gdb, model.AdapterAccount{}.TableName(), "group_code = ? AND id = ?", groupCode, uint(id))
			if err != nil {
				return 0, err
			}
			if tid != 0 {
				return tid, nil
			}
		}
	}
	tid, err := tenant.SingleTenantByKey(ctx, gdb, "integration_accounts", "group_code = ?", strings.ToLower(strings.TrimSpace(string(channel))))
	if err != nil {
		return 0, err
	}
	if tid != 0 {
		return tid, nil
	}
	if accountID == "" && hasGroup {
		tid, err = tenant.SingleTenantByKey(ctx, gdb, model.AdapterAccount{}.TableName(), "group_code = ? AND id > ?", groupCode, 0)
		if err != nil {
			return 0, err
		}
		if tid != 0 {
			return tid, nil
		}
	}
	return 0, fmt.Errorf("%w: channel=%s account=%s", ErrChannelTenantUnresolved, channel, accountID)
}

func (r *ChannelAccountResolver) Identify(ctx context.Context, tenantID, accountID uint, conversationType, speakerID, memberRole string) (*ChannelIdentity, error) {
	if r == nil || r.accountRepo == nil || tenantID == 0 || accountID == 0 {
		return nil, ErrChannelIdentityUnresolved
	}
	acc, err := r.accountRepo.GetByID(ctx, tenantID, accountID)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrChannelIdentityUnresolved
	}
	typ := strings.ToLower(strings.TrimSpace(conversationType))
	out := &ChannelIdentity{
		TenantID:         tenantID,
		ChannelAccountID: accountID,
		ConversationType: typ,
		SpeakerID:        strings.TrimSpace(speakerID),
		Role:             "unknown",
		Evidence:         "unknown",
	}
	switch typ {
	case "dm", "single", "direct", "private":
		role := strings.ToLower(strings.TrimSpace(memberRole))
		if isSelfRole(role) {
			out.Self = true
			out.Role = role
			out.Evidence = "stable_id_or_role"
		} else if role == "customer" || role == "member" || role == "guest" {
			out.Role = role
			out.Evidence = "member_role"
		} else {
			out.Role = "unknown"
		}
	case "group", "group_chat", "chatroom":
		role := strings.ToLower(strings.TrimSpace(memberRole))
		switch {
		case isSelfRole(role):
			out.Self = true
			out.Role = role
			out.Evidence = "member_role"
		case role == "member" || role == "customer" || role == "guest":
			out.Role = role
			out.Evidence = "member_role"
		default:
			out.Role = "unknown"
		}
	default:
		return nil, ErrChannelIdentityUnresolved
	}
	return out, nil
}

func isSelfRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner", "self", "agent", "operator", "staff", "human":
		return true
	default:
		return false
	}
}

func (r *ChannelAccountResolver) GroupCodeByAccountID(ctx context.Context, accountID uint) (string, error) {
	if accountID == 0 || r == nil || r.accountRepo == nil || !r.accountRepo.Available() {
		return "", ErrChannelIdentityUnresolved
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return "", ErrChannelTenantUnresolved
		}
		tid = tenant.DefaultTenantID
		ctx = tenant.WithTenantID(ctx, tid)
	}
	acc, err := r.accountRepo.GetByID(ctx, tid, accountID)
	if err != nil {
		return "", err
	}
	if acc == nil || acc.TenantID != tid {
		return "", ErrChannelIdentityUnresolved
	}
	if code := normalizeServiceGroupCode(acc.GroupCode); code != "" {
		return code, nil
	}
	return "", ErrChannelIdentityInvalid
}

func ResolvedAccountMatchesWebhookChannel(resolved *ResolvedChannelAccount, channel WebhookChannel) bool {
	if resolved == nil {
		return false
	}
	target := strings.TrimSpace(string(channel))
	groupCode := normalizeServiceGroupCode(resolved.GroupCode)
	if groupCode == "" {
		return false
	}
	if strings.EqualFold(groupCode, target) {
		return true
	}
	mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(target)
	return ok && mapped == groupCode
}

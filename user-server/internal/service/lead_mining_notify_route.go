package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/repository"
)

var (
	ErrInvalidNotifyRecipient = fmt.Errorf("%w: 接收人必须是系统用户 ID（员工），不支持智能体 ID", utils.ErrInvalidInput)
	ErrInvalidNotifyType      = fmt.Errorf("%w: 不支持的通知通道（仅站内/TG/飞书/企微）", utils.ErrInvalidInput)
)

func validateNotifyRouteSemantics(m *model.LeadMiningNotifyRoute) error {
	for _, raw := range m.NotifyUserIDs {
		uid := strings.TrimSpace(string(raw))
		if uid == "" {
			continue
		}
		id, err := strconv.ParseUint(uid, 10, 64)
		if err != nil || id == 0 {
			return fmt.Errorf("%w: %q", ErrInvalidNotifyRecipient, string(raw))
		}
	}
	for _, channel := range leadNotifyTypesForRoute(m) {
		switch channel {
		case model.LeadNotifyChannelInApp, model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
		default:
			return fmt.Errorf("%w: %q", ErrInvalidNotifyType, channel)
		}
	}
	return nil
}

func notifyRouteReadiness(m *model.LeadMiningNotifyRoute, account *model.ChannelAccount, users map[uint]*model.SystemUser) []string {
	var gaps []string
	switch strings.ToLower(strings.TrimSpace(m.Scope)) {
	case "account":
		if m.ChannelAccountID == 0 {
			gaps = append(gaps, "未指定渠道账号，选路时不会命中")
		}
	case "channel":
		if strings.TrimSpace(m.Channel) == "" {
			gaps = append(gaps, "渠道级路由未填渠道，选路时不会命中")
		}
	}
	types := leadNotifyTypesForRoute(m)
	if len(m.NotifyTypes) == 0 && strings.TrimSpace(m.NotifyChannel) == "" {
		gaps = append(gaps, "未选通知方式，将回落为站内")
	}
	if _, err := parseLeadNotifyTargetAccountID(m.Target); err != nil {
		for _, channel := range types {
			if channel != model.LeadNotifyChannelInApp {
				gaps = append(gaps, fmt.Sprintf("%s 通道缺少有效发送账号", notifyChannelLabel(channel)))
			}
		}
	}
	if account == nil {
		return append(gaps, "渠道账号不存在或已删除")
	}
	if account.Status != 1 {
		gaps = append(gaps, "渠道账号已停用，无法接收线索通知")
	}
	owners := uniqueLeadNotifyStrings([]string(account.OwnerUserIDs))
	if len(owners) == 0 {
		return append(gaps, "渠道账号未设置负责人，通知无法送达")
	}
	for _, channel := range types {
		missing := make([]string, 0, len(owners))
		for _, owner := range owners {
			uid, err := strconv.ParseUint(owner, 10, strconv.IntSize)
			if err != nil || uid == 0 {
				missing = append(missing, "负责人 ID 无效")
				continue
			}
			user := users[uint(uid)]
			if user == nil {
				missing = append(missing, fmt.Sprintf("#%s 已不存在", owner))
				continue
			}
			if !leadNotifyUserActive(user, account.TenantID, uint(uid)) {
				missing = append(missing, fmt.Sprintf("%s 未启用或不属于当前租户", userDisplayName(user)))
				continue
			}
			if leadNotifyUserIdentity(user, channel) != "" {
				continue
			}
			switch channel {
			case model.LeadNotifyChannelWeCom:
				missing = append(missing, fmt.Sprintf("%s 缺有效企微 userid", userDisplayName(user)))
			case model.LeadNotifyChannelFeishu:
				missing = append(missing, fmt.Sprintf("%s 缺有效飞书 open_id", userDisplayName(user)))
			case model.LeadNotifyChannelTelegram:
				missing = append(missing, fmt.Sprintf("%s 缺有效 TG chat_id", userDisplayName(user)))
			}
		}
		if len(missing) > 0 {
			gaps = append(gaps, fmt.Sprintf("%s 通道待补：%s", notifyChannelLabel(channel), strings.Join(missing, "、")))
		}
	}
	return gaps
}

func userDisplayName(u *model.SystemUser) string {
	if u == nil {
		return ""
	}
	if strings.TrimSpace(u.RealName) != "" {
		return u.RealName
	}
	return u.Username
}

func notifyChannelLabel(channel string) string {
	switch normalizeLeadNotifyChannel(channel) {
	case model.LeadNotifyChannelWeCom:
		return "企业微信"
	case model.LeadNotifyChannelFeishu:
		return "飞书"
	case model.LeadNotifyChannelTelegram:
		return "Telegram"
	case model.LeadNotifyChannelInApp:
		return "站内"
	default:
		return "未知"
	}
}

type LeadMiningNotifyRouteService struct {
	repo     *repository.LeadMiningNotifyRouteRepository
	accounts repository.ChannelAccountRepository
	channels repository.ChannelRepository
	mappings repository.PlatformChannelAccountRepository
	users    leadNotifyUserStore
}

func NewLeadMiningNotifyRouteService() *LeadMiningNotifyRouteService {
	return &LeadMiningNotifyRouteService{
		repo:     repository.NewLeadMiningNotifyRouteRepository(),
		accounts: repository.NewChannelAccountRepository(),
		channels: repository.NewChannelRepository(),
		mappings: repository.NewPlatformChannelAccountRepository(),
		users:    repository.NewLeadNotifyUserRepository(nil),
	}
}

func NewLeadMiningNotifyRouteServiceWithDeps(
	repo *repository.LeadMiningNotifyRouteRepository,
	accounts repository.ChannelAccountRepository,
	users leadNotifyUserStore,
) *LeadMiningNotifyRouteService {
	return &LeadMiningNotifyRouteService{
		repo: repo, accounts: accounts, channels: repository.NewChannelRepository(),
		mappings: repository.NewPlatformChannelAccountRepository(), users: users,
	}
}

func (s *LeadMiningNotifyRouteService) validateCreate(ctx context.Context, m *model.LeadMiningNotifyRoute) error {
	scope := strings.ToLower(strings.TrimSpace(m.Scope))
	switch scope {
	case "", "account":
		scope = "account"
	case "channel", "tenant":
	default:
		return fmt.Errorf("%w: 不支持的选路范围 %q", utils.ErrInvalidInput, m.Scope)
	}
	m.Scope = scope
	tid := m.TenantID
	if contextTID := tenant.WriteTenantID(ctx); contextTID != 0 {
		if tid != 0 && tid != contextTID {
			return fmt.Errorf("%w: 租户信息不一致", utils.ErrInvalidInput)
		}
		tid = contextTID
	}
	if tid == 0 {
		return fmt.Errorf("%w: 缺少租户信息", utils.ErrInvalidInput)
	}
	m.TenantID = tid
	tidCtx := leadNotifyOnlyTenant(ctx, tid)
	m.Channel = repository.LeadNotifySourceChannelCode(m.Channel)
	if scope == "account" {
		if m.ChannelAccountID == 0 {
			return fmt.Errorf("%w: 账号级路由必须指定渠道账号", utils.ErrInvalidInput)
		}
		account, err := s.accounts.GetByID(tidCtx, tid, m.ChannelAccountID)
		if err != nil {
			return err
		}
		if account == nil || account.TenantID != tid {
			return fmt.Errorf("%w: 渠道账号不存在或不属于当前租户", utils.ErrInvalidInput)
		}
		code, err := s.channelCode(tidCtx, tid, account.ChannelID)
		if err != nil {
			return err
		}
		if m.Channel == "" {
			m.Channel = code
		}
		if code != "" && m.Channel != code {
			return fmt.Errorf("%w: 渠道账号与所选渠道不一致", utils.ErrInvalidInput)
		}
	}
	if scope == "channel" && m.Channel == "" {
		return fmt.Errorf("%w: 渠道级路由必须指定渠道", utils.ErrInvalidInput)
	}
	for _, channel := range leadNotifyTypesForRoute(m) {
		if channel == model.LeadNotifyChannelInApp {
			continue
		}
		credentialID, err := parseLeadNotifyTargetAccountID(m.Target)
		if err != nil {
			return fmt.Errorf("%w: 缺少有效发送账号", utils.ErrInvalidInput)
		}
		if err := validateLeadNotifyExternalCredential(tidCtx, tid, channel, credentialID); err != nil {
			return fmt.Errorf("%w: 发送账号不属于所选通知通道或凭据未就绪", utils.ErrInvalidInput)
		}
		if s.mappings != nil {
			mappedChannelAccountID, lookupErr := s.mappings.ChannelAccountIDFor(tidCtx, channel, credentialID)
			if lookupErr != nil && !errors.Is(lookupErr, repository.ErrPlatformAccountUnmapped) {
				return lookupErr
			}
			if lookupErr == nil && mappedChannelAccountID != 0 {
				mappedAccount, accountErr := s.accounts.GetByID(tidCtx, tid, mappedChannelAccountID)
				if accountErr != nil {
					return accountErr
				}
				if mappedAccount == nil || mappedAccount.TenantID != tid {
					return fmt.Errorf("%w: 发送账号映射的渠道账号不存在", utils.ErrInvalidInput)
				}
			}
		}
	}
	return nil
}

func (s *LeadMiningNotifyRouteService) channelCode(ctx context.Context, tenantID, channelID uint) (string, error) {
	if s.channels == nil {
		return "", nil
	}
	channel, err := s.channels.GetByID(ctx, tenantID, channelID)
	if err != nil {
		return "", err
	}
	if channel == nil {
		channel, err = s.channels.GetByID(tenant.WithSystemScope(ctx), 0, channelID)
		if err != nil {
			return "", err
		}
	}
	if channel == nil {
		return "", fmt.Errorf("%w: 渠道账号所属渠道不存在", utils.ErrInvalidInput)
	}
	return strings.ToLower(strings.TrimSpace(channel.Code)), nil
}

func (s *LeadMiningNotifyRouteService) Create(ctx context.Context, m *model.LeadMiningNotifyRoute) error {
	if err := validateNotifyRouteSemantics(m); err != nil {
		return err
	}
	if err := s.validateCreate(ctx, m); err != nil {
		return err
	}
	if m.RouteID == "" {
		m.RouteID = fmt.Sprintf("lnr_%d", time.Now().UnixNano())
	}
	return s.repo.Create(ctx, m)
}

func (s *LeadMiningNotifyRouteService) List(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	return s.repo.List(ctx, channel, accountID)
}

type NotifyRouteView struct {
	model.LeadMiningNotifyRoute
	ReadinessGaps []string `json:"readiness_gaps,omitempty"`
}

func (s *LeadMiningNotifyRouteService) ListWithReadiness(ctx context.Context, channel, accountID string) ([]NotifyRouteView, error) {
	routes, err := s.repo.List(ctx, channel, accountID)
	if err != nil {
		return nil, err
	}
	accounts, users := s.readinessDeps(ctx, routes)
	views := make([]NotifyRouteView, 0, len(routes))
	for i := range routes {
		views = append(views, NotifyRouteView{
			LeadMiningNotifyRoute: routes[i],
			ReadinessGaps:         s.notifyRouteReadiness(ctx, &routes[i], accounts[routes[i].ChannelAccountID], users),
		})
	}
	return views, nil
}

func (s *LeadMiningNotifyRouteService) notifyRouteReadiness(ctx context.Context, route *model.LeadMiningNotifyRoute, account *model.ChannelAccount, users map[uint]*model.SystemUser) []string {
	gaps := notifyRouteReadiness(route, account, users)
	credentialID, err := parseLeadNotifyTargetAccountID(route.Target)
	if err != nil {
		return gaps
	}
	for _, channel := range leadNotifyTypesForRoute(route) {
		if channel == model.LeadNotifyChannelInApp {
			continue
		}
		if err := validateLeadNotifyExternalCredential(ctx, route.TenantID, channel, credentialID); err != nil {
			gaps = append(gaps, fmt.Sprintf("%s 发送账号不可用，请检查租户、启用状态和应用凭据", notifyChannelLabel(channel)))
		}
	}
	return gaps
}

func (s *LeadMiningNotifyRouteService) readinessDeps(ctx context.Context, routes []model.LeadMiningNotifyRoute) (map[uint]*model.ChannelAccount, map[uint]*model.SystemUser) {
	accounts := make(map[uint]*model.ChannelAccount, len(routes))
	users := make(map[uint]*model.SystemUser)
	if s.accounts == nil || s.users == nil {
		return accounts, users
	}
	tid := tenant.WriteTenantID(ctx)
	if tid == 0 {
		return accounts, users
	}
	ownerIDs := make(map[uint]struct{})
	for i := range routes {
		id := routes[i].ChannelAccountID
		if id == 0 {
			continue
		}
		if _, done := accounts[id]; done {
			continue
		}
		acc, err := s.accounts.GetByID(ctx, tid, id)
		if err != nil || acc == nil || acc.TenantID != tid || acc.ID != id {
			continue
		}
		accounts[id] = acc
		for _, raw := range acc.OwnerUserIDs {
			uid, convErr := strconv.ParseUint(strings.TrimSpace(raw), 10, strconv.IntSize)
			if convErr == nil && uid > 0 {
				ownerIDs[uint(uid)] = struct{}{}
			}
		}
	}
	for uid := range ownerIDs {
		user, err := s.users.GetByID(ctx, uid)
		if err == nil && user != nil && user.ID == uid && user.TenantID == tid {
			users[uid] = user
		}
	}
	return accounts, users
}

func (s *LeadMiningNotifyRouteService) Delete(ctx context.Context, routeID string) error {
	return s.repo.Delete(ctx, routeID)
}

func (s *LeadMiningNotifyRouteService) ListEnabledByAccount(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	return s.repo.ListEnabledByAccount(ctx, channel, accountID)
}

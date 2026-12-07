package service

import (
	"context"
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
	for _, raw := range m.NotifyTypes {
		switch normalizeLeadNotifyChannel(string(raw)) {
		case model.LeadNotifyChannelInApp:
		case model.LeadNotifyChannelTelegram, model.LeadNotifyChannelFeishu, model.LeadNotifyChannelWeCom:
		default:
			return fmt.Errorf("%w: %q", ErrInvalidNotifyType, string(raw))
		}
	}
	return nil
}

// notifyRouteReadiness 返回这条路由「能不能真的投出去」的缺口说明。
//
// 收件人固定为渠道账号负责人，负责人的通道身份（企微 userid / 飞书 open_id /
// TG chat_id）存在 system_users，因此缺口判据是「负责人有没有配这个通道」，
// 不再是路由里有没有 target 字符串。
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
	types := uniqueLeadNotifyStrings([]string(m.NotifyTypes))
	if len(types) == 0 {
		gaps = append(gaps, "未选通知方式，将回落为站内")
	}
	if account == nil {
		return append(gaps, "渠道账号不存在或已删除")
	}
	owners := uniqueLeadNotifyStrings([]string(account.OwnerUserIDs))
	if len(owners) == 0 {
		return append(gaps, "渠道账号未设置负责人，通知无法送达")
	}
	for _, raw := range types {
		channel := normalizeLeadNotifyChannel(raw)
		if channel == model.LeadNotifyChannelInApp {
			continue
		}
		if m.ChannelAccountID == 0 && strings.TrimSpace(m.Channel) == "" {
			gaps = append(gaps, "多账号渠道缺少发送账号，无法确定用哪套凭据")
			continue
		}
		missing := make([]string, 0, len(owners))
		for _, owner := range owners {
			uid, err := strconv.ParseUint(strings.TrimSpace(owner), 10, 64)
			if err != nil || uid == 0 {
				continue
			}
			user := users[uint(uid)]
			if user == nil {
				missing = append(missing, fmt.Sprintf("#%s 已不存在", owner))
				continue
			}
			switch channel {
			case model.LeadNotifyChannelWeCom:
				if strings.TrimSpace(user.WeComUserID) == "" {
					missing = append(missing, fmt.Sprintf("%s 缺企微 userid", userDisplayName(user)))
				}
			case model.LeadNotifyChannelFeishu:
				if strings.TrimSpace(user.FeishuOpenID) == "" {
					missing = append(missing, fmt.Sprintf("%s 缺飞书 open_id", userDisplayName(user)))
				}
			case model.LeadNotifyChannelTelegram:
				if strings.TrimSpace(user.TelegramChatID) == "" {
					missing = append(missing, fmt.Sprintf("%s 缺 TG chat_id", userDisplayName(user)))
				}
			}
		}
		if len(missing) > 0 {
			gaps = append(gaps, fmt.Sprintf("%s 通道待补：%s", notifyChannelLabel(channel), strings.Join(missing, "、")))
		}
	}
	return gaps
}

// userDisplayName 员工展示名：优先真实姓名，退化为用户名。
func userDisplayName(u *model.SystemUser) string {
	if u == nil {
		return ""
	}
	if strings.TrimSpace(u.RealName) != "" {
		return u.RealName
	}
	return u.Username
}

// notifyChannelLabel 通道的中文名，与前端选项一一对应。
func notifyChannelLabel(channel string) string {
	switch normalizeLeadNotifyChannel(channel) {
	case model.LeadNotifyChannelWeCom:
		return "企业微信"
	case model.LeadNotifyChannelFeishu:
		return "飞书"
	case model.LeadNotifyChannelTelegram:
		return "Telegram"
	default:
		return "站内"
	}
}

type LeadMiningNotifyRouteService struct {
	repo     *repository.LeadMiningNotifyRouteRepository
	accounts repository.ChannelAccountRepository
	users    leadNotifyUserStore
}

func NewLeadMiningNotifyRouteService() *LeadMiningNotifyRouteService {
	return &LeadMiningNotifyRouteService{
		repo:     repository.NewLeadMiningNotifyRouteRepository(),
		accounts: repository.NewChannelAccountRepository(),
		users:    repository.NewLeadNotifyUserRepository(nil),
	}
}

// NewLeadMiningNotifyRouteServiceWithDeps 供测试注入仓储；nil 依赖按缺口降级，不 panic。
func NewLeadMiningNotifyRouteServiceWithDeps(
	repo *repository.LeadMiningNotifyRouteRepository,
	accounts repository.ChannelAccountRepository,
	users leadNotifyUserStore,
) *LeadMiningNotifyRouteService {
	return &LeadMiningNotifyRouteService{repo: repo, accounts: accounts, users: users}
}

func (s *LeadMiningNotifyRouteService) Create(ctx context.Context, m *model.LeadMiningNotifyRoute) error {
	if err := validateNotifyRouteSemantics(m); err != nil {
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

// NotifyRouteView 是读侧视图：原样带上路由字段，外加「这条路由投不出去」的缺口。
//
// 缺口不阻塞写入（历史路由可能先建后补），但必须能被管理员看见——否则一条
// 负责人没配企微身份的路由会一直静默失败到有人翻 outbox。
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
			ReadinessGaps:         notifyRouteReadiness(&routes[i], accounts[routes[i].ChannelAccountID], users),
		})
	}
	return views, nil
}

// readinessDeps 批量取补齐缺口判断所需的账号与员工，避免逐行查询。
// 任何一侧不可用都退化为空集合（缺口文案会变成「账号不存在」，读侧不因此报错）。
func (s *LeadMiningNotifyRouteService) readinessDeps(ctx context.Context, routes []model.LeadMiningNotifyRoute) (map[uint]*model.ChannelAccount, map[uint]*model.SystemUser) {
	accounts := make(map[uint]*model.ChannelAccount, len(routes))
	users := make(map[uint]*model.SystemUser)
	if s.accounts == nil || s.users == nil {
		return accounts, users
	}
	tid, ok := tenant.FromContext(ctx)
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
		if err != nil || acc == nil {
			continue
		}
		accounts[id] = acc
		for _, raw := range acc.OwnerUserIDs {
			uid, convErr := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 64)
			if convErr == nil && uid > 0 {
				ownerIDs[uint(uid)] = struct{}{}
			}
		}
	}
	if !ok {
		return accounts, users
	}
	for uid := range ownerIDs {
		user, err := s.users.GetByID(ctx, uid)
		if err == nil && user != nil {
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

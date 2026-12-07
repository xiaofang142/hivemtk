package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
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
// 与 validateNotifyRouteSemantics 分工不同：那个函数守的是入库语义（收件人是不是
// 员工 ID、通道是不是已知枚举），历史契约要求它放行 target 未填的路由以便先建后补。
// 本函数只用于读侧提示与审计，不阻塞创建——否则改一条历史路由就会被新校验拦住。
func notifyRouteReadiness(m *model.LeadMiningNotifyRoute) []string {
	var gaps []string
	needsTarget := false
	for _, raw := range m.NotifyTypes {
		if normalizeLeadNotifyChannel(string(raw)) != model.LeadNotifyChannelInApp {
			needsTarget = true
		}
	}
	if needsTarget {
		target := strings.TrimSpace(m.Target)
		if target == "" {
			gaps = append(gaps, "外部通道缺少 target，投递时会记 no_target 并跳过")
		} else if _, err := parseLeadNotifyTargetAccountID(target); err != nil {
			gaps = append(gaps, "target 无法解析为 accountID:目标，投递时会记 no_target 并跳过")
		}
	}
	switch strings.ToLower(strings.TrimSpace(m.Scope)) {
	case "account":
		if m.ChannelAccountID == 0 {
			gaps = append(gaps, "scope=account 但未填 channel_account_id，选路时不会命中")
		}
	case "channel":
		if strings.TrimSpace(m.Channel) == "" {
			gaps = append(gaps, "scope=channel 但未填 channel，选路时不会命中")
		}
	}
	if len(uniqueLeadNotifyStrings([]string(m.NotifyTypes))) == 0 {
		gaps = append(gaps, "未选通知通道，将回落为站内")
	}
	return gaps
}

type LeadMiningNotifyRouteService struct {
	repo *repository.LeadMiningNotifyRouteRepository
}

func NewLeadMiningNotifyRouteService() *LeadMiningNotifyRouteService {
	return &LeadMiningNotifyRouteService{repo: repository.NewLeadMiningNotifyRouteRepository()}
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
// 缺口不阻塞写入（历史契约要求先建后补），但必须能被管理员看见——否则一条
// target 没填的企微路由会一直静默失败到有人翻 outbox。
type NotifyRouteView struct {
	model.LeadMiningNotifyRoute
	ReadinessGaps []string `json:"readiness_gaps,omitempty"`
}

func (s *LeadMiningNotifyRouteService) ListWithReadiness(ctx context.Context, channel, accountID string) ([]NotifyRouteView, error) {
	routes, err := s.repo.List(ctx, channel, accountID)
	if err != nil {
		return nil, err
	}
	views := make([]NotifyRouteView, 0, len(routes))
	for i := range routes {
		views = append(views, NotifyRouteView{
			LeadMiningNotifyRoute: routes[i],
			ReadinessGaps:         notifyRouteReadiness(&routes[i]),
		})
	}
	return views, nil
}

func (s *LeadMiningNotifyRouteService) Delete(ctx context.Context, routeID string) error {
	return s.repo.Delete(ctx, routeID)
}

func (s *LeadMiningNotifyRouteService) ListEnabledByAccount(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	return s.repo.ListEnabledByAccount(ctx, channel, accountID)
}

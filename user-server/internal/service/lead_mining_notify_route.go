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
	ErrInvalidNotifyType      = fmt.Errorf("%w: 不支持的通知通道（仅站内/TG/飞书）", utils.ErrInvalidInput)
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
		switch strings.ToLower(strings.TrimSpace(string(raw))) {
		case "", "in_app", "inapp", "telegram", "tg", "feishu", "lark", "wecom", "wecom_cs", "wechat_work", "qywx":
		default:
			return fmt.Errorf("%w: %q", ErrInvalidNotifyType, string(raw))
		}
	}
	return nil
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

func (s *LeadMiningNotifyRouteService) Delete(ctx context.Context, routeID string) error {
	return s.repo.Delete(ctx, routeID)
}

func (s *LeadMiningNotifyRouteService) ListEnabledByAccount(ctx context.Context, channel, accountID string) ([]model.LeadMiningNotifyRoute, error) {
	return s.repo.ListEnabledByAccount(ctx, channel, accountID)
}

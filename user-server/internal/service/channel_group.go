package service

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

var (
	ErrChannelGroupNotFound   = errors.New("渠道分组不存在")
	ErrChannelDisabled        = errors.New("渠道已停用")
	ErrChannelAccountDisabled = errors.New("渠道账号已停用")
)

const channelGroupEnabledDefault = "1"

type ChannelGroupService interface {
	List(ctx context.Context, tenantID uint, keyword string, enabled *bool) ([]dto.ChannelGroupOption, error)
	GetByCode(ctx context.Context, code string) (*dto.ChannelGroupOption, error)
	ListOptions(ctx context.Context, tenantID uint, q dto.ChannelListQuery) ([]dto.ChannelOption, error)
	GetOption(ctx context.Context, tenantID, id uint) (*dto.ChannelOption, error)
	ResolveAccountGroup(ctx context.Context, tenantID uint, groupCode string, channelGroupID uint) (string, error)
	IsEnabledForTenant(ctx context.Context, tenantID uint, groupCode string) (bool, error)
	SetTenantEnabled(ctx context.Context, tenantID, groupID uint, enabled bool) error
}

type channelGroupService struct {
	groups repository.ChannelGroupRepository
	states repository.ChannelGroupStateRepository
}

func NewChannelGroupService() ChannelGroupService {
	return &channelGroupService{
		groups: repository.NewChannelGroupRepository(),
		states: repository.NewChannelGroupStateRepository(),
	}
}

func NewChannelGroupServiceWithDeps(groups repository.ChannelGroupRepository, states repository.ChannelGroupStateRepository) ChannelGroupService {
	return &channelGroupService{groups: groups, states: states}
}

func toChannelGroupOption(group *model.ChannelGroup) dto.ChannelGroupOption {
	return dto.ChannelGroupOption{
		ID:           group.ID,
		GroupCode:    group.Code,
		Name:         group.Name,
		Direction:    group.Direction,
		OutboundPath: group.OutboundPath,
		MineMode:     group.MineMode,
		Transports:   []string(group.Transports),
		Capabilities: map[string]any(group.Capabilities),
		Experimental: group.Experimental,
		Enabled:      group.Enabled,
		SortOrder:    group.SortOrder,
		Remark:       group.Remark,
	}
}

func toChannelOption(group *model.ChannelGroup, enabled bool) dto.ChannelOption {
	return dto.ChannelOption{
		ID:      group.ID,
		Name:    group.Name,
		Code:    group.Code,
		Type:    group.Direction,
		Enabled: enabled,
		Remark:  group.Remark,
	}
}

func parseEnabledState(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "1", "true":
		return true
	case "0", "false":
		return false
	default:
		return false
	}
}

func (s *channelGroupService) tenantGroupEnabled(ctx context.Context, tenantID uint, group *model.ChannelGroup) (bool, error) {
	if group == nil || !group.Enabled {
		return false, nil
	}
	if s == nil || s.states == nil || !s.states.Available() || tenantID == 0 {
		return group.Enabled, nil
	}
	value, err := s.states.Get(ctx, tenantID, group.Code)
	if err != nil {
		return false, err
	}
	return parseEnabledState(value), nil
}

func (s *channelGroupService) loadGroups(ctx context.Context, keyword string) ([]model.ChannelGroup, error) {
	if s == nil || s.groups == nil || !s.groups.Available() {
		return nil, repository.ErrChannelGroupStoreUnavailable
	}
	return s.groups.List(ctx, repository.ChannelGroupListOptions{Keyword: strings.TrimSpace(keyword)})
}

func (s *channelGroupService) List(ctx context.Context, tenantID uint, keyword string, enabled *bool) ([]dto.ChannelGroupOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	rows, err := s.loadGroups(ctx, keyword)
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelGroupOption, 0, len(rows))
	for i := range rows {
		effective, err := s.tenantGroupEnabled(ctx, tenantID, &rows[i])
		if err != nil {
			return nil, err
		}
		if enabled != nil && effective != *enabled {
			continue
		}
		opt := toChannelGroupOption(&rows[i])
		opt.Enabled = effective
		out = append(out, opt)
	}
	return out, nil
}

func (s *channelGroupService) GetByCode(ctx context.Context, code string) (*dto.ChannelGroupOption, error) {
	if s == nil || s.groups == nil || !s.groups.Available() {
		return nil, repository.ErrChannelGroupStoreUnavailable
	}
	group, err := s.groups.GetByCode(ctx, strings.ToLower(strings.TrimSpace(code)))
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrChannelGroupNotFound
	}
	opt := toChannelGroupOption(group)
	return &opt, nil
}

func (s *channelGroupService) ListOptions(ctx context.Context, tenantID uint, q dto.ChannelListQuery) ([]dto.ChannelOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	rows, err := s.loadGroups(ctx, q.Keyword)
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelOption, 0, len(rows))
	for i := range rows {
		effective, err := s.tenantGroupEnabled(ctx, tenantID, &rows[i])
		if err != nil {
			return nil, err
		}
		if q.Enabled != nil && effective != *q.Enabled {
			continue
		}
		out = append(out, toChannelOption(&rows[i], effective))
	}
	if q.Offset > 0 {
		if q.Offset >= len(out) {
			return []dto.ChannelOption{}, nil
		}
		out = out[q.Offset:]
	}
	if q.Limit > 0 && q.Limit < len(out) {
		out = out[:q.Limit]
	}
	return out, nil
}

func (s *channelGroupService) GetOption(ctx context.Context, tenantID, id uint) (*dto.ChannelOption, error) {
	if tenantID == 0 || id == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if s == nil || s.groups == nil || !s.groups.Available() {
		return nil, repository.ErrChannelGroupStoreUnavailable
	}
	group, err := s.groups.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrChannelGroupNotFound
	}
	effective, err := s.tenantGroupEnabled(ctx, tenantID, group)
	if err != nil {
		return nil, err
	}
	opt := toChannelOption(group, effective)
	return &opt, nil
}

func (s *channelGroupService) lookupGroupID(ctx context.Context, id uint) (*model.ChannelGroup, error) {
	if s == nil || s.groups == nil || !s.groups.Available() {
		return nil, repository.ErrChannelGroupStoreUnavailable
	}
	group, err := s.groups.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if group == nil || !group.Enabled {
		return nil, ErrChannelGroupNotFound
	}
	return group, nil
}

func (s *channelGroupService) ResolveAccountGroup(ctx context.Context, tenantID uint, groupCode string, channelGroupID uint) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(groupCode))
	if normalized != "" {
		if s == nil || s.groups == nil || !s.groups.Available() {
			return "", repository.ErrChannelGroupStoreUnavailable
		}
		group, err := s.groups.GetByCode(ctx, normalized)
		if err != nil {
			return "", err
		}
		if group == nil || !group.Enabled {
			return "", ErrChannelGroupNotFound
		}
		if channelGroupID != 0 {
			byID, err := s.lookupGroupID(ctx, channelGroupID)
			if err != nil {
				return "", err
			}
			if byID.Code != group.Code {
				return "", ErrChannelAccountInvalid
			}
		}
		return group.Code, nil
	}
	if channelGroupID == 0 {
		return "", ErrChannelAccountInvalid
	}
	group, err := s.lookupGroupID(ctx, channelGroupID)
	if err != nil {
		return "", err
	}
	return group.Code, nil
}

func (s *channelGroupService) IsEnabledForTenant(ctx context.Context, tenantID uint, groupCode string) (bool, error) {
	code := strings.ToLower(strings.TrimSpace(groupCode))
	if tenantID == 0 || code == "" {
		return false, nil
	}
	if s == nil || s.groups == nil || !s.groups.Available() {
		return false, repository.ErrChannelGroupStoreUnavailable
	}
	group, err := s.groups.GetByCode(ctx, code)
	if err != nil {
		return false, err
	}
	if group == nil || !group.Enabled {
		return false, nil
	}
	return s.tenantGroupEnabled(ctx, tenantID, group)
}

func (s *channelGroupService) SetTenantEnabled(ctx context.Context, tenantID, groupID uint, enabled bool) error {
	if tenantID == 0 || groupID == 0 {
		return ErrChannelAccountInvalid
	}
	group, err := s.lookupGroupID(ctx, groupID)
	if err != nil {
		return err
	}
	if s == nil || s.states == nil || !s.states.Available() {
		return repository.ErrChannelStoreUnavailable
	}
	value := "0"
	if enabled {
		value = channelGroupEnabledDefault
	}
	return s.states.Set(ctx, tenantID, group.Code, value)
}

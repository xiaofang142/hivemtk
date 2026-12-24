package service

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/repository"
)

var ErrChannelGroupNotFound = errors.New("渠道分组不存在")

type ChannelGroupService interface {
	List(ctx context.Context, tenantID uint, keyword string, enabled *bool) ([]dto.ChannelGroupOption, error)
	GetByCode(ctx context.Context, code string) (*dto.ChannelGroupOption, error)
	ResolveAccountGroup(ctx context.Context, tenantID uint, groupCode string, legacyChannelID uint) (string, error)
}

type channelGroupService struct {
	groups   repository.ChannelGroupRepository
	channels ChannelMasterService
}

func NewChannelGroupService() ChannelGroupService {
	return &channelGroupService{
		groups:   repository.NewChannelGroupRepository(),
		channels: NewChannelMasterService(),
	}
}

func NewChannelGroupServiceWithDeps(groups repository.ChannelGroupRepository, channels ChannelMasterService) ChannelGroupService {
	return &channelGroupService{groups: groups, channels: channels}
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

func (s *channelGroupService) List(ctx context.Context, tenantID uint, keyword string, enabled *bool) ([]dto.ChannelGroupOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if s == nil || s.groups == nil || !s.groups.Available() {
		return nil, repository.ErrChannelGroupStoreUnavailable
	}
	rows, err := s.groups.List(ctx, repository.ChannelGroupListOptions{Enabled: enabled, Keyword: strings.TrimSpace(keyword)})
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelGroupOption, 0, len(rows))
	for i := range rows {
		out = append(out, toChannelGroupOption(&rows[i]))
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

func (s *channelGroupService) ResolveAccountGroup(ctx context.Context, tenantID uint, groupCode string, legacyChannelID uint) (string, error) {
	if code := strings.ToLower(strings.TrimSpace(groupCode)); code != "" {
		if s == nil || s.groups == nil || !s.groups.Available() {
			return "", repository.ErrChannelGroupStoreUnavailable
		}
		group, err := s.groups.GetByCode(ctx, code)
		if err != nil {
			return "", err
		}
		if group == nil || !group.Enabled {
			return "", ErrChannelGroupNotFound
		}
		return group.Code, nil
	}
	if legacyChannelID != 0 {
		if s == nil || s.channels == nil {
			return "", repository.ErrChannelStoreUnavailable
		}
		channel, err := s.channels.Get(ctx, tenantID, legacyChannelID)
		if err != nil {
			return "", err
		}
		return channelgroup.LegacyChannelGroupCode(channel.Code), nil
	}
	return "", ErrChannelAccountInvalid
}

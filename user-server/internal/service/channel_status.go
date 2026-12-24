package service

import (
	"context"
	"errors"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	ErrChannelDisabled        = errors.New("渠道已停用")
	ErrChannelAccountDisabled = errors.New("渠道账号已停用")
)

type ChannelStatusReader interface {
	Available() bool
	ChannelByID(ctx context.Context, tenantID, id uint) (*model.Channel, error)
	AccountByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error)
}

type channelStatusReader struct {
	ch  repository.ChannelRepository
	acc repository.ChannelAccountRepository
}

func NewChannelStatusReader(ch repository.ChannelRepository, acc repository.ChannelAccountRepository) ChannelStatusReader {
	return &channelStatusReader{ch: ch, acc: acc}
}

func (r *channelStatusReader) Available() bool {
	return r != nil && r.ch != nil && r.ch.Available() && r.acc != nil && r.acc.Available()
}

func (r *channelStatusReader) ChannelByID(ctx context.Context, tenantID, id uint) (*model.Channel, error) {
	ch, err := r.ch.GetByID(ctx, tenantID, id)
	if err != nil || ch != nil {
		return ch, err
	}
	return r.ch.GetByID(tenant.WithSystemScope(ctx), repository.ChannelGlobalTenantID, id)
}

func (r *channelStatusReader) AccountByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error) {
	return r.acc.GetByID(ctx, tenantID, id)
}

type ChannelStatusService interface {
	RequireRunnable(ctx context.Context, tenantID, channelID, accountID uint) (*ResolvedChannelAccount, error)
	AccountEnabled(ctx context.Context, tenantID, accountID uint) (bool, error)
	ChannelEnabled(ctx context.Context, tenantID uint, code string) (bool, error)
}

type ChannelRunnableGate interface {
	RequireRunnable(ctx context.Context, tenantID, channelID, accountID uint) (*ResolvedChannelAccount, error)
}

type channelStatusService struct {
	reader ChannelStatusReader
	preset ChannelService
	groups repository.ChannelGroupRepository
}

func NewChannelStatusService() ChannelStatusService {
	return &channelStatusService{
		reader: NewChannelStatusReader(repository.NewChannelRepository(), repository.NewChannelAccountRepository()),
		preset: NewChannelService(),
		groups: repository.NewChannelGroupRepository(),
	}
}

func NewChannelStatusServiceWithDeps(reader ChannelStatusReader, preset ChannelService) ChannelStatusService {
	return &channelStatusService{reader: reader, preset: preset, groups: repository.NewChannelGroupRepository()}
}

func normalizeServiceGroupCode(code string) string {
	normalized := strings.ToLower(strings.TrimSpace(code))
	if normalized == "" {
		return ""
	}
	if channelgroup.KnownGroupCode(normalized) {
		return normalized
	}
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(normalized); ok {
		return mapped
	}
	return normalized
}

func groupEnabledForRunnable(ctx context.Context, groups repository.ChannelGroupRepository, groupCode string) (bool, error) {
	if groupCode == "" {
		return false, nil
	}
	if groups != nil && groups.Available() {
		group, err := groups.GetByCode(ctx, groupCode)
		if err != nil {
			return false, err
		}
		if group != nil {
			return group.Enabled, nil
		}
		return channelgroup.KnownGroupCode(groupCode), nil
	}
	return channelgroup.KnownGroupCode(groupCode), nil
}

func (s *channelStatusService) RequireRunnable(ctx context.Context, tenantID, channelID, accountID uint) (*ResolvedChannelAccount, error) {
	if tenantID == 0 || accountID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if s == nil || s.reader == nil || !s.reader.Available() {
		return nil, repository.ErrChannelStoreUnavailable
	}
	acc, err := s.reader.AccountByID(ctx, tenantID, accountID)
	if err != nil {
		return nil, err
	}
	if acc == nil || acc.Status != 1 {
		return nil, ErrChannelAccountDisabled
	}
	groupCode := normalizeServiceGroupCode(acc.GroupCode)
	if channelID != 0 {
		ch, channelErr := s.reader.ChannelByID(ctx, tenantID, channelID)
		if channelErr != nil {
			return nil, channelErr
		}
		if ch == nil || !ch.Enabled {
			return nil, ErrChannelDisabled
		}
		if s.preset != nil {
			tenantEnabled, presetErr := s.preset.IsEnabledForTenant(ctx, tenantID, ch.Code)
			if presetErr != nil {
				return nil, presetErr
			}
			if !tenantEnabled {
				return nil, ErrChannelDisabled
			}
		}
		legacyGroup := channelgroup.LegacyChannelGroupCode(ch.Code)
		if groupCode != "" && groupCode != legacyGroup {
			return nil, ErrChannelAccountDisabled
		}
		if groupCode == "" {
			groupCode = legacyGroup
		}
	} else {
		enabled, groupErr := groupEnabledForRunnable(ctx, s.groups, groupCode)
		if groupErr != nil {
			return nil, groupErr
		}
		if !enabled {
			return nil, ErrChannelDisabled
		}
	}
	return &ResolvedChannelAccount{
		TenantID: tenantID, ChannelID: channelID, AccountID: accountID,
		GroupCode: groupCode, IdentifyCode: acc.IdentifyCode,
	}, nil
}

func (s *channelStatusService) AccountEnabled(ctx context.Context, tenantID, accountID uint) (bool, error) {
	if tenantID == 0 || accountID == 0 || s == nil || s.reader == nil || !s.reader.Available() {
		return false, repository.ErrChannelStoreUnavailable
	}
	acc, err := s.reader.AccountByID(ctx, tenantID, accountID)
	if err != nil {
		return false, err
	}
	return acc != nil && acc.Status == 1, nil
}

func (s *channelStatusService) ChannelEnabled(ctx context.Context, tenantID uint, code string) (bool, error) {
	if tenantID == 0 || code == "" || s == nil || s.preset == nil {
		return false, ErrChannelAccountInvalid
	}
	return s.preset.IsEnabledForTenant(ctx, tenantID, code)
}

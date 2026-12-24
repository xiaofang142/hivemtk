package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/repository"
)

type ChannelCatalogService interface {
	Catalog(ctx context.Context, tenantID uint) (*dto.ChannelCatalogResponse, error)
	SetChannelEnabledForTenant(ctx context.Context, tenantID, channelID uint, enabled bool) error
}

type channelCatalogService struct {
	channelSvc    ChannelService
	accountSvc    ChannelAccountService
	masterSvc     ChannelMasterService
	mappings      repository.PlatformChannelAccountRepository
	senderOptions repository.LeadNotifySenderOptionsRepository
}

func NewChannelCatalogService() ChannelCatalogService {
	return &channelCatalogService{
		channelSvc:    NewChannelService(),
		accountSvc:    NewChannelAccountService(),
		masterSvc:     NewChannelMasterService(),
		mappings:      repository.NewPlatformChannelAccountRepository(),
		senderOptions: repository.NewLeadNotifySenderOptionsRepository(nil),
	}
}

func NewChannelCatalogServiceWithDeps(channelSvc ChannelService, accountSvc ChannelAccountService, masterSvc ChannelMasterService) ChannelCatalogService {
	return &channelCatalogService{
		channelSvc: channelSvc, accountSvc: accountSvc, masterSvc: masterSvc,
		mappings: repository.NewPlatformChannelAccountRepository(), senderOptions: repository.NewLeadNotifySenderOptionsRepository(nil),
	}
}

func (s *channelCatalogService) Catalog(ctx context.Context, tenantID uint) (*dto.ChannelCatalogResponse, error) {
	if tenantID == 0 {
		return nil, ErrPresetTenantScope
	}
	if s == nil || s.channelSvc == nil || s.accountSvc == nil {
		return nil, fmt.Errorf("channel catalog service not initialized")
	}
	channels, err := s.channelSvc.EnabledOptions(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	accounts, err := s.accountSvc.ListOptions(ctx, tenantID, dto.ChannelAccountListQuery{})
	if err != nil {
		return nil, err
	}
	enabledByID := make(map[uint]dto.ChannelOption, len(channels))
	enabledByGroup := make(map[string]dto.ChannelOption, len(channels))
	out := &dto.ChannelCatalogResponse{
		Channels: make([]dto.ChannelCatalogItem, 0, len(channels)),
		Accounts: make([]dto.ChannelAccountCatalogItem, 0, len(accounts)),
	}
	platforms := make(map[string]bool)
	for i := range channels {
		ch := channels[i]
		enabledByID[ch.ID] = ch
		groupCode := channelgroup.LegacyChannelGroupCode(ch.Code)
		if _, exists := enabledByGroup[groupCode]; !exists || ch.Code == groupCode {
			enabledByGroup[groupCode] = ch
		}
		if isCatalogTrackedPlatform(ch.Code) {
			platforms[strings.ToLower(strings.TrimSpace(ch.Code))] = true
		}
		label := ch.Name
		if label == "" {
			label = ch.Code
		}
		out.Channels = append(out.Channels, dto.ChannelCatalogItem{
			ID: ch.ID, Code: ch.Code, Name: ch.Name, Label: label, Enabled: ch.Enabled, Type: ch.Type,
		})
	}
	mappingByChannelAccount := make(map[uint]model.PlatformChannelAccount)
	readyPlatformAccountIDs := make(map[string]map[uint]bool)
	for platform := range platforms {
		if s.mappings != nil {
			mappings, mapErr := s.mappings.ListMappings(ctx, platform)
			if mapErr != nil {
				return nil, mapErr
			}
			for i := range mappings {
				mappingByChannelAccount[mappings[i].ChannelAccountID] = mappings[i]
			}
		}
		if s.senderOptions == nil {
			continue
		}
		switch platform {
		case model.LeadNotifyChannelWeCom:
			rows, listErr := s.senderOptions.ListWeCom(ctx)
			if listErr != nil {
				return nil, listErr
			}
			ready := make(map[uint]bool, len(rows))
			for i := range rows {
				ready[rows[i].ID] = true
			}
			readyPlatformAccountIDs[platform] = ready
		case model.LeadNotifyChannelFeishu:
			rows, listErr := s.senderOptions.ListFeishu(ctx)
			if listErr != nil {
				return nil, listErr
			}
			ready := make(map[uint]bool, len(rows))
			for i := range rows {
				ready[rows[i].ID] = true
			}
			readyPlatformAccountIDs[platform] = ready
		case model.LeadNotifyChannelTelegram:
			rows, listErr := s.senderOptions.ListTelegram(ctx)
			if listErr != nil {
				return nil, listErr
			}
			ready := make(map[uint]bool, len(rows))
			for i := range rows {
				ready[rows[i].ID] = true
			}
			readyPlatformAccountIDs[platform] = ready
		}
	}
	for i := range accounts {
		acc := accounts[i]
		ch, ok := enabledByGroup[channelgroup.LegacyChannelGroupCode(acc.GroupCode)]
		if !ok {
			continue
		}
		label := acc.Name
		if label == "" {
			label = acc.IdentifyCode
		}
		item := dto.ChannelAccountCatalogItem{
			ID: acc.ID, ChannelID: ch.ID, ChannelCode: ch.Code,
			Name: acc.Name, Label: label, IdentifyCode: acc.IdentifyCode,
			SelfIdentifyName: acc.SelfIdentifyName, Type: acc.Type,
			CredentialReady: true,
		}
		if isCatalogTrackedPlatform(ch.Code) {
			platform := strings.ToLower(strings.TrimSpace(ch.Code))
			item.Platform = platform
			item.CredentialReady = false
			if mapping, mapped := mappingByChannelAccount[acc.ID]; mapped {
				item.PlatformAccountID = mapping.PlatformAccountID
				if ready, tracked := readyPlatformAccountIDs[platform]; tracked {
					item.CredentialReady = ready[mapping.PlatformAccountID]
				} else {
					item.CredentialReady = true
				}
			}
		}
		out.Accounts = append(out.Accounts, item)
	}
	return out, nil
}

var catalogTrackedPlatforms = map[string]struct{}{
	strings.ToLower(model.LeadNotifyChannelTelegram): {},
	strings.ToLower(model.LeadNotifyChannelFeishu):   {},
	strings.ToLower(model.LeadNotifyChannelWeCom):    {},
	strings.ToLower(model.ChannelWeComCS):            {},
}

func isCatalogTrackedPlatform(code string) bool {
	_, ok := catalogTrackedPlatforms[strings.ToLower(strings.TrimSpace(code))]
	return ok
}

func (s *channelCatalogService) SetChannelEnabledForTenant(ctx context.Context, tenantID, channelID uint, enabled bool) error {
	if tenantID == 0 || channelID == 0 {
		return ErrPresetTenantScope
	}
	if s == nil || s.channelSvc == nil || s.masterSvc == nil {
		return fmt.Errorf("channel catalog service not initialized")
	}
	ch, err := s.masterSvc.Get(ctx, tenantID, channelID)
	if err != nil {
		return err
	}
	if ch == nil {
		return ErrChannelNotFound
	}
	err = s.channelSvc.SetPresetEnabledForTenant(ctx, tenantID, ch.Code, enabled)
	if !errors.Is(err, ErrPresetChannelNotFound) {
		return err
	}
	return s.masterSvc.Update(ctx, tenantID, channelID, &dto.ChannelSave{
		Name: ch.Name, Code: ch.Code, Type: ch.Type, Enabled: &enabled, Remark: ch.Remark,
	})
}

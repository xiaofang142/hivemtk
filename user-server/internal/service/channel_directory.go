package service

import (
	"context"
	"fmt"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/repository"
)

type ChannelDirectoryService interface {
	Catalog(ctx context.Context, tenantID uint) (*dto.ChannelCatalogResponse, error)
	SetChannelEnabledForTenant(ctx context.Context, tenantID, groupID uint, enabled bool) error
}

type channelDirectoryService struct {
	groups        ChannelGroupService
	accountSvc    ChannelAccountService
	mappings      repository.PlatformChannelAccountRepository
	senderOptions repository.LeadNotifySenderOptionsRepository
}

func NewChannelDirectoryService() ChannelDirectoryService {
	return &channelDirectoryService{
		groups:        NewChannelGroupService(),
		accountSvc:    NewChannelAccountService(),
		mappings:      repository.NewPlatformChannelAccountRepository(),
		senderOptions: repository.NewLeadNotifySenderOptionsRepository(nil),
	}
}

func NewChannelDirectoryServiceWithDeps(groups ChannelGroupService, accountSvc ChannelAccountService) ChannelDirectoryService {
	return &channelDirectoryService{
		groups:        groups,
		accountSvc:    accountSvc,
		mappings:      repository.NewPlatformChannelAccountRepository(),
		senderOptions: repository.NewLeadNotifySenderOptionsRepository(nil),
	}
}

func (s *channelDirectoryService) Catalog(ctx context.Context, tenantID uint) (*dto.ChannelCatalogResponse, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if s == nil || s.groups == nil || s.accountSvc == nil {
		return nil, fmt.Errorf("channel directory service not initialized")
	}
	enabled := true
	groups, err := s.groups.ListOptions(ctx, tenantID, dto.ChannelListQuery{Enabled: &enabled})
	if err != nil {
		return nil, err
	}
	accounts, err := s.accountSvc.ListOptions(ctx, tenantID, dto.ChannelAccountListQuery{})
	if err != nil {
		return nil, err
	}
	byCode := make(map[string]dto.ChannelOption, len(groups))
	out := &dto.ChannelCatalogResponse{
		Channels: make([]dto.ChannelCatalogItem, 0, len(groups)),
		Accounts: make([]dto.ChannelAccountCatalogItem, 0, len(accounts)),
	}
	platforms := make(map[string]bool)
	for i := range groups {
		group := groups[i]
		code := strings.ToLower(strings.TrimSpace(group.Code))
		if code == "" {
			continue
		}
		byCode[code] = group
		label := group.Name
		if label == "" {
			label = code
		}
		out.Channels = append(out.Channels, dto.ChannelCatalogItem{
			ID: group.ID, Code: code, Name: group.Name, Label: label, Enabled: group.Enabled, Type: group.Type,
		})
		if isCatalogTrackedPlatform(code) {
			platforms[code] = true
		}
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
		groupCode := strings.ToLower(strings.TrimSpace(acc.GroupCode))
		group, ok := byCode[groupCode]
		if !ok {
			continue
		}
		label := acc.Name
		if label == "" {
			label = acc.IdentifyCode
		}
		item := dto.ChannelAccountCatalogItem{
			ID: acc.ID, ChannelID: group.ID, ChannelCode: groupCode, GroupCode: groupCode,
			Name: acc.Name, Label: label, IdentifyCode: acc.IdentifyCode,
			SelfIdentifyName: acc.SelfIdentifyName, Type: acc.Type,
			CredentialReady: true,
		}
		if isCatalogTrackedPlatform(groupCode) {
			item.Platform = groupCode
			item.CredentialReady = false
			if mapping, mapped := mappingByChannelAccount[acc.ID]; mapped {
				item.PlatformAccountID = mapping.PlatformAccountID
				if ready, tracked := readyPlatformAccountIDs[groupCode]; tracked {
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

func (s *channelDirectoryService) SetChannelEnabledForTenant(ctx context.Context, tenantID, groupID uint, enabled bool) error {
	if tenantID == 0 || groupID == 0 {
		return ErrChannelAccountInvalid
	}
	if s == nil || s.groups == nil {
		return fmt.Errorf("channel directory service not initialized")
	}
	return s.groups.SetTenantEnabled(ctx, tenantID, groupID, enabled)
}

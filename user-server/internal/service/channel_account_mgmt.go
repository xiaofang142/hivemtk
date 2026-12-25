package service

import (
	"context"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type ChannelAccountManageService interface {
	ListManaged(ctx context.Context, tenantID uint, q dto.ChannelAccountListQuery) ([]dto.ChannelAccountDetail, int64, error)
	GetDetail(ctx context.Context, tenantID, id uint) (*dto.ChannelAccountDetail, error)
	UpdateManaged(ctx context.Context, tenantID, id uint, in *ChannelAccountManagedSave) error
	SetStatus(ctx context.Context, tenantID, id uint, status int) error
}

type ChannelAccountManagedSave struct {
	ChannelID                      *uint
	GroupCode                      *string
	Name                           *string
	Remark                         *string
	SelfIdentifyName               *string
	Type                           *string
	GroupReplyEnabled              *bool
	GroupReplyMessageThreshold     *int
	GroupLeadEnabled               *bool
	GroupLeadMessageThreshold      *int
	PrivateReplyEnabled            *bool
	PrivateReplyMessageThreshold   *int
	PrivateLeadEnabled             *bool
	PrivateLeadMessageThreshold    *int
	GroupProfileEnabled            *bool
	GroupProfileMessageThreshold   *int
	PrivateProfileEnabled          *bool
	PrivateProfileMessageThreshold *int
}

type channelAccountManageService struct {
	repo             repository.ChannelAccountRepository
	groups           ChannelGroupService
	channelGroups    repository.ChannelGroupRepository
	agents           accountBindingStore
	mgmt             repository.ChannelAccountManageRepository
	platformMappings repository.PlatformChannelAccountRepository
}

func NewChannelAccountManageService() ChannelAccountManageService {
	return &channelAccountManageService{
		repo:             repository.NewChannelAccountRepository(),
		groups:           NewChannelGroupService(),
		channelGroups:    repository.NewChannelGroupRepository(),
		agents:           repository.NewAIAgentRepository(),
		mgmt:             repository.NewChannelAccountManageRepository(),
		platformMappings: repository.NewPlatformChannelAccountRepository(),
	}
}

func NewChannelAccountManageServiceWithRepos(repo repository.ChannelAccountRepository, mgmt repository.ChannelAccountManageRepository) ChannelAccountManageService {
	return NewChannelAccountManageServiceWithRepositories(repo, mgmt, repository.NewAIAgentRepository())
}

func NewChannelAccountManageServiceWithRepositories(repo repository.ChannelAccountRepository, mgmt repository.ChannelAccountManageRepository, agents *repository.AIAgentRepository) ChannelAccountManageService {
	return &channelAccountManageService{repo: repo, groups: NewChannelGroupService(), channelGroups: repository.NewChannelGroupRepository(), mgmt: mgmt, agents: agents}
}

func (s *channelAccountManageService) ListManaged(ctx context.Context, tenantID uint, q dto.ChannelAccountListQuery) ([]dto.ChannelAccountDetail, int64, error) {
	if tenantID == 0 {
		return nil, 0, ErrChannelAccountInvalid
	}
	if s == nil || s.mgmt == nil || !s.mgmt.Available() {
		return nil, 0, repository.ErrChannelStoreUnavailable
	}
	if s.platformMappings != nil {
		if tid, ok := tenant.FromContext(ctx); !ok || tid != tenantID || tenant.IsSystemScope(ctx) {
			return nil, 0, ErrChannelAccountInvalid
		}
		if err := s.platformMappings.Synchronize(ctx); err != nil {
			return nil, 0, err
		}
	}
	groupCode := strings.TrimSpace(q.GroupCode)
	if groupCode == "" && q.ChannelID != 0 {
		resolved, err := s.groups.ResolveAccountGroup(ctx, tenantID, "", q.ChannelID)
		if err != nil {
			return nil, 0, err
		}
		groupCode = resolved
	}
	opts := repository.ChannelAccountListOptions{
		TenantID: tenantID, GroupCode: groupCode, Status: q.Status,
		Keyword: q.Keyword, IDs: q.IDs, Limit: q.Limit, Offset: q.Offset,
	}
	rows, err := s.mgmt.ListManaged(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.mgmt.CountManaged(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	out := make([]dto.ChannelAccountDetail, 0, len(rows))
	groupIDs := loadChannelGroupIDByCode(ctx, s.channelGroups)
	for i := range rows {
		out = append(out, toAccountDetail(&rows[i], groupIDs))
	}
	return out, total, nil
}

func (s *channelAccountManageService) GetDetail(ctx context.Context, tenantID, id uint) (*dto.ChannelAccountDetail, error) {
	if tenantID == 0 || id == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return nil, repository.ErrChannelStoreUnavailable
	}
	acc, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrChannelAccountNotFound
	}
	detail := toAccountDetail(acc, loadChannelGroupIDByCode(ctx, s.channelGroups))
	return &detail, nil
}

func (s *channelAccountManageService) UpdateManaged(ctx context.Context, tenantID, id uint, in *ChannelAccountManagedSave) error {
	if tenantID == 0 || id == 0 || in == nil {
		return ErrChannelAccountInvalid
	}
	if err := validateAccountMessageThresholds(in.GroupReplyMessageThreshold, in.GroupLeadMessageThreshold, in.PrivateReplyMessageThreshold, in.PrivateLeadMessageThreshold, in.GroupProfileMessageThreshold, in.PrivateProfileMessageThreshold); err != nil {
		return err
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return repository.ErrChannelStoreUnavailable
	}
	existing, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrChannelAccountNotFound
	}
	updates := map[string]any{}
	groupCode := existing.GroupCode
	var requestedGroupCode string
	var requestedGroupID uint
	if in.GroupCode != nil {
		requestedGroupCode = strings.TrimSpace(*in.GroupCode)
	}
	if in.ChannelID != nil {
		requestedGroupID = *in.ChannelID
	}
	if requestedGroupCode != "" || requestedGroupID != 0 {
		if s.groups == nil {
			return repository.ErrChannelGroupStoreUnavailable
		}
		resolved, err := s.groups.ResolveAccountGroup(ctx, tenantID, requestedGroupCode, requestedGroupID)
		if err != nil {
			return err
		}
		groupCode = resolved
		if groupCode != existing.GroupCode || (in.GroupCode != nil && requestedGroupCode != "") || in.ChannelID != nil {
			updates["group_code"] = resolved
		}
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return ErrChannelAccountInvalid
		}
		if err := validateChannelAccountTextLengths(name, "", ""); err != nil {
			return err
		}
		updates["name"] = name
	}
	if in.Remark != nil {
		if err := validateChannelAccountTextLengths("", "", *in.Remark); err != nil {
			return err
		}
		updates["remark"] = *in.Remark
	}
	if in.SelfIdentifyName != nil {
		if err := validateChannelAccountTextLengths("", *in.SelfIdentifyName, ""); err != nil {
			return err
		}
		updates["self_identify_name"] = *in.SelfIdentifyName
	}
	if in.Type != nil {
		typ := strings.ToLower(strings.TrimSpace(*in.Type))
		if typ != "" && !allowedChannelAccountTypes[typ] {
			return ErrChannelAccountInvalid
		}
		updates["type"] = typ
	}
	if existing.GroupCode != groupCode {
		if err := ensureChannelAccountNotPlatformMapped(ctx, s.platformMappings, existing.ID); err != nil {
			return err
		}
	}
	if existing.GroupCode != groupCode {
		if err := validateChannelGroupProvisioning(groupCode); err != nil {
			return err
		}
		if IsWeComManagedGroup(existing.GroupCode) || IsWeComManagedGroup(groupCode) {
			return errWeComManagedIdentity
		}
	}
	if in.Type != nil && strings.TrimSpace(*in.Type) != "" && strings.ToLower(strings.TrimSpace(*in.Type)) != "dm" &&
		(IsWeComManagedGroup(existing.GroupCode) || IsWeComManagedGroup(groupCode)) {
		return errWeComManagedIdentity
	}
	policyInput := &dto.ChannelAccountSave{
		AutoReplyAgentID:       existing.AutoReplyAgentID,
		LeadMiningAgentID:      existing.LeadMiningAgentID,
		CustomerProfileAgentID: existing.CustomerProfileAgentID,
		GroupReplyEnabled:      in.GroupReplyEnabled, GroupLeadEnabled: in.GroupLeadEnabled,
		GroupReplyMessageThreshold: in.GroupReplyMessageThreshold,
		GroupLeadMessageThreshold:  in.GroupLeadMessageThreshold,
		PrivateReplyEnabled:        in.PrivateReplyEnabled, PrivateLeadEnabled: in.PrivateLeadEnabled,
		PrivateReplyMessageThreshold:   in.PrivateReplyMessageThreshold,
		PrivateLeadMessageThreshold:    in.PrivateLeadMessageThreshold,
		GroupProfileEnabled:            in.GroupProfileEnabled,
		GroupProfileMessageThreshold:   in.GroupProfileMessageThreshold,
		PrivateProfileEnabled:          in.PrivateProfileEnabled,
		PrivateProfileMessageThreshold: in.PrivateProfileMessageThreshold,
	}
	for key, value := range accountMessagePolicyUpdates(policyInput) {
		updates[key] = value
	}
	if len(updates) == 0 {
		return nil
	}
	var enabled []accountAgentPolicy
	for _, policy := range accountAgentPolicies(policyInput) {
		if policy.enabled() {
			enabled = append(enabled, policy)
		}
	}
	return saveWithAccountBindings(ctx, s.agents, tenantID, enabled, func(txCtx context.Context) error {
		if err := s.repo.Update(txCtx, tenantID, id, updates); err != nil || len(enabled) == 0 {
			return err
		}
		current, err := s.repo.GetByID(txCtx, tenantID, id)
		if err != nil {
			return err
		}
		if current == nil {
			return ErrChannelAccountNotFound
		}
		bindings := storedAccountBindings(current)
		for _, policy := range enabled {
			if bound := bindings[policy.column]; bound == nil || *bound != *policy.agentID {
				return ErrChannelAccountInvalid
			}
		}
		return nil
	})
}

func (s *channelAccountManageService) SetStatus(ctx context.Context, tenantID, id uint, status int) error {
	if tenantID == 0 || id == 0 || (status != 0 && status != 1) {
		return ErrChannelAccountInvalid
	}
	if s == nil || s.repo == nil || !s.repo.Available() {
		return repository.ErrChannelStoreUnavailable
	}
	acc, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if acc == nil {
		return ErrChannelAccountNotFound
	}
	return s.repo.Update(ctx, tenantID, id, map[string]any{"status": status})
}

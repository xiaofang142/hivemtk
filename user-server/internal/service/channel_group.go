package service

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/repository"
)

var (
	ErrChannelGroupNotFound   = errors.New("渠道分组不存在")
	ErrChannelGroupInvalid    = errors.New("渠道分组参数错误")
	ErrChannelGroupExists     = errors.New("渠道分组已存在")
	ErrChannelGroupInUse      = errors.New("渠道分组正在使用")
	ErrChannelGroupProtected  = errors.New("内置渠道分组不可删除")
	ErrChannelDisabled        = errors.New("渠道已停用")
	ErrChannelAccountDisabled = errors.New("渠道账号已停用")
)

const channelGroupEnabledDefault = "1"

var channelGroupCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

var allowedChannelGroupDirections = map[string]bool{
	channelgroup.DirectionInbound:  true,
	channelgroup.DirectionOutbound: true,
	channelgroup.DirectionBoth:     true,
}

var allowedChannelGroupOutboundPaths = map[string]bool{
	channelgroup.OutboundPathBridgeOutbox: true,
	channelgroup.OutboundPathDirectAPI:    true,
	channelgroup.OutboundPathNone:         true,
}

var allowedChannelGroupMineModes = map[string]bool{
	channelgroup.MineModeBridge: true,
	channelgroup.MineModeDirect: true,
	channelgroup.MineModeNone:   true,
}

var allowedChannelGroupTransports = map[string]bool{
	"http":      true,
	"websocket": true,
	"internal":  true,
}

type ChannelGroupService interface {
	List(ctx context.Context, tenantID uint, keyword string, enabled *bool) ([]dto.ChannelGroupOption, error)
	GetByCode(ctx context.Context, code string) (*dto.ChannelGroupOption, error)
	GetByCodeForTenant(ctx context.Context, tenantID uint, code string) (*dto.ChannelGroupOption, error)
	ListOptions(ctx context.Context, tenantID uint, q dto.ChannelListQuery) ([]dto.ChannelOption, error)
	GetOption(ctx context.Context, tenantID, id uint) (*dto.ChannelOption, error)
	ResolveAccountGroup(ctx context.Context, tenantID uint, groupCode string, channelGroupID uint) (string, error)
	IsEnabledForTenant(ctx context.Context, tenantID uint, groupCode string) (bool, error)
	SetTenantEnabled(ctx context.Context, tenantID, groupID uint, enabled bool) error
	SetTenantEnabledByCode(ctx context.Context, tenantID uint, groupCode string, enabled bool) error
	Create(ctx context.Context, in *dto.ChannelGroupSave) (*dto.ChannelGroupOption, error)
	Update(ctx context.Context, groupCode string, in *dto.ChannelGroupSave) (*dto.ChannelGroupOption, error)
	Delete(ctx context.Context, groupCode string) error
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
	group, err := s.groups.GetByCode(ctx, channelgroup.Normalize(code))
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrChannelGroupNotFound
	}
	opt := toChannelGroupOption(group)
	return &opt, nil
}

func (s *channelGroupService) GetByCodeForTenant(ctx context.Context, tenantID uint, code string) (*dto.ChannelGroupOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	opt, err := s.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	group, err := s.groups.GetByCode(ctx, opt.GroupCode)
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
	opt.Enabled = effective
	return opt, nil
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
	normalized := normalizeServiceGroupCode(groupCode)
	if normalized != "" {
		if s == nil || s.groups == nil || !s.groups.Available() {
			return "", repository.ErrChannelGroupStoreUnavailable
		}
		group, err := s.groups.GetByCode(ctx, normalized)
		if err != nil {
			return "", err
		}
		if group == nil {
			return "", ErrChannelGroupNotFound
		}
		enabled, err := s.tenantGroupEnabled(ctx, tenantID, group)
		if err != nil {
			return "", err
		}
		if !enabled {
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
	enabled, err := s.tenantGroupEnabled(ctx, tenantID, group)
	if err != nil {
		return "", err
	}
	if !enabled {
		return "", ErrChannelGroupNotFound
	}
	return group.Code, nil
}

func (s *channelGroupService) IsEnabledForTenant(ctx context.Context, tenantID uint, groupCode string) (bool, error) {
	code := normalizeServiceGroupCode(groupCode)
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

func (s *channelGroupService) setTenantEnabled(ctx context.Context, tenantID uint, group *model.ChannelGroup, enabled bool) error {
	if s == nil || s.states == nil || !s.states.Available() {
		return repository.ErrChannelStoreUnavailable
	}
	value := "0"
	if enabled {
		value = channelGroupEnabledDefault
	}
	return s.states.Set(ctx, tenantID, group.Code, value)
}

func (s *channelGroupService) SetTenantEnabled(ctx context.Context, tenantID, groupID uint, enabled bool) error {
	if tenantID == 0 || groupID == 0 {
		return ErrChannelAccountInvalid
	}
	group, err := s.lookupGroupID(ctx, groupID)
	if err != nil {
		return err
	}
	return s.setTenantEnabled(ctx, tenantID, group, enabled)
}

func (s *channelGroupService) SetTenantEnabledByCode(ctx context.Context, tenantID uint, groupCode string, enabled bool) error {
	code := normalizeServiceGroupCode(groupCode)
	if tenantID == 0 || code == "" {
		return ErrChannelAccountInvalid
	}
	if s == nil || s.groups == nil || !s.groups.Available() {
		return repository.ErrChannelGroupStoreUnavailable
	}
	group, err := s.groups.GetByCode(ctx, code)
	if err != nil {
		return err
	}
	if group == nil || !group.Enabled {
		return ErrChannelGroupNotFound
	}
	return s.setTenantEnabled(ctx, tenantID, group, enabled)
}

func normalizeChannelGroupTransports(values []string) ([]string, error) {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		normalized := strings.ToLower(strings.TrimSpace(value))
		if normalized == "" {
			continue
		}
		if !allowedChannelGroupTransports[normalized] {
			return nil, ErrChannelGroupInvalid
		}
		if seen[normalized] {
			continue
		}
		seen[normalized] = true
		out = append(out, normalized)
	}
	return out, nil
}

func normalizeChannelGroupCapabilities(values map[string]any) (model.JSONMap, error) {
	if values == nil {
		return model.JSONMap{}, nil
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return nil, ErrChannelGroupInvalid
	}
	var out model.JSONMap
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil, ErrChannelGroupInvalid
	}
	for key := range out {
		if strings.TrimSpace(key) == "" {
			return nil, ErrChannelGroupInvalid
		}
	}
	return out, nil
}

func validateChannelGroupSaveInput(code string, in *dto.ChannelGroupSave) error {
	if in == nil || !channelGroupCodePattern.MatchString(code) || strings.TrimSpace(in.Name) == "" || len([]rune(strings.TrimSpace(in.Name))) > 100 {
		return ErrChannelGroupInvalid
	}
	if len([]rune(in.Remark)) > 500 {
		return ErrChannelGroupInvalid
	}
	return nil
}

func normalizedChannelGroupSaveFields(in *dto.ChannelGroupSave) (direction, outboundPath, mineMode string, transports []string, capabilities model.JSONMap, err error) {
	direction = strings.ToLower(strings.TrimSpace(in.Direction))
	if direction == "" {
		direction = channelgroup.DirectionBoth
	}
	if !allowedChannelGroupDirections[direction] {
		return "", "", "", nil, nil, ErrChannelGroupInvalid
	}
	outboundPath = strings.ToLower(strings.TrimSpace(in.OutboundPath))
	if outboundPath == "" {
		outboundPath = channelgroup.OutboundPathNone
	}
	if !allowedChannelGroupOutboundPaths[outboundPath] {
		return "", "", "", nil, nil, ErrChannelGroupInvalid
	}
	mineMode = strings.ToLower(strings.TrimSpace(in.MineMode))
	if mineMode == "" {
		mineMode = channelgroup.MineModeNone
	}
	if !allowedChannelGroupMineModes[mineMode] {
		return "", "", "", nil, nil, ErrChannelGroupInvalid
	}
	transports, err = normalizeChannelGroupTransports(in.Transports)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	capabilities, err = normalizeChannelGroupCapabilities(in.Capabilities)
	if err != nil {
		return "", "", "", nil, nil, err
	}
	return direction, outboundPath, mineMode, transports, capabilities, nil
}

func (s *channelGroupService) Create(ctx context.Context, in *dto.ChannelGroupSave) (*dto.ChannelGroupOption, error) {
	if in == nil || s == nil || s.groups == nil || !s.groups.Available() {
		return nil, ErrChannelGroupInvalid
	}
	code := strings.ToLower(strings.TrimSpace(in.GroupCode))
	if err := validateChannelGroupSaveInput(code, in); err != nil {
		return nil, err
	}
	if channelgroup.KnownGroupCode(code) {
		return nil, ErrChannelGroupInvalid
	}
	if mapped, ok := channelgroup.ResolveLegacyChannelGroupCode(code); ok && mapped != code {
		return nil, ErrChannelGroupInvalid
	}
	existing, err := s.groups.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, ErrChannelGroupExists
	}
	direction, outboundPath, mineMode, transports, capabilities, err := normalizedChannelGroupSaveFields(in)
	if err != nil {
		return nil, err
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	experimental := false
	if in.Experimental != nil {
		experimental = *in.Experimental
	}
	sortOrder := 0
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	group := &model.ChannelGroup{
		TenantID: 0, Code: code, Name: strings.TrimSpace(in.Name),
		Direction: direction, OutboundPath: outboundPath, MineMode: mineMode,
		Transports: model.JSONStrings(transports), Capabilities: capabilities,
		Experimental: experimental, Enabled: enabled, SortOrder: sortOrder, Remark: in.Remark,
	}
	if err := s.groups.Create(ctx, group); err != nil {
		return nil, err
	}
	_ = refreshChannelGroupCapabilities(ctx, s.groups)
	opt := toChannelGroupOption(group)
	return &opt, nil
}

func (s *channelGroupService) Update(ctx context.Context, groupCode string, in *dto.ChannelGroupSave) (*dto.ChannelGroupOption, error) {
	if in == nil || s == nil || s.groups == nil || !s.groups.Available() {
		return nil, ErrChannelGroupInvalid
	}
	code := channelgroup.Normalize(groupCode)
	if code == "" {
		return nil, ErrChannelGroupInvalid
	}
	if trimmed := strings.ToLower(strings.TrimSpace(in.GroupCode)); trimmed != "" && trimmed != code {
		return nil, ErrChannelGroupInvalid
	}
	if err := validateChannelGroupSaveInput(code, in); err != nil {
		return nil, err
	}
	existing, err := s.groups.GetByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, ErrChannelGroupNotFound
	}
	direction, outboundPath, mineMode, transports, capabilities, err := normalizedChannelGroupSaveFields(in)
	if err != nil {
		return nil, err
	}
	updated := map[string]any{
		"name":          strings.TrimSpace(in.Name),
		"direction":     direction,
		"outbound_path": outboundPath,
		"mine_mode":     mineMode,
		"transports":    model.JSONStrings(transports),
		"capabilities":  capabilities,
		"remark":        in.Remark,
	}
	if in.Experimental != nil {
		updated["experimental"] = *in.Experimental
	}
	if in.Enabled != nil {
		updated["enabled"] = *in.Enabled
	}
	if in.SortOrder != nil {
		updated["sort_order"] = *in.SortOrder
	}
	group, err := s.groups.Update(ctx, code, updated)
	if err != nil {
		return nil, err
	}
	if group == nil {
		return nil, ErrChannelGroupNotFound
	}
	_ = refreshChannelGroupCapabilities(ctx, s.groups)
	opt := toChannelGroupOption(group)
	return &opt, nil
}

func (s *channelGroupService) Delete(ctx context.Context, groupCode string) error {
	if s == nil || s.groups == nil || !s.groups.Available() {
		return repository.ErrChannelGroupStoreUnavailable
	}
	code := channelgroup.Normalize(groupCode)
	if code == "" {
		return ErrChannelGroupInvalid
	}
	if channelgroup.KnownGroupCode(code) {
		return ErrChannelGroupProtected
	}
	existing, err := s.groups.GetByCode(ctx, code)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrChannelGroupNotFound
	}
	count, err := s.groups.CountChannelAccounts(ctx, code)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrChannelGroupInUse
	}
	if s.states != nil && s.states.Available() {
		if err := s.states.Clear(ctx, code); err != nil {
			return err
		}
	}
	if err := s.groups.Delete(ctx, code); err != nil {
		return err
	}
	_ = refreshChannelGroupCapabilities(ctx, s.groups)
	return nil
}

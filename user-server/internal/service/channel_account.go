package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

var (
	// ErrChannelAccountNotFound 渠道账号不存在（Controller 映射 404）。
	ErrChannelAccountNotFound = errors.New("渠道账号不存在")
	// ErrChannelAccountInvalid 渠道账号参数错误（Controller 映射 400）。
	ErrChannelAccountInvalid = errors.New("渠道账号参数错误")
	// ErrChannelNotFound 渠道不存在。
	ErrChannelNotFound = errors.New("渠道不存在")
	// ErrChannelAccountDataScopeInvalid 数据授权 scope 不是合法 JSON 对象。
	ErrChannelAccountDataScopeInvalid = errors.New("数据授权范围必须是 JSON 对象")
	// ErrAccountAuthorizationInvalid 账号授权输入非法（空授权、非法行业/角色）。
	ErrAccountAuthorizationInvalid = errors.New("账号授权参数错误")
	// ErrAccountAuthorizationTenantMismatch 用户/账号不属于当前租户。
	ErrAccountAuthorizationTenantMismatch = errors.New("账号或员工不属于当前租户")
	// ErrAccountAuthorizationStoreUnavailable 授权存储未就绪，fail-closed。
	ErrAccountAuthorizationStoreUnavailable = errors.New("账号授权存储不可用")
)

// allowedChannelAccountTypes 渠道账号类型白名单（单聊/群聊/客服）。
var allowedChannelAccountTypes = map[string]bool{"dm": true, "single": true, "group": true, "group_chat": true, "cs": true, "service": true}

// validateChannelAccountSave 校验渠道账号入参（FR-024 全字段完整化后的统一校验口）。
func validateChannelAccountTextLengths(name, selfIdentifyName, remark string) error {
	if utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("%w: 账号名称不能超过100个字符", ErrChannelAccountInvalid)
	}
	if utf8.RuneCountInString(selfIdentifyName) > 100 {
		return fmt.Errorf("%w: 发送者名称标记不能超过100个字符", ErrChannelAccountInvalid)
	}
	if utf8.RuneCountInString(remark) > 500 {
		return fmt.Errorf("%w: 备注不能超过500个字符", ErrChannelAccountInvalid)
	}
	return nil
}

func validateChannelAccountSave(in *dto.ChannelAccountSave) error {
	if in == nil || (in.ChannelID == 0 && strings.TrimSpace(in.GroupCode) == "") || strings.TrimSpace(in.Name) == "" {
		return ErrChannelAccountInvalid
	}
	name := strings.TrimSpace(in.Name)
	if err := validateChannelAccountTextLengths(name, in.SelfIdentifyName, in.Remark); err != nil {
		return err
	}
	if in.Type != "" && !allowedChannelAccountTypes[strings.ToLower(strings.TrimSpace(in.Type))] {
		return fmt.Errorf("%w: 不支持的账号类型 %q", ErrChannelAccountInvalid, in.Type)
	}
	if in.DataScope != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(in.DataScope), &obj); err != nil || obj == nil {
			return ErrChannelAccountDataScopeInvalid
		}
	}
	if in.Status != nil && *in.Status != 0 && *in.Status != 1 {
		return ErrChannelAccountInvalid
	}
	return validateAccountMessageThresholds(in.GroupReplyMessageThreshold, in.GroupLeadMessageThreshold, in.PrivateReplyMessageThreshold, in.PrivateLeadMessageThreshold, in.GroupProfileMessageThreshold, in.PrivateProfileMessageThreshold)
}

type accountBindingStore interface {
	WithBindingAgents(ctx context.Context, ids []uint, save func(context.Context, []model.AIAgent) error) error
}

type accountAgentPolicy struct {
	name           string
	column         string
	agentID        *uint
	groupEnabled   *bool
	privateEnabled *bool
	allowedTypes   []model.AgentType
}

func accountAgentPolicies(in *dto.ChannelAccountSave) []accountAgentPolicy {
	return []accountAgentPolicy{
		{
			name: "自动回复", column: "auto_reply_agent_id", agentID: in.AutoReplyAgentID,
			groupEnabled: in.GroupReplyEnabled, privateEnabled: in.PrivateReplyEnabled,
			allowedTypes: []model.AgentType{model.AgentTypeSales, model.AgentTypeCustomerService, model.AgentTypeHybrid},
		},
		{
			name: "线索发现", column: "lead_mining_agent_id", agentID: in.LeadMiningAgentID,
			groupEnabled: in.GroupLeadEnabled, privateEnabled: in.PrivateLeadEnabled,
			allowedTypes: []model.AgentType{model.AgentTypeLeadMining},
		},
		{
			name: "客户画像", column: "customer_profile_agent_id", agentID: in.CustomerProfileAgentID,
			groupEnabled: in.GroupProfileEnabled, privateEnabled: in.PrivateProfileEnabled,
			allowedTypes: []model.AgentType{model.AgentTypeCustomerProfile},
		},
	}
}

func storedAccountBindings(account *model.ChannelAccount) map[string]*uint {
	return map[string]*uint{
		"auto_reply_agent_id":       account.AutoReplyAgentID,
		"lead_mining_agent_id":      account.LeadMiningAgentID,
		"customer_profile_agent_id": account.CustomerProfileAgentID,
	}
}

func (policy accountAgentPolicy) enabled() bool {
	return policy.groupEnabled != nil && *policy.groupEnabled || policy.privateEnabled != nil && *policy.privateEnabled
}

func (policy accountAgentPolicy) explicitlyDisabled() bool {
	return policy.groupEnabled != nil && policy.privateEnabled != nil && !*policy.groupEnabled && !*policy.privateEnabled
}

func saveWithAccountBindings(ctx context.Context, agents accountBindingStore, tenantID uint, policies []accountAgentPolicy, save func(context.Context) error) error {
	var ids []uint
	for _, policy := range policies {
		if policy.agentID == nil || *policy.agentID == 0 {
			if policy.enabled() {
				return fmt.Errorf("%w：启用%s前请选择智能体", ErrChannelAccountInvalid, policy.name)
			}
			continue
		}
		ids = append(ids, *policy.agentID)
	}
	if len(ids) == 0 {
		return save(ctx)
	}
	if agents == nil || tenant.WriteTenantID(ctx) != tenantID || tenant.IsSystemScope(ctx) {
		return ErrChannelAccountInvalid
	}
	return agents.WithBindingAgents(ctx, ids, func(txCtx context.Context, rows []model.AIAgent) error {
		byID := make(map[uint]model.AIAgent, len(rows))
		for _, row := range rows {
			byID[row.ID] = row
		}
		for _, policy := range policies {
			if policy.agentID == nil || *policy.agentID == 0 {
				continue
			}
			agent, found := byID[*policy.agentID]
			if !found || agent.TenantID != tenantID || agent.Status != 1 {
				return fmt.Errorf("%w：%s智能体不存在或已停用", ErrChannelAccountInvalid, policy.name)
			}
			if !slices.Contains(policy.allowedTypes, model.AgentType(strings.ToLower(strings.TrimSpace(agent.AgentType)))) {
				return fmt.Errorf("%w：%s智能体类型不匹配", ErrChannelAccountInvalid, policy.name)
			}
		}
		return save(txCtx)
	})
}

func toAccountDetail(acc *model.ChannelAccount) dto.ChannelAccountDetail {
	return dto.ChannelAccountDetail{
		ID: acc.ID, ChannelID: acc.ChannelID, GroupCode: acc.GroupCode, Name: acc.Name, Remark: acc.Remark,
		SelfIdentifyName: acc.SelfIdentifyName, Type: acc.Type,
		AutoReplyAgentID: acc.AutoReplyAgentID, LeadMiningAgentID: acc.LeadMiningAgentID,
		CustomerProfileAgentID:         acc.CustomerProfileAgentID,
		GroupReplyEnabled:              acc.GroupReplyEnabled,
		GroupLeadEnabled:               acc.GroupLeadEnabled,
		GroupProfileEnabled:            acc.GroupProfileEnabled,
		GroupReplyMessageThreshold:     acc.GroupReplyMessageThreshold,
		GroupLeadMessageThreshold:      acc.GroupLeadMessageThreshold,
		GroupProfileMessageThreshold:   acc.GroupProfileMessageThreshold,
		PrivateReplyEnabled:            acc.PrivateReplyEnabled,
		PrivateLeadEnabled:             acc.PrivateLeadEnabled,
		PrivateProfileEnabled:          acc.PrivateProfileEnabled,
		PrivateReplyMessageThreshold:   acc.PrivateReplyMessageThreshold,
		PrivateLeadMessageThreshold:    acc.PrivateLeadMessageThreshold,
		PrivateProfileMessageThreshold: acc.PrivateProfileMessageThreshold,
		OwnerUserIDs:                   []string(acc.OwnerUserIDs), DataScope: acc.DataScope,
		IdentifyCode: acc.IdentifyCode, Status: acc.Status,
		CreatedAt: acc.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt: acc.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// ChannelAccountService 渠道账号业务服务。
//
// ListOptions 是所有内部渠道账号选择（下拉、配置页、规则作用域选择、通知人配置等）
// 的唯一入口（FR-029）——任何调用方不得自己拼 repository 选项或直查表。
type ChannelAccountService interface {
	// ListAccounts 是内部调用（解析器/分发/租户绑定）的统一账号选择口，
	// 保留仓储选项的完整语义（含非启用账号），返回 model 行。
	ListAccounts(ctx context.Context, opts repository.ChannelAccountListOptions) ([]model.ChannelAccount, error)
	ListOptions(ctx context.Context, tenantID uint, q dto.ChannelAccountListQuery) ([]dto.ChannelAccountOption, error)
	Get(ctx context.Context, tenantID, id uint) (*dto.ChannelAccountOption, error)
	// GetDetail 返回全字段（含备注/负责人/数据授权），管理面编辑回填用。
	GetDetail(ctx context.Context, tenantID, id uint) (*dto.ChannelAccountDetail, error)
	Create(ctx context.Context, tenantID uint, in *dto.ChannelAccountSave) (*dto.ChannelAccountOption, error)
	Update(ctx context.Context, tenantID, id uint, in *dto.ChannelAccountSave) error
	Delete(ctx context.Context, tenantID, id uint) error
}

type channelAccountDisplayProvisioner interface {
	EnsureForLinkedAccount(ctx context.Context, tenantID, accountID uint, accountName string) error
}

type channelAccountService struct {
	repo             repository.ChannelAccountRepository
	channels         ChannelMasterService
	groups           ChannelGroupService
	identify         ChannelIdentifyService
	agents           accountBindingStore
	platformMappings repository.PlatformChannelAccountRepository
	displayChannels  channelAccountDisplayProvisioner
}

// NewChannelAccountService 创建渠道账号服务。
func NewChannelAccountService() ChannelAccountService {
	return NewChannelAccountServiceWithRepo(repository.NewChannelAccountRepository())
}

// NewChannelAccountServiceWithRepo 用显式仓储构造（装配点/测试用）。
func NewChannelAccountServiceWithRepo(repo repository.ChannelAccountRepository) ChannelAccountService {
	return NewChannelAccountServiceWithRepositories(repo, repository.NewAIAgentRepository())
}

func NewChannelAccountServiceWithRepositories(repo repository.ChannelAccountRepository, agents *repository.AIAgentRepository) ChannelAccountService {
	svc := &channelAccountService{repo: repo, channels: NewChannelMasterService(), groups: NewChannelGroupService(), identify: NewChannelIdentifyService(), agents: agents, platformMappings: repository.NewPlatformChannelAccountRepository()}
	if chatRepo := repository.NewChatChannelRepositoryForAccounts(repo); chatRepo != nil {
		if chatSvc, err := NewChatChannelService(chatRepo); err == nil {
			svc.displayChannels = chatSvc
		}
	}
	return svc
}

var errPlatformAccountIdentity = fmt.Errorf("%w：该渠道账号请在对应的平台账号配置中创建，以自动生成识别码与账号映射", ErrChannelAccountInvalid)

var errPlatformLinkedChannelAccount = fmt.Errorf("%w：该渠道账号已关联平台账号，请在对应的平台账号配置中停用或删除", ErrChannelAccountInvalid)

func ensureChannelAccountNotPlatformMapped(ctx context.Context, mappings repository.PlatformChannelAccountRepository, channelAccountID uint) error {
	if mappings == nil || channelAccountID == 0 {
		return nil
	}
	mapped, err := mappings.ChannelAccountMapped(ctx, channelAccountID)
	if err != nil {
		if errors.Is(err, repository.ErrChannelStoreUnavailable) || errors.Is(err, repository.ErrPlatformAccountIdentity) {
			return nil
		}
		return err
	}
	if mapped {
		return errPlatformLinkedChannelAccount
	}
	return nil
}

func channelAccountRequiresDisplay(ctx context.Context, channels ChannelMasterService, tenantID, channelID uint) (bool, error) {
	if channels == nil {
		return false, repository.ErrChannelStoreUnavailable
	}
	channel, err := channels.Get(ctx, tenantID, channelID)
	if err != nil {
		return false, err
	}
	if channel == nil {
		return false, ErrChannelNotFound
	}
	code := strings.ToLower(strings.TrimSpace(channel.Code))
	return code == "web" || code == string(model.PlatformWebEmbed), nil
}

func validateChannelAccountProvisioning(ctx context.Context, channels ChannelMasterService, tenantID, channelID uint) error {
	if channels == nil {
		return repository.ErrChannelStoreUnavailable
	}
	channel, err := channels.Get(ctx, tenantID, channelID)
	if err != nil {
		return err
	}
	if channel == nil {
		return ErrChannelNotFound
	}
	code := strings.ToLower(strings.TrimSpace(channel.Code))
	switch code {
	case model.ChannelWeCom, model.ChannelWeComCS:
		return errWeComManagedIdentity
	case model.ChannelTelegram, model.ChannelFeishu:
		return errPlatformAccountIdentity
	default:
		return nil
	}
}

func validateChannelGroupProvisioning(groupCode string) error {
	switch strings.ToLower(strings.TrimSpace(groupCode)) {
	case channelgroup.CodeWeCom, channelgroup.CodeWeComCS:
		return errWeComManagedIdentity
	case channelgroup.CodeTelegram, channelgroup.CodeFeishu:
		return errPlatformAccountIdentity
	default:
		return nil
	}
}

func IsWeComManagedGroup(groupCode string) bool {
	code := strings.ToLower(strings.TrimSpace(groupCode))
	return code == channelgroup.CodeWeCom || code == channelgroup.CodeWeComCS
}

func channelGroupRequiresDisplay(groupCode string) bool {
	return strings.ToLower(strings.TrimSpace(groupCode)) == channelgroup.CodeWeb
}

func validateAccountChannelChange(ctx context.Context, channels ChannelMasterService, tenantID, previousID, nextID uint, accountType *string) error {
	if previousID == nextID && (accountType == nil || *accountType == "dm") {
		return nil
	}
	if channels == nil {
		return repository.ErrChannelStoreUnavailable
	}
	check := func(id uint) error {
		channel, err := channels.Get(ctx, tenantID, id)
		if err != nil {
			return err
		}
		if IsWeComManagedChannel(channel.Code) {
			return errWeComManagedIdentity
		}
		return nil
	}
	if previousID != 0 {
		if err := check(previousID); err != nil {
			return err
		}
	}
	if nextID != 0 && nextID != previousID {
		return check(nextID)
	}
	return nil
}

func toAccountOption(acc *model.ChannelAccount) dto.ChannelAccountOption {
	return dto.ChannelAccountOption{
		ID:                             acc.ID,
		ChannelID:                      acc.ChannelID,
		GroupCode:                      acc.GroupCode,
		Name:                           acc.Name,
		IdentifyCode:                   acc.IdentifyCode,
		Type:                           acc.Type,
		Status:                         acc.Status,
		SelfIdentifyName:               acc.SelfIdentifyName,
		OwnerUserIDs:                   []string(acc.OwnerUserIDs),
		AutoReplyAgentID:               acc.AutoReplyAgentID,
		LeadMiningAgentID:              acc.LeadMiningAgentID,
		CustomerProfileAgentID:         acc.CustomerProfileAgentID,
		GroupReplyEnabled:              acc.GroupReplyEnabled,
		GroupLeadEnabled:               acc.GroupLeadEnabled,
		GroupProfileEnabled:            acc.GroupProfileEnabled,
		GroupReplyMessageThreshold:     acc.GroupReplyMessageThreshold,
		GroupLeadMessageThreshold:      acc.GroupLeadMessageThreshold,
		GroupProfileMessageThreshold:   acc.GroupProfileMessageThreshold,
		PrivateReplyEnabled:            acc.PrivateReplyEnabled,
		PrivateLeadEnabled:             acc.PrivateLeadEnabled,
		PrivateProfileEnabled:          acc.PrivateProfileEnabled,
		PrivateReplyMessageThreshold:   acc.PrivateReplyMessageThreshold,
		PrivateLeadMessageThreshold:    acc.PrivateLeadMessageThreshold,
		PrivateProfileMessageThreshold: acc.PrivateProfileMessageThreshold,
	}
}

// ListAccounts 内部统一账号选择口：所有仓库级账号列表必须经此方法，
// 避免各调用方自行拼选项造成口径漂移（FR-029/SC-006）。
func (s *channelAccountService) ListAccounts(ctx context.Context, opts repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	return listChannelAccounts(ctx, s.repo, opts)
}

// listChannelAccounts 是仓库级账号查询的唯一实现：解析器/分发/租户绑定/服务层
// 都必须经此函数，避免各自拼 ChannelAccountListOptions 造成口径漂移。
func listChannelAccounts(ctx context.Context, repo repository.ChannelAccountRepository, opts repository.ChannelAccountListOptions) ([]model.ChannelAccount, error) {
	if repo == nil || !repo.Available() {
		return nil, repository.ErrChannelStoreUnavailable
	}
	return repo.List(ctx, opts)
}

// ListOptions 统一下拉：默认只返回启用中的账号，避免停用的账号被继续选中。
func (s *channelAccountService) ListOptions(ctx context.Context, tenantID uint, q dto.ChannelAccountListQuery) ([]dto.ChannelAccountOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	status := q.Status
	if status == nil {
		on := 1
		status = &on
	}
	rows, err := s.ListAccounts(ctx, repository.ChannelAccountListOptions{
		TenantID:  tenantID,
		ChannelID: q.ChannelID,
		GroupCode: q.GroupCode,
		Status:    status,
		Keyword:   q.Keyword,
		IDs:       q.IDs,
		Limit:     q.Limit,
		Offset:    q.Offset,
	})
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelAccountOption, 0, len(rows))
	for i := range rows {
		out = append(out, toAccountOption(&rows[i]))
	}
	return out, nil
}

func (s *channelAccountService) Get(ctx context.Context, tenantID, id uint) (*dto.ChannelAccountOption, error) {
	if tenantID == 0 || id == 0 {
		return nil, ErrChannelAccountInvalid
	}
	acc, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrChannelAccountNotFound
	}
	opt := toAccountOption(acc)
	return &opt, nil
}

func (s *channelAccountService) GetDetail(ctx context.Context, tenantID, id uint) (*dto.ChannelAccountDetail, error) {
	if tenantID == 0 || id == 0 {
		return nil, ErrChannelAccountInvalid
	}
	acc, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrChannelAccountNotFound
	}
	detail := toAccountDetail(acc)
	return &detail, nil
}

func (s *channelAccountService) resolveAccountGroup(ctx context.Context, tenantID uint, groupCode string, legacyChannelID uint) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(groupCode))
	if normalized != "" {
		if s.groups != nil {
			resolved, err := s.groups.ResolveAccountGroup(ctx, tenantID, normalized, 0)
			if err != nil {
				return "", err
			}
			normalized = resolved
		}
		if legacyChannelID != 0 && s.channels != nil {
			channel, err := s.channels.Get(ctx, tenantID, legacyChannelID)
			if err != nil {
				return "", err
			}
			if channelgroup.LegacyChannelGroupCode(channel.Code) != normalized {
				return "", ErrChannelAccountInvalid
			}
		}
		return normalized, nil
	}
	if legacyChannelID == 0 {
		return "", ErrChannelAccountInvalid
	}
	if s.channels != nil {
		channel, err := s.channels.Get(ctx, tenantID, legacyChannelID)
		if err != nil {
			return "", err
		}
		return channelgroup.LegacyChannelGroupCode(channel.Code), nil
	}
	if s.groups != nil {
		return s.groups.ResolveAccountGroup(ctx, tenantID, "", legacyChannelID)
	}
	return channelgroup.CodeCustom, nil
}

func (s *channelAccountService) Create(ctx context.Context, tenantID uint, in *dto.ChannelAccountSave) (*dto.ChannelAccountOption, error) {
	if tenantID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if err := validateChannelAccountSave(in); err != nil {
		return nil, err
	}
	groupCode, err := s.resolveAccountGroup(ctx, tenantID, in.GroupCode, in.ChannelID)
	if err != nil {
		return nil, err
	}
	needsDisplay := channelGroupRequiresDisplay(groupCode)
	if in.ChannelID != 0 {
		if err := validateChannelAccountProvisioning(ctx, s.channels, tenantID, in.ChannelID); err != nil {
			return nil, err
		}
		needsDisplay, err = channelAccountRequiresDisplay(ctx, s.channels, tenantID, in.ChannelID)
		if err != nil {
			return nil, err
		}
		if err := validateAccountChannelChange(ctx, s.channels, tenantID, 0, in.ChannelID, nil); err != nil {
			return nil, err
		}
	} else if err := validateChannelGroupProvisioning(groupCode); err != nil {
		return nil, err
	}
	status := 1
	if in.Status != nil {
		status = *in.Status
	}
	typ := strings.ToLower(strings.TrimSpace(in.Type))
	if typ == "" {
		typ = "dm"
	}
	acc := &model.ChannelAccount{
		TenantID:                       tenantID,
		ChannelID:                      in.ChannelID,
		GroupCode:                      groupCode,
		Name:                           strings.TrimSpace(in.Name),
		Remark:                         in.Remark,
		SelfIdentifyName:               in.SelfIdentifyName,
		Type:                           typ,
		AutoReplyAgentID:               in.AutoReplyAgentID,
		LeadMiningAgentID:              in.LeadMiningAgentID,
		CustomerProfileAgentID:         in.CustomerProfileAgentID,
		OwnerUserIDs:                   model.JSONStrings(in.OwnerUserIDs),
		DataScope:                      "{}",
		Status:                         status,
		GroupReplyMessageThreshold:     20,
		GroupLeadMessageThreshold:      20,
		PrivateReplyMessageThreshold:   2,
		PrivateLeadMessageThreshold:    2,
		GroupProfileMessageThreshold:   100,
		PrivateProfileMessageThreshold: 1,
	}
	if in.GroupReplyEnabled != nil {
		acc.GroupReplyEnabled = *in.GroupReplyEnabled
	}
	if in.GroupReplyMessageThreshold != nil {
		acc.GroupReplyMessageThreshold = *in.GroupReplyMessageThreshold
	}
	if in.GroupLeadEnabled != nil {
		acc.GroupLeadEnabled = *in.GroupLeadEnabled
	}
	if in.GroupLeadMessageThreshold != nil {
		acc.GroupLeadMessageThreshold = *in.GroupLeadMessageThreshold
	}
	if in.PrivateReplyEnabled != nil {
		acc.PrivateReplyEnabled = *in.PrivateReplyEnabled
	}
	if in.PrivateReplyMessageThreshold != nil {
		acc.PrivateReplyMessageThreshold = *in.PrivateReplyMessageThreshold
	}
	if in.PrivateLeadEnabled != nil {
		acc.PrivateLeadEnabled = *in.PrivateLeadEnabled
	}
	if in.PrivateLeadMessageThreshold != nil {
		acc.PrivateLeadMessageThreshold = *in.PrivateLeadMessageThreshold
	}
	if in.GroupProfileEnabled != nil {
		acc.GroupProfileEnabled = *in.GroupProfileEnabled
	}
	if in.GroupProfileMessageThreshold != nil {
		acc.GroupProfileMessageThreshold = *in.GroupProfileMessageThreshold
	}
	if in.PrivateProfileEnabled != nil {
		acc.PrivateProfileEnabled = *in.PrivateProfileEnabled
	}
	if in.PrivateProfileMessageThreshold != nil {
		acc.PrivateProfileMessageThreshold = *in.PrivateProfileMessageThreshold
	}
	if in.DataScope != "" {
		acc.DataScope = in.DataScope
	}
	if err := saveWithAccountBindings(ctx, s.agents, tenantID, accountAgentPolicies(in), func(txCtx context.Context) error {
		return s.repo.Create(txCtx, acc)
	}); err != nil {
		return nil, err
	}
	// 新建账号即刻生成识别码：桥接扩展用 identify_code 上报，空码等于账号不可用，
	// 必须再点一次“重置识别码”才能接入（2026-11-28 深审计 D-11）。生成失败视为
	// 创建失败，不把不可上报的账号交给调用方。
	if s.identify != nil && strings.TrimSpace(acc.IdentifyCode) == "" {
		view, err := s.identify.CreateOrRotateForAccount(ctx, tenantID, acc.ChannelID, acc.ID)
		if err != nil {
			return nil, fmt.Errorf("生成渠道账号识别码失败: %w", err)
		}
		if view != nil {
			acc.IdentifyCode = view.Code
		}
	}
	if needsDisplay && s.displayChannels != nil {
		if err := s.displayChannels.EnsureForLinkedAccount(ctx, tenantID, acc.ID, acc.Name); err != nil {
			_ = s.repo.Delete(ctx, tenantID, acc.ID)
			return nil, fmt.Errorf("创建账号展示配置失败: %w", err)
		}
	}
	opt := toAccountOption(acc)
	return &opt, nil
}

func (s *channelAccountService) Update(ctx context.Context, tenantID, id uint, in *dto.ChannelAccountSave) error {
	if tenantID == 0 || id == 0 {
		return ErrChannelAccountInvalid
	}
	if err := validateChannelAccountSave(in); err != nil {
		return err
	}
	existing, err := s.repo.GetByID(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return ErrChannelAccountNotFound
	}
	typ := strings.ToLower(strings.TrimSpace(in.Type))
	var accountType *string
	if typ != "" {
		accountType = &typ
	}
	existingGroup := existing.GroupCode
	targetGroup := strings.ToLower(strings.TrimSpace(in.GroupCode))
	targetChannelID := in.ChannelID
	if targetGroup == "" && (targetChannelID == 0 || targetChannelID == existing.ChannelID) {
		if targetChannelID == 0 {
			targetChannelID = existing.ChannelID
		}
		targetGroup = existingGroup
	} else {
		targetGroup, err = s.resolveAccountGroup(ctx, tenantID, targetGroup, targetChannelID)
		if err != nil {
			return err
		}
		if targetChannelID == 0 && existing.ChannelID != 0 && targetGroup == existingGroup {
			targetChannelID = existing.ChannelID
		}
	}
	if existing.ChannelID != targetChannelID || existingGroup != targetGroup {
		if err := ensureChannelAccountNotPlatformMapped(ctx, s.platformMappings, existing.ID); err != nil {
			return err
		}
	}
	if targetChannelID != 0 || existing.ChannelID != 0 {
		if err := validateAccountChannelChange(ctx, s.channels, tenantID, existing.ChannelID, targetChannelID, accountType); err != nil {
			return err
		}
	}
	if existingGroup != targetGroup && (IsWeComManagedGroup(existingGroup) || IsWeComManagedGroup(targetGroup)) {
		return errWeComManagedIdentity
	}
	updates := map[string]any{
		"channel_id":         targetChannelID,
		"group_code":         targetGroup,
		"name":               strings.TrimSpace(in.Name),
		"remark":             in.Remark,
		"self_identify_name": in.SelfIdentifyName,
		"owner_user_ids":     model.JSONStrings(in.OwnerUserIDs),
	}
	if typ != "" {
		updates["type"] = typ
	}
	if in.DataScope != "" {
		updates["data_scope"] = in.DataScope
	}
	if in.Status != nil {
		updates["status"] = *in.Status
	}
	for key, value := range accountMessagePolicyUpdates(in) {
		updates[key] = value
	}
	previous := storedAccountBindings(existing)
	var policies []accountAgentPolicy
	for _, policy := range accountAgentPolicies(in) {
		oldID := previous[policy.column]
		if !policy.enabled() && oldID != nil && policy.agentID != nil && *oldID == *policy.agentID {
			continue
		}
		if policy.agentID != nil && *policy.agentID != 0 {
			updates[policy.column] = *policy.agentID
		} else if policy.explicitlyDisabled() {
			updates[policy.column] = nil
		}
		policies = append(policies, policy)
	}
	err = saveWithAccountBindings(ctx, s.agents, tenantID, policies, func(txCtx context.Context) error {
		return s.repo.Update(txCtx, tenantID, id, updates)
	})
	if err != nil {
		return err
	}
	for column, oldID := range previous {
		if next, changed := updates[column]; changed && oldID != nil && *oldID != 0 && next != *oldID {
			invalidateAgentContexts(*oldID)
		}
	}
	if s.displayChannels != nil {
		needsDisplay := channelGroupRequiresDisplay(targetGroup)
		if targetChannelID != 0 && s.channels != nil {
			needsDisplay, err = channelAccountRequiresDisplay(ctx, s.channels, tenantID, targetChannelID)
			if err != nil {
				return err
			}
		}
		if needsDisplay {
			if err := s.displayChannels.EnsureForLinkedAccount(ctx, tenantID, id, strings.TrimSpace(in.Name)); err != nil {
				return fmt.Errorf("补齐账号展示配置失败: %w", err)
			}
		}
	}
	return nil
}

func (s *channelAccountService) Delete(ctx context.Context, tenantID, id uint) error {
	account, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return err
	}
	if err := ensureChannelAccountNotPlatformMapped(ctx, s.platformMappings, account.ID); err != nil {
		return err
	}
	if account.ChannelID != 0 {
		if err := validateAccountChannelChange(ctx, s.channels, tenantID, account.ChannelID, 0, nil); err != nil {
			return err
		}
	} else if IsWeComManagedGroup(account.GroupCode) {
		return errWeComManagedIdentity
	}
	return s.repo.Delete(ctx, tenantID, id)
}

type AccountAuthorizationPair struct {
	AccountID     uint     `json:"account_id"`
	Industries    []string `json:"industries,omitempty"`
	AllIndustries bool     `json:"all_industries,omitempty"`
	Role          string   `json:"role,omitempty"`
	OwnerUserID   uint     `json:"owner_user_id,omitempty"`
}

type authorizationAccountReader interface {
	Available() bool
	GetByID(ctx context.Context, tenantID, id uint) (*model.ChannelAccount, error)
	List(ctx context.Context, opts repository.ChannelAccountListOptions) ([]model.ChannelAccount, error)
}

type authorizationUserReader interface {
	GetByID(ctx context.Context, id uint) (*model.SystemUser, error)
}

type AccountAuthorizationService struct {
	accounts authorizationAccountReader
	users    authorizationUserReader
	store    accountAuthorizationStore
	dicts    crmBusinessDictReader
}

type accountAuthorizationStore interface {
	ListByUser(ctx context.Context, userID uint) ([]model.ChannelAccountAuthorization, error)
	Replace(ctx context.Context, tenantID, userID uint, rows []model.ChannelAccountAuthorization) error
	Revoke(ctx context.Context, tenantID, userID, accountID uint) error
}

func NewAccountAuthorizationService() *AccountAuthorizationService {
	return &AccountAuthorizationService{
		accounts: repository.NewChannelAccountRepository(), users: repository.NewSystemUserRepository(),
		store: repository.NewChannelAccountGrantStore(), dicts: NewCRMBusinessDictionaryService(),
	}
}

func NewAccountAuthorizationServiceWithDeps(accounts authorizationAccountReader, users authorizationUserReader, store accountAuthorizationStore) *AccountAuthorizationService {
	return &AccountAuthorizationService{accounts: accounts, users: users, store: store, dicts: NewSeedOnlyDictionaryService()}
}

func (s *AccountAuthorizationService) currentTenant(ctx context.Context) (uint, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrAccountAuthorizationTenantMismatch
	}
	return tid, nil
}

// AvailableAccounts 返回当前租户可选择授权的账号（可读选择源）。
func (s *AccountAuthorizationService) AvailableAccounts(ctx context.Context, keyword string) ([]dto.ChannelAccountOption, error) {
	tid, err := s.currentTenant(ctx)
	if err != nil {
		return nil, err
	}
	if s.accounts == nil || !s.accounts.Available() {
		return nil, ErrAccountAuthorizationStoreUnavailable
	}
	rows, err := s.accounts.List(ctx, repository.ChannelAccountListOptions{TenantID: tid, Keyword: strings.TrimSpace(keyword)})
	if err != nil {
		return nil, err
	}
	out := make([]dto.ChannelAccountOption, 0, len(rows))
	for i := range rows {
		out = append(out, toAccountOption(&rows[i]))
	}
	return out, nil
}

func (s *AccountAuthorizationService) Save(ctx context.Context, tenantID, userID uint, pairs []AccountAuthorizationPair) ([]model.ChannelAccountAuthorization, error) {
	rows, err := s.buildGrants(ctx, tenantID, userID, pairs)
	if err != nil {
		return nil, err
	}
	if err := s.store.Replace(ctx, tenantID, userID, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *AccountAuthorizationService) SaveOne(ctx context.Context, tenantID, userID, id uint, pair AccountAuthorizationPair) (*model.ChannelAccountAuthorization, error) {
	if pair.AllIndustries != (len(pair.Industries) == 0) || strings.TrimSpace(pair.Role) == "" {
		return nil, ErrAccountAuthorizationInvalid
	}
	rows, err := s.buildGrants(ctx, tenantID, userID, []AccountAuthorizationPair{pair})
	if err != nil {
		return nil, err
	}
	store, ok := s.store.(repository.ChannelAccountGrantStore)
	if !ok {
		return nil, ErrAccountAuthorizationStoreUnavailable
	}
	rows[0].ID = id
	if err := store.SaveOne(ctx, &rows[0]); err != nil {
		return nil, err
	}
	return &rows[0], nil
}

func (s *AccountAuthorizationService) buildGrants(ctx context.Context, tenantID, userID uint, pairs []AccountAuthorizationPair) ([]model.ChannelAccountAuthorization, error) {
	if s == nil || s.store == nil || s.accounts == nil || s.users == nil {
		return nil, ErrAccountAuthorizationStoreUnavailable
	}
	ctxTid, err := s.currentTenant(ctx)
	if err != nil {
		return nil, err
	}
	if tenantID == 0 || tenantID != ctxTid || userID == 0 || len(pairs) == 0 {
		return nil, ErrAccountAuthorizationInvalid
	}
	u, err := s.users.GetByID(ctx, userID)
	if err != nil || u == nil || u.TenantID != tenantID {
		return nil, ErrAccountAuthorizationTenantMismatch
	}
	rows := make([]model.ChannelAccountAuthorization, 0, len(pairs))
	seen := make(map[uint]bool, len(pairs))
	for _, p := range pairs {
		if p.AccountID == 0 || seen[p.AccountID] {
			return nil, ErrAccountAuthorizationInvalid
		}
		seen[p.AccountID] = true
		role := strings.ToLower(strings.TrimSpace(p.Role))
		if role == "" {
			role = "viewer"
		}
		if _, _, valid := channelGrantAccess(role); !valid {
			return nil, ErrAccountAuthorizationInvalid
		}
		acc, err := s.accounts.GetByID(ctx, tenantID, p.AccountID)
		if err != nil || acc == nil || acc.TenantID != tenantID {
			return nil, ErrAccountAuthorizationTenantMismatch
		}
		codes := make([]string, 0, len(p.Industries))
		for _, value := range p.Industries {
			item, err := crmClassificationItem(ctx, s.dicts, CRMDictIndustry, strings.TrimSpace(value))
			if err != nil && !errors.Is(err, ErrCRMClassification) {
				return nil, err
			}
			if err != nil || strings.TrimSpace(value) == "" || item.Code == "" || !item.Enabled {
				return nil, ErrAccountAuthorizationInvalid
			}
			codes = append(codes, item.Code)
		}
		inds, err := encodeAuthorizationIndustries(codes)
		if err != nil {
			return nil, ErrAccountAuthorizationInvalid
		}
		rows = append(rows, model.ChannelAccountAuthorization{
			TenantID: tenantID, UserID: userID, ChannelAccountID: p.AccountID,
			VisibleIndustryScope: inds, Role: role,
		})
	}
	return rows, nil
}

func (s *AccountAuthorizationService) List(ctx context.Context, tenantID, userID uint) ([]model.ChannelAccountAuthorization, error) {
	if s == nil || s.store == nil {
		return nil, ErrAccountAuthorizationStoreUnavailable
	}
	ctxTid, err := s.currentTenant(ctx)
	if err != nil {
		return nil, err
	}
	if tenantID == 0 || tenantID != ctxTid || userID == 0 {
		return nil, ErrAccountAuthorizationInvalid
	}
	all, err := s.store.ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]model.ChannelAccountAuthorization, 0, len(all))
	for _, row := range all {
		if row.TenantID == tenantID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *AccountAuthorizationService) Revoke(ctx context.Context, tenantID, userID, accountID uint) error {
	if s == nil || s.store == nil {
		return ErrAccountAuthorizationStoreUnavailable
	}
	ctxTid, err := s.currentTenant(ctx)
	if err != nil {
		return err
	}
	if tenantID == 0 || tenantID != ctxTid || userID == 0 || accountID == 0 {
		return ErrAccountAuthorizationInvalid
	}
	return s.store.Revoke(ctx, tenantID, userID, accountID)
}

// ---- LEAD-02：账号侧回复 Agent 绑定作为回复执行的唯一配置来源 ----

var (
	// ErrReplyAgentBindingInvalid 绑定目标不存在、停用或不属于当前租户。
	ErrReplyAgentBindingInvalid = errors.New("回复智能体绑定无效")
	// ErrReplyAgentBindingWrongType 绑定目标不是回复类智能体。
	ErrReplyAgentBindingWrongType = errors.New("回复智能体类型错误")
)

// ReplyAgentExecutionContext 一次回复执行实际采用的 Agent 配置证明。
// 捕获 ID/模型/提示词，供模型请求与测试核对真实执行配置，而非只看绑定 ID。
type ReplyAgentExecutionContext struct {
	AgentID      uint   `json:"agent_id"`
	AgentType    string `json:"agent_type"`
	LLMModel     string `json:"llm_model"`
	SystemPrompt string `json:"system_prompt"`
}

// ReplyAgentBindingService 账号侧回复绑定解析（LEAD-02）。
// 只接受 sales/customer_service/hybrid 三类回复 Agent；停用、缺失、跨租户一律拒绝。
type ReplyAgentBindingService struct {
	accounts authorizationAccountReader
	agents   replyAgentReader
}

type replyAgentReader interface {
	GetByID(ctx context.Context, id uint) (*model.AIAgent, error)
}

// NewReplyAgentBindingService 生产构造；accounts/agents 可为 nil（Resolve 时 fail-closed）。
func NewReplyAgentBindingService(accounts authorizationAccountReader, agents replyAgentReader) *ReplyAgentBindingService {
	return &ReplyAgentBindingService{accounts: accounts, agents: agents}
}

func (s *ReplyAgentBindingService) Resolve(ctx context.Context, tenantID, accountID uint, boundAgentID *uint) (*ReplyAgentExecutionContext, error) {
	if s == nil || s.accounts == nil || s.agents == nil || tenantID == 0 || accountID == 0 || boundAgentID == nil || *boundAgentID == 0 {
		return nil, ErrReplyAgentBindingInvalid
	}
	acc, err := s.accounts.GetByID(ctx, tenantID, accountID)
	if err != nil || acc == nil || acc.TenantID != tenantID {
		return nil, ErrReplyAgentBindingInvalid
	}
	agent, err := s.agents.GetByID(ctx, *boundAgentID)
	if err != nil || agent == nil || agent.TenantID != tenantID || agent.Status != 1 {
		return nil, ErrReplyAgentBindingInvalid
	}
	switch strings.ToLower(strings.TrimSpace(agent.AgentType)) {
	case string(model.AgentTypeSales), string(model.AgentTypeCustomerService), string(model.AgentTypeHybrid):
	default:
		return nil, ErrReplyAgentBindingWrongType
	}
	return s.ExecutionContext(agent), nil
}

// ExecutionContext 把真实 Agent 配置投影成执行配置证明（无 DB 依赖）。
func (s *ReplyAgentBindingService) ExecutionContext(agent *model.AIAgent) *ReplyAgentExecutionContext {
	if agent == nil {
		return nil
	}
	return &ReplyAgentExecutionContext{
		AgentID: agent.ID, AgentType: agent.AgentType,
		LLMModel: agent.LLMModel, SystemPrompt: agent.SystemPrompt,
	}
}

// LegacyReplyBindingMigration 旧 ChannelAgentBinding → 账号侧绑定的迁移预览项。
type LegacyReplyBindingMigration struct {
	LegacyBindingID             uint   `json:"legacy_binding_id"`
	ChannelType                 string `json:"channel_type"`
	AccountID                   string `json:"account_id"`
	ChatID                      string `json:"chat_id,omitempty"`
	AgentID                     uint   `json:"agent_id"`
	ConflictsWithAccountBinding bool   `json:"conflicts_with_account_binding"`
	RedirectToAccountBinding    bool   `json:"redirect_to_account_binding"`
}

// PreviewLegacyReplyBindings 先预览映射/冲突，再由管理面确认迁移或转向账号侧绑定。
// 只预览启用的主绑定；停用/辅绑定不进入迁移，避免两套权威并存。
func PreviewLegacyReplyBindings(rows []model.ChannelAgentBinding, accountAgentID *uint) []LegacyReplyBindingMigration {
	out := make([]LegacyReplyBindingMigration, 0, len(rows))
	for _, b := range rows {
		if b.Enabled != nil && !*b.Enabled {
			continue
		}
		if b.IsPrimary == nil || !*b.IsPrimary {
			continue
		}
		out = append(out, LegacyReplyBindingMigration{
			LegacyBindingID: b.ID, ChannelType: b.ChannelType, AccountID: b.AccountID,
			ChatID: b.ChatID, AgentID: b.AgentID,
			ConflictsWithAccountBinding: accountAgentID != nil && *accountAgentID != b.AgentID,
			RedirectToAccountBinding:    accountAgentID != nil && *accountAgentID == b.AgentID,
		})
	}
	return out
}

// LegacyReplyBindingNotice 旧入口统一提示：账号侧绑定是唯一权威，旧入口只预览/转向。
func LegacyReplyBindingNotice() string {
	return "账号侧回复智能体绑定是唯一权威来源；旧入口仅预览映射，确认后转向账号绑定，不再产生第二套配置。"
}

func encodeAuthorizationIndustries(inds []string) (string, error) {
	if len(inds) == 0 {
		return "[]", nil
	}
	seen := make(map[string]bool, len(inds))
	out := make([]string, 0, len(inds))
	for _, ind := range inds {
		ind = strings.TrimSpace(ind)
		if ind == "" || seen[ind] {
			continue
		}
		seen[ind] = true
		out = append(out, ind)
	}
	if len(out) == 0 {
		return "", ErrAccountAuthorizationInvalid
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "", ErrAccountAuthorizationInvalid
	}
	return string(b), nil
}

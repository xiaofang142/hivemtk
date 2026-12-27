package service

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"sync/atomic"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/channelgroup"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"

	"gorm.io/gorm"
)

// ChannelDispatchService 账号自动均衡收发（路由2）。
// 策略：会话粘性优先（已有会话绑定账号）-> 启用账号 round-robin。
// 五层纪律：数据访问全部经 repository，本层不持有 *gorm.DB。
type ChannelDispatchService struct {
	convRepo    ChannelDispatchConversationReader
	accRepo     repository.ChannelAccountRepository
	groupRepo   repository.ChannelGroupRepository
	groupStates repository.ChannelGroupStateRepository
	gate        ChannelRunnableGate
	rr          atomic.Uint64
}

type ChannelRunnableGate interface {
	RequireRunnable(ctx context.Context, tenantID, accountID uint) (*ResolvedChannelAccount, error)
}

type channelRowStatusGate struct {
	accounts repository.ChannelAccountRepository
	groups   repository.ChannelGroupRepository
	states   repository.ChannelGroupStateRepository
}

func (g *channelRowStatusGate) RequireRunnable(ctx context.Context, tenantID, accountID uint) (*ResolvedChannelAccount, error) {
	if tenantID == 0 || accountID == 0 {
		return nil, ErrChannelAccountInvalid
	}
	if g == nil || g.accounts == nil || !g.accounts.Available() {
		return nil, repository.ErrChannelStoreUnavailable
	}
	acc, err := g.accounts.GetByID(ctx, tenantID, accountID)
	if err != nil {
		return nil, err
	}
	if acc == nil || acc.Status != 1 {
		return nil, ErrChannelAccountDisabled
	}
	groupCode := normalizeKnownOrStoredGroupCode(acc.GroupCode)
	if groupCode == "" {
		return nil, ErrChannelIdentityInvalid
	}
	enabled, groupErr := groupEnabledForRunnable(ctx, g.groups, g.states, tenantID, groupCode)
	if groupErr != nil {
		return nil, groupErr
	}
	if !enabled {
		return nil, ErrChannelDisabled
	}
	return &ResolvedChannelAccount{
		TenantID: tenantID, AccountID: accountID,
		GroupCode: groupCode, IdentifyCode: acc.IdentifyCode,
	}, nil
}

// ChannelDispatchConversationReader 是渠道分发只需要的最小会话查询端口。
type ChannelDispatchConversationReader interface {
	FindLatestByPlatformAndPeer(
		ctx context.Context,
		tenantID uint,
		platform string,
		byConversationID string,
		peer string,
	) (*model.InboxConversation, error)
}

// NewChannelDispatchService 使用全局 DB 对应的默认仓储构造。
func NewChannelDispatchService() *ChannelDispatchService {
	accRepo := repository.NewChannelAccountRepository()
	groupRepo := repository.NewChannelGroupRepository()
	stateRepo := repository.NewChannelGroupStateRepository()
	return NewChannelDispatchServiceWithGate(
		groupRepo,
		repository.NewInboxConversationRepository(),
		accRepo,
		&channelRowStatusGate{accounts: accRepo, groups: groupRepo, states: stateRepo},
	)
}

// NewChannelDispatchServiceWithRepos 用显式仓储构造（装配点/测试用）。
// 不注入闸门，保留纯选号语义（粘性/分页/轮转）的既有契约。
func NewChannelDispatchServiceWithRepos(
	groupRepo repository.ChannelGroupRepository,
	convRepo ChannelDispatchConversationReader,
	accRepo repository.ChannelAccountRepository,
) *ChannelDispatchService {
	return NewChannelDispatchServiceWithGate(groupRepo, convRepo, accRepo, nil)
}

// NewChannelDispatchServiceWithGate 注入显式仓储 + 运行闸门（装配点/测试用）。
func NewChannelDispatchServiceWithGate(
	groupRepo repository.ChannelGroupRepository,
	convRepo ChannelDispatchConversationReader,
	accRepo repository.ChannelAccountRepository,
	gate ChannelRunnableGate,
) *ChannelDispatchService {
	if groupRepo == nil {
		groupRepo = repository.NewChannelGroupRepository()
	}
	return &ChannelDispatchService{
		convRepo:    convRepo,
		accRepo:     accRepo,
		groupRepo:   groupRepo,
		groupStates: repository.NewChannelGroupStateRepository(),
		gate:        gate,
	}
}

func (s *ChannelDispatchService) runnable(ctx context.Context, tenantID, accountID uint) error {
	if s == nil || s.gate == nil {
		return nil
	}
	_, err := s.gate.RequireRunnable(ctx, tenantID, accountID)
	return err
}

type DispatchPickInput struct {
	TenantID           uint
	Channel            string
	ConversationID     string
	CustomerID         string
	PreferredAccountID uint
}

type DispatchPickResult struct {
	AccountID    uint   `json:"account_id"`
	AccountName  string `json:"account_name"`
	IdentifyCode string `json:"identify_code"`
	Reason       string `json:"reason"`
}

// PickAccount 为发送选择账号。
func (s *ChannelDispatchService) PickAccount(ctx context.Context, in DispatchPickInput) (*DispatchPickResult, error) {
	if in.TenantID == 0 {
		if tid, ok := tenant.FromContext(ctx); ok {
			in.TenantID = tid
		}
	}
	if in.TenantID == 0 {
		return nil, fmt.Errorf("tenant required")
	}
	groupCode := normalizeKnownOrStoredGroupCode(in.Channel)
	if groupCode == "" {
		return nil, fmt.Errorf("channel required")
	}
	accountMatchesGroup := func(acc *model.ChannelAccount) bool {
		return acc != nil && normalizeKnownOrStoredGroupCode(acc.GroupCode) == groupCode
	}

	if in.ConversationID != "" || in.CustomerID != "" {
		peer := in.CustomerID
		if in.ConversationID != "" {
			peer = in.ConversationID
		}
		conv, err := s.convRepo.FindLatestByPlatformAndPeer(ctx, in.TenantID, groupCode, in.ConversationID, peer)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("query sticky conversation: %w", err)
		}
		if err == nil && conv != nil && conv.AccountID != "" {
			var aid uint
			_, _ = fmt.Sscanf(conv.AccountID, "%d", &aid)
			if aid > 0 {
				acc, err := s.accRepo.GetByID(ctx, in.TenantID, aid)
				if err != nil {
					return nil, fmt.Errorf("query sticky account: %w", err)
				}
				if acc != nil && !accountMatchesGroup(acc) {
					return nil, fmt.Errorf("sticky account %d belongs to group %s, expected %s", aid, acc.GroupCode, groupCode)
				}
				if acc != nil && acc.Status == 1 {
					if err := s.runnable(ctx, in.TenantID, acc.ID); err != nil {
						return nil, fmt.Errorf("sticky account %d not runnable: %w", acc.ID, err)
					}
					return &DispatchPickResult{AccountID: acc.ID, AccountName: acc.Name, IdentifyCode: acc.IdentifyCode, Reason: "sticky"}, nil
				}
			}
		}
	}

	if in.PreferredAccountID > 0 {
		acc, err := s.accRepo.GetByID(ctx, in.TenantID, in.PreferredAccountID)
		if err != nil {
			return nil, fmt.Errorf("query preferred account: %w", err)
		}
		if acc != nil && acc.Status == 1 && accountMatchesGroup(acc) {
			if err := s.runnable(ctx, in.TenantID, acc.ID); err != nil {
				return nil, fmt.Errorf("preferred account %d not runnable: %w", acc.ID, err)
			}
			return &DispatchPickResult{AccountID: acc.ID, AccountName: acc.Name, IdentifyCode: acc.IdentifyCode, Reason: "preferred"}, nil
		}
	}

	status := 1
	const pageSize = 500
	var accs []model.ChannelAccount
	for offset := 0; ; offset += pageSize {
		page, err := s.accRepo.List(ctx, repository.ChannelAccountListOptions{
			TenantID: in.TenantID, GroupCode: groupCode, Status: &status,
			Limit: pageSize, Offset: offset,
		})
		if err != nil {
			return nil, err
		}
		accs = append(accs, page...)
		if len(page) < pageSize {
			break
		}
	}
	if len(accs) == 0 {
		return nil, fmt.Errorf("no active account")
	}
	start := int(s.rr.Add(1)-1) % len(accs)
	if in.ConversationID != "" {
		h := fnv.New32a()
		_, _ = h.Write([]byte(in.ConversationID))
		start = int(h.Sum32()) % len(accs)
	}
	for k := 0; k < len(accs); k++ {
		acc := accs[(start+k)%len(accs)]
		if err := s.runnable(ctx, in.TenantID, acc.ID); err != nil {
			continue
		}
		return &DispatchPickResult{AccountID: acc.ID, AccountName: acc.Name, IdentifyCode: acc.IdentifyCode, Reason: "round_robin"}, nil
	}
	return nil, fmt.Errorf("no runnable account")
}

// ResolveExplicitOutboundAccount 解析出站账号：只有空账号允许自动分派；bridge 显式账号
// 必须精确命中租户内启用账号与渠道，任何无效或仓储错误都原样返回，绝不退化为其他账号。
func (s *ChannelDispatchService) resolveGroupOnlyOutboundAccount(ctx context.Context, tenantID uint, acc *model.ChannelAccount, channel string) (string, error) {
	if acc == nil || acc.Status != 1 {
		return "", fmt.Errorf("explicit outbound account is disabled")
	}
	groupCode := normalizeKnownOrStoredGroupCode(acc.GroupCode)
	if groupCode == "" {
		return "", fmt.Errorf("explicit outbound account %d has no valid group", acc.ID)
	}
	requested := normalizeKnownOrStoredGroupCode(channel)
	if requested != "" && requested != groupCode {
		requestedIsGroup := channelgroup.KnownGroupCode(requested)
		if !requestedIsGroup && s.groupRepo != nil && s.groupRepo.Available() {
			requestedGroup, err := s.groupRepo.GetByCode(ctx, requested)
			if err != nil {
				return "", fmt.Errorf("query explicit outbound requested group: %w", err)
			}
			requestedIsGroup = requestedGroup != nil
		}
		if requestedIsGroup {
			return "", fmt.Errorf("explicit outbound account %d group mismatch: account=%s requested=%s", acc.ID, groupCode, channel)
		}
	}
	found := false
	if s.groupRepo != nil && s.groupRepo.Available() {
		group, err := s.groupRepo.GetByCode(ctx, groupCode)
		if err != nil {
			return "", fmt.Errorf("query explicit outbound group: %w", err)
		}
		found = group != nil
	}
	if !found && !channelgroup.KnownGroupCode(groupCode) {
		return "", fmt.Errorf("explicit outbound account %d group %s not found", acc.ID, groupCode)
	}
	enabled, err := groupEnabledForRunnable(ctx, s.groupRepo, s.groupStates, tenantID, groupCode)
	if err != nil {
		return "", fmt.Errorf("query explicit outbound group: %w", err)
	}
	if !enabled {
		return "", fmt.Errorf("explicit outbound account %d group %s disabled", acc.ID, groupCode)
	}
	return strconv.FormatUint(uint64(acc.ID), 10), nil
}

func (s *ChannelDispatchService) ResolveExplicitOutboundAccount(ctx context.Context, tenantID uint, channel, accountID string) (string, error) {
	accountID = strings.TrimSpace(accountID)
	requestedGroup := normalizeKnownOrStoredGroupCode(channel)
	if !isBridgeOutboundChannel(WebhookChannel(channel)) {
		if requestedGroup != "" && s != nil && s.accRepo != nil && s.accRepo.Available() && accountID != "" {
			if id, err := strconv.ParseUint(accountID, 10, 32); err == nil && id > 0 {
				acc, err := s.accRepo.GetByID(ctx, tenantID, uint(id))
				if err != nil {
					return "", fmt.Errorf("query explicit outbound account: %w", err)
				}
				if acc == nil {
					return accountID, nil
				}
				if acc.Status != 1 {
					return "", fmt.Errorf("explicit outbound account %s is disabled", accountID)
				}
				if normalizeKnownOrStoredGroupCode(acc.GroupCode) != requestedGroup {
					return "", fmt.Errorf("explicit outbound account %s group mismatch: account=%s requested=%s", accountID, acc.GroupCode, channel)
				}
				return s.resolveGroupOnlyOutboundAccount(ctx, tenantID, acc, channel)
			}
		}
		return accountID, nil
	}
	if s == nil || s.accRepo == nil {
		return "", fmt.Errorf("outbound account resolver unavailable")
	}
	if tenantID == 0 {
		if tid, ok := tenant.FromContext(ctx); ok {
			tenantID = tid
		}
	}
	if tenantID == 0 && !tenant.IsMultiTenant() {
		tenantID = tenant.DefaultTenantID
	}
	if tenantID == 0 {
		return "", fmt.Errorf("outbound account tenant required")
	}
	if accountID == "" {
		pick, err := s.PickAccount(ctx, DispatchPickInput{TenantID: tenantID, Channel: channel})
		if err != nil {
			return "", fmt.Errorf("pick outbound account: %w", err)
		}
		if pick == nil || pick.AccountID == 0 {
			return "", fmt.Errorf("pick outbound account: no active account")
		}
		return strconv.FormatUint(uint64(pick.AccountID), 10), nil
	}
	id, err := strconv.ParseUint(accountID, 10, 32)
	if err != nil || id == 0 {
		return "", fmt.Errorf("invalid explicit outbound account ID %q", accountID)
	}
	acc, err := s.accRepo.GetByID(ctx, tenantID, uint(id))
	if err != nil {
		return "", fmt.Errorf("query explicit outbound account: %w", err)
	}
	if acc == nil {
		return "", fmt.Errorf("explicit outbound account %s not found", accountID)
	}
	if acc.Status != 1 {
		return "", fmt.Errorf("explicit outbound account %s is disabled", accountID)
	}
	accountRef := channel
	if normalizeKnownOrStoredGroupCode(accountRef) == "" {
		accountRef = acc.GroupCode
	}
	if _, err := s.resolveGroupOnlyOutboundAccount(ctx, tenantID, acc, accountRef); err != nil {
		return "", err
	}
	if err := s.runnable(ctx, tenantID, acc.ID); err != nil {
		return "", fmt.Errorf("explicit outbound account %s not runnable: %w", accountID, err)
	}
	return strconv.FormatUint(uint64(acc.ID), 10), nil
}

package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type leadHistoryScope struct {
	repository.MessageHubHistoryScope
	tenantID          uint
	namespace         string
	accountID         uint
	channelID         uint
	accountKey        string
	sourceRef         string
	leadMiningAgentID uint
}

type leadHistoryScopeKey struct{}

func leadHistoryNamespace(extra model.JSONMap) string {
	if extra == nil {
		return ""
	}
	raw, _ := extra["account_namespace"].(string)
	return strings.TrimSpace(raw)
}

func (s *Service) historyScope(ctx context.Context, hub *model.MessageHub) (*leadHistoryScope, error) {
	tid, ok := tenant.FromContext(ctx)
	if hub == nil || !ok || tid == 0 || tenant.IsSystemScope(ctx) || (hub.TenantID != 0 && hub.TenantID != tid) || strings.TrimSpace(hub.AccountID) == "" || strings.TrimSpace(hub.Platform) == "" {
		return nil, repository.ErrMessageHubHistoryScope
	}
	namespace := leadHistoryNamespace(hub.Extra)
	if scope, ok := ctx.Value(leadHistoryScopeKey{}).(*leadHistoryScope); ok && scope.tenantID == tid && scope.namespace == namespace && scope.sourceRef == hub.AccountID && scope.Platform == hub.Platform && scope.IsGroup == hub.IsGroup {
		return scope, nil
	}
	scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{
		Platform: hub.Platform, AccountIDs: []string{hub.AccountID}, IsGroup: hub.IsGroup,
	}, tenantID: tid, namespace: namespace, sourceRef: hub.AccountID, accountKey: "raw:" + hub.AccountID}
	r := s.channelResolver
	if r == nil {
		r = NewChannelResolver()
	}
	if strings.EqualFold(namespace, AccountNamespacePlatform) {
		return s.platformHistoryScope(ctx, hub, scope, r)
	}
	byCode, codeErr := r.ResolveByIdentifyCode(ctx, hub.AccountID)
	if errors.Is(codeErr, ErrChannelIdentityAmbiguous) {
		return nil, codeErr
	}
	resolved, err := r.ResolveByAccountRef(ctx, hub.Platform, hub.AccountID)
	if byCode != nil {
		resolved, err = byCode, nil
	}
	if err != nil || resolved == nil {
		if errors.Is(err, ErrChannelIdentityAmbiguous) {
			return nil, err
		}
		logger.Ctx(ctx).Warn().Err(err).Str("account", hub.AccountID).Msg("[lead-mining] 账号解析降级：仅精确来源账号历史，禁用共享摘要")
		return scope, nil
	}
	if resolved.TenantID != tid || resolved.AccountID == 0 || r.accountRepo == nil || r.channelRepo == nil {
		return nil, ErrChannelTenantUnresolved
	}
	acc, err := r.accountRepo.GetByID(ctx, tid, resolved.AccountID)
	if err != nil {
		return nil, err
	}
	if acc == nil || acc.TenantID != tid {
		return nil, ErrChannelTenantUnresolved
	}
	ch, err := r.ChannelForAccount(ctx, tid, acc.ChannelID)
	if err != nil {
		return nil, err
	}
	if ch == nil || (!strings.EqualFold(ch.Code, hub.Platform) && !strings.EqualFold(ch.Type, hub.Platform)) {
		return nil, ErrChannelIdentityUnresolved
	}
	if err := leadHistoryRefUnique(ctx, r, scope, acc.ID, hub.AccountID); err != nil {
		return nil, err
	}
	scope.accountID, scope.channelID = acc.ID, acc.ChannelID
	if acc.LeadMiningAgentID != nil {
		scope.leadMiningAgentID = *acc.LeadMiningAgentID
	}
	id := strconv.FormatUint(uint64(acc.ID), 10)
	scope.accountKey = "id:" + id
	for _, ref := range []string{id, acc.Name, acc.IdentifyCode} {
		if strings.TrimSpace(ref) == "" || ref == hub.AccountID {
			continue
		}
		if _, err := r.ResolveByIdentifyCode(ctx, ref); errors.Is(err, ErrChannelIdentityAmbiguous) {
			continue
		}
		alias, err := r.ResolveByAccountRef(ctx, hub.Platform, ref)
		if err == nil && alias != nil && alias.TenantID == tid && alias.AccountID == acc.ID && alias.ChannelID == acc.ChannelID && leadHistoryRefUnique(ctx, r, scope, acc.ID, ref) == nil {
			scope.AccountIDs = append(scope.AccountIDs, ref)
		}
	}
	return scope, nil
}

func (s *Service) platformHistoryScope(ctx context.Context, hub *model.MessageHub, scope *leadHistoryScope, resolver *ChannelResolver) (*leadHistoryScope, error) {
	accountID, resolveErr := s.platformHistoryAccountID(ctx, hub)
	if accountID == 0 || resolver.accountRepo == nil || resolver.channelRepo == nil {
		logger.Ctx(ctx).Warn().Err(resolveErr).Str("account", hub.AccountID).Msg("[lead-mining] 账号解析降级：仅精确来源账号历史，禁用共享摘要")
		return scope, nil
	}
	account, err := resolver.accountRepo.GetByID(ctx, scope.tenantID, accountID)
	if err != nil || account == nil || account.TenantID != scope.tenantID {
		logger.Ctx(ctx).Warn().Err(err).Str("account", hub.AccountID).Msg("[lead-mining] 账号解析降级：仅精确来源账号历史，禁用共享摘要")
		return scope, nil
	}
	channel, err := resolver.ChannelForAccount(ctx, scope.tenantID, account.ChannelID)
	if err != nil || channel == nil || (!strings.EqualFold(channel.Code, hub.Platform) && !strings.EqualFold(channel.Type, hub.Platform)) {
		logger.Ctx(ctx).Warn().Err(err).Str("account", hub.AccountID).Msg("[lead-mining] 账号解析降级：仅精确来源账号历史，禁用共享摘要")
		return scope, nil
	}
	scope.accountID, scope.channelID = account.ID, account.ChannelID
	if account.LeadMiningAgentID != nil {
		scope.leadMiningAgentID = *account.LeadMiningAgentID
	}
	scope.accountKey = "id:" + strconv.FormatUint(uint64(account.ID), 10)
	return scope, nil
}

func (s *Service) platformHistoryAccountID(ctx context.Context, hub *model.MessageHub) (uint, error) {
	repo := s.platformAccounts
	if repo == nil {
		repo = repository.NewPlatformChannelAccountRepository()
	}
	var mappingErr error
	if raw := strings.TrimSpace(hub.AccountID); raw != "" {
		if id, err := strconv.ParseUint(raw, 10, 64); err == nil && id > 0 {
			mapped, err := repo.ChannelAccountIDFor(ctx, hub.Platform, uint(id))
			if err == nil && mapped > 0 {
				return mapped, nil
			}
			mappingErr = err
		}
	}
	if hub.Extra != nil {
		if raw, ok := hub.Extra["analysis_account_id"].(string); ok {
			if id, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64); err == nil && id > 0 {
				return uint(id), nil
			}
		}
	}
	return 0, mappingErr
}

func leadHistoryRefUnique(ctx context.Context, resolver *ChannelResolver, scope *leadHistoryScope, accountID uint, ref string) error {
	rows, err := listChannelAccounts(ctx, resolver.accountRepo, repository.ChannelAccountListOptions{
		TenantID: scope.tenantID, Keyword: strings.TrimSpace(ref),
	})
	if err != nil {
		return err
	}
	if id, err := strconv.ParseUint(strings.TrimSpace(ref), 10, 64); err == nil && id > 0 && uint(id) != accountID {
		acc, err := resolver.accountRepo.GetByID(ctx, scope.tenantID, uint(id))
		if err != nil {
			return err
		}
		if acc != nil {
			rows = append(rows, *acc)
		}
	}
	for _, acc := range rows {
		if acc.ID == accountID || (strconv.FormatUint(uint64(acc.ID), 10) != strings.TrimSpace(ref) && !strings.EqualFold(strings.TrimSpace(acc.Name), strings.TrimSpace(ref)) && !strings.EqualFold(strings.TrimSpace(acc.IdentifyCode), strings.TrimSpace(ref))) {
			continue
		}
		ch, err := resolver.ChannelForAccount(ctx, scope.tenantID, acc.ChannelID)
		if err != nil {
			return err
		}
		if ch != nil && (strings.EqualFold(ch.Code, scope.Platform) || strings.EqualFold(ch.Type, scope.Platform)) {
			return ErrChannelIdentityAmbiguous
		}
	}
	return nil
}

func leadScopedConversation(ctx context.Context, repo repository.ConversationContextRepository, accountID uint, conversationID string) (*model.ConversationContext, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || repo == nil || accountID == 0 || conversationID == "" {
		return nil, repository.ErrMessageHubHistoryScope
	}
	return repo.Get(ctx, accountID, conversationID)
}

func leadHistoryConversationID(hub *model.MessageHub) string {
	if hub == nil {
		return ""
	}
	return conversationContextID(hub.ConversationID, ConversationContextScope{Platform: hub.Platform, IsGroup: hub.IsGroup, GroupID: hub.GroupID})
}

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
	accountID         uint
	channelID         uint
	accountKey        string
	sourceRef         string
	leadMiningAgentID uint
}

type leadHistoryScopeKey struct{}

func (s *Service) historyScope(ctx context.Context, hub *model.MessageHub) (*leadHistoryScope, error) {
	tid, ok := tenant.FromContext(ctx)
	if hub == nil || !ok || tid == 0 || tenant.IsSystemScope(ctx) || (hub.TenantID != 0 && hub.TenantID != tid) || strings.TrimSpace(hub.AccountID) == "" || strings.TrimSpace(hub.Platform) == "" {
		return nil, repository.ErrMessageHubHistoryScope
	}
	if scope, ok := ctx.Value(leadHistoryScopeKey{}).(*leadHistoryScope); ok && scope.tenantID == tid && scope.sourceRef == hub.AccountID && scope.Platform == hub.Platform && scope.IsGroup == hub.IsGroup {
		return scope, nil
	}
	scope := &leadHistoryScope{MessageHubHistoryScope: repository.MessageHubHistoryScope{
		Platform: hub.Platform, AccountIDs: []string{hub.AccountID}, IsGroup: hub.IsGroup,
	}, tenantID: tid, sourceRef: hub.AccountID, accountKey: "raw:" + hub.AccountID}
	r := s.channelResolver
	if r == nil {
		r = NewChannelResolver()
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

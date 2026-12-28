package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	agentcontext "hivemtk-user/internal/aiagent/context"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

type leadReactJudgementStore interface {
	Available() bool
	ListRecentForReAct(ctx context.Context, platform string, accountIDs []string, conversationID, groupID, senderID string, isGroup bool, query string, limit int) ([]model.LeadMiningJudgement, error)
}

type leadReactSessionStore interface {
	Available() bool
	ListRecentForReAct(ctx context.Context, platform string, accountIDs []string, userID string, limit int) ([]*model.CustomerSession, int64, error)
	CountByStatusForReAct(ctx context.Context, platform string, accountIDs []string, userID string) (map[model.SessionStatus]int64, error)
}

type leadReactFrozenJudgementStore interface {
	ListRecentFrozenForReAct(context.Context, repository.LeadReactHistoryScope, string, int) ([]model.LeadMiningJudgement, error)
}

type leadReactFrozenSessionStore interface {
	ReadFrozenForReAct(context.Context, repository.LeadReactHistoryScope, int) ([]*model.CustomerSession, int64, map[model.SessionStatus]int64, error)
}

type leadReactFrozenHistoryKey struct{}

type leadReactFrozenHistory struct {
	scope        repository.LeadReactHistoryScope
	conversation agentcontext.ConversationScope
}

func bindLeadReactFrozenHistory(ctx context.Context, jctx *LeadJudgeContext) (context.Context, error) {
	if jctx.ContextView == nil || jctx.ContextView.Provenance.SourcePolicyVersion != "lead-frozen-v1" {
		return ctx, nil
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || jctx.Scope == nil || *jctx.Scope != jctx.ContextView.Scope ||
		jctx.Evidence == nil || len(jctx.Evidence.Messages) == 0 || jctx.Scope.TenantID != tid ||
		jctx.Scope.ChannelAccountID != jctx.ChannelAccountID || jctx.Scope.GroupCode != jctx.GroupCode || jctx.Scope.IsGroup != jctx.IsGroup ||
		jctx.Scope.GroupID != jctx.GroupID || !leadAnalysisIdentifier(jctx.ContextView.Current.SenderID) {
		return ctx, repository.ErrLeadAnalysisIdentity
	}
	derived, err := agentcontext.DeriveScopeIdentity(*jctx.Scope)
	if err != nil || derived.BusLLMSessionID != jctx.Scope.BusLLMSessionID ||
		derived.ScopeHash != jctx.ContextView.LLMConversation.ScopeHash || derived.LLMConversationID != jctx.ContextView.LLMConversation.ID {
		return ctx, repository.ErrLeadAnalysisIdentity
	}
	namespace, _ := jctx.Evidence.Messages[0].Extra["account_namespace"].(string)
	identity := repository.LeadAnalysisIdentity{CanonicalAccountID: jctx.ChannelAccountID, GroupCode: jctx.GroupCode,
		Namespace: namespace, AccountID: jctx.AccountID, IsGroup: jctx.IsGroup, ConversationID: jctx.Scope.ConversationID, Module: "lead"}
	if identity.IsGroup {
		identity.ConversationID = jctx.Scope.GroupID
	}
	if (namespace != AccountNamespacePlatform && namespace != AccountNamespaceChannel) || !leadAnalysisIdentifier(identity.AccountID) ||
		!leadAnalysisIdentifier(identity.ConversationID) || (identity.IsGroup && jctx.Scope.ConversationID != jctx.Scope.GroupID) {
		return ctx, repository.ErrLeadAnalysisIdentity
	}
	for _, row := range jctx.Evidence.Messages {
		if err := validateLeadAnalysisRow(row, tid, identity, false); err != nil {
			return ctx, err
		}
	}
	bound := leadReactFrozenHistory{scope: repository.LeadReactHistoryScope{Identity: identity, SenderID: jctx.ContextView.Current.SenderID}, conversation: *jctx.Scope}
	return context.WithValue(ctx, leadReactFrozenHistoryKey{}, bound), nil
}

func leadReactFrozenScope(ctx context.Context, task LeadReactTask) (repository.LeadReactHistoryScope, bool, error) {
	bound, ok := ctx.Value(leadReactFrozenHistoryKey{}).(leadReactFrozenHistory)
	frozen := task.ContextView != nil && task.ContextView.Provenance.SourcePolicyVersion == "lead-frozen-v1"
	if !ok && !frozen {
		return repository.LeadReactHistoryScope{}, false, nil
	}
	tid, _ := tenant.FromContext(ctx)
	identity := bound.scope.Identity
	if !ok || !frozen || task.RawFallback || task.Scope == nil || *task.Scope != bound.conversation || task.ContextView.Scope != bound.conversation ||
		task.TenantID != tid || tid != bound.conversation.TenantID || task.CanonicalAccountID != identity.CanonicalAccountID ||
		normalizeServiceGroupCode(task.GroupCode) != normalizeServiceGroupCode(identity.GroupCode) || task.SourceRef != identity.AccountID || task.IsGroup != identity.IsGroup ||
		task.ConversationID != bound.conversation.ConversationID || task.GroupID != bound.conversation.GroupID || task.SenderID != bound.scope.SenderID {
		// 逐项比对并记录不符字段：只回一个 tool_unavailable 无法定位是哪一项失配，
		// 线上 68% 的 ReAct 降级都停在这里，缺这条日志就只能靠猜。
		logger.Warnf("[lead-react] frozen scope 失配 ok=%v frozen=%v rawFallback=%v diffs=%v",
			ok, frozen, task.RawFallback, leadReactScopeDiffs(task, bound, tid))
		return repository.LeadReactHistoryScope{}, true, errLeadReactToolUnavailable
	}
	return bound.scope, true, ctx.Err()
}

func NewLeadReactResolver(judgements leadReactJudgementStore, sessions leadReactSessionStore) (LeadReactResolver, error) {
	if judgements == nil || sessions == nil || !judgements.Available() || !sessions.Available() {
		return LeadReactResolver{}, errors.New("ReAct resolver 依赖不完整")
	}
	return LeadReactResolver{
		HistoricalLeads: func(ctx context.Context, task LeadReactTask, query string) (string, error) {
			if !validLeadReactTaskContext(ctx, task) {
				logger.Warnf("[lead-react] 历史线索工具拒绝：task 上下文无效 platform=%q sourceRef=%q conv=%q sender=%q",
					task.GroupCode, task.SourceRef, task.ConversationID, task.SenderID)
				return "", errLeadReactToolUnavailable
			}
			scope, frozen, err := leadReactFrozenScope(ctx, task)
			if err != nil {
				return "", err
			}
			var rows []model.LeadMiningJudgement
			if frozen {
				store, ok := judgements.(leadReactFrozenJudgementStore)
				if !ok {
					return "", errLeadReactToolUnavailable
				}
				rows, err = store.ListRecentFrozenForReAct(ctx, scope, query, 20)
			} else {
				rows, err = judgements.ListRecentForReAct(ctx, task.GroupCode, task.AccountIDs, task.ConversationID, task.GroupID, task.SenderID, task.IsGroup, query, 20)
			}
			if err != nil {
				return "", err
			}
			type leadSummary struct {
				JudgementID      string `json:"judgement_id"`
				CreatedAt        any    `json:"created_at"`
				LeadRole         string `json:"lead_role"`
				IntentScore      int    `json:"intent_score"`
				Matched          bool   `json:"matched"`
				ClueType         string `json:"clue_type"`
				Summary          string `json:"summary"`
				Reason           string `json:"reason"`
				Degraded         bool   `json:"degraded"`
				EvidenceComplete bool   `json:"evidence_complete"`
			}
			out := make([]leadSummary, 0, len(rows))
			for _, row := range rows {
				out = append(out, leadSummary{
					JudgementID: row.JudgementID, CreatedAt: row.CreatedAt,
					LeadRole: row.LeadRole, IntentScore: row.IntentScore, Matched: row.Matched,
					ClueType: row.ClueType, Summary: truncateLeadReactRunes(row.Summary, 500),
					Reason: truncateLeadReactRunes(row.Reason, 500), Degraded: row.Degraded,
					EvidenceComplete: row.EvidenceComplete,
				})
			}
			raw, err := json.Marshal(map[string]any{"items": out, "count": len(out)})
			if err != nil {
				return "", err
			}
			return string(raw), nil
		},
		Customer360: func(ctx context.Context, task LeadReactTask, query string) (string, error) {
			if !validLeadReactTaskContext(ctx, task) || task.RawFallback {
				// RawFallback 表示账号未绑定渠道、只能按原始 sourceRef 匹配。
				// 这类任务拿不到可信会话范围，工具必须拒绝；但要能看出是这条原因。
				logger.Warnf("[lead-react] 客户360工具拒绝：rawFallback=%v 上下文有效=%v platform=%q account=%q",
					task.RawFallback, validLeadReactTaskContext(ctx, task), task.GroupCode, task.SourceRef)
				return "", errLeadReactToolUnavailable
			}
			userID := strings.TrimSpace(task.SenderID)
			if userID == "" {
				logger.Warnf("[lead-react] 客户360工具拒绝：sender 为空 platform=%q conv=%q", task.GroupCode, task.ConversationID)
				return "", errLeadReactToolUnavailable
			}
			scope, frozen, err := leadReactFrozenScope(ctx, task)
			if err != nil {
				return "", err
			}
			var recentSessions []*model.CustomerSession
			var total int64
			var statusCounts map[model.SessionStatus]int64
			if frozen {
				store, ok := sessions.(leadReactFrozenSessionStore)
				if !ok {
					return "", errLeadReactToolUnavailable
				}
				recentSessions, total, statusCounts, err = store.ReadFrozenForReAct(ctx, scope, 10)
			} else {
				recentSessions, total, err = sessions.ListRecentForReAct(ctx, task.GroupCode, task.AccountIDs, userID, 10)
				if err == nil {
					statusCounts, err = sessions.CountByStatusForReAct(ctx, task.GroupCode, task.AccountIDs, userID)
				}
			}
			if err != nil {
				return "", err
			}
			userName := ""
			var lastSeen any
			type sessionSummary struct {
				SessionID       string `json:"session_id"`
				Status          string `json:"status"`
				HandlerType     string `json:"handler_type"`
				LastMessageAt   any    `json:"last_message_at,omitempty"`
				MessageCount    int    `json:"message_count"`
				AIReplyCount    int    `json:"ai_reply_count"`
				HumanReplyCount int    `json:"human_reply_count"`
			}
			recent := make([]sessionSummary, 0, len(recentSessions))
			for _, session := range recentSessions {
				if userName == "" {
					userName = session.UserName
				}
				if lastSeen == nil && session.LastMessageAt != nil {
					lastSeen = *session.LastMessageAt
				}
				recent = append(recent, sessionSummary{
					SessionID: session.SessionID, Status: string(session.Status), HandlerType: string(session.HandlerType),
					LastMessageAt: session.LastMessageAt, MessageCount: session.MessageCount,
					AIReplyCount: session.AIReplyCount, HumanReplyCount: session.HumanReplyCount,
				})
			}
			raw, err := json.Marshal(map[string]any{
				"user_id": userID, "user_name": userName, "session_count": total,
				"status_counts": statusCounts, "last_seen": lastSeen, "recent_sessions": recent,
			})
			if err != nil {
				return "", err
			}
			return string(raw), nil
		},
	}, nil
}

// leadReactScopeDiffs 列出 task 与 frozen bound 不一致的字段，供日志定位。
// 只在失配分支调用，正常路径零开销。
func leadReactScopeDiffs(task LeadReactTask, bound leadReactFrozenHistory, tid uint) []string {
	diffs := make([]string, 0, 9)
	add := func(name string, bad bool) {
		if bad {
			diffs = append(diffs, name)
		}
	}
	add("scope_nil", task.Scope == nil)
	if task.Scope != nil {
		add("scope_neq", *task.Scope != bound.conversation)
	}
	if task.ContextView != nil {
		add("ctxview_scope", task.ContextView.Scope != bound.conversation)
		add("provenance", task.ContextView.Provenance.SourcePolicyVersion != "lead-frozen-v1")
	} else {
		diffs = append(diffs, "ctxview_nil")
	}
	add("tenant", task.TenantID != tid || tid != bound.conversation.TenantID)
	add("canonical_account", task.CanonicalAccountID != bound.scope.Identity.CanonicalAccountID)
	add("group_code", normalizeServiceGroupCode(task.GroupCode) != normalizeServiceGroupCode(bound.scope.Identity.GroupCode))
	add("source_ref", task.SourceRef != bound.scope.Identity.AccountID)
	add("is_group", task.IsGroup != bound.scope.Identity.IsGroup)
	add("conversation", task.ConversationID != bound.conversation.ConversationID)
	add("group", task.GroupID != bound.conversation.GroupID)
	add("sender", task.SenderID != bound.scope.SenderID)
	return diffs
}

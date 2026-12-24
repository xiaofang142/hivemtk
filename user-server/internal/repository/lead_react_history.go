package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

type LeadReactHistoryScope struct {
	Identity LeadAnalysisIdentity
	SenderID string
}

func validateLeadReactHistoryScope(ctx context.Context, scope LeadReactHistoryScope) (uint, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrLeadTenantRequired
	}
	identity := scope.Identity
	if identity.CanonicalAccountID == 0 || identity.Module != "lead" ||
		(identity.Namespace != "platform" && identity.Namespace != "channel") {
		return 0, ErrLeadAnalysisIdentity
	}
	for _, value := range []string{identity.Platform, identity.AccountID, identity.ConversationID, scope.SenderID} {
		if value == "" || strings.TrimSpace(value) != value {
			return 0, ErrLeadAnalysisIdentity
		}
	}
	return tid, ctx.Err()
}

func (r *leadMiningJudgementRepo) ListRecentFrozenForReAct(ctx context.Context, scope LeadReactHistoryScope, query string, limit int) ([]model.LeadMiningJudgement, error) {
	tid, err := validateLeadReactHistoryScope(ctx, scope)
	if err != nil {
		return nil, err
	}
	if !r.Available() {
		return nil, gorm.ErrInvalidDB
	}
	identity := scope.Identity
	canonical := strconv.FormatUint(uint64(identity.CanonicalAccountID), 10)
	conversation := map[string]any{"TenantID": tid, "Platform": identity.Platform, "ChannelAccountID": identity.CanonicalAccountID,
		"IsGroup": identity.IsGroup, "ConversationID": identity.ConversationID}
	if identity.IsGroup {
		conversation["GroupID"] = identity.ConversationID
	} else {
		conversation["GroupID"] = ""
		conversation["StablePeerID"] = scope.SenderID
	}
	proof, err := json.Marshal(map[string]any{
		"ChannelAccountID": identity.CanonicalAccountID, "Platform": identity.Platform, "AccountID": identity.AccountID, "IsGroup": identity.IsGroup,
		"Scope": conversation,
		"ContextView": map[string]any{"Scope": conversation, "Provenance": map[string]any{"SourcePolicyVersion": "lead-frozen-v1"},
			"Current": map[string]any{"SourceMetadata": map[string]string{"account_namespace": identity.Namespace,
				"canonical_account_id": canonical, "account_id": identity.AccountID}}},
	})
	if err != nil {
		return nil, err
	}
	source := map[string]any{"tenant_id": tid, "platform": identity.Platform, "account_id": identity.AccountID, "is_group": identity.IsGroup,
		"extra": map[string]string{"account_namespace": identity.Namespace}}
	if identity.IsGroup {
		source["group_id"] = identity.ConversationID
	} else {
		source["conversation_id"], source["group_id"] = identity.ConversationID, ""
	}
	sourceProof, err := json.Marshal(source)
	if err != nil {
		return nil, err
	}
	invalidSources := r.db.WithContext(ctx).
		Table("jsonb_array_elements(CASE WHEN jsonb_typeof(context_json #> '{Evidence,Messages}') = 'array' THEN context_json #> '{Evidence,Messages}' ELSE '[]'::jsonb END) AS evidence(message)").
		Select("1").Where("NOT (message @> ?::jsonb) OR (message #> '{extra,analysis_account_id}' IS NOT NULL AND message #> '{extra,analysis_account_id}' <> to_jsonb(?::text))", string(sourceProof), canonical)
	q := r.db.WithContext(ctx).Model(&model.LeadMiningJudgement{}).Scopes(messageHubGroupScope(identity.Platform)).Where("tenant_id = ? AND account_id = ? AND channel_account_id = ? AND is_group = ?", tid, identity.AccountID, identity.CanonicalAccountID, identity.IsGroup).
		Where("context_json @> ?::jsonb", string(proof)).
		Where("jsonb_typeof(context_json #> '{Evidence,Messages}') = 'array' AND context_json #> '{Evidence,Messages}' <> '[]'::jsonb").
		Where("NOT EXISTS (?)", invalidSources)
	if identity.IsGroup {
		q = q.Where("group_id = ?", identity.ConversationID)
	} else {
		q = q.Where("conversation_id = ? AND group_id = ? AND sender_id = ?", identity.ConversationID, "", scope.SenderID)
	}
	if query = strings.TrimSpace(query); query != "" {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
		q = q.Where(`(summary ILIKE ? ESCAPE '\' OR reason ILIKE ? ESCAPE '\')`, like, like)
	}
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	var rows []model.LeadMiningJudgement
	err = q.Select("judgement_id", "created_at", "lead_role", "intent_score", "matched", "clue_type", "summary", "reason", "degraded", "evidence_complete").
		Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func leadReactFrozenSessionQuery(ctx context.Context, db *gorm.DB, scope LeadReactHistoryScope) (*gorm.DB, error) {
	tid, err := validateLeadReactHistoryScope(ctx, scope)
	if err != nil {
		return nil, err
	}
	identity := scope.Identity
	metadata, err := json.Marshal(map[string]string{"account_namespace": identity.Namespace,
		"analysis_account_id": strconv.FormatUint(uint64(identity.CanonicalAccountID), 10)})
	if err != nil {
		return nil, err
	}
	messages := func() *gorm.DB {
		return db.WithContext(ctx).Model(&model.SessionMessage{}).
			Where("session_messages.tenant_id = ? AND session_messages.tenant_id = customer_sessions.tenant_id AND session_messages.session_id = customer_sessions.session_id", tid)
	}
	hubs := func() *gorm.DB {
		return db.WithContext(ctx).Unscoped().Model(&model.MessageHub{}).
			Where("message_hub.tenant_id = ? AND message_hub.tenant_id = session_messages.tenant_id AND message_hub.extra::jsonb ->> 'correlation_id' = session_messages.correlation_id", tid)
	}
	owned := hubs().Select("1").Scopes(messageHubGroupScopeWithAlias("message_hub", identity.Platform)).Where("message_hub.deleted_at IS NULL AND message_hub.account_id = ? AND message_hub.is_group = ?", identity.AccountID, identity.IsGroup).
		Where("message_hub.extra::jsonb @> ?::jsonb AND message_hub.sender_id = session_messages.sender_id", string(metadata)).
		Where("message_hub.visibility = ?", model.VisibilityPublic)
	if identity.IsGroup {
		owned = owned.Where("message_hub.group_id = ?", identity.ConversationID)
	} else {
		owned = owned.Where("message_hub.conversation_id = ? AND message_hub.group_id = ?", identity.ConversationID, "")
	}
	invalid := messages().Select("1").
		Where("session_messages.correlation_id IS NULL OR session_messages.correlation_id = '' OR (?) <> 1 OR NOT EXISTS (?)", hubs().Select("COUNT(*)"), owned)
	return db.WithContext(ctx).Model(&model.CustomerSession{}).Scopes(messageHubGroupScopeWithAlias("customer_sessions", identity.Platform)).Where("customer_sessions.tenant_id = ? AND customer_sessions.account_id = ? AND customer_sessions.user_id = ?", tid, identity.AccountID, scope.SenderID).
		Where("EXISTS (?)", messages().Select("1").Where("session_messages.sender_type = ? AND session_messages.sender_id = ? AND session_messages.is_internal = ?", "user", scope.SenderID, false)).
		Where("NOT EXISTS (?)", invalid), nil
}

func (r *CustomerSessionRepository) ReadFrozenForReAct(ctx context.Context, scope LeadReactHistoryScope, limit int) ([]*model.CustomerSession, int64, map[model.SessionStatus]int64, error) {
	if _, err := validateLeadReactHistoryScope(ctx, scope); err != nil {
		return nil, 0, nil, err
	}
	if !r.Available() {
		return nil, 0, nil, gorm.ErrInvalidDB
	}
	if limit <= 0 || limit > 20 {
		limit = 20
	}
	var sessions []*model.CustomerSession
	var total int64
	counts := make(map[model.SessionStatus]int64)
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q, err := leadReactFrozenSessionQuery(ctx, tx, scope)
		if err != nil {
			return err
		}
		var statuses []struct {
			Status model.SessionStatus
			Count  int64
		}
		if err := q.Session(&gorm.Session{}).Select("status, COUNT(*) AS count").Group("status").Scan(&statuses).Error; err != nil {
			return err
		}
		for _, row := range statuses {
			counts[row.Status] = row.Count
			total += row.Count
		}
		return q.Session(&gorm.Session{}).Select("session_id", "user_name", "status", "handler_type", "last_message_at", "message_count", "ai_reply_count", "human_reply_count").
			Order("COALESCE(last_message_at, created_at) DESC, id DESC").Limit(limit).Find(&sessions).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, nil, err
	}
	return sessions, total, counts, nil
}

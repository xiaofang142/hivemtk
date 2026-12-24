package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/google/uuid"
)

var errDelayedOutboundUnavailable = errors.New("delayed outbound repository not initialized")

func clampBatchLimit(limit int) int {
	if limit < 1 {
		return 1
	}
	if limit > 200 {
		return 200
	}
	return limit
}

const DelayedOutboundLease = 5 * time.Minute

const DuplicateBridgeOutboundFailureWindow = 10 * time.Minute

type DelayedOutboundRepository struct {
	db *gorm.DB
}

func NewDelayedOutboundRepository(db *gorm.DB) *DelayedOutboundRepository {
	return &DelayedOutboundRepository{db: db}
}

func NewDelayedOutboundRepositoryDefault() *DelayedOutboundRepository {
	return NewDelayedOutboundRepository(GetDB())
}

func NewDelayedOutboundRepositoryWithDB(db *gorm.DB) *DelayedOutboundRepository {
	return NewDelayedOutboundRepository(db)
}

func delayedReplyScope(query *gorm.DB, task *model.DelayedOutboundReply) *gorm.DB {
	namespace, _ := task.HubExtra["account_namespace"].(string)
	return query.Model(&model.MessageHub{}).
		Scopes(groupCodeScope(task.GroupCode)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ?", task.TenantID, task.AccountID, task.ConversationID).
		Where("direction = 'outbound' AND recalled_at IS NULL AND is_group = ? AND (NOT is_group OR group_id = ?)", task.IsGroup, task.GroupID).
		Where("COALESCE(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'account_namespace', '') = ?", namespace).
		Where(outboundDeliveryPredicate(""))
}

func heldQuietReply(query *gorm.DB, task *model.DelayedOutboundReply) *gorm.DB {
	extra := "COALESCE(NULLIF(extra, ''), '{}')::jsonb"
	return delayedReplyScope(query, task).
		Where("right(msg_id, length(?) + 5) = '-out-' || ? AND receiver_id = ? AND content = ?", task.CorrelationID, task.CorrelationID, task.SenderID, task.Content).
		Where(extra+"->>'correlation_id' = ? AND COALESCE("+extra+"->>'origin', '') = ?", task.CorrelationID, task.Origin).
		Where("COALESCE("+extra+"->>'session_id', '') = ?", task.SessionID).
		Where("("+extra+"->'cards') IS NOT DISTINCT FROM (?::jsonb->'cards')", task.Cards).
		Where("("+extra+"->'source_message_id') IS NOT DISTINCT FROM (?::jsonb->'source_message_id')", task.HubExtra).
		Where("("+extra+"->'reply_message_batch_id') IS NOT DISTINCT FROM (?::jsonb->'reply_message_batch_id')", task.HubExtra).
		Where("("+extra+"->'turn_id') IS NOT DISTINCT FROM (?::jsonb->'turn_id')", task.HubExtra).
		Where(extra+" @> ?::jsonb", `{"canonical_outbound":true,"quiet_hours_hold":true}`).
		Where(trustedDelayedReplyMetadata(extra)).
		Where("(status = 'pending' AND COALESCE(" + extra + "->>'delivery_state', '') IN ('', 'pending')) OR (status IN ('sent', 'delivered') AND COALESCE(" + extra + "->>'delivery_state', '') IN ('', 'pending', 'sent', 'delivered'))")
}

func hasDeliveredReplacement(tx *gorm.DB, task *model.DelayedOutboundReply, until time.Time) (bool, error) {
	namespace, _ := task.HubExtra["account_namespace"].(string)
	if namespace != "channel" && namespace != "platform" || task.CreatedAt.IsZero() || strings.TrimSpace(task.CorrelationID) == "" || strings.TrimSpace(task.GroupCode) == "" ||
		strings.TrimSpace(task.AccountID) == "" || strings.TrimSpace(task.ConversationID) == "" || strings.TrimSpace(task.SenderID) == "" ||
		task.IsGroup && strings.TrimSpace(task.GroupID) == "" {
		return false, nil
	}
	extra := "COALESCE(NULLIF(extra, ''), '{}')::jsonb"
	query := delayedReplyScope(tx, task).
		Where("status = 'delivered' AND sent_at >= ? AND sent_at <= ?", task.CreatedAt, until).
		Where("sender_id = account_id AND receiver_id = ?", task.SenderID).
		Where("push_error NOT IN ('ack_unknown', 'outbound_commit_expired') AND NOT starts_with(push_error, 'reconciled_unknown:')").
		Where(quietHoursDeliveryPredicate("")).
		Where(trustedDelayedReplyMetadata(extra)).
		Where("COALESCE("+extra+"->>'delivery_state', '') IN ('', 'sent', 'delivered')").
		Where("COALESCE(msg_type, '') <> ?", "event").
		Where("btrim(msg_id) <> '' AND right(msg_id, length(?) + 5) <> '-out-' || ?", task.CorrelationID, task.CorrelationID).
		Where("COALESCE(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'correlation_id', '') <> ?", task.CorrelationID).
		Where("COALESCE(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'llm_correlation_id', '') <> ?", task.CorrelationID).
		Clauses(clause.Locking{Strength: "SHARE"})
	var replacementID uint
	err := query.Limit(1).Pluck("id", &replacementID).Error
	return replacementID != 0, err
}

func activeDelayedReplay(query *gorm.DB, snapshot *model.DelayedOutboundReply, now time.Time) *gorm.DB {
	return query.Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND id = ? AND claim_token = ? AND status = ? AND correlation_id = ?", snapshot.TenantID, snapshot.ID, snapshot.ClaimToken, model.DelayedStatusSending, snapshot.CorrelationID).
		Where(activeDelayedLeasePredicate).Where("lease_until > ?", now).
		Where("created_at = ? AND claimed_at = ? AND lease_until = ? AND send_at = ? AND attempts = ?", snapshot.CreatedAt, snapshot.ClaimedAt, snapshot.LeaseUntil, snapshot.SendAt, snapshot.Attempts).
		Where("kind = ? AND is_group = ? AND (NOT is_group OR group_id = ?)", snapshot.Kind, snapshot.IsGroup, snapshot.GroupID).
		Scopes(groupCodeScope(snapshot.GroupCode)).Where("account_id = ? AND conversation_id = ? AND sender_id = ?", snapshot.AccountID, snapshot.ConversationID, snapshot.SenderID).
		Where("content = ? AND COALESCE(origin, '') = ? AND COALESCE(session_id, '') = ?", snapshot.Content, snapshot.Origin, snapshot.SessionID).
		Where("COALESCE(cards, '{}'::jsonb) = ?::jsonb AND COALESCE(hub_extra, '{}'::jsonb) = ?::jsonb", snapshot.Cards, snapshot.HubExtra).
		Where(delayedOutboundIntentPredicate(""))
}

func (r *DelayedOutboundRepository) SupersedeIfDelivered(ctx context.Context, snapshot *model.DelayedOutboundReply) (bool, error) {
	if r == nil || r.db == nil || ctx == nil || tenant.IsSystemScope(ctx) || snapshot == nil || snapshot.TenantID == 0 || snapshot.TenantID != tenant.WriteTenantID(ctx) {
		return false, errors.New("delayed reply scope unavailable")
	}
	var replaced bool
	err := r.db.WithContext(tenant.OnlyTenant(ctx, snapshot.TenantID)).Transaction(func(tx *gorm.DB) error {
		var current model.DelayedOutboundReply
		if err := activeDelayedReplay(tx, snapshot, time.Now()).Clauses(clause.Locking{Strength: "UPDATE"}).First(&current).Error; err != nil {
			return err
		}
		var err error
		replaced, err = hasDeliveredReplacement(tx, &current, time.Now())
		if err != nil || !replaced {
			return err
		}
		return _db.EnsureAffected(activeDelayedReplay(tx, &current, time.Now()).Updates(map[string]any{
			"status": model.DelayedStatusSuperseded, "lease_until": nil, "sent_at": nil, "last_error": "同租户同账号会话已有更新的已送达回复",
		}))
	})
	return replaced && err == nil, err
}

func (r *MessageHubRepository) FindOtherQuietHoursConflict(ctx context.Context, held *model.MessageHub) (*model.MessageHub, error) {
	if r == nil || r.db == nil || held == nil || held.ID == 0 || ctx == nil || tenant.IsSystemScope(ctx) || held.TenantID == 0 || tenant.WriteTenantID(ctx) != held.TenantID {
		return nil, errors.New("quiet outbound conflict scope unavailable")
	}
	var conflict model.MessageHub
	err := r.db.WithContext(tenant.OnlyTenant(ctx, held.TenantID)).
		Scopes(groupCodeScope(held.GroupCode)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ?", held.TenantID, held.AccountID, held.ConversationID).
		Where("id <> ? AND content = ? AND direction = 'outbound' AND status IN ?", held.ID, held.Content, []string{"pending", "inflight", "committing", "sent", "delivered"}).
		First(&conflict).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &conflict, nil
}

func (r *MessageHubRepository) HoldOutboundForQuietHours(ctx context.Context, row *model.MessageHub) error {
	if r == nil || r.db == nil {
		return gorm.ErrInvalidDB
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || row == nil || row.ID == 0 {
		return errors.New("quiet outbound hold scope unavailable")
	}
	tenantID := tenant.WriteTenantID(ctx)
	correlationID := hubOutboundCorrelationID(row.Extra)
	if tenantID == 0 || tenantID != row.TenantID || correlationID == "" || row.GroupCode == "" || row.AccountID == "" || row.ConversationID == "" {
		return errors.New("quiet outbound hold identity unavailable")
	}
	return r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Transaction(func(tx *gorm.DB) error {
		var current model.MessageHub
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Scopes(groupCodeScope(row.GroupCode)).Where("tenant_id = ? AND id = ? AND account_id = ? AND conversation_id = ? AND direction = ?", tenantID, row.ID, row.AccountID, row.ConversationID, "outbound").
			First(&current).Error; err != nil {
			return err
		}
		if hubOutboundCorrelationID(current.Extra) != correlationID || current.Status != "pending" || current.ClaimedAt != nil || current.PushAttempts != 0 || current.Extra["canonical_outbound"] != true {
			return errors.New("quiet outbound hold canonical row changed")
		}
		extra := make(model.JSONMap, len(current.Extra)+1)
		for key, value := range current.Extra {
			extra[key] = value
		}
		extra["quiet_hours_hold"] = true
		result := tx.Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ? AND status = 'pending'", tenantID, current.ID).
			Where(outboundDeliveryPredicate("")).
			Update("extra", extra)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		row.Extra = extra
		return nil
	})
}

func (r *DelayedOutboundRepository) WithReplaySettlement(ctx context.Context, snapshot *model.DelayedOutboundReply, canonicalID uint, settle func(*MessageHubRepository, *DelayedOutboundRepository) error) error {
	if r == nil || r.db == nil || ctx == nil || tenant.IsSystemScope(ctx) || snapshot == nil || snapshot.TenantID == 0 ||
		snapshot.TenantID != tenant.WriteTenantID(ctx) || canonicalID == 0 || settle == nil {
		return errors.New("delayed replay settlement scope unavailable")
	}
	return r.db.WithContext(tenant.OnlyTenant(ctx, snapshot.TenantID)).Transaction(func(tx *gorm.DB) error {
		var current model.DelayedOutboundReply
		if err := activeDelayedReplay(tx, snapshot, time.Now()).Clauses(clause.Locking{Strength: "UPDATE"}).First(&current).Error; err != nil {
			return err
		}
		var canonical model.MessageHub
		if err := delayedReplyScope(tx, &current).Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND right(msg_id, length(?) + 5) = '-out-' || ? AND status = 'pending'", canonicalID, current.CorrelationID, current.CorrelationID).
			First(&canonical).Error; err != nil {
			return err
		}
		tasks := NewDelayedOutboundRepository(tx)
		if _, err := tasks.ConfirmReplayLease(ctx, &current, time.Now()); err != nil {
			return err
		}
		if err := settle(NewMessageHubRepositoryWithDB(tx), tasks); err != nil {
			return err
		}
		if !current.LeaseUntil.After(time.Now()) {
			return errors.New("delayed replay lease expired during settlement")
		}
		return nil
	})
}

func (r *DelayedOutboundRepository) CompleteQuietHoursReplay(ctx context.Context, snapshot *model.DelayedOutboundReply, now time.Time) (string, error) {
	if r == nil || r.db == nil {
		return "", errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || snapshot == nil || snapshot.Kind != model.DelayedKindQuietHours {
		return "", errors.New("quiet replay completion scope unavailable")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || snapshot.TenantID != tenantID || snapshot.ID == 0 || snapshot.ClaimToken == "" || snapshot.GroupCode == "" || snapshot.AccountID == "" || snapshot.ConversationID == "" || snapshot.CorrelationID == "" || snapshot.CreatedAt.IsZero() {
		return "", errors.New("quiet replay completion identity unavailable")
	}
	status := ""
	err := r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Transaction(func(tx *gorm.DB) error {
		var current model.DelayedOutboundReply
		if err := activeDelayedReplay(tx, snapshot, now).Clauses(clause.Locking{Strength: "UPDATE"}).First(&current).Error; err != nil {
			return err
		}
		if current.Kind != model.DelayedKindQuietHours || current.CreatedAt.IsZero() {
			return errors.New("quiet replay completion task changed")
		}
		var canonical model.MessageHub
		if err := heldQuietReply(tx, &current).Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(outboundReplySourcePredicate("message_hub")).
			Where("(status = 'pending' AND claimed_at IS NULL AND push_attempts = 0 AND COALESCE(platform_msg_id, '') = '') OR status IN ?", []string{"sent", "delivered"}).
			First(&canonical).Error; err != nil {
			return err
		}
		deliveredReplacement, err := hasDeliveredReplacement(tx, &current, time.Now())
		if err != nil {
			return err
		}
		now = now.UTC()
		updates := map[string]any{"lease_until": nil, "last_error": ""}
		if deliveredReplacement {
			status = model.DelayedStatusSuperseded
			updates["status"] = status
			updates["sent_at"] = nil
			updates["last_error"] = "同租户同账号会话已有更新的已送达回复"
		} else {
			status = model.DelayedStatusSent
			updates["status"] = status
			updates["sent_at"] = &now
			if err := _db.EnsureAffected(tx.Model(&model.MessageHub{}).
				Where("tenant_id = ? AND id = ? AND status = ?", tenantID, canonical.ID, canonical.Status).
				Update("extra", gorm.Expr("(COALESCE(NULLIF(extra, ''), '{}')::jsonb - 'quiet_hours_hold')::text"))); err != nil {
				return err
			}
		}
		result := tx.Model(&model.DelayedOutboundReply{}).
			Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND lease_until > clock_timestamp()",
				tenantID, current.ID, model.DelayedStatusSending, snapshot.ClaimToken).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return status, nil
}

func (r *DelayedOutboundRepository) ResolveExpiredQuietHoursLease(ctx context.Context, snapshot *model.DelayedOutboundReply, now time.Time) (string, error) {
	if r == nil || r.db == nil {
		return "", errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || snapshot == nil {
		return "", errors.New("expired replay resolution scope unavailable")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || snapshot.TenantID != tenantID || snapshot.ID == 0 || snapshot.LeaseUntil == nil || snapshot.LeaseUntil.After(now) {
		return "", errors.New("expired replay resolution identity unavailable")
	}
	status := ""
	err := r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Transaction(func(tx *gorm.DB) error {
		var current model.DelayedOutboundReply
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND status = ? AND COALESCE(claim_token, '') = ?", tenantID, snapshot.ID, model.DelayedStatusSending, snapshot.ClaimToken).
			Where("lease_until = ? AND lease_until <= ? AND lease_until <= clock_timestamp()", snapshot.LeaseUntil, now).
			First(&current).Error; err != nil {
			return err
		}
		status = model.DelayedStatusUnknown
		lastError := "投递租约过期，外部发送结果未知"
		if strings.TrimSpace(current.ClaimToken) != "" && current.ClaimedAt != nil && !current.ClaimedAt.Before(current.CreatedAt) && current.ClaimedAt.Before(*current.LeaseUntil) {
			deliveredReplacement, err := hasDeliveredReplacement(tx, &current, now)
			if err != nil {
				return err
			}
			if deliveredReplacement {
				status = model.DelayedStatusSuperseded
				lastError = "租约过期后发现同租户同账号会话已有已送达回复"
			}
		}
		result := tx.Model(&model.DelayedOutboundReply{}).
			Where("tenant_id = ? AND id = ? AND status = ? AND COALESCE(claim_token, '') = ? AND lease_until <= ?",
				tenantID, current.ID, model.DelayedStatusSending, snapshot.ClaimToken, now).
			Updates(map[string]any{"status": status, "sent_at": nil, "lease_until": nil, "last_error": lastError})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return status, nil
}

func NewReplayRepositories(r *DelayedOutboundRepository) (*CustomerSessionRepository, *MessageHubRepository) {
	if r == nil {
		return nil, nil
	}
	return NewCustomerSessionRepositoryWithDB(r.db), NewMessageHubRepositoryWithDB(r.db)
}

func issueDelayedOutboundLease(query *gorm.DB, claimed *model.DelayedOutboundReply) *gorm.DB {
	return query.Model(claimed).Clauses(clause.Returning{}).
		Where("created_at <= statement_timestamp()").
		Updates(map[string]any{
			"status":      model.DelayedStatusSending,
			"claim_token": uuid.NewString(),
			"claimed_at":  gorm.Expr("statement_timestamp()"),
			"lease_until": gorm.Expr("statement_timestamp() + ? * interval '1 microsecond'", DelayedOutboundLease.Microseconds()),
		})
}

func (r *DelayedOutboundRepository) ClaimForReplay(ctx context.Context, id uint, platform, accountID string) (*model.DelayedOutboundReply, error) {
	if r == nil || r.db == nil {
		return nil, errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || id == 0 || platform == "" || accountID == "" {
		return nil, errors.New("delayed replay claim scope unavailable")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return nil, errors.New("delayed replay claim tenant unavailable")
	}
	var current model.DelayedOutboundReply
	err := r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Transaction(func(tx *gorm.DB) error {
		if err := tx.Scopes(groupCodeScope(platform)).Where("tenant_id = ? AND id = ? AND account_id = ?", tenantID, id, accountID).
			Where("kind = ?", model.DelayedKindSendRetry).
			Where("status = ? AND send_at <= clock_timestamp()", model.DelayedStatusPending).
			Where(delayedOutboundReplayPredicate("")).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).First(&current).Error; err != nil {
			return err
		}
		if current.ConversationID == "" || current.SenderID == "" || current.CorrelationID == "" {
			return errors.New("delayed replay claim identity unavailable")
		}
		eligible := tx.Model(&model.DelayedOutboundReply{}).
			Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, model.DelayedStatusPending).
			Where(delayedOutboundReplayPredicate(""))
		return _db.EnsureAffected(issueDelayedOutboundLease(eligible, &current))
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &current, nil
}

func (r *DelayedOutboundRepository) MarkDueByConversation(ctx context.Context, platform, accountID, conversationID string, now time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return 0, errors.New("delayed outbound: tenant unavailable")
	}
	res := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ?", tenant.WriteTenantID(ctx)).
		Scopes(groupCodeScope(platform)).Where("account_id = ? AND conversation_id = ? AND status = ? AND kind = ?", accountID, conversationID, model.DelayedStatusPending, model.DelayedKindSendRetry).
		Where(delayedOutboundReplayPredicate("")).
		Updates(map[string]any{"send_at": now})
	return res.RowsAffected, res.Error
}

func createDelayedOutboundTask(db *gorm.DB, task *model.DelayedOutboundReply) error {
	if task.CreatedAt.IsZero() {
		if err := db.Raw("SELECT clock_timestamp()").Row().Scan(&task.CreatedAt); err != nil {
			return err
		}
	}
	return db.Create(task).Error
}

func (r *DelayedOutboundRepository) CreatePending(ctx context.Context, rec *model.DelayedOutboundReply) error {
	if r == nil || r.db == nil {
		return errDelayedOutboundUnavailable
	}
	if rec == nil {
		return errors.New("delayed outbound: nil 记录不是入队对象")
	}
	if rec.CorrelationID != "" {
		var existing model.DelayedOutboundReply
		err := r.db.WithContext(ctx).
			Where("tenant_id = ? AND correlation_id = ?", rec.TenantID, rec.CorrelationID).
			First(&existing).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	return createDelayedOutboundTask(r.db.WithContext(ctx), rec)
}

func (r *MessageHubRepository) WithQuietHoursTransaction(ctx context.Context, delayed *DelayedOutboundRepository, stage func(*MessageHubRepository, *DelayedOutboundRepository, ReplyMessageBatchRepository) error) error {
	if r == nil || r.db == nil || r.db.Statement == nil || r.db.Statement.ConnPool == nil || delayed == nil || delayed.db == nil || delayed.db.Statement == nil || r.db.Statement.ConnPool != delayed.db.Statement.ConnPool || stage == nil {
		return errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return errors.New("quiet outbound transaction scope unavailable")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return stage(NewMessageHubRepositoryWithDB(tx), NewDelayedOutboundRepository(tx), NewReplyMessageBatchRepositoryWithDB(tx))
	})
}

func stagedQuietHoursReply(query *gorm.DB, task *model.DelayedOutboundReply) *gorm.DB {
	return query.Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND kind = ? AND correlation_id = ?", task.TenantID, model.DelayedKindQuietHours, task.CorrelationID).
		Scopes(groupCodeScope(task.GroupCode)).Where("account_id = ? AND conversation_id = ? AND sender_id = ?", task.AccountID, task.ConversationID, task.SenderID).
		Where("is_group = ? AND (NOT is_group OR group_id = ?) AND content = ? AND origin = ?", task.IsGroup, task.GroupID, task.Content, task.Origin).
		Where("(hub_extra->'account_namespace') IS NOT DISTINCT FROM (?::jsonb->'account_namespace')", task.HubExtra).
		Where("(hub_extra->'source_message_id') IS NOT DISTINCT FROM (?::jsonb->'source_message_id')", task.HubExtra).
		Where("(hub_extra->'reply_message_batch_id') IS NOT DISTINCT FROM (?::jsonb->'reply_message_batch_id')", task.HubExtra).
		Where("(hub_extra->'turn_id') IS NOT DISTINCT FROM (?::jsonb->'turn_id')", task.HubExtra).
		Where("COALESCE(cards, '{}'::jsonb) = ?::jsonb AND COALESCE(session_id, '') = ?", task.Cards, task.SessionID).
		Where("(status = 'pending' OR (status = 'sending' AND " + activeDelayedLeasePredicate + "))").
		Where(delayedOutboundIntentPredicate(""))
}

func (r *DelayedOutboundRepository) IsQuietHoursReplyStaged(ctx context.Context, task *model.DelayedOutboundReply) (bool, error) {
	if r == nil || r.db == nil || task == nil || ctx == nil || tenant.IsSystemScope(ctx) || task.TenantID == 0 || tenant.WriteTenantID(ctx) != task.TenantID {
		return false, errDelayedOutboundUnavailable
	}
	query := r.db.WithContext(tenant.OnlyTenant(ctx, task.TenantID))
	held := heldQuietReply(query, task).Select("1").Where("status = 'pending' AND claimed_at IS NULL AND push_attempts = 0 AND COALESCE(platform_msg_id, '') = ''")
	var count int64
	err := stagedQuietHoursReply(query, task).Where("EXISTS (?)", held).Count(&count).Error
	return count == 1, err
}

func (r *DelayedOutboundRepository) StageQuietHoursReply(ctx context.Context, canonicalID uint, task *model.DelayedOutboundReply) error {
	if r == nil || r.db == nil || task == nil || ctx == nil || tenant.IsSystemScope(ctx) || canonicalID == 0 || task.TenantID == 0 || tenant.WriteTenantID(ctx) != task.TenantID {
		return errDelayedOutboundUnavailable
	}
	if task.Kind != model.DelayedKindQuietHours || task.Status != model.DelayedStatusPending || task.HubExtra["quiet_hours_hold"] != true ||
		strings.TrimSpace(task.CorrelationID) == "" || strings.TrimSpace(task.SenderID) == "" || task.SendAt.IsZero() {
		return errors.New("quiet outbound task identity unavailable")
	}
	return r.db.WithContext(tenant.OnlyTenant(ctx, task.TenantID)).Transaction(func(tx *gorm.DB) error {
		var held model.MessageHub
		if err := heldQuietReply(tx, task).Where("id = ? AND status = 'pending' AND claimed_at IS NULL AND push_attempts = 0 AND COALESCE(platform_msg_id, '') = ''", canonicalID).
			Clauses(clause.Locking{Strength: "UPDATE"}).First(&held).Error; err != nil {
			return err
		}
		var matches []model.DelayedOutboundReply
		if err := tx.Where("tenant_id = ? AND correlation_id = ?", task.TenantID, task.CorrelationID).Limit(2).Find(&matches).Error; err != nil {
			return err
		}
		if len(matches) == 0 {
			if err := createDelayedOutboundTask(tx, task); err != nil {
				return err
			}
		} else if len(matches) == 1 {
			task.ID = matches[0].ID
		} else {
			return errors.New("quiet outbound task identity ambiguous")
		}
		var stored model.DelayedOutboundReply
		if err := stagedQuietHoursReply(tx, task).Where("id = ?", task.ID).First(&stored).Error; err != nil {
			return err
		}
		*task = stored
		return nil
	})
}

func (r *DelayedOutboundRepository) FindByCorrelationID(ctx context.Context, tenantID uint, correlationID string) (*model.DelayedOutboundReply, error) {
	if r == nil || r.db == nil || ctx == nil || tenant.IsSystemScope(ctx) || tenantID == 0 || tenant.WriteTenantID(ctx) != tenantID || strings.TrimSpace(correlationID) == "" {
		return nil, errDelayedOutboundUnavailable
	}
	var records []model.DelayedOutboundReply
	err := r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).
		Where("tenant_id = ? AND correlation_id = ?", tenantID, correlationID).
		Limit(2).Find(&records).Error
	if err != nil || len(records) == 0 {
		return nil, err
	}
	if len(records) != 1 {
		return nil, errors.New("delayed outbound correlation ambiguous")
	}
	return &records[0], nil
}

func (r *DelayedOutboundRepository) ConfirmReplayLease(ctx context.Context, snapshot *model.DelayedOutboundReply, now time.Time) (*model.DelayedOutboundReply, error) {
	if r == nil || r.db == nil {
		return nil, errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || snapshot == nil {
		return nil, errors.New("delayed outbound: 未确认重放上下文")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 || snapshot.TenantID != tenantID {
		return nil, errors.New("delayed outbound: 重放租户不匹配")
	}
	if snapshot.ID == 0 || snapshot.ClaimToken == "" || snapshot.GroupCode == "" || snapshot.AccountID == "" || snapshot.ConversationID == "" || snapshot.SenderID == "" {
		return nil, errors.New("delayed outbound: 重放身份或令牌缺失")
	}
	var current model.DelayedOutboundReply
	err := activeDelayedReplay(r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)), snapshot, now).
		Where(delayedOutboundReplayPredicate("")).First(&current).Error
	if err != nil {
		return nil, err
	}
	if current.Kind == model.DelayedKindQuietHours {
		var held model.MessageHub
		if err := heldQuietReply(r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)), &current).
			Where("status = 'pending' AND claimed_at IS NULL AND push_attempts = 0 AND COALESCE(platform_msg_id, '') = ''").First(&held).Error; err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if current.LeaseUntil == nil || !current.LeaseUntil.After(time.Now()) {
		return nil, errors.New("delayed outbound: 查询返回时租约已失效")
	}
	return &current, nil
}

func (r *DelayedOutboundRepository) PickDueForUpdate(ctx context.Context, now time.Time, limit int) ([]model.DelayedOutboundReply, error) {
	if r == nil || r.db == nil || ctx == nil || !tenant.IsSystemScope(ctx) && tenant.WriteTenantID(ctx) == 0 {
		return nil, errDelayedOutboundUnavailable
	}
	var picked []model.DelayedOutboundReply
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := dueDelayedReplies(tx, ctx, now).
			Order("send_at ASC").
			Limit(clampBatchLimit(limit)).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Find(&picked).Error; err != nil {
			return err
		}
		for i := range picked {
			eligible := dueDelayedReplies(tx, ctx, now).Where("tenant_id = ? AND id = ?", picked[i].TenantID, picked[i].ID)
			if err := _db.EnsureAffected(issueDelayedOutboundLease(eligible, &picked[i])); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return picked, nil
}

func (r *DelayedOutboundRepository) ExpireStale(ctx context.Context, cutoff time.Time) (int64, error) {
	if r.db == nil {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("status = ? AND send_at < ?", "pending", cutoff).
		Update("status", "expired")
	return res.RowsAffected, res.Error
}

func (r *DelayedOutboundRepository) CountStuckSending(ctx context.Context, sendAtBefore time.Time) (int64, error) {
	if r.db == nil {
		return 0, nil
	}
	var n int64
	err := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("status = ? AND send_at < ?", "sending", sendAtBefore).
		Count(&n).Error
	return n, err
}

func dueDelayedReplies(query *gorm.DB, ctx context.Context, now time.Time) *gorm.DB {
	query = query.Model(&model.DelayedOutboundReply{}).
		Where("status = ? AND send_at <= ? AND send_at <= clock_timestamp()", model.DelayedStatusPending, now).
		Where(delayedOutboundReplayPredicate(""))
	if !tenant.IsSystemScope(ctx) {
		query = query.Where("tenant_id = ?", tenant.WriteTenantID(ctx))
	}
	return query
}

func (r *DelayedOutboundRepository) PluckDueIDs(ctx context.Context, now time.Time, limit int) ([]uint, error) {
	if r == nil || r.db == nil || ctx == nil || !tenant.IsSystemScope(ctx) && tenant.WriteTenantID(ctx) == 0 {
		return nil, errDelayedOutboundUnavailable
	}
	var ids []uint
	err := dueDelayedReplies(r.db.WithContext(ctx), ctx, now).
		Order("send_at ASC").Limit(clampBatchLimit(limit)).
		Pluck("id", &ids).Error
	return ids, err
}

func (r *DelayedOutboundRepository) ClaimDueByIDs(ctx context.Context, ids []uint, now time.Time) ([]model.DelayedOutboundReply, error) {
	if r == nil || r.db == nil || ctx == nil || !tenant.IsSystemScope(ctx) && tenant.WriteTenantID(ctx) == 0 {
		return nil, errDelayedOutboundUnavailable
	}
	var claimed []model.DelayedOutboundReply
	for _, id := range ids {
		var rec model.DelayedOutboundReply
		eligible := dueDelayedReplies(r.db.WithContext(ctx), ctx, now).Where("id = ?", id)
		res := issueDelayedOutboundLease(eligible, &rec)
		if res.Error != nil {
			return claimed, res.Error
		}
		if res.RowsAffected == 0 {
			continue
		}
		claimed = append(claimed, rec)
	}
	return claimed, nil
}

func (r *DelayedOutboundRepository) replayUpdate(ctx context.Context, id uint, token string) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || id == 0 || token == "" {
		return nil, errors.New("delayed outbound: 当前执行身份未确认")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return nil, errors.New("delayed outbound: 当前租户未确认")
	}
	return r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ?", tenantID, id, model.DelayedStatusSending, token).
		Where(activeDelayedLeasePredicate), nil
}

func (r *DelayedOutboundRepository) MarkSent(ctx context.Context, id uint, token string, sentAt time.Time) error {
	q, err := r.replayUpdate(ctx, id, token)
	if err != nil {
		return err
	}
	return _db.EnsureAffected(q.Where("kind = ?", model.DelayedKindSendRetry).Updates(map[string]any{"status": model.DelayedStatusSent, "sent_at": &sentAt, "lease_until": nil}))
}

func (r *DelayedOutboundRepository) HasPendingByConversation(ctx context.Context, conversationID string) (bool, error) {
	if r.db == nil || conversationID == "" {
		return false, nil
	}
	var n int64
	err := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("conversation_id = ? AND status = ?", conversationID, model.DelayedStatusPending).
		Count(&n).Error
	return n > 0, err
}

func (r *DelayedOutboundRepository) ScheduleRetry(ctx context.Context, id uint, token string, nextAt time.Time, lastError string) error {
	q, err := r.replayUpdate(ctx, id, token)
	if err != nil {
		return err
	}
	return _db.EnsureAffected(q.Where("kind = ?", model.DelayedKindSendRetry).Updates(map[string]any{
		"status":      model.DelayedStatusPending,
		"send_at":     nextAt,
		"attempts":    gorm.Expr("attempts + 1"),
		"last_error":  truncateForColumn(lastError, 1024),
		"claim_token": "",
		"claimed_at":  nil,
		"lease_until": nil,
		"sent_at":     nil,
	}))
}

func (r *DelayedOutboundRepository) FinishReplay(ctx context.Context, id uint, token, status string, at time.Time, lastError string) error {
	switch status {
	case model.DelayedStatusSent, model.DelayedStatusSuperseded, model.DelayedStatusFailed, model.DelayedStatusUnknown:
	default:
		return errors.New("delayed outbound: 非法执行收口状态")
	}
	q, err := r.replayUpdate(ctx, id, token)
	if err != nil {
		return err
	}
	if status == model.DelayedStatusSuperseded {
		var current model.DelayedOutboundReply
		if err := q.First(&current).Error; err != nil {
			return err
		}
		replaced, err := r.SupersedeIfDelivered(ctx, &current)
		if err != nil {
			return err
		}
		if !replaced {
			return errors.New("delayed outbound: 未找到同范围的替代送达证据")
		}
		return nil
	}
	updates := map[string]any{"status": status, "sent_at": nil, "lease_until": nil}
	if status == model.DelayedStatusSent {
		q = q.Where("kind = ?", model.DelayedKindSendRetry)
		updates["sent_at"] = &at
	}
	if lastError != "" {
		updates["last_error"] = truncateForColumn(lastError, 1024)
	}
	return _db.EnsureAffected(q.Updates(updates))
}

func (r *DelayedOutboundRepository) ListExpiredLeaseSending(ctx context.Context, now time.Time, limit int) ([]model.DelayedOutboundReply, error) {
	if r.db == nil {
		return nil, nil
	}
	var rows []model.DelayedOutboundReply
	err := r.db.WithContext(ctx).
		Where("status = ? AND lease_until IS NOT NULL AND lease_until < ?", "sending", now).
		Order("send_at ASC").Limit(clampBatchLimit(limit)).
		Find(&rows).Error
	return rows, err
}

func (r *DelayedOutboundRepository) ListLegacyStuckSending(ctx context.Context, sendAtBefore time.Time, limit int) ([]model.DelayedOutboundReply, error) {
	if r.db == nil {
		return nil, nil
	}
	var rows []model.DelayedOutboundReply
	err := r.db.WithContext(ctx).
		Where("status = ? AND (lease_until IS NULL) AND send_at < ?", "sending", sendAtBefore).
		Order("send_at ASC").Limit(clampBatchLimit(limit)).
		Find(&rows).Error
	return rows, err
}

func (r *DelayedOutboundRepository) MarkSendingUnknown(ctx context.Context, id uint, token, reason string) error {
	if r == nil || r.db == nil {
		return errDelayedOutboundUnavailable
	}
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return errors.New("delayed outbound: tenant scope unavailable")
	}
	tenantID := tenant.WriteTenantID(ctx)
	if tenantID == 0 {
		return errors.New("delayed outbound: tenant unavailable")
	}
	q := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, model.DelayedStatusSending)
	if token != "" {
		q = q.Where("claim_token = ?", token)
	} else {
		q = q.Where("lease_until IS NULL")
	}
	updates := map[string]any{
		"status":      model.DelayedStatusUnknown,
		"sent_at":     nil,
		"lease_until": nil,
		"last_error":  truncateForColumn("发送结果未知待核对: "+reason, 1024),
	}
	return _db.EnsureAffected(q.Updates(updates))
}

func (r *DelayedOutboundRepository) ResolveUnknown(ctx context.Context, id uint, target string, sendAt time.Time, note string) error {
	if r == nil || r.db == nil {
		return errDelayedOutboundUnavailable
	}
	if id == 0 {
		return errors.New("delayed outbound: 空 ID 不是核对对象")
	}
	if ctx == nil || tenant.IsSystemScope(ctx) || tenant.WriteTenantID(ctx) == 0 {
		return errors.New("delayed outbound: tenant scope unavailable")
	}
	tenantID := tenant.WriteTenantID(ctx)
	affected, err := resolveDelayedUnknown(r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Where("tenant_id = ?", tenantID), id, target, sendAt, note)
	if err == nil && affected == 0 {
		return gorm.ErrRecordNotFound
	}
	return err
}

func resolveDelayedUnknown(query *gorm.DB, id uint, target string, resolvedAt time.Time, note string) (int64, error) {
	updates := map[string]any{"lease_until": nil, "status": target}
	switch target {
	case model.DelayedStatusPending:
		updates["send_at"] = resolvedAt
		updates["claim_token"] = ""
		updates["claimed_at"] = nil
		updates["sent_at"] = nil
	case model.DelayedStatusSent:
		updates["sent_at"] = &resolvedAt
	case model.DelayedStatusSuperseded:
		updates["sent_at"] = nil
	default:
		return 0, fmt.Errorf("delayed outbound: 不支持的 unknown 核对出口 %q（允许 pending/sent/superseded）", target)
	}
	if note != "" {
		updates["last_error"] = truncateForColumn("人工核对: "+note, 1024)
	}
	result := query.Model(&model.DelayedOutboundReply{}).
		Where("id = ? AND status = ?", id, model.DelayedStatusUnknown).Updates(updates)
	return result.RowsAffected, result.Error
}

func truncateForColumn(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s)
	if len(r) > max {
		r = r[:max]
	}
	return string(r)
}

func (r *DelayedOutboundRepository) CreateMessageHubIdempotent(ctx context.Context, msg *model.MessageHub) (persisted *model.MessageHub, firstErr error) {
	if r.db == nil {
		return msg, nil
	}
	if err := prepareMessageHubTenant(ctx, msg); err != nil {
		return nil, err
	}
	conflict := clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}, {Name: "account_id"}, {Name: "msg_id"}, {Name: "conversation_id"}, {Name: "direction"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"status":      "pending",
			"deleted_at":  nil,
			"claimed_at":  nil,
			"push_error":  "",
			"content":     clause.Column{Table: "excluded", Name: "content"},
			"msg_type":    clause.Column{Table: "excluded", Name: "msg_type"},
			"media_url":   clause.Column{Table: "excluded", Name: "media_url"},
			"sent_at":     clause.Column{Table: "excluded", Name: "sent_at"},
			"trace_id":    clause.Column{Table: "excluded", Name: "trace_id"},
			"is_ai_reply": clause.Column{Table: "excluded", Name: "is_ai_reply"},
			"ai_agent":    clause.Column{Table: "excluded", Name: "ai_agent"},
			"extra":       clause.Column{Table: "excluded", Name: "extra"},
			"receiver_id": clause.Column{Table: "excluded", Name: "receiver_id"},
			"sender_id":   clause.Column{Table: "excluded", Name: "sender_id"},
		}),
		Where: clause.Where{Exprs: []clause.Expression{gorm.Expr(
			"excluded.status = 'pending' AND excluded.direction = 'outbound' AND " +
				outboundDeliveryPredicate("excluded") + " AND " +
				outboundDeliveryPredicate("message_hub") + " AND " +
				"(message_hub.status = 'failed' OR (message_hub.status = 'pending' AND message_hub.deleted_at IS NOT NULL)) AND " +
				"message_hub.push_attempts = 0 AND message_hub.claimed_at IS NULL AND " +
				outboundRecoverableErrorPredicate("message_hub"),
		)}},
	}
	if err := r.db.WithContext(ctx).Clauses(conflict).Create(msg).Error; err != nil {
		return nil, err
	}
	return msg, nil
}

func (r *DelayedOutboundRepository) FindDeliveredReply(ctx context.Context, tenantID uint, platform, accountID, msgID, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var row model.MessageHub
	err := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("tenant_id = ? AND account_id = ? AND msg_id = ? AND conversation_id = ? AND direction = ? AND status IN ?", tenantID, accountID, msgID, conversationID, "outbound", []string{"delivered", "sent"}).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *DelayedOutboundRepository) FindDuplicateBridgeOutbound(ctx context.Context, tenantID uint, platform, accountID, conversationID, content string, excludeID uint) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var row model.MessageHub
	err := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND content = ? AND direction = ? AND (status IN ? OR (status = ? AND created_at > ?)) AND id <> ?", tenantID, accountID, conversationID, content, "outbound",
		[]string{"pending", "delivered", "sent"}, "send_failed",
		time.Now().Add(-DuplicateBridgeOutboundFailureWindow), excludeID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *DelayedOutboundRepository) CreateMessageHubAudit(ctx context.Context, msg *model.MessageHub) (*model.MessageHub, error) {
	if err := prepareMessageHubTenant(ctx, msg); err != nil {
		return nil, err
	}
	msg.Status, msg.Direction = "failed", "outbound"
	extra := make(model.JSONMap, len(msg.Extra)+1)
	for key, value := range msg.Extra {
		extra[key] = value
	}
	extra["delivery_kind"] = "audit"
	msg.Extra = extra
	if r.db == nil {
		return msg, nil
	}
	conflict := clause.OnConflict{
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "group_code"}, {Name: "account_id"}, {Name: "msg_id"}, {Name: "conversation_id"}, {Name: "direction"}},
		DoNothing: true,
	}
	if err := r.db.WithContext(ctx).Clauses(conflict).Create(msg).Error; err != nil {
		return nil, err
	}
	return msg, nil
}

func prepareMessageHubTenant(ctx context.Context, msg *model.MessageHub) error {
	if msg == nil {
		return fmt.Errorf("message_hub 落库缺消息")
	}
	if msg.TenantID != 0 {
		return nil
	}
	if tid, ok := tenant.FromContext(ctx); ok && tid != 0 {
		msg.TenantID = tid
		return nil
	}
	return fmt.Errorf("message_hub 落库缺租户上下文（fail-closed）：platform=%s msg_id=%s conv=%s",
		msg.GroupCode, msg.MsgID, msg.ConversationID)
}

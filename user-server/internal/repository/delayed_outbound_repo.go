// delayed_outbound_repo.go AI 回复延迟出站与 bridge 出站持久化仓储（五层 L5）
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

// clampBatchLimit 夹取批量上限：GORM 的 Limit(0) 等于**不加 limit**，
// 一次误传 0 就会把整张待投队列读进内存（本表按设计只该有几打到几百行，
// 但 0 的含义是「无限」，不是「零条」）。
func clampBatchLimit(limit int) int {
	if limit < 1 {
		return 1
	}
	if limit > 200 {
		return 200
	}
	return limit
}

// DelayedOutboundLease 单次投递租约时长（D03）。正常投递秒级收敛，5 分钟足够
// 覆盖外部渠道超时；租约过期即视为持有者已失联，回收进程可以接管该行。
const DelayedOutboundLease = 5 * time.Minute

// DuplicateBridgeOutboundFailureWindow 让刚失败的同内容出站也参与去重。
// 只按 pending/delivered/sent 去重时，send_failed 行不在白名单里，同一会话的
// 失败回复会在重试窗口内被反复重新生成并落库（线上曾出现同一秒 6 条同内容行）。
// 限定时间窗是为了避免永久封死：内容相同的再次真实需求在窗口过后仍可发送。
const DuplicateBridgeOutboundFailureWindow = 10 * time.Minute

// DelayedOutboundRepository reach_delayed_outbound 队列收口
type DelayedOutboundRepository struct {
	db *gorm.DB
}

// NewDelayedOutboundRepository 构造
func NewDelayedOutboundRepository(db *gorm.DB) *DelayedOutboundRepository {
	return &DelayedOutboundRepository{db: db}
}

// NewDelayedOutboundRepositoryDefault 默认构造（全局句柄；与传 GetDB() 同语义）。
//
// AV-04c 批次6：service/inbox_ingress.go 装配（SetPendingOutboundProbe 的默认探针）
// 原先自己取全局句柄再传进来（service 直取 DB 句柄的宽口径），收口为包级构造——
// 调用方以 repository.DBReady() 探针保持「无库即留 nil」的原装配语义。
func NewDelayedOutboundRepositoryDefault() *DelayedOutboundRepository {
	return NewDelayedOutboundRepository(GetDB())
}

// NewDelayedOutboundRepositoryWithDB 使用指定连接，供生命周期与真实库 parity 测试复用。
func NewDelayedOutboundRepositoryWithDB(db *gorm.DB) *DelayedOutboundRepository {
	return NewDelayedOutboundRepository(db)
}

func delayedReplyScope(query *gorm.DB, task *model.DelayedOutboundReply) *gorm.DB {
	namespace, _ := task.HubExtra["account_namespace"].(string)
	return query.Model(&model.MessageHub{}).
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ?", task.TenantID, task.Platform, task.AccountID, task.ConversationID).
		Where("direction = 'outbound' AND recalled_at IS NULL AND is_group = ? AND (NOT is_group OR group_id = ?)", task.IsGroup, task.GroupID).
		Where("COALESCE(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'account_namespace', '') = ?", namespace).
		Where(outboundDeliveryPredicate(""))
}

func heldQuietReply(query *gorm.DB, task *model.DelayedOutboundReply) *gorm.DB {
	extra := "COALESCE(NULLIF(extra, ''), '{}')::jsonb"
	return delayedReplyScope(query, task).
		Where("msg_id = ? AND receiver_id = ? AND content = ?", task.Platform+"-out-"+task.CorrelationID, task.SenderID, task.Content).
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
	if namespace != "channel" && namespace != "platform" || task.CreatedAt.IsZero() || strings.TrimSpace(task.CorrelationID) == "" || strings.TrimSpace(task.Platform) == "" ||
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
		Where("btrim(msg_id) <> '' AND msg_id <> ?", task.Platform+"-out-"+task.CorrelationID).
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
		Where("platform = ? AND account_id = ? AND conversation_id = ? AND sender_id = ?", snapshot.Platform, snapshot.AccountID, snapshot.ConversationID, snapshot.SenderID).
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
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ?", held.TenantID, held.Platform, held.AccountID, held.ConversationID).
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
	if tenantID == 0 || tenantID != row.TenantID || correlationID == "" || row.Platform == "" || row.AccountID == "" || row.ConversationID == "" {
		return errors.New("quiet outbound hold identity unavailable")
	}
	return r.db.WithContext(tenant.OnlyTenant(ctx, tenantID)).Transaction(func(tx *gorm.DB) error {
		var current model.MessageHub
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND direction = ?",
				tenantID, row.ID, row.Platform, row.AccountID, row.ConversationID, "outbound").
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
			Where("id = ? AND msg_id = ? AND status = 'pending'", canonicalID, current.Platform+"-out-"+current.CorrelationID).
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
	if tenantID == 0 || snapshot.TenantID != tenantID || snapshot.ID == 0 || snapshot.ClaimToken == "" || snapshot.Platform == "" || snapshot.AccountID == "" || snapshot.ConversationID == "" || snapshot.CorrelationID == "" || snapshot.CreatedAt.IsZero() {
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

// NewReplayRepositories 保持回扫资格查询与任务仓储使用相同句柄，不向Service暴露数据库。
func NewReplayRepositories(r *DelayedOutboundRepository) (*CustomerSessionRepository, *MessageHubRepository) {
	if r == nil {
		return nil, nil
	}
	return NewCustomerSessionRepositoryWithDB(r.db), NewMessageHubRepositoryWithDB(r.db)
}

// ClaimForReplay 只认领指定租户与账号的到期任务，返回含随机租约的权威载荷。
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
		if err := tx.Where("tenant_id = ? AND id = ? AND platform = ? AND account_id = ?", tenantID, id, platform, accountID).
			Where("kind = ?", model.DelayedKindSendRetry).
			Where("status = ? AND send_at <= clock_timestamp()", model.DelayedStatusPending).
			Where(delayedOutboundReplayPredicate("")).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).First(&current).Error; err != nil {
			return err
		}
		if current.ConversationID == "" || current.SenderID == "" || current.CorrelationID == "" {
			return errors.New("delayed replay claim identity unavailable")
		}
		now := time.Now().Truncate(time.Microsecond)
		until := now.Add(DelayedOutboundLease)
		current.ClaimToken, current.ClaimedAt, current.LeaseUntil = uuid.NewString(), &now, &until
		current.Status = model.DelayedStatusSending
		return _db.EnsureAffected(tx.Model(&model.DelayedOutboundReply{}).
			Where("tenant_id = ? AND id = ? AND status = ?", tenantID, id, model.DelayedStatusPending).
			Where(delayedOutboundReplayPredicate("")).
			Updates(map[string]any{"status": current.Status, "claim_token": current.ClaimToken,
				"claimed_at": now, "lease_until": until}))
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// 未到期或已被其它执行者认领属于正常空结果，不掩盖其它数据库错误。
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
		Where("platform = ? AND account_id = ? AND conversation_id = ? AND status = ? AND kind = ?",
			platform, accountID, conversationID, model.DelayedStatusPending, model.DelayedKindSendRetry).
		Where(delayedOutboundReplayPredicate("")).
		Updates(map[string]any{"send_at": now})
	return res.RowsAffected, res.Error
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
	return r.db.WithContext(ctx).Create(rec).Error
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
		Where("platform = ? AND account_id = ? AND conversation_id = ? AND sender_id = ?", task.Platform, task.AccountID, task.ConversationID, task.SenderID).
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
			if err := tx.Create(task).Error; err != nil {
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

// ConfirmReplayLease 在投递前确认当前租约和身份，返回数据库中的权威载荷。
// 不持锁跨网络调用；后续回写仍须使用原有令牌栅栏。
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
	if snapshot.ID == 0 || snapshot.ClaimToken == "" || snapshot.Platform == "" || snapshot.AccountID == "" || snapshot.ConversationID == "" || snapshot.SenderID == "" {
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
	// 查询等待也会消耗租约：SQL中的起始时间不能代替返回时的有效期。
	if current.LeaseUntil == nil || !current.LeaseUntil.After(time.Now()) {
		return nil, errors.New("delayed outbound: 查询返回时租约已失效")
	}
	return &current, nil
}

// PickDueForUpdate 事务：FOR UPDATE SKIP LOCKED 抢占到期的 pending 记录并置 sending，
// 逐行签发 claim_token + lease_until（D03）。token 是后续回写的栅栏：
// 租约过期行被回收/重认领后，旧持有者带旧 token 的回写必须 0 行拒绝。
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
		if len(picked) == 0 {
			return nil
		}
		for i := range picked {
			token := uuid.NewString()
			claimedAt := time.Now().Truncate(time.Microsecond)
			leaseUntil := claimedAt.Add(DelayedOutboundLease)
			if err := _db.EnsureAffected(dueDelayedReplies(tx, ctx, now).Where("tenant_id = ? AND id = ?", picked[i].TenantID, picked[i].ID).
				Updates(map[string]any{
					"status":      "sending",
					"claim_token": token,
					"claimed_at":  claimedAt,
					"lease_until": leaseUntil,
				})); err != nil {
				return err
			}
			picked[i].Status = "sending"
			picked[i].ClaimToken = token
			picked[i].ClaimedAt = &claimedAt
			picked[i].LeaseUntil = &leaseUntil
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return picked, nil
}

// ExpireStale 把 send_at 早于 cutoff 且仍 pending 的记录判为 expired，返回影响行数。
// 边界取严格小于：恰好等于 cutoff 的行本轮不动（时间单调前进，下一轮必然覆盖）。
func (r *DelayedOutboundRepository) ExpireStale(ctx context.Context, cutoff time.Time) (int64, error) {
	if r.db == nil {
		return 0, nil
	}
	res := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("status = ? AND send_at < ?", "pending", cutoff).
		Update("status", "expired")
	return res.RowsAffected, res.Error
}

// CountStuckSending 只读观测：统计"到期已远超 send_at 却仍卡在 sending"的行数。
// 行进入 sending 时不另记时间戳，故以 send_at 年龄为代理信号——正常一轮投递在秒级
// 收敛，阈值外仍为 sending 即意味着进程在投递中途崩溃。本方法不改任何状态，
// 回收/重投语义待产品拍板后再引入。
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
		token := uuid.NewString()
		claimedAt := time.Now().Truncate(time.Microsecond)
		leaseUntil := claimedAt.Add(DelayedOutboundLease)
		var rec model.DelayedOutboundReply
		res := dueDelayedReplies(r.db.WithContext(ctx), ctx, now).Model(&rec).Clauses(clause.Returning{}).
			Where("id = ?", id).
			Updates(map[string]any{
				"status":      model.DelayedStatusSending,
				"claim_token": token,
				"claimed_at":  claimedAt,
				"lease_until": leaseUntil,
			})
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

// replayUpdate 只允许仍持有效租约的当前执行者改写自己的租户行。
// 使用数据库当前时钟，避免等待行锁后仍沿用进入方法时的过期许可。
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

// MarkSent 重放成功：status → sent，仅代表已向下游交接。
//
// 0 行 ⇒ ErrRecordNotFound：可能是这行在投递途中被删，也可能（D03）是本 worker
// 租约已过期、行已被重认领给新 token —— 两种情况都不得把「状态没回写」记成
// 「已送达」。
func (r *DelayedOutboundRepository) MarkSent(ctx context.Context, id uint, token string, sentAt time.Time) error {
	q, err := r.replayUpdate(ctx, id, token)
	if err != nil {
		return err
	}
	return _db.EnsureAffected(q.Where("kind = ?", model.DelayedKindSendRetry).Updates(map[string]any{"status": model.DelayedStatusSent, "sent_at": &sentAt, "lease_until": nil}))
}

// HasPendingByConversation 该会话是否还有「尚未投递且仍会被投递」的延迟出站。
//
// 只认 pending：sending 是本轮已抢占的瞬时态，进程崩溃时会永久悬挂在该状态，
// 若把它算作待发，recheck 就会被一条没人投的行长期压制，客户反而永远收不到回复。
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

// ScheduleRetry 重投失败后原地改排：回到 pending、send_at 推到 nextAt、attempts+1、记 last_error、
// 清租约。不新建行：一条待投回复在队列里始终只有一行，避免同一份内容因多次失败被重放多次。
// 必须持当前有效 token；终态、过期执行者和未认领行均不可改排。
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

// FinishReplay 重放收口到终态（sent / superseded / failed / unknown），失败原因留在 last_error。
// 当前执行者仅可从有效 sending 租约收口；只有 sent 填写发送时间。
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

// ListExpiredLeaseSending 列出租约已过期的 sending 行（D03 回收对象）。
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

// ListLegacyStuckSending 列出无租约字段的历史 sending 悬挂行（D03 之前的旧数据：
// 没有 claim_token/lease_until，只能按 send_at 年龄判定）。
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

// MarkSendingUnknown 把 sending 行（带或不带 token）判为 unknown 待人工核对。
// 外部渠道不提供可靠的按条查询时，「可能已发」的行禁止自动重发，只能转 unknown。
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

// ResolveUnknown 人工核对 unknown 行后的收敛出口（D03：不永久无主悬挂）。
//   - target=pending：核对确认没发出去，重新入队（sendAt=now 立即投）；
//   - target=sent：核对确认已送达（补记 sentAt）；
//   - target=superseded：核对确认不需要再发（如人工已另行回复）。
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

// truncateForColumn 按 rune 上限截断入库文本（varchar 超长会整条 UPDATE 失败，
// 宁可截断也不能让失败原因把重试改排一起带崩）。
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

// CreateMessageHubIdempotent 幂等写 message_hub（platform+msg_id+conversation_id 冲突忽略），
// 返回实际持久化的行与首次错误（供调用方重试判定）。
//
// 租户 fail-closed（2026-11-14 生产事故修复）：msg.TenantID==0 时先从 ctx 补租户；
// ctx 也没有则**拒绝落库**而非放行——隔离 callback 对无租户 ctx 不填列，gorm
// default:1 会把行写进 tenant 1，成为"认领查不到、管理台看不见、AI 侧却记已回复"
// 的三重静默孤儿（2026-11-14 douyin 4610 行实证；10-22/11-04 另有 3 条同型孤儿）。
func (r *DelayedOutboundRepository) CreateMessageHubIdempotent(ctx context.Context, msg *model.MessageHub) (persisted *model.MessageHub, firstErr error) {
	if r.db == nil {
		return msg, nil
	}
	if err := prepareMessageHubTenant(ctx, msg); err != nil {
		return nil, err
	}
	// 未尝试/未认领的真实失败仍可恢复，避免唯一键静默吞回复；审计、已尝试失败、
	// 已交付/未知/对账终态不得因同文案或软删自动复活。恢复不是新预算。
	conflict := clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "platform"}, {Name: "account_id"}, {Name: "msg_id"}, {Name: "conversation_id"}, {Name: "direction"}},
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
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND msg_id = ? AND conversation_id = ? AND direction = ? AND status IN ?",
			tenantID, platform, accountID, msgID, conversationID, "outbound", []string{"delivered", "sent"}).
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
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND content = ? AND direction = ? AND (status IN ? OR (status = ? AND created_at > ?)) AND id <> ?",
			tenantID, platform, accountID, conversationID, content, "outbound",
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

// CreateMessageHubAudit 持久化不可投递的失败审计；同键重入只保留原记录，不改状态或预算。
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
		Columns:   []clause.Column{{Name: "tenant_id"}, {Name: "platform"}, {Name: "account_id"}, {Name: "msg_id"}, {Name: "conversation_id"}, {Name: "direction"}},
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
		msg.Platform, msg.MsgID, msg.ConversationID)
}

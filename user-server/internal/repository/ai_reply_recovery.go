package repository

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
)

const (
	aiReplyRecoveryClaimLease = 2 * time.Minute
	aiReplyRecoveryMaxBatch   = 100
)

var ErrAIReplyRecoveryStoreUnavailable = errors.New("ai reply recovery repository not initialized")

type AIReplyRecoveryRepository struct {
	database *gorm.DB
}

func NewAIReplyRecoveryRepository(database *gorm.DB) *AIReplyRecoveryRepository {
	if database == nil {
		database = _db.GetDB()
	}
	return &AIReplyRecoveryRepository{database: database}
}

func (r *AIReplyRecoveryRepository) ready() error {
	if r == nil || r.database == nil {
		return ErrAIReplyRecoveryStoreUnavailable
	}
	return nil
}

func aiReplyRecoveryTenantID(ctx context.Context) (uint, error) {
	id, ok := tenant.FromContext(ctx)
	if ok && id != 0 {
		return id, nil
	}
	if tenant.IsMultiTenant() {
		return 0, errors.New("ai reply recovery requires tenant context")
	}
	return tenant.DefaultTenantID, nil
}

func (r *AIReplyRecoveryRepository) Enqueue(ctx context.Context, task *model.AIReplyRecovery) error {
	if err := r.ready(); err != nil {
		return err
	}
	if task == nil || task.ConversationID == "" {
		return errors.New("ai reply recovery requires conversation id")
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return err
	}
	nextAttemptAt := task.NextAttemptAt
	if nextAttemptAt.IsZero() {
		nextAttemptAt = time.Now()
	}
	maxAttempts := task.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = model.AIReplyRecoveryDefaultMaxAttempts
	}

	wakeAfterConflict := false
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&model.AIReplyRecovery{}).
			Scopes(messageHubGroupScope(task.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ?", tenantID, task.AccountID, task.ConversationID).
			Where("status IN ?", []string{model.AIReplyRecoveryPending, model.AIReplyRecoveryRetry, model.AIReplyRecoveryRunning}).
			Updates(map[string]any{
				"next_attempt_at": gorm.Expr("LEAST(next_attempt_at, ?)", nextAttemptAt),
				"origin_key":      task.OriginKey,
				"reason":          task.Reason,
				"revision":        gorm.Expr("revision + 1"),
				"attempts": gorm.Expr(
					"CASE WHEN status = ? AND attempts >= max_attempts THEN 0 ELSE attempts END",
					model.AIReplyRecoveryRetry),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			return nil
		}
		if reviewed, err := r.wakeReviewedReplyRecovery(ctx, tx, tenantID, task, nextAttemptAt, maxAttempts); reviewed || err != nil {
			return err
		}
		row := &model.AIReplyRecovery{
			TenantID:       tenantID,
			Platform:       task.Platform,
			AccountID:      task.AccountID,
			ConversationID: task.ConversationID,
			OriginKey:      task.OriginKey,
			Reason:         task.Reason,
			Status:         model.AIReplyRecoveryPending,
			MaxAttempts:    maxAttempts,
			NextAttemptAt:  nextAttemptAt,
		}
		inserted := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "tenant_id"}, {Name: "platform"}, {Name: "account_id"}, {Name: "conversation_id"},
			},
			DoUpdates: clause.Assignments(map[string]any{
				"origin_key": task.OriginKey,
				"reason":     task.Reason,
				"revision":   gorm.Expr("ai_reply_recovery.revision + 1"),
				"status": gorm.Expr(
					"CASE WHEN ai_reply_recovery.status IN (?, ?) THEN ? ELSE ai_reply_recovery.status END",
					model.AIReplyRecoveryDelivered, model.AIReplyRecoveryExhausted, model.AIReplyRecoveryPending),
				"attempts": gorm.Expr(
					"CASE WHEN ai_reply_recovery.status IN (?, ?) THEN 0 ELSE ai_reply_recovery.attempts END",
					model.AIReplyRecoveryDelivered, model.AIReplyRecoveryExhausted),
				"max_attempts": gorm.Expr(
					"CASE WHEN ai_reply_recovery.status IN (?, ?) THEN ? ELSE ai_reply_recovery.max_attempts END",
					model.AIReplyRecoveryDelivered, model.AIReplyRecoveryExhausted, maxAttempts),
				"next_attempt_at": gorm.Expr(
					"CASE WHEN ai_reply_recovery.status IN (?, ?) THEN ? ELSE LEAST(ai_reply_recovery.next_attempt_at, ?) END",
					model.AIReplyRecoveryDelivered, model.AIReplyRecoveryExhausted, nextAttemptAt, nextAttemptAt),
				"last_error":   "",
				"claim_token":  "",
				"lease_until":  nil,
				"delivered_at": nil,
			}),
			Where: clause.Where{Exprs: []clause.Expression{clause.Neq{Column: clause.Column{Table: "ai_reply_recovery", Name: "status"}, Value: model.AIReplyRecoveryReview}}},
		}).Create(row)
		if inserted.Error != nil {
			return inserted.Error
		}
		if inserted.RowsAffected == 0 {
			wakeAfterConflict = true
		}
		return nil
	})
	if err != nil || !wakeAfterConflict {
		return err
	}
	return r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		_, err := r.wakeReviewedReplyRecovery(ctx, tx, tenantID, task, nextAttemptAt, maxAttempts)
		return err
	})
}

func (r *AIReplyRecoveryRepository) ReclaimExpired(ctx context.Context, now time.Time) (reclaimed int64, exhausted int64, err error) {
	if err := r.ready(); err != nil {
		return 0, 0, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, 0, err
	}
	expired := r.database.WithContext(ctx).Model(&model.AIReplyRecovery{}).
		Where("tenant_id = ? AND status = ? AND lease_until IS NOT NULL AND lease_until < ?",
			tenantID, model.AIReplyRecoveryRunning, now)
	resExhausted := expired.Where("attempts >= max_attempts").
		Updates(map[string]any{
			"status":      model.AIReplyRecoveryExhausted,
			"claim_token": "",
			"lease_until": nil,
		})
	if resExhausted.Error != nil {
		return 0, 0, resExhausted.Error
	}
	resRetry := r.database.WithContext(ctx).Model(&model.AIReplyRecovery{}).
		Where("tenant_id = ? AND status = ? AND lease_until IS NOT NULL AND lease_until < ? AND attempts < max_attempts",
			tenantID, model.AIReplyRecoveryRunning, now).
		Updates(map[string]any{
			"status":          model.AIReplyRecoveryRetry,
			"claim_token":     "",
			"lease_until":     nil,
			"next_attempt_at": now,
		})
	return resRetry.RowsAffected, resExhausted.RowsAffected, resRetry.Error
}

func (r *AIReplyRecoveryRepository) ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.AIReplyRecovery, error) {
	if err := r.ready(); err != nil {
		return nil, err
	}
	if lease <= 0 || lease > aiReplyRecoveryClaimLease {
		return nil, errors.New("ai reply recovery lease out of range")
	}
	if limit <= 0 || limit > aiReplyRecoveryMaxBatch {
		limit = aiReplyRecoveryMaxBatch
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return nil, err
	}
	rows := []model.AIReplyRecovery{}
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND status IN ? AND next_attempt_at <= ? AND attempts < max_attempts",
			tenantID, []string{model.AIReplyRecoveryPending, model.AIReplyRecoveryRetry}, now).
			Order("next_attempt_at ASC, id ASC").Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Find(&rows).Error; err != nil {
			return err
		}
		for i := range rows {
			token := uuid.NewString()
			leaseUntil := now.Add(lease)
			res := tx.Model(&model.AIReplyRecovery{}).
				Where("tenant_id = ? AND id = ? AND status IN ?", tenantID, rows[i].ID,
					[]string{model.AIReplyRecoveryPending, model.AIReplyRecoveryRetry}).
				Updates(map[string]any{
					"status":      model.AIReplyRecoveryRunning,
					"claim_token": token,
					"lease_until": leaseUntil,
					"attempts":    gorm.Expr("attempts + 1"),
				})
			if err := _db.EnsureAffected(res); err != nil {
				return err
			}
			rows[i].Status = model.AIReplyRecoveryRunning
			rows[i].ClaimToken = token
			rows[i].LeaseUntil = &leaseUntil
			rows[i].Attempts++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *AIReplyRecoveryRepository) MarkOriginDelivered(ctx context.Context, platform, accountID, conversationID, originKey string, now time.Time) (int64, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(accountID) == "" ||
		strings.TrimSpace(conversationID) == "" || strings.TrimSpace(originKey) == "" {
		return 0, nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	result := r.database.WithContext(ctx).Model(&model.AIReplyRecovery{}).
		Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND origin_key = ?", tenantID, accountID, conversationID, originKey).
		Where("status IN ?", []string{model.AIReplyRecoveryPending, model.AIReplyRecoveryRetry,
			model.AIReplyRecoveryRunning, model.AIReplyRecoveryExhausted}).
		Updates(map[string]any{
			"status":       model.AIReplyRecoveryDelivered,
			"delivered_at": now,
			"claim_token":  "",
			"lease_until":  nil,
			"last_error":   "",
		})
	return result.RowsAffected, result.Error
}

func (r *AIReplyRecoveryRepository) HasTerminalInboundDisposition(ctx context.Context, platform, conversationID, groupID, senderID, messageID string) (bool, error) {
	if err := r.ready(); err != nil {
		return false, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(messageID) == "" {
		return false, nil
	}
	candidates := make([]string, 0, 3)
	for _, value := range []string{conversationID, groupID, senderID} {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		duplicate := false
		for _, existing := range candidates {
			if existing == trimmed {
				duplicate = true
				break
			}
		}
		if !duplicate {
			candidates = append(candidates, trimmed)
		}
	}
	query := r.database.WithContext(ctx).Model(&model.ConversationMessageDisposition{}).
		Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND message_id = ?", tenantID, messageID).
		Where("status IN ?", []string{model.ConversationDispositionSkipped, model.ConversationDispositionReplied, model.ConversationDispositionMerged})
	if len(candidates) > 0 {
		query = query.Where("conversation_id IN ?", candidates)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *AIReplyRecoveryRepository) MarkDelivered(ctx context.Context, row *model.AIReplyRecovery, now time.Time) error {
	if row == nil || row.ID == 0 || row.ClaimToken == "" {
		return errors.New("ai reply recovery delivery requires a claimed row")
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return err
	}
	res := r.database.WithContext(ctx).Model(&model.AIReplyRecovery{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND revision = ?",
			tenantID, row.ID, model.AIReplyRecoveryRunning, row.ClaimToken, row.Revision).
		Updates(map[string]any{
			"status":       model.AIReplyRecoveryDelivered,
			"delivered_at": now,
			"claim_token":  "",
			"lease_until":  nil,
		})
	return _db.EnsureAffected(res)
}

func (r *AIReplyRecoveryRepository) ScheduleRetry(ctx context.Context, row *model.AIReplyRecovery, nextAttemptAt time.Time, lastError string) error {
	if row == nil || row.ID == 0 || row.ClaimToken == "" {
		return errors.New("ai reply recovery retry requires a claimed row")
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return err
	}
	res := r.database.WithContext(ctx).Model(&model.AIReplyRecovery{}).
		Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND revision = ?",
			tenantID, row.ID, model.AIReplyRecoveryRunning, row.ClaimToken, row.Revision).
		Updates(map[string]any{
			"status":          gorm.Expr("CASE WHEN attempts >= max_attempts THEN ? ELSE ? END", model.AIReplyRecoveryExhausted, model.AIReplyRecoveryRetry),
			"next_attempt_at": nextAttemptAt,
			"last_error":      truncateForColumn(lastError, 4096),
			"claim_token":     "",
			"lease_until":     nil,
		})
	return _db.EnsureAffected(res)
}

type staleReplyReceiptRow struct {
	Platform       string
	AccountID      string
	ConversationID string
	MsgID          string
}

func (r *AIReplyRecoveryRepository) EnqueueStaleReplyReceipts(ctx context.Context, now time.Time, olderThan time.Duration, limit int) (int, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	if olderThan <= 0 || limit <= 0 {
		return 0, nil
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, err
	}
	if limit > 100 {
		limit = 100
	}
	boundary, err := NewTenantConfigParamRepository(r.database).ReadReplyRecoveryHistoryBoundary(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	if boundary != nil && boundary.Phase != "frozen" {
		return 0, ErrReplyRecoveryHistoryBoundary
	}
	query := r.database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND state = ? AND batch_id = ? AND created_at <= ?", tenantID, "pending", "", now.Add(-olderThan))
	if boundary != nil {
		maximum, _ := strconv.ParseUint(boundary.MaxHubID, 10, 63)
		latest := r.database.WithContext(ctx).Table("message_hub AS history_source").Select("history_source.id").
			Where("history_source.tenant_id = s.tenant_id AND history_source.platform = s.platform AND history_source.account_id = s.account_id AND history_source.conversation_id = s.conversation_id").
			Where("history_source.direction = ? AND history_source.deleted_at IS NULL", "inbound").
			Where(notSystemEventCond, notSystemEventArgs...).Order(hubNaturalOrder).Limit(1)
		held := r.database.WithContext(ctx).Table("ai_reply_recovery AS recovery").Select("1").
			Joins("JOIN reply_message_scopes s ON s.tenant_id = recovery.tenant_id AND s.platform = recovery.platform AND s.account_id = recovery.account_id AND s.conversation_id = recovery.conversation_id").
			Where("recovery.tenant_id = ? AND recovery.status = ? AND s.scope_id = reply_message_receipts.scope_id AND s.tenant_id = reply_message_receipts.tenant_id", tenantID, model.AIReplyRecoveryReview).
			Where("(?) <= ?", latest, maximum)
		query = query.Where("NOT EXISTS (?)", held)
	}
	var receipts []model.ReplyMessageReceipt
	if err := query.
		Order("created_at DESC, hub_id DESC").Limit(limit).Find(&receipts).Error; err != nil {
		return 0, err
	}
	enqueued := 0
	for _, receipt := range receipts {
		var scope model.ReplyMessageScope
		if err := r.database.WithContext(ctx).Model(&model.ReplyMessageScope{}).
			Where("tenant_id = ? AND scope_id = ?", tenantID, receipt.ScopeID).Take(&scope).Error; err != nil {
			continue
		}
		if scope.IsGroup {
			continue
		}
		var hub model.MessageHub
		if err := r.database.WithContext(ctx).Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ?", tenantID, receipt.HubID).Take(&hub).Error; err != nil {
			continue
		}
		row := staleReplyReceiptRow{
			Platform: scope.Platform, AccountID: scope.AccountID,
			ConversationID: hub.ConversationID, MsgID: hub.MsgID,
		}
		if strings.TrimSpace(row.ConversationID) == "" || strings.TrimSpace(row.Platform) == "" || strings.TrimSpace(row.AccountID) == "" {
			continue
		}
		terminal, err := r.closeStaleTerminalReceipt(ctx, &scope, &receipt, &hub)
		if err != nil && !errors.Is(err, ErrReplyRecoveryTerminalResultInvalid) {
			return enqueued, err
		}
		if terminal {
			continue
		}
		latest, err := latestReplyRecoverySource(r.database.WithContext(ctx), tenantID, row.Platform, row.AccountID, row.ConversationID)
		if err != nil {
			return enqueued, err
		}
		latestTerminal, err := r.HasTerminalReplySource(ctx, latest)
		if err != nil && !errors.Is(err, ErrReplyRecoveryTerminalResultInvalid) {
			return enqueued, err
		}
		if latestTerminal {
			if _, err := r.SkipTerminalReplyReceipt(ctx, latest.ID); err != nil {
				return enqueued, err
			}
			continue
		}
		if isolated, err := r.IsolateHistoryReplySource(ctx, nil, latest, now); err != nil {
			if errors.Is(err, ErrReplyMessageBatchBusy) || errors.Is(err, ErrReplyRecoverySourceChanged) {
				continue
			}
			return enqueued, err
		} else if isolated {
			continue
		}
		if err := r.Enqueue(ctx, &model.AIReplyRecovery{
			Platform:       row.Platform,
			AccountID:      row.AccountID,
			ConversationID: row.ConversationID,
			OriginKey:      row.MsgID,
			Reason:         "reply_message_threshold_wait",
			NextAttemptAt:  now,
		}); err != nil {
			return enqueued, err
		}
		enqueued++
	}
	return enqueued, nil
}

func (r *AIReplyRecoveryRepository) SkipPendingReplyReceipts(ctx context.Context, platform, accountID, conversationID string) (int64, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(accountID) == "" || strings.TrimSpace(conversationID) == "" {
		return 0, nil
	}
	var last model.MessageHub
	if err := r.database.WithContext(ctx).Model(&model.MessageHub{}).
		Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND deleted_at IS NULL", tenantID, accountID, conversationID).
		Order("COALESCE(occurred_at, sent_at) DESC, COALESCE(client_seq, 0) DESC, id DESC").Take(&last).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	if last.Direction != "outbound" || !last.IsAIReply && strings.TrimSpace(last.Content) == "" {
		return 0, nil
	}
	var scopes []model.ReplyMessageScope
	if err := r.database.WithContext(ctx).Model(&model.ReplyMessageScope{}).
		Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ?", tenantID, accountID).Find(&scopes).Error; err != nil {
		return 0, err
	}
	scopeIDs := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		if scope.IsGroup && last.IsGroup && scope.ConversationID == last.GroupID ||
			!scope.IsGroup && !last.IsGroup && scope.ConversationID == last.ConversationID {
			scopeIDs = append(scopeIDs, scope.ScopeID)
		}
	}
	if len(scopeIDs) == 0 {
		return 0, nil
	}
	result := r.database.WithContext(ctx).Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND scope_id IN ? AND state = ? AND batch_id = ?", tenantID, scopeIDs, "pending", "").
		Update("state", "skipped")
	return result.RowsAffected, result.Error
}

func (r *AIReplyRecoveryRepository) SkipPendingReplyReceiptsForScope(ctx context.Context, platform, accountID, conversationID string, isGroup bool, groupID string) (int64, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(accountID) == "" {
		return 0, nil
	}
	scopeKey := strings.TrimSpace(conversationID)
	if isGroup {
		scopeKey = strings.TrimSpace(groupID)
	}
	if scopeKey == "" {
		return 0, nil
	}
	closed := int64(0)
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var scopes []model.ReplyMessageScope
		if err := tx.Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND is_group = ? AND conversation_id = ?", tenantID, accountID, isGroup, scopeKey).
			Clauses(clause.Locking{Strength: "UPDATE"}).Find(&scopes).Error; err != nil {
			return err
		}
		for _, scope := range scopes {
			if scope.ActiveBatchID != "" {
				var batch model.ReplyMessageBatch
				err := tx.Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", tenantID, scope.ScopeID, scope.ActiveBatchID).
					Clauses(clause.Locking{Strength: "UPDATE"}).Take(&batch).Error
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err == nil && batch.Status == "running" {
					frozen := tx.Model(&model.ReplyMessageReceipt{}).
						Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = ?", tenantID, scope.ScopeID, batch.BatchID, "frozen").
						Update("state", "skipped")
					if frozen.Error != nil {
						return frozen.Error
					}
					if frozen.RowsAffected != int64(len(batch.MessageIDs)) {
						return errors.New("reply batch frozen receipt count changed during skip")
					}
					closed += frozen.RowsAffected
					if err := tx.Model(&batch).Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", tenantID, scope.ScopeID, batch.BatchID).
						Updates(map[string]any{"status": "expired", "lease_token": ""}).Error; err != nil {
						return err
					}
				}
				if err := tx.Model(&scope).Where("tenant_id = ? AND scope_id = ?", tenantID, scope.ScopeID).
					Update("active_batch_id", "").Error; err != nil {
					return err
				}
			}
			result := tx.Model(&model.ReplyMessageReceipt{}).
				Where("tenant_id = ? AND scope_id = ? AND state = ? AND batch_id = ?", tenantID, scope.ScopeID, "pending", "").
				Update("state", "skipped")
			if result.Error != nil {
				return result.Error
			}
			closed += result.RowsAffected
		}
		return nil
	})
	return closed, err
}

func (r *AIReplyRecoveryRepository) ExpireStaleReplyBatches(ctx context.Context, now time.Time, grace time.Duration) (int, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, err
	}
	if grace <= 0 {
		grace = 5 * time.Minute
	}
	var scopes []model.ReplyMessageScope
	if err := r.database.WithContext(ctx).Model(&model.ReplyMessageScope{}).
		Where("tenant_id = ? AND active_batch_id <> ''", tenantID).Find(&scopes).Error; err != nil {
		return 0, err
	}
	expired := 0
	for _, scope := range scopes {
		var batch model.ReplyMessageBatch
		if err := r.database.WithContext(ctx).Model(&model.ReplyMessageBatch{}).
			Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", tenantID, scope.ScopeID, scope.ActiveBatchID).Take(&batch).Error; err != nil {
			continue
		}
		if batch.Status != "running" || !batch.LeaseUntil.Before(now.Add(-grace)) {
			continue
		}
		if err := r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if batch.CreatedAt.After(now.Add(-time.Hour)) {
				res := tx.Model(&model.ReplyMessageReceipt{}).
					Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = ?", tenantID, scope.ScopeID, batch.BatchID, "frozen").
					Updates(map[string]any{"state": "pending", "batch_id": "", "created_at": now})
				if res.Error != nil {
					return res.Error
				}
				if res.RowsAffected != int64(len(batch.MessageIDs)) {
					return errors.New("reply batch receipt count changed during requeue")
				}
				if err := tx.Model(&model.ReplyMessageBatch{}).
					Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", tenantID, scope.ScopeID, batch.BatchID).
					Updates(map[string]any{"status": "expired", "lease_token": ""}).Error; err != nil {
					return err
				}
				return tx.Model(&model.ReplyMessageScope{}).Where("tenant_id = ? AND scope_id = ?", tenantID, scope.ScopeID).
					Update("active_batch_id", "").Error
			}
			return expireReplyBatch(tx, &scope, &batch)
		}); err != nil {
			continue
		}
		expired++
	}
	return expired, nil
}

package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	dbutil "hivemtk-user/internal/pkg/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const replyRecoveryHistoryReason = "legacy_delivery_unknown"

var ErrReplyRecoverySourceChanged = errors.New("reply recovery source or claim changed")

func (r *MessageHubRepository) GuardReplyRecheckHistorySource(ctx context.Context, source *model.MessageHub, now time.Time) (bool, error) {
	if r == nil || r.db == nil || source == nil {
		return false, ErrAIReplyRecoveryStoreUnavailable
	}
	boundary, err := NewTenantConfigParamRepository(r.db).ReadReplyRecoveryHistoryBoundary(ctx, source.TenantID)
	if err != nil {
		return false, err
	}
	if boundary == nil {
		return true, nil
	}
	if boundary.Phase != "frozen" {
		return false, ErrReplyRecoveryHistoryBoundary
	}
	store := NewAIReplyRecoveryRepository(r.db)
	terminal, terminalError := store.HasTerminalReplySource(ctx, source)
	if terminalError != nil && !errors.Is(terminalError, ErrReplyRecoveryTerminalResultInvalid) {
		return false, terminalError
	}
	if terminal {
		_, err := store.SkipTerminalReplyReceipt(ctx, source.ID)
		return false, err
	}
	isolated, err := store.IsolateHistoryReplySource(ctx, nil, source, now)
	if err != nil || isolated {
		return false, err
	}
	if terminalError != nil {
		return false, terminalError
	}
	return true, nil
}

func (r *AIReplyRecoveryRepository) HasTerminalReplySource(ctx context.Context, source *model.MessageHub) (bool, error) {
	if err := r.ready(); err != nil {
		return false, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil || source == nil || source.TenantID != tenantID {
		return false, ErrReplyMessageBatchIdentity
	}
	terminal, traceError := r.HasTerminalAIResult(ctx, source.Platform, source.AccountID, source.ConversationID, source.MsgID)
	if terminal || traceError != nil && !errors.Is(traceError, ErrReplyRecoveryTerminalResultInvalid) {
		return terminal, traceError
	}
	scope, err := replyRecoverySourceScope(r.database.WithContext(ctx), tenantID, source)
	if err != nil {
		return false, err
	}
	var dispositions int64
	if err := r.database.WithContext(ctx).Model(&model.ConversationMessageDisposition{}).
		Scopes(messageHubGroupScope(source.Platform)).Where("tenant_id = ? AND channel_account_id = ? AND conversation_id = ? AND message_id = ? AND status IN ?", tenantID, scope.CanonicalAccountID, source.ConversationID, source.MsgID,
		[]string{model.ConversationDispositionSkipped, model.ConversationDispositionReplied, model.ConversationDispositionMerged}).Count(&dispositions).Error; err != nil {
		return false, err
	}
	if dispositions > 0 {
		return true, nil
	}
	return false, traceError
}

func (r *AIReplyRecoveryRepository) CheckReplyRecoveryHistoryBoundary(ctx context.Context) error {
	if err := r.ready(); err != nil {
		return err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return err
	}
	boundary, err := NewTenantConfigParamRepository(r.database).ReadReplyRecoveryHistoryBoundary(ctx, tenantID)
	if err != nil {
		return err
	}
	if boundary != nil && boundary.Phase != "frozen" {
		return ErrReplyRecoveryHistoryBoundary
	}
	return nil
}

func latestReplyRecoverySource(tx *gorm.DB, tenantID uint, platform, accountID, conversationID string) (*model.MessageHub, error) {
	var source model.MessageHub
	err := tx.Scopes(messageHubGroupScope(platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND direction = ?", tenantID, accountID, conversationID, "inbound").
		Where(notSystemEventCond, notSystemEventArgs...).Order(hubNaturalOrder).Take(&source).Error
	return &source, err
}

func replyRecoverySourceScope(tx *gorm.DB, tenantID uint, source *model.MessageHub) (*model.ReplyMessageScope, error) {
	namespace, _ := source.Extra["account_namespace"].(string)
	var scopes []model.ReplyMessageScope
	query := tx.Scopes(messageHubGroupScope(source.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND is_group = ?", tenantID, source.AccountID, replyMessageBatchConversation(*source), source.IsGroup)
	if namespace != "" {
		query = query.Where("namespace = ?", namespace)
	}
	if err := query.Order("scope_id ASC").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&scopes).Error; err != nil {
		return nil, err
	}
	if len(scopes) != 1 || scopes[0].CanonicalAccountID == 0 {
		return nil, ErrReplyMessageBatchIdentity
	}
	return &scopes[0], nil
}

func (r *AIReplyRecoveryRepository) IsolateHistoryReplySource(ctx context.Context, claimed *model.AIReplyRecovery, source *model.MessageHub, now time.Time) (bool, error) {
	if err := r.ready(); err != nil {
		return false, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return false, err
	}
	boundary, err := NewTenantConfigParamRepository(r.database).ReadReplyRecoveryHistoryBoundary(ctx, tenantID)
	if err != nil {
		return false, err
	}
	if boundary == nil {
		return false, nil
	}
	if boundary.Phase != "frozen" {
		return false, ErrReplyRecoveryHistoryBoundary
	}
	if source == nil || source.ID == 0 || source.TenantID != tenantID || now.IsZero() {
		return false, ErrReplyMessageBatchIdentity
	}
	maximum, _ := strconv.ParseUint(boundary.MaxHubID, 10, 63)
	if uint64(source.ID) > maximum {
		return false, nil
	}
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		scope, err := replyRecoverySourceScope(tx, tenantID, source)
		if err != nil {
			return err
		}
		if scope.ActiveBatchID != "" {
			return ErrReplyMessageBatchBusy
		}
		var current model.AIReplyRecovery
		if claimed != nil {
			if claimed.TenantID != tenantID || claimed.ClaimToken == "" || claimed.Platform != source.Platform || claimed.AccountID != source.AccountID || claimed.ConversationID != source.ConversationID {
				return ErrReplyRecoverySourceChanged
			}
			if err := tx.Where("tenant_id = ? AND id = ? AND status = ? AND claim_token = ? AND revision = ? AND lease_until > ?",
				tenantID, claimed.ID, model.AIReplyRecoveryRunning, claimed.ClaimToken, claimed.Revision, now).
				Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrReplyRecoverySourceChanged
				}
				return err
			}
		} else {
			row := model.AIReplyRecovery{TenantID: tenantID, Platform: source.Platform, AccountID: source.AccountID,
				ConversationID: source.ConversationID, OriginKey: source.MsgID, Reason: replyRecoveryHistoryReason,
				Status: model.AIReplyRecoveryPending, NextAttemptAt: now}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "platform"}, {Name: "account_id"}, {Name: "conversation_id"}}, DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
			if err := tx.Scopes(messageHubGroupScope(source.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ?", tenantID, source.AccountID, source.ConversationID).
				Clauses(clause.Locking{Strength: "UPDATE"}).Take(&current).Error; err != nil {
				return err
			}
			if current.Status == model.AIReplyRecoveryRunning {
				return ErrReplyRecoverySourceChanged
			}
		}
		latest, err := latestReplyRecoverySource(tx, tenantID, source.Platform, source.AccountID, source.ConversationID)
		if err != nil {
			return err
		}
		if latest.ID != source.ID {
			return ErrReplyRecoverySourceChanged
		}
		source = latest
		namespace, _ := source.Extra["account_namespace"].(string)
		if source.IsGroup != scope.IsGroup || replyMessageBatchConversation(*source) != scope.ConversationID || namespace != "" && namespace != scope.Namespace {
			return ErrReplyMessageBatchIdentity
		}
		store := NewAIReplyRecoveryRepository(tx)
		terminal, err := store.HasTerminalAIResult(ctx, source.Platform, source.AccountID, source.ConversationID, source.MsgID)
		if err != nil && !errors.Is(err, ErrReplyRecoveryTerminalResultInvalid) {
			return err
		}
		var dispositions int64
		if err := tx.Model(&model.ConversationMessageDisposition{}).
			Scopes(messageHubGroupScope(source.Platform)).Where("tenant_id = ? AND channel_account_id = ? AND conversation_id = ? AND message_id = ? AND status IN ?", tenantID, scope.CanonicalAccountID, source.ConversationID, source.MsgID,
			[]string{model.ConversationDispositionSkipped, model.ConversationDispositionReplied, model.ConversationDispositionMerged}).Count(&dispositions).Error; err != nil {
			return err
		}
		if terminal || dispositions > 0 {
			return ErrReplyRecoverySourceChanged
		}
		receipt := model.ReplyMessageReceipt{TenantID: tenantID, HubID: int64(source.ID), ScopeID: scope.ScopeID, State: "review"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND hub_id = ?", tenantID, source.ID).Take(&receipt).Error; err != nil {
			return err
		}
		if receipt.ScopeID != scope.ScopeID || receipt.BatchID != "" || (receipt.State != "pending" && receipt.State != "review") {
			return ErrReplyRecoverySourceChanged
		}
		var latestTrace model.MessageTrace
		traceResult := tx.Select("id").Scopes(legacyColumnGroupScope("channel", source.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND node = ?", tenantID, source.AccountID, source.ConversationID, source.MsgID, "ai_result").Order("id DESC").Limit(1).Find(&latestTrace)
		if traceResult.Error != nil {
			return traceResult.Error
		}
		checkpoint, err := json.Marshal(map[string]any{"hub_id": strconv.FormatUint(uint64(source.ID), 10), "scope_id": scope.ScopeID,
			"platform": source.Platform, "account_id": source.AccountID, "conversation_id": source.ConversationID,
			"message_id": source.MsgID, "boundary": boundary, "latest_trace_id": latestTrace.ID, "recovery_revision": current.Revision})
		if err != nil {
			return err
		}
		review, failure, err := isolateAgentWorkFailureTx(tx, tenantID, model.AgentWorkTypeReplyRecoverySource,
			strconv.FormatUint(uint64(source.ID), 10), scope.ScopeID, model.AgentWorkStageAnalyse,
			replyRecoveryHistoryReason, string(checkpoint), nil, nil, now)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.AgentQualityReview{}).Where("tenant_id = ? AND id = ?", tenantID, review.ID).Update("failure_id", failure.ID).Error; err != nil {
			return err
		}
		updated := tx.Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND hub_id = ? AND scope_id = ? AND state IN ? AND batch_id = ?", tenantID, source.ID, scope.ScopeID, []string{"pending", "review"}, "").UpdateColumn("state", "review")
		if err := dbutil.EnsureAffected(updated); err != nil {
			return err
		}
		query := tx.Model(&model.AIReplyRecovery{}).Where("tenant_id = ? AND id = ? AND status = ? AND revision = ?",
			tenantID, current.ID, current.Status, current.Revision)
		if claimed != nil {
			query = query.Where("claim_token = ? AND lease_until > ?", claimed.ClaimToken, now)
		}
		updated = query.Updates(map[string]any{"status": model.AIReplyRecoveryReview, "last_error": replyRecoveryHistoryReason,
			"origin_key": source.MsgID, "reason": replyRecoveryHistoryReason,
			"claim_token": "", "lease_until": nil, "delivered_at": nil})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrReplyRecoverySourceChanged
		}
		latest, err = latestReplyRecoverySource(tx, tenantID, source.Platform, source.AccountID, source.ConversationID)
		if err != nil {
			return err
		}
		if latest.ID != source.ID {
			return ErrReplyRecoverySourceChanged
		}
		return nil
	})
	return err == nil, err
}

func (r *AIReplyRecoveryRepository) wakeReviewedReplyRecovery(ctx context.Context, tx *gorm.DB, tenantID uint, task *model.AIReplyRecovery, next time.Time, maximumAttempts int) (bool, error) {
	var row model.AIReplyRecovery
	result := tx.Scopes(messageHubGroupScope(task.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND status = ?", tenantID, task.AccountID, task.ConversationID, model.AIReplyRecoveryReview).Take(&row)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if result.Error != nil {
		return true, result.Error
	}
	boundary, err := NewTenantConfigParamRepository(tx).ReadReplyRecoveryHistoryBoundary(ctx, tenantID)
	if err != nil {
		return true, err
	}
	if boundary == nil || boundary.Phase != "frozen" {
		return true, ErrReplyRecoveryHistoryBoundary
	}
	source, err := latestReplyRecoverySource(tx, tenantID, task.Platform, task.AccountID, task.ConversationID)
	if err != nil {
		return true, err
	}
	maximum, _ := strconv.ParseUint(boundary.MaxHubID, 10, 63)
	if uint64(source.ID) <= maximum {
		return true, nil
	}
	scope, err := replyRecoverySourceScope(tx, tenantID, source)
	if err != nil {
		return true, err
	}
	if scope.ActiveBatchID != "" {
		return true, ErrReplyMessageBatchBusy
	}
	latest, err := latestReplyRecoverySource(tx, tenantID, task.Platform, task.AccountID, task.ConversationID)
	if err != nil {
		return true, err
	}
	if latest.ID != source.ID {
		return true, ErrReplyRecoverySourceChanged
	}
	updated := tx.Model(&model.AIReplyRecovery{}).Where("tenant_id = ? AND id = ? AND status = ? AND revision = ?",
		tenantID, row.ID, model.AIReplyRecoveryReview, row.Revision).
		Updates(map[string]any{"status": model.AIReplyRecoveryPending, "origin_key": source.MsgID, "reason": task.Reason,
			"revision": gorm.Expr("revision + 1"), "attempts": 0, "max_attempts": maximumAttempts,
			"next_attempt_at": next, "last_error": "", "claim_token": "", "lease_until": nil, "delivered_at": nil})
	if err := dbutil.EnsureAffected(updated); err != nil {
		return true, err
	}
	latest, err = latestReplyRecoverySource(tx, tenantID, task.Platform, task.AccountID, task.ConversationID)
	if err != nil {
		return true, err
	}
	if latest.ID != source.ID {
		return true, ErrReplyRecoverySourceChanged
	}
	return true, nil
}

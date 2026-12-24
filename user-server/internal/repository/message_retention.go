package repository

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const messageRetentionBatchCeiling = 1000

const (
	messageHubRetentionGuard           = "NOT (direction = 'outbound' AND status IN ('pending','inflight','committing','unknown')) AND NOT (direction = 'inbound' AND is_read = false) AND NOT EXISTS (SELECT 1 FROM inbox_conversations ic WHERE ic.tenant_id = message_hub.tenant_id AND ic.last_message_id = message_hub.id AND ic.deleted_at IS NULL)"
	messageHubPurgeGuard               = "NOT (direction = 'outbound' AND status IN ('pending','inflight','committing','unknown'))"
	visitorIngressOutboxRetentionGuard = "status IN ('delivered','exhausted')"
)

type MessageRetentionRepository struct {
	db *gorm.DB
}

func NewMessageRetentionRepository() *MessageRetentionRepository {
	return &MessageRetentionRepository{db: _db.GetDB()}
}

func NewMessageRetentionRepositoryWithDB(db *gorm.DB) *MessageRetentionRepository {
	return &MessageRetentionRepository{db: db}
}

type MessagePurgeTarget struct {
	ConversationID string
	CustomerID     string
	SessionID      string
}

type MessagePurgeResult struct {
	DryRun             bool  `json:"dry_run"`
	ConversationIDs    int   `json:"conversation_ids"`
	MessageHub         int64 `json:"message_hub"`
	SessionMessages    int64 `json:"session_messages"`
	InboxConversations int64 `json:"inbox_conversations"`
	ProtectedMessages  int64 `json:"protected_messages"`
	Archived           int64 `json:"archived"`
}

type retentionArchiveCandidate struct {
	ID      uint
	RowData []byte
}

func (r *MessageRetentionRepository) conn() (*gorm.DB, error) {
	if r != nil && r.db != nil {
		return r.db, nil
	}
	if g := _db.GetDB(); g != nil {
		return g, nil
	}
	return nil, gorm.ErrInvalidDB
}

func (r *MessageRetentionRepository) requireTenant(ctx context.Context) (uint, error) {
	if ctx == nil {
		return 0, errors.New("message retention: tenant context is required")
	}
	tenantID, bound := tenant.FromContext(ctx)
	if !bound || tenant.IsSystemScope(ctx) {
		return 0, errors.New("message retention: isolated tenant context is required")
	}
	return tenantID, nil
}

func messageRetentionTableFor(m any) (table, timeColumn, guard string, err error) {
	switch m.(type) {
	case model.MessageHub, *model.MessageHub:
		return "message_hub", "created_at", messageHubRetentionGuard, nil
	case model.SessionMessage, *model.SessionMessage:
		return "session_messages", "created_at", "", nil
	case model.WebhookEvent, *model.WebhookEvent:
		return "webhook_events", "created_at", "processed = true", nil
	case model.VisitorIngressOutbox, *model.VisitorIngressOutbox:
		return "visitor_ingress_outbox", "created_at", visitorIngressOutboxRetentionGuard, nil
	case model.InboxConversation, *model.InboxConversation:
		return "inbox_conversations", "deleted_at", "deleted_at IS NOT NULL", nil
	default:
		return "", "", "", errors.New("message retention: model is not approved")
	}
}

func (r *MessageRetentionRepository) CountBefore(ctx context.Context, m any, timeCol string, before time.Time) (int64, error) {
	table, approvedTimeCol, guard, err := messageRetentionTableFor(m)
	if err != nil {
		return 0, err
	}
	if timeCol != approvedTimeCol {
		return 0, errors.New("message retention: time column does not match the approved model")
	}
	tenantID, err := r.requireTenant(ctx)
	if err != nil {
		return 0, err
	}
	db, err := r.conn()
	if err != nil {
		return 0, err
	}
	return countMessageRetentionCandidates(db.WithContext(ctx), table, guard, func(q *gorm.DB) *gorm.DB {
		return q.Where("tenant_id = ?", tenantID).Where(timeCol+" < ?", before)
	})
}

func (r *MessageRetentionRepository) ArchiveAndDeleteBeforeBatch(ctx context.Context, m any, timeCol string, before time.Time, batchLimit int) (int64, error) {
	table, approvedTimeCol, guard, err := messageRetentionTableFor(m)
	if err != nil {
		return 0, err
	}
	if timeCol != approvedTimeCol {
		return 0, errors.New("message retention: time column does not match the approved model")
	}
	if batchLimit <= 0 {
		return 0, nil
	}
	if batchLimit > messageRetentionBatchCeiling {
		batchLimit = messageRetentionBatchCeiling
	}
	tenantID, err := r.requireTenant(ctx)
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	db, err := r.conn()
	if err != nil {
		return 0, err
	}
	return r.archiveAndDeleteBatch(ctx, db, tenantID, table, guard, func(q *gorm.DB) *gorm.DB {
		return q.Where("tenant_id = ?", tenantID).Where(timeCol+" < ?", before)
	}, batchLimit)
}

func (r *MessageRetentionRepository) Purge(ctx context.Context, target MessagePurgeTarget, dryRun bool, batchLimit int) (MessagePurgeResult, error) {
	result := MessagePurgeResult{DryRun: dryRun}
	if strings.TrimSpace(target.ConversationID) == "" && strings.TrimSpace(target.CustomerID) == "" && strings.TrimSpace(target.SessionID) == "" {
		return result, errors.New("message retention: purge target is required")
	}
	tenantID, err := r.requireTenant(ctx)
	if err != nil {
		return result, err
	}
	if batchLimit <= 0 || batchLimit > messageRetentionBatchCeiling {
		batchLimit = messageRetentionBatchCeiling
	}
	db, err := r.conn()
	if err != nil {
		return result, err
	}
	conversationIDs, err := r.purgeConversationIDs(ctx, db, tenantID, target)
	if err != nil {
		return result, err
	}
	result.ConversationIDs = len(conversationIDs)

	sessionIDs, err := r.purgeSessionIDs(ctx, db, tenantID, target, conversationIDs)
	if err != nil {
		return result, err
	}

	if len(conversationIDs) > 0 {
		hubApply := func(q *gorm.DB) *gorm.DB {
			return q.Where("tenant_id = ? AND conversation_id IN ?", tenantID, conversationIDs)
		}
		if dryRun {
			result.MessageHub, err = countMessageRetentionCandidates(db.WithContext(ctx), "message_hub", messageHubPurgeGuard, hubApply)
			if err != nil {
				return result, err
			}
			result.ProtectedMessages, err = countMessageRetentionCandidates(db.WithContext(ctx), "message_hub", "NOT ("+messageHubPurgeGuard+")", hubApply)
			if err != nil {
				return result, err
			}
		} else {
			result.MessageHub, _, err = r.drainArchiveAndDelete(ctx, db, tenantID, "message_hub", messageHubPurgeGuard, hubApply, batchLimit)
			if err != nil {
				return result, err
			}
		}
	}

	if len(sessionIDs) > 0 {
		sessionApply := func(q *gorm.DB) *gorm.DB {
			return q.Where("tenant_id = ? AND session_id IN ?", tenantID, sessionIDs)
		}
		if dryRun {
			result.SessionMessages, err = countMessageRetentionCandidates(db.WithContext(ctx), "session_messages", "", sessionApply)
		} else {
			result.SessionMessages, _, err = r.drainArchiveAndDelete(ctx, db, tenantID, "session_messages", "", sessionApply, batchLimit)
		}
		if err != nil {
			return result, err
		}
	}

	var inboxApply func(*gorm.DB) *gorm.DB
	if target.CustomerID != "" {
		inboxApply = func(q *gorm.DB) *gorm.DB {
			return q.Where("tenant_id = ? AND customer_id = ?", tenantID, target.CustomerID)
		}
	} else if len(conversationIDs) > 0 {
		inboxApply = func(q *gorm.DB) *gorm.DB {
			return q.Where("tenant_id = ? AND conversation_id IN ?", tenantID, conversationIDs)
		}
	}
	if inboxApply != nil {
		if dryRun {
			result.InboxConversations, err = countMessageRetentionCandidates(db.WithContext(ctx), "inbox_conversations", "", inboxApply)
		} else {
			result.InboxConversations, _, err = r.drainArchiveAndDelete(ctx, db, tenantID, "inbox_conversations", "", inboxApply, batchLimit)
		}
	}
	if !dryRun {
		result.Archived = result.MessageHub + result.SessionMessages + result.InboxConversations
	}
	return result, err
}

func (r *MessageRetentionRepository) purgeConversationIDs(ctx context.Context, db *gorm.DB, tenantID uint, target MessagePurgeTarget) ([]string, error) {
	seen := map[string]struct{}{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" {
			seen[id] = struct{}{}
		}
	}
	add(target.ConversationID)
	add(target.SessionID)
	if target.CustomerID != "" {
		var ids []string
		if err := db.WithContext(ctx).Unscoped().Model(&model.InboxConversation{}).
			Where("tenant_id = ? AND customer_id = ? AND conversation_id <> ''", tenantID, target.CustomerID).
			Order("id ASC").Pluck("conversation_id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			add(id)
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func (r *MessageRetentionRepository) purgeSessionIDs(ctx context.Context, db *gorm.DB, tenantID uint, target MessagePurgeTarget, conversationIDs []string) ([]string, error) {
	seen := map[string]struct{}{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" {
			seen[id] = struct{}{}
		}
	}
	for _, id := range conversationIDs {
		add(id)
	}
	add(target.SessionID)

	if target.CustomerID != "" {
		var ids []string
		if err := db.WithContext(ctx).Unscoped().Model(&model.CustomerSession{}).
			Where("tenant_id = ? AND (user_id = ? OR one_id = ?)", tenantID, target.CustomerID, target.CustomerID).
			Pluck("session_id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			add(id)
		}
	}

	if len(conversationIDs) > 0 {
		var ids []string
		if err := db.WithContext(ctx).Unscoped().Model(&model.CustomerSession{}).
			Where("tenant_id = ? AND (session_id IN ? OR one_id IN ?)", tenantID, conversationIDs, conversationIDs).
			Pluck("session_id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			add(id)
		}

		var conversations []model.InboxConversation
		if err := db.WithContext(ctx).Unscoped().Model(&model.InboxConversation{}).
			Select("group_code, account_id, customer_id").
			Where("tenant_id = ? AND conversation_id IN ? AND customer_id <> ''", tenantID, conversationIDs).
			Find(&conversations).Error; err != nil {
			return nil, err
		}
		pairs := map[string]struct{}{}
		customers := map[string]struct{}{}
		for _, conv := range conversations {
			pairs[conv.GroupCode+"\x00"+conv.AccountID] = struct{}{}
			customers[conv.CustomerID] = struct{}{}
		}
		if len(customers) > 0 {
			customerIDs := make([]string, 0, len(customers))
			for id := range customers {
				customerIDs = append(customerIDs, id)
			}
			var sessions []model.CustomerSession
			if err := db.WithContext(ctx).Unscoped().Model(&model.CustomerSession{}).
				Select("session_id, group_code, account_id, user_id").
				Where("tenant_id = ? AND user_id IN ?", tenantID, customerIDs).
				Find(&sessions).Error; err != nil {
				return nil, err
			}
			for _, session := range sessions {
				if _, ok := pairs[string(session.GroupCode)+"\x00"+session.AccountID]; ok {
					add(session.SessionID)
				}
			}
		}
	}

	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

func (r *MessageRetentionRepository) drainArchiveAndDelete(ctx context.Context, db *gorm.DB, tenantID uint, table, guard string, apply func(*gorm.DB) *gorm.DB, batchLimit int) (deleted, archived int64, err error) {
	for {
		if err := ctx.Err(); err != nil {
			return deleted, archived, err
		}
		n, derr := r.archiveAndDeleteBatch(ctx, db, tenantID, table, guard, apply, batchLimit)
		if derr != nil {
			return deleted, archived, derr
		}
		deleted += n
		archived += n
		if n < int64(batchLimit) {
			return deleted, archived, nil
		}
	}
}

func (r *MessageRetentionRepository) archiveAndDeleteBatch(ctx context.Context, db *gorm.DB, tenantID uint, table, guard string, apply func(*gorm.DB) *gorm.DB, batchLimit int) (int64, error) {
	var deleted int64
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var candidates []retentionArchiveCandidate
		query := tx.Unscoped().Table(table).Select("id, to_jsonb(" + table + ") AS row_data")
		query = apply(query)
		if guard != "" {
			query = query.Where(guard)
		}
		if err := query.Order("id ASC").Limit(batchLimit).
			Clauses(clause.Locking{Strength: "UPDATE"}).Scan(&candidates).Error; err != nil {
			return err
		}
		if len(candidates) == 0 {
			return nil
		}
		archivedAt := time.Now()
		archives := make([]model.RetentionArchive, len(candidates))
		ids := make([]uint, len(candidates))
		for i := range candidates {
			if len(candidates[i].RowData) == 0 {
				return errors.New("message retention: empty archive payload")
			}
			ids[i] = candidates[i].ID
			archives[i] = model.RetentionArchive{
				TenantID:    tenantID,
				SourceTable: table,
				SourceID:    candidates[i].ID,
				RowData:     string(candidates[i].RowData),
				ArchivedAt:  archivedAt,
			}
		}
		if err := tx.CreateInBatches(&archives, 200).Error; err != nil {
			return err
		}
		deletion := tx.Unscoped().Table(table).Where("tenant_id = ? AND id IN ?", tenantID, ids)
		if guard != "" {
			deletion = deletion.Where(guard)
		}
		res := deletion.Delete(nil)
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return nil
	})
	return deleted, err
}

func countMessageRetentionCandidates(db *gorm.DB, table, guard string, apply func(*gorm.DB) *gorm.DB) (int64, error) {
	query := db.Unscoped().Table(table)
	query = apply(query)
	if guard != "" {
		query = query.Where(guard)
	}
	var n int64
	err := query.Count(&n).Error
	return n, err
}

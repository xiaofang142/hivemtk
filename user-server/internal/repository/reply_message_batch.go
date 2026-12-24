package repository

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ReplyBatchPendingTimeout = 2 * time.Minute

const replyBatchPendingTimeout = ReplyBatchPendingTimeout

var (
	ErrReplyMessageBatchIdentity  = errors.New("reply message batch identity is invalid")
	ErrReplyMessageBatchBusy      = errors.New("reply message batch has an active lease")
	ErrReplyMessageBatchLeaseLost = errors.New("reply message batch lease lost")
)

const replyBatchRetryWindow = 5 * time.Minute

type ReplyMessageBatchIdentity struct {
	CanonicalAccountID uint
	GroupCode          string
	Namespace          string
	AccountID          string
	ConversationID     string
	IsGroup            bool
}

type ReplyMessageBatchRepository interface {
	Register(ctx context.Context, identity ReplyMessageBatchIdentity, hubID int64) error
	Claim(ctx context.Context, identity ReplyMessageBatchIdentity, threshold int, lease time.Duration) (*model.ReplyMessageBatch, error)
	Release(ctx context.Context, identity ReplyMessageBatchIdentity, batchID, leaseToken string) error
	Consume(ctx context.Context, identity ReplyMessageBatchIdentity, batchID, leaseToken string) error
}

type replyMessageBatchRepo struct{ db *gorm.DB }

func NewReplyMessageBatchRepository() ReplyMessageBatchRepository {
	return NewReplyMessageBatchRepositoryWithDB(_db.GetDB())
}

func NewReplyMessageBatchRepositoryWithDB(db *gorm.DB) ReplyMessageBatchRepository {
	return &replyMessageBatchRepo{db: db}
}

func replyMessageBatchScope(ctx context.Context, identity ReplyMessageBatchIdentity) (model.ReplyMessageScope, error) {
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || identity.CanonicalAccountID == 0 || identity.GroupCode == "" ||
		identity.AccountID == "" || identity.ConversationID == "" || (identity.Namespace != "channel" && identity.Namespace != "platform") {
		return model.ReplyMessageScope{}, ErrReplyMessageBatchIdentity
	}
	normalizedGroupCode := resolvedGroupCode(identity.GroupCode)
	encoded, err := json.Marshal([]any{tid, normalizedGroupCode, identity.CanonicalAccountID, identity.Namespace, identity.AccountID, identity.IsGroup, identity.ConversationID})
	if err != nil {
		return model.ReplyMessageScope{}, err
	}
	digest := sha256.Sum256(encoded)
	return model.ReplyMessageScope{
		ScopeID: hex.EncodeToString(digest[:]), TenantID: tid, CanonicalAccountID: identity.CanonicalAccountID,
		GroupCode: normalizedGroupCode, Namespace: identity.Namespace, AccountID: identity.AccountID,
		IsGroup: identity.IsGroup, ConversationID: identity.ConversationID,
	}, nil
}

func replyMessageBatchConversation(hub model.MessageHub) string {
	if hub.IsGroup {
		return hub.GroupID
	}
	return hub.ConversationID
}

func validateReplyMessageBatchHub(hub model.MessageHub, identity ReplyMessageBatchIdentity) error {
	namespace, _ := hub.Extra["account_namespace"].(string)
	if resolvedGroupCode(hub.GroupCode) != resolvedGroupCode(identity.GroupCode) || hub.AccountID != identity.AccountID || hub.IsGroup != identity.IsGroup ||
		namespace != identity.Namespace || replyMessageBatchConversation(hub) != identity.ConversationID ||
		hub.Direction != "inbound" || hub.IsAIReply {
		return ErrReplyMessageBatchIdentity
	}
	return nil
}

func (r *replyMessageBatchRepo) Register(ctx context.Context, identity ReplyMessageBatchIdentity, hubID int64) error {
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		return err
	}
	if hubID <= 0 || r == nil || r.db == nil {
		return ErrReplyMessageBatchIdentity
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var hub model.MessageHub
		if err := tx.Scopes(groupCodeScope(identity.GroupCode)).Where("tenant_id = ? AND id = ? AND account_id = ? AND is_group = ?", scope.TenantID, hubID, identity.AccountID, identity.IsGroup).Take(&hub).Error; err != nil {
			return err
		}
		if err := validateReplyMessageBatchHub(hub, identity); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&scope).Error; err != nil {
			return err
		}
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			return err
		}
		receipt := model.ReplyMessageReceipt{TenantID: scope.TenantID, HubID: hubID, ScopeID: scope.ScopeID, State: "pending"}
		if err := setMessageCreationTime(tx, &receipt.CreatedAt); err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt).Error; err != nil {
			return err
		}
		var stored model.ReplyMessageReceipt
		if err := tx.Where("tenant_id = ? AND hub_id = ?", scope.TenantID, hubID).Take(&stored).Error; err != nil {
			return err
		}
		if stored.ScopeID != scope.ScopeID {
			return ErrReplyMessageBatchIdentity
		}
		return nil
	})
}

func expireReplyBatch(tx *gorm.DB, scope *model.ReplyMessageScope, batch *model.ReplyMessageBatch) error {
	receipts := tx.Model(&model.ReplyMessageReceipt{}).
		Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = ?", scope.TenantID, scope.ScopeID, batch.BatchID, "frozen").
		Update("state", "review")
	if receipts.Error != nil {
		return receipts.Error
	}
	if receipts.RowsAffected != int64(len(batch.MessageIDs)) {
		return errors.New("reply batch receipt count changed during expiry")
	}
	if err := tx.Model(batch).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
		Updates(map[string]any{"status": "expired", "lease_token": ""}).Error; err != nil {
		return err
	}
	return tx.Model(scope).Where("tenant_id = ?", scope.TenantID).Update("active_batch_id", "").Error
}

func (r *replyMessageBatchRepo) Claim(ctx context.Context, identity ReplyMessageBatchIdentity, threshold int, lease time.Duration) (*model.ReplyMessageBatch, error) {
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		return nil, err
	}
	if r == nil || r.db == nil || threshold < 1 || threshold > 10000 || lease <= 0 {
		return nil, ErrReplyMessageBatchIdentity
	}
	var out *model.ReplyMessageBatch
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		var now time.Time
		if err := tx.Raw("SELECT clock_timestamp()").Row().Scan(&now); err != nil {
			return err
		}
		if scope.ActiveBatchID != "" {
			var batch model.ReplyMessageBatch
			if err := tx.Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", scope.TenantID, scope.ScopeID, scope.ActiveBatchID).
				Clauses(clause.Locking{Strength: "UPDATE"}).Take(&batch).Error; err != nil {
				if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
				if err := tx.Model(&scope).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Update("active_batch_id", "").Error; err != nil {
					return err
				}
				scope.ActiveBatchID = ""
			}
			if scope.ActiveBatchID != "" {
				if batch.Status != "running" {
					if err := tx.Model(&scope).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Update("active_batch_id", "").Error; err != nil {
						return err
					}
					scope.ActiveBatchID = ""
				} else if batch.LeaseUntil.After(now) {
					return ErrReplyMessageBatchBusy
				} else if batch.CreatedAt.After(now.Add(-replyBatchRetryWindow)) {
					batch.LeaseToken = strings.ReplaceAll(uuid.NewString(), "-", "")
					batch.LeaseUntil = now.Add(lease)
					if err := tx.Model(&batch).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
						Updates(map[string]any{"lease_token": batch.LeaseToken, "lease_until": batch.LeaseUntil}).Error; err != nil {
						return err
					}
					out = &batch
					return nil
				} else if err := expireReplyBatch(tx, &scope, &batch); err != nil {
					return err
				}
			}
		}
		var ids []int64
		if err := tx.Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND scope_id = ? AND state = ?", scope.TenantID, scope.ScopeID, "pending").
			Order("created_at ASC, hub_id ASC").Limit(threshold).Pluck("hub_id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if len(ids) < threshold {
			if identity.IsGroup {
				return nil
			}
			var oldest time.Time
			if err := tx.Model(&model.ReplyMessageReceipt{}).
				Where("tenant_id = ? AND scope_id = ? AND state = ?", scope.TenantID, scope.ScopeID, "pending").
				Select("MIN(created_at)").Scan(&oldest).Error; err != nil {
				return err
			}
			if oldest.IsZero() || now.Sub(oldest) < replyBatchPendingTimeout {
				return nil
			}
		}
		batch := model.ReplyMessageBatch{
			BatchID: strings.ReplaceAll(uuid.NewString(), "-", ""), TenantID: scope.TenantID, ScopeID: scope.ScopeID,
			Status: "running", LeaseToken: strings.ReplaceAll(uuid.NewString(), "-", ""), LeaseUntil: now.Add(lease),
			MessageIDs: model.JSONStrings{}, CreatedAt: now,
		}
		for _, id := range ids {
			batch.MessageIDs = append(batch.MessageIDs, strconv.FormatInt(id, 10))
		}
		if err := tx.Create(&batch).Error; err != nil {
			return err
		}
		result := tx.Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND scope_id = ? AND state = ? AND hub_id IN ?", scope.TenantID, scope.ScopeID, "pending", ids).
			Updates(map[string]any{"state": "frozen", "batch_id": batch.BatchID})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return fmt.Errorf("reply message batch frozen receipt count changed")
		}
		if err := tx.Model(&scope).Where("tenant_id = ?", scope.TenantID).Update("active_batch_id", batch.BatchID).Error; err != nil {
			return err
		}
		out = &batch
		return nil
	})
	return out, err
}

func (r *replyMessageBatchRepo) Release(ctx context.Context, identity ReplyMessageBatchIdentity, batchID, leaseToken string) error {
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || batchID == "" || leaseToken == "" {
		return ErrReplyMessageBatchLeaseLost
	}
	result := r.db.WithContext(ctx).Model(&model.ReplyMessageBatch{}).
		Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND lease_token = ? AND status = ?",
			scope.TenantID, scope.ScopeID, batchID, leaseToken, "running").
		Update("lease_until", gorm.Expr("clock_timestamp()"))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrReplyMessageBatchLeaseLost
	}
	return nil
}

func (r *replyMessageBatchRepo) Consume(ctx context.Context, identity ReplyMessageBatchIdentity, batchID, leaseToken string) error {
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || batchID == "" || leaseToken == "" {
		return ErrReplyMessageBatchLeaseLost
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrReplyMessageBatchLeaseLost
			}
			return err
		}
		if scope.ActiveBatchID != batchID {
			return ErrReplyMessageBatchLeaseLost
		}
		var batch model.ReplyMessageBatch
		if err := tx.Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND lease_token = ? AND status = ?",
			scope.TenantID, scope.ScopeID, batchID, leaseToken, "running").
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&batch).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrReplyMessageBatchLeaseLost
			}
			return err
		}
		result := tx.Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = ?", scope.TenantID, scope.ScopeID, batchID, "frozen").
			Update("state", "consumed")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(batch.MessageIDs)) {
			return fmt.Errorf("reply message batch frozen receipt count changed")
		}
		completion := tx.Model(&batch).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Updates(map[string]any{
				"status": "completed", "lease_token": "", "lease_until": gorm.Expr("statement_timestamp()"),
				"consumed_at": gorm.Expr("floor(extract(epoch FROM statement_timestamp()) * 1000)::bigint"),
			})
		if completion.Error != nil {
			return completion.Error
		}
		if completion.RowsAffected != 1 {
			return ErrReplyMessageBatchLeaseLost
		}
		return tx.Model(&scope).Where("tenant_id = ?", scope.TenantID).Update("active_batch_id", "").Error
	})
}

func (r *replyMessageBatchRepo) Skip(ctx context.Context, identity ReplyMessageBatchIdentity, batchID, leaseToken string) error {
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || batchID == "" || leaseToken == "" {
		return ErrReplyMessageBatchLeaseLost
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&scope).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrReplyMessageBatchLeaseLost
			}
			return err
		}
		if scope.ActiveBatchID != batchID {
			return ErrReplyMessageBatchLeaseLost
		}
		var batch model.ReplyMessageBatch
		if err := tx.Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND lease_token = ? AND status = ?",
			scope.TenantID, scope.ScopeID, batchID, leaseToken, "running").
			Clauses(clause.Locking{Strength: "UPDATE"}).Take(&batch).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrReplyMessageBatchLeaseLost
			}
			return err
		}
		result := tx.Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND state = ?", scope.TenantID, scope.ScopeID, batchID, "frozen").
			Update("state", "skipped")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(batch.MessageIDs)) {
			return fmt.Errorf("reply message batch frozen receipt count changed")
		}
		if err := tx.Model(&batch).Where("tenant_id = ? AND scope_id = ? AND batch_id = ?", scope.TenantID, scope.ScopeID, batchID).
			Updates(map[string]any{"status": "expired", "lease_token": ""}).Error; err != nil {
			return err
		}
		return tx.Model(&scope).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Update("active_batch_id", "").Error
	})
}

func (r *replyMessageBatchRepo) RenewLease(ctx context.Context, identity ReplyMessageBatchIdentity, batchID, leaseToken string, lease time.Duration) error {
	scope, err := replyMessageBatchScope(ctx, identity)
	if err != nil {
		return err
	}
	if r == nil || r.db == nil || batchID == "" || leaseToken == "" || lease <= 0 {
		return ErrReplyMessageBatchLeaseLost
	}
	result := r.db.WithContext(ctx).Model(&model.ReplyMessageBatch{}).
		Where("tenant_id = ? AND scope_id = ? AND batch_id = ? AND lease_token = ? AND status = ?",
			scope.TenantID, scope.ScopeID, batchID, leaseToken, "running").
		Updates(map[string]any{"lease_until": gorm.Expr("clock_timestamp() + (? * interval '1 second')", int64(lease/time.Second))})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrReplyMessageBatchLeaseLost
	}
	return nil
}

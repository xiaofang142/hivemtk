package repository

import (
	"context"
	"errors"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrOutboundClaimInvalid = errors.New("outbound claim identity incomplete or mismatched")

const legacyOutboundAckPredicate = "COALESCE(COALESCE(NULLIF(extra, ''), '{}')::jsonb->>'outbound_protocol', '') <> '4'"

func reliableOutboundClaimUpdates() map[string]any {
	return map[string]any{
		"status":        "inflight",
		"claimed_at":    time.Now(),
		"push_attempts": gorm.Expr("push_attempts + 1"),
		"extra":         gorm.Expr("(COALESCE(NULLIF(extra, ''), '{}')::jsonb || jsonb_build_object('outbound_protocol', 4))::text"),
	}
}

func (r *MessageHubRepository) FindOutboundClaim(ctx context.Context, claim model.OutboundClaim) (*model.MessageHub, error) {
	q, err := r.outboundClaimQuery(ctx, claim)
	if err != nil {
		return nil, err
	}
	q = q.Where("status = 'inflight' AND push_attempts <= ?", MaxOutboundPushAttempts).Where(outboundDeliveryEligibilityPredicate("message_hub"))
	var row model.MessageHub
	if err := q.First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

func (r *MessageHubRepository) outboundClaimQuery(ctx context.Context, claim model.OutboundClaim) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, ErrDBNotReady
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) || tid != claim.TenantID || claim.Platform == "" || claim.AccountID == "" || claim.ConversationID == "" || claim.MsgID == "" || claim.ClaimedAt.IsZero() || claim.PushAttempts <= 0 {
		return nil, ErrOutboundClaimInvalid
	}
	return r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Scopes(messageHubGroupScope(claim.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND direction = 'outbound'", tid, claim.AccountID, claim.ConversationID, claim.MsgID).
		Where("claimed_at = ? AND push_attempts = ?", claim.ClaimedAt, claim.PushAttempts).
		Where(outboundDeliveryPredicate("")), nil
}

func (r *MessageHubRepository) CommitOutboundClaim(ctx context.Context, claim model.OutboundClaim, cutoff time.Time) (bool, error) {
	if _, err := r.outboundClaimQuery(ctx, claim); err != nil {
		return false, err
	}
	if cutoff.IsZero() || r == nil || r.db == nil {
		return false, ErrOutboundClaimInvalid
	}
	var applied bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q, err := (&MessageHubRepository{db: tx}).outboundClaimQuery(ctx, claim)
		if err != nil {
			return err
		}
		var row model.MessageHub
		if err := q.Where("status = 'inflight' AND claimed_at > ? AND push_attempts <= ?", cutoff, MaxOutboundPushAttempts).
			Where(outboundDeliveryEligibilityPredicate("message_hub")).
			Clauses(clause.Locking{Strength: "UPDATE"}).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if row.IsAIReply && replyMetadataTrue(row.Extra, "reply_authorization_checked") {
			authorization := NewReplyAuthorizationRepositoryWithDB(tx)
			if err := authorization.AuthorizeDispatchHandoff(ctx, &row, time.Now().UTC()); err != nil {
				return err
			}
		}
		result := tx.Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ? AND status = 'inflight' AND claimed_at = ? AND push_attempts = ?", row.TenantID, row.ID, row.ClaimedAt, row.PushAttempts).
			Updates(map[string]any{"status": model.OutboundStatusCommitting})
		if result.Error != nil {
			return result.Error
		}
		applied = result.RowsAffected == 1
		return nil
	})
	return applied, err
}

func (r *MessageHubRepository) AckOutboundClaim(ctx context.Context, claim model.OutboundClaim, status string, leaseTimeout time.Duration) (*model.MessageHub, bool, error) {
	if !model.IsBridgeAckTerminalStatus(status) || leaseTimeout <= 0 {
		return nil, false, ErrOutboundClaimInvalid
	}
	if _, err := r.outboundClaimQuery(ctx, claim); err != nil {
		return nil, false, err
	}
	var row model.MessageHub
	var applied bool
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		q, err := (&MessageHubRepository{db: tx}).outboundClaimQuery(ctx, claim)
		if err != nil {
			return err
		}
		if err := q.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		cutoff := time.Now().Add(-leaseTimeout)
		allowed := (row.Status == model.OutboundStatusCommitting && row.UpdatedAt.After(cutoff)) ||
			(row.Status == "inflight" && row.ClaimedAt != nil && row.ClaimedAt.After(cutoff) && status != model.BridgeAckStatusDelivered)
		if !allowed {
			return nil
		}
		updates := terminalAckUpdates(status)
		res := tx.Model(&model.MessageHub{}).Where("tenant_id = ? AND id = ? AND status = ? AND claimed_at = ? AND push_attempts = ?", claim.TenantID, row.ID, row.Status, claim.ClaimedAt, claim.PushAttempts).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		applied = res.RowsAffected == 1
		if applied {
			row.Status = status
			if row.IsAIReply && replyMetadataTrue(row.Extra, "reply_authorization_checked") {
				deliveryStatus := "unknown"
				decision := "handed_off"
				if status == model.BridgeAckStatusDelivered {
					deliveryStatus = "confirmed"
					decision = "confirmed"
				} else if status == model.BridgeAckStatusFailed {
					deliveryStatus = "failed"
				}
				confirmed := tx.Model(&model.ReplyDispatchDecision{}).
					Where("tenant_id = ? AND outbound_hub_id = ? AND decision = 'handed_off'", claim.TenantID, row.ID).
					Updates(map[string]any{"decision": decision, "confirmed_at": gorm.Expr("CASE WHEN ? THEN COALESCE(confirmed_at, ?) ELSE confirmed_at END", status == model.BridgeAckStatusDelivered, time.Now().UTC()), "delivery_status": deliveryStatus})
				if confirmed.Error != nil {
					return confirmed.Error
				}
				if confirmed.RowsAffected != 1 {
					return ErrOutboundClaimInvalid
				}
			}
		}
		return nil
	})
	if err != nil || row.ID == 0 {
		return nil, false, err
	}
	return &row, applied, nil
}

func (r *MessageHubRepository) ReclaimCommittingOutbound(ctx context.Context, cutoff time.Time) (int64, error) {
	if r == nil || r.db == nil || cutoff.IsZero() {
		return 0, ErrDBNotReady
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 || tenant.IsSystemScope(ctx) {
		return 0, ErrOutboundClaimInvalid
	}
	res := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("tenant_id = ?", tid).
		Where("direction = 'outbound' AND status = ? AND updated_at < ?", model.OutboundStatusCommitting, cutoff).
		Where(outboundDeliveryPredicate("")).
		Updates(map[string]any{"status": model.BridgeAckStatusUnknown, "push_error": "outbound_commit_expired"})
	return res.RowsAffected, res.Error
}

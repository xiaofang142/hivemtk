package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OutboundArtifactReceipt struct {
	ArtifactID     string `json:"artifact_id"`
	PlatformMsgID  string `json:"platform_msg_id,omitempty"`
	Status         string `json:"status"`
	Error          string `json:"error,omitempty"`
	DeliveryKind   string `json:"delivery_kind,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type OutboundSettlement struct {
	RowID         uint
	TenantID      uint
	CorrelationID string
	Status        string
	PlatformMsgID string
	Reason        string
	Receipts      []OutboundArtifactReceipt
	Partial       bool
	Unknown       bool
	SentAt        *time.Time
	Extra         model.JSONMap
}

// FindConflictingOutboundReply 返回同租户、同渠道账号会话下已投递或仍在投递的同文案出站行，
// 供桥接出站拒绝重复话术；未命中返回 nil, nil。
func (r *MessageHubRepository) FindConflictingOutboundReply(ctx context.Context, probe *model.MessageHub) (*model.MessageHub, error) {
	if r == nil || r.db == nil || probe == nil {
		return nil, nil
	}
	var found model.MessageHub
	err := r.db.WithContext(ctx).
		Scopes(messageHubGroupScope(probe.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND direction = ? AND content = ? AND status IN ?", probe.TenantID, probe.AccountID, probe.ConversationID,
		"outbound", probe.Content, []string{"pending", "inflight", "sent", "delivered"}).
		Order("id DESC").
		First(&found).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &found, nil
}

func (r *MessageHubRepository) PrepareOutbound(ctx context.Context, msg *model.MessageHub) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("outbound lifecycle repository not initialized")
	}
	if msg == nil {
		return nil, errors.New("outbound lifecycle: nil message")
	}
	if err := prepareOutboundLifecycleTenant(ctx, msg); err != nil {
		return nil, err
	}
	if msg.Direction != "outbound" || msg.MsgID == "" || msg.Platform == "" || msg.AccountID == "" {
		return nil, errors.New("outbound lifecycle: canonical identity incomplete")
	}

	findCanonical := func() (*model.MessageHub, error) {
		var existing model.MessageHub
		if err := r.db.WithContext(ctx).
			Scopes(messageHubGroupScope(msg.Platform)).Where("tenant_id = ? AND account_id = ? AND msg_id = ? AND conversation_id = ? AND direction = ?", msg.TenantID, msg.AccountID, msg.MsgID, msg.ConversationID, msg.Direction).
			First(&existing).Error; err != nil {
			return nil, err
		}
		if hubOutboundCorrelationID(existing.Extra) != hubOutboundCorrelationID(msg.Extra) {
			return nil, errors.New("outbound lifecycle: canonical row correlation mismatch")
		}
		if existing.AccountID != msg.AccountID || existing.IsGroup != msg.IsGroup || existing.GroupID != msg.GroupID {
			return nil, errors.New("outbound lifecycle: canonical row scope mismatch")
		}
		return &existing, nil
	}
	existing, err := findCanonical()
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("find canonical outbound: %w", err)
	}

	conflict := clause.OnConflict{
		Columns: []clause.Column{
			{Name: "tenant_id"}, {Name: "platform"}, {Name: "account_id"}, {Name: "msg_id"},
			{Name: "conversation_id"}, {Name: "direction"},
		},
		DoNothing: true,
	}
	if err := setMessageCreationTime(r.db.WithContext(ctx), &msg.CreatedAt); err != nil {
		return nil, err
	}
	created := r.db.WithContext(ctx).Clauses(conflict).Create(msg)
	if created.Error != nil {
		return nil, fmt.Errorf("create canonical outbound: %w", created.Error)
	}
	if created.RowsAffected == 0 {
		existing, err := findCanonical()
		if err != nil {
			return nil, fmt.Errorf("reload canonical outbound: %w", err)
		}
		return existing, nil
	}
	return msg, nil
}

func (r *MessageHubRepository) SettleOutbound(ctx context.Context, settlement OutboundSettlement) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("outbound lifecycle repository not initialized")
	}
	if settlement.RowID == 0 || settlement.TenantID == 0 || settlement.CorrelationID == "" {
		return nil, errors.New("outbound lifecycle: settlement identity incomplete")
	}
	switch settlement.Status {
	case "pending", "sent", "send_failed", "unknown":
	default:
		return nil, fmt.Errorf("outbound lifecycle: unsupported settlement status %q", settlement.Status)
	}

	var row model.MessageHub
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("tenant_id = ? AND id = ? AND direction = ?", settlement.TenantID, settlement.RowID, "outbound").
			First(&row).Error; err != nil {
			return fmt.Errorf("lock canonical outbound: %w", err)
		}
		if hubOutboundCorrelationID(row.Extra) != settlement.CorrelationID {
			return errors.New("outbound lifecycle: settlement correlation mismatch")
		}
		extra := make(model.JSONMap, len(row.Extra)+len(settlement.Extra)+5)
		for key, value := range row.Extra {
			extra[key] = value
		}
		for key, value := range settlement.Extra {
			extra[key] = value
		}
		if row.Platform == model.ChannelWeComCS {
			if row.Status != "pending" || row.Extra[WeComCSReplyReservation] != settlement.Extra[WeComCSReplyReservation] {
				return ErrWeComCSReplyClaimed
			}
			delete(extra, WeComCSReplyReservation)
		}
		extra["receipts"] = settlement.Receipts
		extra["partial"] = settlement.Partial
		extra["unknown"] = settlement.Unknown
		if settlement.Reason != "" {
			extra["settlement_reason"] = settlement.Reason
		}

		updates := map[string]any{
			"status":          settlement.Status,
			"extra":           extra,
			"push_error":      truncateForColumn(settlement.Reason, 200),
			"sent_at":         row.SentAt,
			"platform_msg_id": settlement.PlatformMsgID,
		}
		if settlement.SentAt != nil {
			updates["sent_at"] = *settlement.SentAt
		}
		if err := tx.Model(&model.MessageHub{}).
			Where("tenant_id = ? AND id = ? AND direction = ?", settlement.TenantID, settlement.RowID, "outbound").
			Updates(updates).Error; err != nil {
			return fmt.Errorf("update canonical outbound: %w", err)
		}
		if settlement.Status == "sent" && settlement.SentAt != nil {
			if err := alignOutboundSessionTx(tx, settlement.TenantID, settlement.CorrelationID, row.Content, row.IsAIReply, row.SenderID, settlement.SentAt); err != nil {
				return fmt.Errorf("align outbound session message: %w", err)
			}
		}
		row.Status = settlement.Status
		row.PlatformMsgID = settlement.PlatformMsgID
		row.Extra = extra
		if settlement.SentAt != nil {
			row.SentAt = *settlement.SentAt
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *MessageHubRepository) AlignOutboundSession(ctx context.Context, row *model.MessageHub, deliveredAt *time.Time) error {
	if r == nil || r.db == nil {
		return errors.New("outbound lifecycle repository not initialized")
	}
	if row == nil || row.TenantID == 0 {
		return errors.New("outbound lifecycle: session alignment scope incomplete")
	}
	correlationID := hubOutboundCorrelationID(row.Extra)
	if correlationID == "" {
		return errors.New("outbound lifecycle: session alignment correlation missing")
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return alignOutboundSessionTx(tx, row.TenantID, correlationID, row.Content, row.IsAIReply, row.SenderID, deliveredAt)
	})
}

func alignOutboundSessionTx(tx *gorm.DB, tenantID uint, correlationID, content string, aiReply bool, senderID string, deliveredAt *time.Time) error {
	senderType := "agent"
	if aiReply {
		senderType = "ai"
	}
	updates := map[string]any{
		"content":     content,
		"sender_type": senderType,
		"sender_id":   senderID,
	}
	if deliveredAt != nil {
		updates["delivered_at"] = *deliveredAt
	}
	return tx.Model(&model.SessionMessage{}).
		Where("tenant_id = ? AND correlation_id = ?", tenantID, correlationID).
		Updates(updates).Error
}

func prepareOutboundLifecycleTenant(ctx context.Context, msg *model.MessageHub) error {
	if ctx == nil || tenant.IsSystemScope(ctx) {
		return errors.New("outbound lifecycle: tenant scope unavailable")
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if !tenant.IsMultiTenant() {
			tid = tenant.DefaultTenantID
		} else {
			return errors.New("outbound lifecycle: tenant scope unavailable")
		}
	}
	if msg.TenantID == 0 {
		msg.TenantID = tid
	}
	if msg.TenantID != tid {
		return errors.New("outbound lifecycle: tenant binding mismatch")
	}
	return nil
}

func hubOutboundCorrelationID(extra model.JSONMap) string {
	for _, key := range []string{"correlation_id", "llm_correlation_id"} {
		if value, ok := extra[key].(string); ok {
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		}
	}
	return ""
}

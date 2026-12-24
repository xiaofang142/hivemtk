package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"hivemtk-user/internal/model"
)

var ErrReplyRecoveryTerminalResultInvalid = errors.New("invalid recovery terminal result")

func (r *AIReplyRecoveryRepository) HasTerminalAIResult(ctx context.Context, platform, accountID, conversationID, messageID string) (bool, error) {
	if err := r.ready(); err != nil {
		return false, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(platform) == "" || strings.TrimSpace(accountID) == "" || strings.TrimSpace(conversationID) == "" || strings.TrimSpace(messageID) == "" {
		return false, nil
	}
	var trace model.MessageTrace
	err = r.database.WithContext(ctx).Select("id", "status", "output", "error").
		Scopes(legacyColumnGroupScope("channel", platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id = ? AND msg_id = ? AND node = ?", tenantID, accountID, conversationID, messageID, "ai_result").
		Order("id DESC").Take(&trace).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if trace.Status != "skipped" || strings.TrimSpace(trace.Error) != "" {
		return false, nil
	}
	var result struct {
		Outcome      string `json:"outcome"`
		SendAccepted *bool  `json:"send_accepted"`
		Enqueued     *bool  `json:"enqueued"`
	}
	if err := json.Unmarshal([]byte(trace.Output), &result); err != nil {
		return false, ErrReplyRecoveryTerminalResultInvalid
	}
	if result.SendAccepted == nil || result.Enqueued == nil || *result.SendAccepted || *result.Enqueued {
		return false, nil
	}
	switch result.Outcome {
	case "handoff", "no_reply", "no_answer":
		return true, nil
	default:
		return false, nil
	}
}

func (r *AIReplyRecoveryRepository) closeStaleTerminalReceipt(ctx context.Context, scope *model.ReplyMessageScope, receipt *model.ReplyMessageReceipt, hub *model.MessageHub) (bool, error) {
	if scope.Platform != hub.Platform || scope.AccountID != hub.AccountID || scope.ConversationID != hub.ConversationID {
		return false, errors.New("recovery receipt identity mismatch")
	}
	var dispositions int64
	err := r.database.WithContext(ctx).Model(&model.ConversationMessageDisposition{}).
		Scopes(messageHubGroupScope(scope.Platform)).Where("tenant_id = ? AND channel_account_id = ? AND conversation_id = ? AND message_id = ? AND status IN ?", scope.TenantID, scope.CanonicalAccountID, hub.ConversationID, hub.MsgID, []string{"skipped", "replied", "merged"}).
		Count(&dispositions).Error
	if err != nil {
		return false, err
	}
	terminal := dispositions > 0
	if !terminal {
		terminal, err = r.HasTerminalAIResult(ctx, hub.Platform, hub.AccountID, hub.ConversationID, hub.MsgID)
		if err != nil {
			return false, err
		}
	}
	if !terminal {
		return false, nil
	}
	err = r.database.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked model.ReplyMessageScope
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND scope_id = ?", scope.TenantID, scope.ScopeID).Take(&locked).Error; err != nil {
			return err
		}
		result := tx.Model(&model.ReplyMessageReceipt{}).
			Where("tenant_id = ? AND hub_id = ? AND scope_id = ? AND state = ? AND batch_id = ?", scope.TenantID, receipt.HubID, scope.ScopeID, "pending", "").
			UpdateColumn("state", "skipped")
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return errors.New("recovery terminal receipt changed")
		}
		return nil
	})
	return true, err
}

func (r *AIReplyRecoveryRepository) SkipTerminalReplyReceipt(ctx context.Context, hubID uint) (int64, error) {
	if err := r.ready(); err != nil {
		return 0, err
	}
	tenantID, err := aiReplyRecoveryTenantID(ctx)
	if err != nil {
		return 0, err
	}
	if hubID == 0 {
		return 0, errors.New("recovery terminal hub unavailable")
	}
	var receipt model.ReplyMessageReceipt
	if err := r.database.WithContext(ctx).Where("tenant_id = ? AND hub_id = ?", tenantID, hubID).Take(&receipt).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	if receipt.State == "skipped" || receipt.State == "consumed" {
		return 0, nil
	}
	if receipt.State != "pending" || receipt.BatchID != "" {
		return 0, errors.New("recovery terminal receipt still active")
	}
	var scope model.ReplyMessageScope
	if err := r.database.WithContext(ctx).Where("tenant_id = ? AND scope_id = ?", tenantID, receipt.ScopeID).Take(&scope).Error; err != nil {
		return 0, err
	}
	var hub model.MessageHub
	if err := r.database.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, hubID).Take(&hub).Error; err != nil {
		return 0, err
	}
	terminal, err := r.closeStaleTerminalReceipt(ctx, &scope, &receipt, &hub)
	if err != nil {
		return 0, err
	}
	if !terminal {
		return 0, errors.New("recovery terminal evidence unavailable")
	}
	return 1, nil
}

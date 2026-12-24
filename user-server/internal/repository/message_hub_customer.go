package repository

import (
	"context"
	"strings"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func (r *MessageHubRepository) ListRecentCustomerInboundMessages(ctx context.Context, origin *model.MessageHub, limit int) ([]model.MessageHub, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || origin == nil || origin.TenantID != tenantID || origin.Direction != "inbound" ||
		strings.TrimSpace(origin.ConversationID) == "" || strings.TrimSpace(origin.SenderID) == "" ||
		(origin.IsGroup && strings.TrimSpace(origin.GroupID) == "") {
		return nil, ErrMessageHubHistoryScope
	}
	query, err := r.historyQuery(ctx, MessageHubHistoryScope{
		GroupCode: origin.GroupCode, AccountIDs: []string{origin.AccountID}, IsGroup: origin.IsGroup,
	}, limit)
	if err != nil {
		return nil, err
	}
	query = query.Where("conversation_id = ? AND direction = ?", origin.ConversationID, "inbound")
	if origin.IsGroup {
		query = query.Where("group_id = ? AND sender_id = ?", origin.GroupID, origin.SenderID)
	} else {
		query = query.Where("sender_id = ?", origin.SenderID)
	}
	var messages []model.MessageHub
	err = query.Find(&messages).Error
	return messages, err
}

func (r *MessageHubRepository) ListRecentCustomerMessages(ctx context.Context, origin *model.MessageHub, limit int) ([]model.MessageHub, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || origin == nil || origin.TenantID != tenantID || origin.Direction != "inbound" ||
		strings.TrimSpace(origin.ConversationID) == "" || strings.TrimSpace(origin.SenderID) == "" ||
		(origin.IsGroup && strings.TrimSpace(origin.GroupID) == "") {
		return nil, ErrMessageHubHistoryScope
	}
	query, err := r.historyQuery(ctx, MessageHubHistoryScope{
		GroupCode: origin.GroupCode, AccountIDs: []string{origin.AccountID}, IsGroup: origin.IsGroup,
	}, limit)
	if err != nil {
		return nil, err
	}
	query = query.Where("conversation_id = ?", origin.ConversationID)
	if origin.IsGroup {
		query = query.Where("group_id = ? AND direction = ? AND sender_id = ?", origin.GroupID, "inbound", origin.SenderID)
	} else {
		query = query.Where("(direction = ? AND sender_id = ?) OR (direction = ? AND receiver_id = ?)",
			"inbound", origin.SenderID, "outbound", origin.SenderID)
	}
	var messages []model.MessageHub
	err = query.Find(&messages).Error
	return messages, err
}

package repository

import (
	"context"

	"hivemtk-user/internal/model"
)

func (r *MessageHubRepository) ListByInboxConversation(ctx context.Context, conversation *model.InboxConversation) ([]*model.MessageHub, error) {
	if r == nil || r.db == nil || conversation == nil {
		return nil, nil
	}
	var groupCount int64
	if err := r.db.WithContext(ctx).Model(&model.InboxConversation{}).
		Where("id = ? AND tenant_id = ? AND account_id = ?", conversation.ID, conversation.TenantID, conversation.AccountID).Scopes(messageHubGroupScope(conversation.Platform)).
		Where(inboxGroupConvPredicate).Count(&groupCount).Error; err != nil {
		return nil, err
	}
	query := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Scopes(messageHubGroupScope(conversation.Platform)).Where("tenant_id = ? AND account_id = ?", conversation.TenantID, conversation.AccountID)
	if groupCount > 0 {
		query = query.Where("conversation_id = ?", conversation.ConversationID)
	} else {
		groupConversations := r.db.WithContext(ctx).Model(&model.InboxConversation{}).
			Select("conversation_id").
			Scopes(messageHubGroupScope(conversation.Platform)).Where("tenant_id = ? AND account_id = ? AND conversation_id <> ''", conversation.TenantID, conversation.AccountID).
			Where(inboxGroupConvPredicate)
		query = query.Where("(sender_id = ? OR receiver_id = ?)", conversation.CustomerID, conversation.CustomerID).
			Where("COALESCE(is_group, false) = false AND COALESCE(group_id, '') = ''").
			Where("COALESCE(conversation_id, '') NOT IN (?)", groupConversations)
	}
	var messages []*model.MessageHub
	err := query.Where(undeliveredOutboundCond, undeliveredOutboundArgs...).
		Order("sent_at DESC, id DESC").Limit(conversationContextLimit).Find(&messages).Error
	return messages, err
}

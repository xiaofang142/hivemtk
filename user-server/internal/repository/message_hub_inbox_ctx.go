package repository

import (
	"context"
	"strings"

	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

func (r *MessageHubRepository) GetLastByPlatformAccount(ctx context.Context, platform, accountID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	var msg model.MessageHub
	err := r.db.WithContext(ctx).
		Where("platform = ? AND account_id = ?", platform, accountID).
		Order(hubNaturalOrder).First(&msg).Error
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

// CountPriorInbound 统计同一会话在指定消息之前是否已有入站（用于判断陌生人首触）。
func (r *MessageHubRepository) CountPriorInbound(ctx context.Context, channel, accountID, conversationID, excludeMsgID string) (int64, error) {
	return r.CountPriorInboundExcluding(ctx, channel, accountID, conversationID, []string{excludeMsgID})
}

func (r *MessageHubRepository) CountPriorInboundExcluding(ctx context.Context, channel, accountID, conversationID string, excludeMsgIDs []string) (int64, error) {
	if r == nil || r.db == nil || conversationID == "" {
		return 0, nil
	}
	q := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("platform = ? AND conversation_id = ? AND direction = ?",
			channel, conversationID, "inbound")
	if accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	ids := make([]string, 0, len(excludeMsgIDs))
	seen := make(map[string]struct{}, len(excludeMsgIDs))
	for _, msgID := range excludeMsgIDs {
		msgID = strings.TrimSpace(msgID)
		if msgID == "" {
			continue
		}
		if _, ok := seen[msgID]; ok {
			continue
		}
		seen[msgID] = struct{}{}
		ids = append(ids, msgID)
	}
	if len(ids) > 0 {
		q = q.Where("msg_id NOT IN ?", ids)
	}
	var n int64
	err := q.Count(&n).Error
	return n, err
}

// undeliveredOutboundCond 排除投递失败的出站行（客户从未收到，不能充当「已回复」证据）。
// status 列可空（历史/直插行为 NULL），必须 NULL 安全比较，否则正常出站被误滤、补触发风暴复发。
const undeliveredOutboundCond = "NOT (direction = ? AND COALESCE(status, '') = ?)"

var undeliveredOutboundArgs = []any{"outbound", "send_failed"}

// notSystemEventCond 排除渠道系统事件行（msg_type='event'：TG 入群/退群、审批通知等），
// 这类行不是客户问话，入站主路径不回它。历史/直插行 msg_type 可能为空串，同样走 NULL 安全口径。
const notSystemEventCond = "COALESCE(msg_type, '') <> ?"

var notSystemEventArgs = []any{"event"}

// hubNaturalOrder 是消息发生顺序的统一 SQL 口径：真实发生时间优先，
// 同毫秒用客户端自然序号破平，id 只是稳定性兜底（不是业务顺序）。
// 所有"最新一条/最近 N 条"的读取必须共用它，否则 AI 判定与收件箱展示会错位。
const hubNaturalOrder = "COALESCE(occurred_at, sent_at) DESC, COALESCE(client_seq,0) DESC, id DESC"

type MessageHubConversationScope struct {
	Platform  string
	AccountID string
}

func (r *MessageHubRepository) HasUnrepliedCustomerMessage(ctx context.Context, conversationID string, replyWindow time.Duration, scopes ...MessageHubConversationScope) (unreplied bool, withinWindow bool, err error) {
	if r == nil || r.db == nil {
		return false, false, nil
	}
	if conversationID == "" {
		return false, false, nil
	}
	var last model.MessageHub
	q := r.db.WithContext(ctx)
	if len(scopes) > 0 {
		q = r.inMessageAccount(ctx, scopes[0].Platform, scopes[0].AccountID).db
	}

	if err := q.
		Where("conversation_id = ?", conversationID).
		Where(undeliveredOutboundCond, undeliveredOutboundArgs...).
		Where(notSystemEventCond, notSystemEventArgs...).
		Order(hubNaturalOrder).
		Limit(1).
		First(&last).Error; err != nil {
		if err == gorm.ErrRecordNotFound {

			return true, true, nil
		}

		return false, false, err
	}

	if last.Direction != "inbound" {
		return false, false, nil
	}

	cutoff := time.Now().Add(-replyWindow)
	if last.SentAt.Before(cutoff) {

		return true, false, nil
	}
	return true, true, nil
}

func (r *MessageHubRepository) GetLastOutboundByConversation(ctx context.Context, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	if conversationID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	cutoff := time.Now().Add(-5 * time.Minute)
	var msg model.MessageHub
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND direction = ? AND sent_at >= ?", conversationID, "outbound", cutoff).
		Order(hubNaturalOrder).
		First(&msg).Error
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

func (r *MessageHubRepository) GetLastInboundByConversation(ctx context.Context, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	if conversationID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var msg model.MessageHub
	err := r.db.WithContext(ctx).
		Where("conversation_id = ? AND direction = ?", conversationID, "inbound").
		Where(notSystemEventCond, notSystemEventArgs...).
		Order(hubNaturalOrder).
		First(&msg).Error
	if err != nil {
		return nil, err
	}
	return &msg, nil
}

func (r *MessageHubRepository) GetLastInboundInScope(ctx context.Context, platform, accountID, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return r.inMessageAccount(ctx, platform, accountID).GetLastInboundByConversation(ctx, conversationID)
}

func (r *MessageHubRepository) GetLastByConversationInScope(ctx context.Context, platform, accountID, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return r.inMessageAccount(ctx, platform, accountID).GetLastByConversation(ctx, conversationID)
}

func (r *DelayedOutboundRepository) HasPendingInConversation(ctx context.Context, platform, accountID, conversationID string) (bool, error) {
	if r == nil || r.db == nil || conversationID == "" {
		return false, nil
	}
	var count int64
	err := r.db.WithContext(ctx).Model(&model.DelayedOutboundReply{}).
		Where("tenant_id = ? AND platform = ? AND account_id = ? AND conversation_id = ? AND status = ?",
			tenant.WriteTenantID(ctx), platform, accountID, conversationID, model.DelayedStatusPending).
		Count(&count).Error
	return count > 0, err
}

// conversationContextLimit 会话上下文读取上限：取最近 N 条，防止长会话无界读。
const conversationContextLimit = 1000

func (r *MessageHubRepository) ListByConversationContext(ctx context.Context, platform, accountID, customerID string) ([]*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var hubs []*model.MessageHub
	if err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("platform = ? AND account_id = ? AND (sender_id = ? OR receiver_id = ?)",
			platform, accountID, customerID, customerID).
		Where(undeliveredOutboundCond, undeliveredOutboundArgs...).
		Order("sent_at DESC, id DESC").
		Limit(conversationContextLimit).
		Find(&hubs).Error; err != nil {
		return nil, err
	}
	return hubs, nil
}

func (r *MessageHubRepository) FindNullConversationIDRows(ctx context.Context) ([]model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var rows []model.MessageHub
	if err := r.db.WithContext(ctx).
		Where("conversation_id IS NULL OR conversation_id = ?", "").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *MessageHubRepository) UpdateConversationID(ctx context.Context, id uint, conversationID string) error {
	if r == nil || r.db == nil {
		return nil
	}
	return r.db.WithContext(ctx).
		Model(&model.MessageHub{}).
		Where("id = ?", id).
		Update("conversation_id", conversationID).Error
}

func (r *MessageHubRepository) FindConversationIDsMissingInbox(ctx context.Context) ([]string, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	var convIDs []string
	missingInbox := r.db.WithContext(ctx).
		Select("1").
		Table("inbox_conversations").
		Where("inbox_conversations.conversation_id = message_hub.conversation_id")
	err := r.db.WithContext(ctx).
		Table("message_hub").
		Distinct().
		Where("message_hub.conversation_id IS NOT NULL AND message_hub.conversation_id <> ''").
		Where("NOT EXISTS (?)", missingInbox).
		Pluck("conversation_id", &convIDs).Error
	if err != nil {
		return nil, err
	}
	return convIDs, nil
}

func (r *MessageHubRepository) FindLatestByConversation(ctx context.Context, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil {
		return nil, gorm.ErrRecordNotFound
	}
	if conversationID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var msg model.MessageHub
	if err := r.db.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order(hubNaturalOrder).
		First(&msg).Error; err != nil {
		return nil, err
	}
	return &msg, nil
}

func (r *MessageHubRepository) NormalizePollutedConversationIDs(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}

	const tsPat = "( 昨天 \\d{1,2}:\\d{2}| 今天 \\d{1,2}:\\d{2}| 前天 \\d{1,2}:\\d{2}| 明天 \\d{1,2}:\\d{2}" +
		"| 刚刚| 刚才| 前天| 大前天| 昨天| 今天| 明天| 周[一二三四五六日天]" +
		"| \\d+分钟前| \\d+小时前| \\d+天前" +
		"| \\d{4}/\\d{1,2}/\\d{1,2}| \\d{1,2}/\\d{1,2}| \\d{1,2}:\\d{2}" +
		"| 有新交易评价| 交易成功)$"
	res := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("conversation_id LIKE 'conv:%'").
		Where("conversation_id LIKE (sender_id || ' %') OR conversation_id LIKE (receiver_id || ' %')").
		Updates(map[string]any{
			"conversation_id": gorm.Expr(
				"regexp_replace(CASE "+
					"WHEN conversation_id LIKE (sender_id || ' %') THEN sender_id "+
					"WHEN conversation_id LIKE (receiver_id || ' %') THEN receiver_id "+
					"ELSE conversation_id END, ?, '', 'g')", tsPat),
		})
	return res.RowsAffected, res.Error
}

func (r *MessageHubRepository) NormalizePollutedTraceConversationIDs(ctx context.Context) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	const tsPat = "( 昨天 \\d{1,2}:\\d{2}| 今天 \\d{1,2}:\\d{2}| 前天 \\d{1,2}:\\d{2}| 明天 \\d{1,2}:\\d{2}" +
		"| 刚刚| 刚才| 前天| 大前天| 昨天| 今天| 明天| 周[一二三四五六日天]" +
		"| \\d+分钟前| \\d+小时前| \\d+天前" +
		"| \\d{4}/\\d{1,2}/\\d{1,2}| \\d{1,2}/\\d{1,2}| \\d{1,2}:\\d{2}" +
		"| 有新交易评价| 交易成功)$"
	res := r.db.WithContext(ctx).Table("message_trace").
		Where("conversation_id LIKE 'conv:% %'").
		Updates(map[string]any{
			"conversation_id": gorm.Expr("regexp_replace(conversation_id, ?, '', 'g')", tsPat),
		})
	return res.RowsAffected, res.Error
}

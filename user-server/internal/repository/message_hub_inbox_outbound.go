package repository

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// MaxOutboundPushAttempts 出站行的重推上界。一次认领成功 = 服务端把这一行交给桥端一次，
// 到界后该行落终态 failed、不再由任何取行路径给出。三条取行路径必须同口径，上界因此放在仓储。
const MaxOutboundPushAttempts = 20

func (r *MessageHubRepository) AckOutboundDeliveredBatch(ctx context.Context, channel, accountID string, msgIDs []string) (int64, error) {
	if r.db == nil || len(msgIDs) == 0 {
		return 0, nil
	}
	res := r.db.WithContext(ctx).
		Model(&model.MessageHub{}).
		Scopes(groupCodeScope(channel)).Where("account_id = ? AND direction = 'outbound' AND msg_id IN ? AND status IN ('pending','inflight')", accountID, msgIDs).
		Where(legacyOutboundAckPredicate).
		Update("status", model.BridgeAckStatusDelivered)
	return res.RowsAffected, res.Error
}

func (r *MessageHubRepository) AckOutboundDeliveredBatchReturning(ctx context.Context, channel, accountID string, msgIDs []string) (updatedIDs []string, affectedRows int64, err error) {
	if r.db == nil || len(msgIDs) == 0 {
		return nil, 0, nil
	}
	updatedIDs = make([]string, 0, len(msgIDs))
	// 事务内 FOR UPDATE 取号 + 条件更新，行锁保证取号与更新之间状态不被并发改写。
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Model(&model.MessageHub{}).
			Scopes(groupCodeScope(channel)).Where("account_id = ? AND direction = 'outbound' AND msg_id IN ? AND status IN ('pending','inflight')", accountID, msgIDs).
			Where(legacyOutboundAckPredicate).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Pluck("msg_id", &updatedIDs).Error; e != nil {
			return e
		}
		if len(updatedIDs) == 0 {
			affectedRows = 0
			return nil
		}
		res := tx.Model(&model.MessageHub{}).
			Scopes(groupCodeScope(channel)).Where("account_id = ? AND msg_id IN ? AND status IN ('pending','inflight')", accountID, updatedIDs).
			Where(legacyOutboundAckPredicate).
			Updates(map[string]any{"status": model.BridgeAckStatusDelivered, "sent_at": time.Now()})
		if res.Error != nil {
			return res.Error
		}
		affectedRows = res.RowsAffected
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return updatedIDs, affectedRows, nil
}

func exhaustOutbound(query *gorm.DB, cutoff time.Time) *gorm.DB {
	return query.Model(&model.MessageHub{}).
		Where(outboundDuePredicate, cutoff).
		Where("push_attempts >= ?", MaxOutboundPushAttempts).
		Where(outboundQueuePredicate("message_hub")).
		Updates(map[string]any{
			"status":     "failed",
			"push_error": pushExhaustedError,
			"claimed_at": nil,
		})
}

func reclaimUncommittedOutbound(query *gorm.DB, cutoff time.Time) *gorm.DB {
	return query.Model(&model.MessageHub{}).
		Where("status = 'inflight' AND claimed_at < ? AND push_attempts < ?", cutoff, MaxOutboundPushAttempts).
		Where(outboundDeliveryEligibilityPredicate("message_hub")).
		Updates(map[string]any{"status": "pending", "claimed_at": nil})
}

const pushStaleExpiredError = "outbound_stale_expired"

func (r *MessageHubRepository) ReclaimOutboundSweep(ctx context.Context, claimTimeout, staleAfter time.Duration) (reclaimed, exhausted, aged int64, err error) {
	if r == nil || r.db == nil || claimTimeout <= 0 {
		return 0, 0, 0, nil
	}
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	now := time.Now()
	claimCutoff := now.Add(-claimTimeout)
	aged, err = r.ReclaimCommittingOutbound(ctx, claimCutoff)
	if err != nil {
		return 0, 0, 0, err
	}

	res := exhaustOutbound(query, claimCutoff)
	if res.Error != nil {
		return 0, 0, 0, res.Error
	}
	exhausted = res.RowsAffected

	if staleAfter > 0 {
		staleCutoff := now.Add(-staleAfter)
		res = query.Model(&model.MessageHub{}).
			Where(outboundDuePredicate, claimCutoff).
			Where("created_at < ?", staleCutoff).
			Where(outboundQueuePredicate("message_hub")).
			Where("push_attempts < ?", MaxOutboundPushAttempts).
			Updates(map[string]any{
				"status":     "expired",
				"push_error": pushStaleExpiredError,
				"claimed_at": nil,
			})
		if res.Error != nil {
			return reclaimed, exhausted, 0, res.Error
		}
		aged += res.RowsAffected
	}
	res = reclaimUncommittedOutbound(query, claimCutoff)
	return res.RowsAffected, exhausted, aged, res.Error
}

// pushExhaustedError 写在行上的失败原因。刻意不带界数字：行上的 push_attempts 就是那个数。
const pushExhaustedError = "outbound_push_exhausted"

// pushAckUnknownError CH-37b 刀4（R2/R6）：详细 ack 落 unknown 终态时写在 push_error 上的
// 原因标记。push_error 在这一格充当「操作来源」痕迹：status='unknown' + push_error=
// 'ack_unknown' = 桥端 ack 报告结果不明（而非对账/回收写入）。
const pushAckUnknownError = "ack_unknown"

// pushReconciledUnknownPrefix CH-37b 刀4（R2/R6）：对账迁移在 push_error 上留的操作来源前缀，
// 完整值为 <prefix><operator>（operator 由 service 层强制非空）。status 是 delivered/failed
// 而 push_error 带本前缀 = 这行曾进 unknown、由人工/API 显式对账迁出。
const pushReconciledUnknownPrefix = "reconciled_unknown:"

// terminalAckUpdates 详细 ack 终态翻转的列值集：三态共用（delivered/failed/unknown）。
// sent_at 与桥端主动 ack failed 路径同口径照写（提交动作确实发生过）；unknown 额外写
// push_error=ack_unknown 记「结果不明」的来源（delivered/failed 不碰 push_error，
// 与既有二值行为逐字节一致）。
func terminalAckUpdates(terminalStatus string) map[string]any {
	upd := map[string]any{"status": terminalStatus, "sent_at": time.Now()}
	if terminalStatus == model.BridgeAckStatusUnknown {
		upd["push_error"] = pushAckUnknownError
	}
	return upd
}

// CountRecentOutboundClaims 统计某 (channel, account_id) 在 since 以来被认领下发的出站行数。
//
// 服务端下发限速兜底的计数口径（DeliverRateLimitPerMin，架构文档 §4.2 承诺的落地）：
// 认领即「交给桥端去发」，claimed_at 在 ack 翻转 delivered/unknown 时保留、仅超时回收清空，
// 因此 outbound 行 claimed_at > since 的集合 = 该窗口内真实交给桥端的次数（inflight+终态都算）。
// 只读 COUNT，不加锁不写库；限速判定本身在 service 层（可单测）。
func (r *MessageHubRepository) CountRecentOutboundClaims(ctx context.Context, channel, accountID string, since time.Time) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	var n int64
	err := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Scopes(groupCodeScope(channel)).Where("account_id = ? AND direction = 'outbound' AND claimed_at IS NOT NULL AND claimed_at > ?",
		accountID, since).
		Count(&n).Error
	return n, err
}

func (r *MessageHubRepository) ClaimPendingOutbound(ctx context.Context, channel, accountID string, limit int, claimTimeout time.Duration) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || limit <= 0 || claimTimeout <= 0 || channel == "" || accountID == "" {
		return nil, nil
	}
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return nil, err
	}
	query = query.Scopes(groupCodeScope(channel)).Where("account_id = ?", accountID).Session(&gorm.Session{})
	cutoff := time.Now().Add(-claimTimeout)

	if err := exhaustOutbound(query, cutoff).Error; err != nil {
		if r.deliveryPage {
			return nil, err
		}
		logger.Warnf("[ClaimPendingOutbound] 到界行升级终态失败（继续认领）: %v", err)
	}

	if err := reclaimUncommittedOutbound(query, cutoff).Error; err != nil {
		if r.deliveryPage {
			return nil, err
		}
		logger.Warnf("[ClaimPendingOutbound] 回收超时 inflight 失败（继续认领）: %v", err)
	}

	var claimed []model.MessageHub
	err = query.Transaction(func(tx *gorm.DB) error {
		pending := tx.Where("status = 'pending' AND push_attempts < ?", MaxOutboundPushAttempts).
			Where(outboundDeliveryEligibilityPredicate("message_hub")).Session(&gorm.Session{})
		var ids []uint
		if err := pending.Model(&model.MessageHub{}).Order("id ASC").Limit(limit).
			Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		return pending.Model(&claimed).Clauses(clause.Returning{}).Where("id IN ?", ids).
			Updates(reliableOutboundClaimUpdates()).Error
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(claimed, func(i, j int) bool { return claimed[i].ID < claimed[j].ID })
	return claimed, nil
}

func (r *MessageHubRepository) ClaimOutboundForPush(ctx context.Context, id uint64, claimTimeout time.Duration) (bool, error) {
	if r == nil || r.db == nil || id == 0 || claimTimeout <= 0 {
		return false, nil
	}
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return false, err
	}
	cutoff := time.Now().Add(-claimTimeout)
	res := query.Model(&model.MessageHub{}).
		Where("id = ? AND push_attempts < ?", id, MaxOutboundPushAttempts).
		Where(outboundDuePredicate, cutoff).
		Where(outboundDeliveryEligibilityPredicate("message_hub")).
		Updates(reliableOutboundClaimUpdates())
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

func (r *MessageHubRepository) FetchOutboundUndelivered(ctx context.Context, channel, accountID string, claimTimeout time.Duration, limit int) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || channel == "" || accountID == "" || claimTimeout <= 0 {
		return nil, nil
	}
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return nil, err
	}
	query = query.Scopes(groupCodeScope(channel)).Where("account_id = ?", accountID).Session(&gorm.Session{})
	if limit <= 0 || limit > 200 {
		limit = 200
	}
	cutoff := time.Now().Add(-claimTimeout)
	if err := exhaustOutbound(query, cutoff).Error; err != nil {
		if r.deliveryPage {
			return nil, err
		}
		logger.Warnf("[FetchOutboundUndelivered] 到界行升级终态失败（继续取待推）: %v", err)
	}
	var rows []model.MessageHub
	err = query.Where("push_attempts < ?", MaxOutboundPushAttempts).
		Where(outboundDeliveryEligibilityPredicate("message_hub")).
		Where(outboundDuePredicate, cutoff).
		Order("id ASC").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// PrevInboundCreatedAt 查询同会话、早于 beforeTime 的最近一条 inbound 创建时刻。
// 供自适应合并窗判定「客户是否在连发」用（2026-11-15 首响时延优化）：
// 上一条 inbound 距本条 < 合并窗 = 客户连发中 → 进窗合并；否则静默后首条 → 立即触发。
func (r *MessageHubRepository) PrevInboundCreatedAt(ctx context.Context, platform, accountID, conversationID string, beforeTime time.Time) (time.Time, error) {
	if r == nil || r.db == nil {
		return time.Time{}, nil
	}
	var row model.MessageHub
	err := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("account_id = ? AND conversation_id = ? AND direction = 'inbound' AND deleted_at IS NULL AND created_at < ?",
		accountID, conversationID, beforeTime).
		Order("id DESC").First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	return row.CreatedAt, nil
}

func (r *MessageHubRepository) ReviveSendFailedByConversation(ctx context.Context, platform, accountID, conversationID string) (int64, error) {
	if r == nil || r.db == nil || platform == "" || accountID == "" || conversationID == "" {
		return 0, nil
	}
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return 0, err
	}
	res := query.Model(&model.MessageHub{}).
		Scopes(groupCodeScope(platform)).Where("account_id = ? AND conversation_id = ? AND status = 'send_failed' AND claimed_at IS NULL",
		accountID, conversationID).
		Where("push_attempts < ?", MaxOutboundPushAttempts).
		Where(outboundDeliveryEligibilityPredicate("message_hub")).
		Updates(map[string]any{
			"status":     "pending",
			"push_error": "",
			"claimed_at": nil,
		})
	return res.RowsAffected, res.Error
}

func (r *MessageHubRepository) GetByMsgIDsInScope(ctx context.Context, platform, accountID string, msgIDs []string) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || len(msgIDs) == 0 || platform == "" || accountID == "" {
		return nil, nil
	}
	rows := make([]model.MessageHub, 0, len(msgIDs))
	err := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("account_id = ? AND direction = 'outbound' AND msg_id IN ?", accountID, msgIDs).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *MessageHubRepository) GetOutboundByCorrelationInScope(ctx context.Context, platform, accountID, conversationID, correlationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || platform == "" || accountID == "" || conversationID == "" || strings.TrimSpace(correlationID) == "" {
		return nil, nil
	}
	var rows []model.MessageHub
	err := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).
		Where("account_id = ? AND conversation_id = ? AND direction = 'outbound'", accountID, conversationID).
		Where("(right(msg_id, length(?) + 5) = '-out-' || ? OR COALESCE(NULLIF(extra, '')::jsonb->>'correlation_id', '') = ? OR COALESCE(NULLIF(extra, '')::jsonb->>'llm_correlation_id', '') = ?)",
			correlationID, correlationID, correlationID, correlationID).
		Order("id ASC").Limit(2).Find(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *MessageHubRepository) GetByMsgIDsInScopeWithConv(ctx context.Context, platform, accountID, conversationID string, msgIDs []string) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || len(msgIDs) == 0 || platform == "" || accountID == "" {
		return nil, nil
	}
	rows := make([]model.MessageHub, 0, len(msgIDs))
	q := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("account_id = ? AND direction = 'outbound' AND msg_id IN ?", accountID, msgIDs)
	if conversationID != "" {
		q = q.Where("conversation_id = ?", conversationID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *MessageHubRepository) GetOutboundByPlatformSenderContent(ctx context.Context, platform, senderName, content string) (*model.MessageHub, error) {
	return r.GetOutboundByPlatformSenderContentConv(ctx, platform, senderName, content, "")
}

// GetOutboundByPlatformSenderContentConv 同上但按 conversation_id 限定范围（包含匹配兜底必需）。
func (r *MessageHubRepository) GetOutboundByPlatformSenderContentConv(ctx context.Context, platform, senderName, content, conversationID string) (*model.MessageHub, error) {
	if r == nil || r.db == nil || platform == "" || content == "" {
		return nil, nil
	}
	var row model.MessageHub
	q := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("direction = 'outbound' AND content = ?", content).
		Where("(CASE WHEN sent_at > '2000-01-01'::timestamptz THEN sent_at ELSE created_at END) > now() - interval '2 hours'").
		Order("id DESC")
	if conversationID != "" {
		q = q.Where("conversation_id = ?", conversationID)
	}
	if senderName != "" {
		q = q.Where("(sender_name = ? OR sender_name = '' OR sender_name IS NULL)", senderName)
	}
	if err := q.First(&row).Error; err == nil {
		return &row, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	if conversationID == "" || len(content) < 20 {
		return nil, nil
	}
	var rows []model.MessageHub
	subQ := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("direction = 'outbound' AND conversation_id = ?", conversationID).
		Where("(CASE WHEN sent_at > '2000-01-01'::timestamptz THEN sent_at ELSE created_at END) > now() - interval '2 hours'").
		Where("length(content) >= 10").
		Order("id DESC").
		Limit(20)
	if err := subQ.Find(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		oc := rows[i].Content
		if len(oc) >= 10 && len(content) > len(oc) && strings.Contains(content, oc) {
			return &rows[i], nil
		}
	}
	return nil, nil
}

// ListRecentOutboundInConv 列出同会话近期 outbound（回环兜底检测用）。
// 仓储只按 sent_at 物理时间窗取候选行，内容归一化与变体比对在 service 层。
func (r *MessageHubRepository) ListRecentOutboundInConv(ctx context.Context, platform, accountID, conversationID string, since time.Time, limit int) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || platform == "" || conversationID == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var rows []model.MessageHub
	q := r.db.WithContext(ctx).
		Scopes(groupCodeScope(platform)).Where("direction = 'outbound' AND conversation_id = ?", conversationID).
		Where("sent_at > ?", since).
		Order("id DESC").
		Limit(limit)
	if accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	err := q.Find(&rows).Error
	return rows, err
}

func (r *MessageHubRepository) AckOutboundDeliveredBatchReturningWithStatus(
	ctx context.Context,
	channel, accountID, conversationID, terminalStatus string,
	msgIDs []string,
) (updatedIDs []string, affectedRows int64, err error) {
	if r.db == nil || len(msgIDs) == 0 {
		return nil, 0, nil
	}
	// CH-37b 刀4：terminalStatus 扩为三值（delivered/failed/unknown），词表收口到
	// model.IsBridgeAckTerminalStatus。unknown 走同一谓词（pending/inflight → 终态），
	// 差别仅在列值集（terminalAckUpdates：unknown 额外写 push_error=ack_unknown）。
	if !model.IsBridgeAckTerminalStatus(terminalStatus) {
		return nil, 0, fmt.Errorf("invalid terminal status: %q", terminalStatus)
	}
	updatedIDs = make([]string, 0, len(msgIDs))

	// 事务内 FOR UPDATE 取号 + 条件更新（与无状态版同构）
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		sel := tx.Model(&model.MessageHub{}).
			Scopes(groupCodeScope(channel)).Where("account_id = ? AND direction = 'outbound' AND msg_id IN ? AND status IN ('pending','inflight')",
			accountID, msgIDs).
			Where(legacyOutboundAckPredicate)
		if conversationID != "" {
			sel = sel.Where("conversation_id = ?", conversationID)
		}
		if e := sel.Clauses(clause.Locking{Strength: "UPDATE"}).Pluck("msg_id", &updatedIDs).Error; e != nil {
			return e
		}
		if len(updatedIDs) == 0 {
			affectedRows = 0
			return nil
		}
		upd := tx.Model(&model.MessageHub{}).
			Scopes(groupCodeScope(channel)).Where("account_id = ? AND msg_id IN ? AND status IN ('pending','inflight')",
			accountID, updatedIDs).
			Where(legacyOutboundAckPredicate)
		if conversationID != "" {
			upd = upd.Where("conversation_id = ?", conversationID)
		}
		res := upd.Updates(terminalAckUpdates(terminalStatus))
		if res.Error != nil {
			return res.Error
		}
		affectedRows = res.RowsAffected
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return updatedIDs, affectedRows, nil
}

func (r *MessageHubRepository) AckOutboundDeliveredBatchReturningWithStatusFenced(
	ctx context.Context,
	channel, accountID, conversationID, terminalStatus string,
	msgIDs []string,
	claimedAtByMsgID map[string]time.Time,
) (updatedIDs []string, affectedRows int64, err error) {
	if r.db == nil || len(msgIDs) == 0 || len(claimedAtByMsgID) == 0 {
		return nil, 0, nil
	}
	if !model.IsBridgeAckTerminalStatus(terminalStatus) {
		return nil, 0, fmt.Errorf("invalid terminal status: %q", terminalStatus)
	}
	leasePairs := make([]clause.Expression, 0, len(msgIDs))
	seenMessages := make(map[string]struct{}, len(msgIDs))
	for _, id := range msgIDs {
		lease, ok := claimedAtByMsgID[id]
		if !ok {
			continue
		}
		if _, dup := seenMessages[id]; dup {
			continue
		}
		seenMessages[id] = struct{}{}
		leasePairs = append(leasePairs, clause.Expr{SQL: "(msg_id = ? AND claimed_at = ?)", Vars: []any{id, lease}})
	}
	if len(leasePairs) == 0 {
		return nil, 0, nil
	}
	updatedIDs = make([]string, 0, len(msgIDs))

	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		sel := tx.Model(&model.MessageHub{}).
			Scopes(groupCodeScope(channel)).Where("account_id = ? AND direction = 'outbound' AND status = 'inflight'", accountID).
			Where(legacyOutboundAckPredicate).
			Where(clause.Or(leasePairs...))
		if conversationID != "" {
			sel = sel.Where("conversation_id = ?", conversationID)
		}
		if e := sel.Clauses(clause.Locking{Strength: "UPDATE"}).Pluck("msg_id", &updatedIDs).Error; e != nil {
			return e
		}
		if len(updatedIDs) == 0 {
			affectedRows = 0
			return nil
		}
		upd := tx.Model(&model.MessageHub{}).
			Scopes(groupCodeScope(channel)).Where("account_id = ? AND direction = 'outbound' AND msg_id IN ? AND status = 'inflight'", accountID, updatedIDs).
			Where(legacyOutboundAckPredicate).
			Where(clause.Or(leasePairs...))
		if conversationID != "" {
			upd = upd.Where("conversation_id = ?", conversationID)
		}
		res := upd.Updates(terminalAckUpdates(terminalStatus))
		if res.Error != nil {
			return res.Error
		}
		affectedRows = res.RowsAffected
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return updatedIDs, affectedRows, nil
}

// ReconcileUnknownOutbound CH-37b 刀4（R2/R6）对账出口：把 unknown 行**显式**迁移到
// delivered 或 failed（unknown 的唯一出路——永不自动重发，详见 model.BridgeAckStatusUnknown）。
//
// 谓词刻意收窄到 status='unknown'：与 ack/回收/exhaust 的取行集合零交集，因此
//   - 对账与迟到 ack 并发时二者互斥（ack 谓词 pending/inflight 匹配不到 unknown 行）；
//   - 两个对账并发时 PG 行锁 + WHERE status='unknown' 重评保证单胜者（败者 0 行）。
//
// 操作来源痕迹：push_error 写 'reconciled_unknown:<operator>'（operator 由 service 层强制
// 非空；本层再兜一道）。sent_at/claimed_at 不动：unknown 翻入时已盖 sent_at，行已是终态，
// 重盖只会抹掉「何时变成结果不明」的现场。租户作用域依赖隔离 callback（on 模式下 ctx
// 未绑租户即 fail-closed 拒绝），与仓内其余 message_hub 写路径同口径。
func (r *MessageHubRepository) ReconcileUnknownOutbound(ctx context.Context, channel, accountID string, ids []uint, target, operator string) (int64, error) {
	if r == nil || r.db == nil || len(ids) == 0 {
		return 0, nil
	}
	// 对账目标只许 delivered/failed：unknown→unknown 无意义，其余值一律拒绝。
	if target != model.BridgeAckStatusDelivered && target != model.BridgeAckStatusFailed {
		return 0, fmt.Errorf("invalid reconcile target: %q (must be delivered or failed)", target)
	}
	if strings.TrimSpace(operator) == "" {
		return 0, errors.New("reconcile operator required: 对账必须留操作来源")
	}
	trace := pushReconciledUnknownPrefix + operator
	// push_error varchar(200)：按 rune 边界截断 operator，保住前缀可辨识且不产生非法 UTF-8。
	trace = truncateUTF8Safe(trace, 200)
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return 0, err
	}
	res := query.Model(&model.MessageHub{}).
		Scopes(groupCodeScope(channel)).Where("account_id = ? AND id IN ? AND status = ?",
		accountID, ids, model.BridgeAckStatusUnknown).
		Updates(map[string]any{"status": target, "push_error": trace})
	return res.RowsAffected, res.Error
}

// CountOutboundUnknown CH-37b 刀4（R2/R6）：unknown 行数计量（对账入口的待办读数）。
// channel/accountID 传空串 = 不按该维过滤（全局口径）；租户作用域同上依赖隔离 callback。
func (r *MessageHubRepository) CountOutboundUnknown(ctx context.Context, channel, accountID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, nil
	}
	q := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("direction = 'outbound' AND status = ?", model.BridgeAckStatusUnknown)
	if channel != "" {
		q = applyGroupCodeScope(q, channel)
	}
	if accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	var n int64
	err := q.Count(&n).Error
	return n, err
}

// OutboundUnknownRow unknown 对账管理面的行视图（CH-37b 刀5）：只暴露对账需要的字段，
// 不整行返回——content 等大字段与客户侧消息体对管理动作无用且可能含 PII。
type OutboundUnknownRow struct {
	ID             uint       `json:"id"`
	Platform       string     `json:"platform"`
	AccountID      string     `json:"account_id"`
	ConversationID string     `json:"conversation_id"`
	MsgID          string     `json:"msg_id"`
	Status         string     `json:"status"`
	PushError      string     `json:"push_error"`
	PushAttempts   int        `json:"push_attempts"`
	CreatedAt      time.Time  `json:"created_at"`
	SentAt         *time.Time `json:"sent_at"`
}

// ListOutboundUnknown CH-37b 刀5：unknown 行清单（对账入口的待办读数，与
// CountOutboundUnknown 同谓词同作用域）。id 游标升序分页——对账操作按行 id 定位，
// 稳定排序保证翻页不重不漏。channel/accountID 传空串 = 不按该维过滤（全局口径）；
// 租户作用域同 CountOutboundUnknown 依赖隔离 callback。limit<=0 用默认 50，上界 200
// （管理读口不承载全量导出）。
func (r *MessageHubRepository) ListOutboundUnknown(ctx context.Context, channel, accountID string, limit, offset int) ([]OutboundUnknownRow, error) {
	if r == nil || r.db == nil {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	q := r.db.WithContext(ctx).Model(&model.MessageHub{}).
		Where("direction = 'outbound' AND status = ?", model.BridgeAckStatusUnknown).
		Select("id, group_code AS platform, account_id, conversation_id, msg_id, status, push_error, push_attempts, created_at, sent_at").
		Order("id ASC").
		Limit(limit).Offset(offset)
	if channel != "" {
		q = applyGroupCodeScope(q, channel)
	}
	if accountID != "" {
		q = q.Where("account_id = ?", accountID)
	}
	rows := make([]OutboundUnknownRow, 0, limit)
	err := q.Scan(&rows).Error
	return rows, err
}

func (r *MessageHubRepository) AnyExistsByMsgIDs(ctx context.Context, channel string, msgIDs []string) (map[string]bool, error) {
	if r == nil || r.db == nil || len(msgIDs) == 0 || channel == "" {
		return map[string]bool{}, nil
	}
	out := make(map[string]bool, len(msgIDs))
	for _, id := range msgIDs {
		out[id] = false
	}
	type idRow struct {
		MsgID string `gorm:"column:msg_id"`
	}
	var rows []idRow
	err := r.db.WithContext(ctx).
		Model(&model.MessageHub{}).
		Select("DISTINCT msg_id").
		Scopes(groupCodeScope(channel)).Where("msg_id IN ?", msgIDs).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.MsgID] = true
	}
	return out, nil
}

func (r *MessageHubRepository) FetchOutboundSince(ctx context.Context, channel, accountID string, sinceID uint64, limit int) ([]model.MessageHub, error) {
	if r == nil || r.db == nil || channel == "" || accountID == "" {
		return nil, nil
	}
	query, err := r.outboundDeliveryQuery(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	var rows []model.MessageHub
	q := query.Scopes(groupCodeScope(channel)).Where("account_id = ?", accountID).
		Where("status = 'pending' AND push_attempts < ?", MaxOutboundPushAttempts).
		Where(outboundDeliveryEligibilityPredicate("message_hub"))
	if sinceID > 0 {
		q = q.Where("id > ?", sinceID)
	}
	q = q.Order("id ASC").Limit(limit)
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

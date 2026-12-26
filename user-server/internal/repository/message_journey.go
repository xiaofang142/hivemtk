package repository

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

type JourneyReplyCounts struct {
	Generated int64
	HandedOff int64
	Confirmed int64
	Failed    int64
	Unknown   int64
	Skipped   int64
	AvgMs     int64
}

type MessageJourneyRepository interface {
	Sources(ctx context.Context, since time.Time) ([]model.JourneyChannelSource, error)
	BusSummary(ctx context.Context, since time.Time) (inbound, eligible, noReceipt int64, err error)
	ReplySummary(ctx context.Context, since time.Time) (JourneyReplyCounts, error)
	DiscoverySummary(ctx context.Context, since time.Time) (judged, matched, backlog int64, reasons []model.JourneyReasonCount, err error)
	ClueSummary(ctx context.Context, since time.Time) (created int64, falsePositive int64, feedbacked int64, err error)
	NotifySummary(ctx context.Context, since time.Time) (sent, delivered int64, err error)
	PipelineStuck(ctx context.Context, since time.Time) (stuck int64, err error)
	QualityMetricsSnapshot(ctx context.Context, since, asOf time.Time) (*model.AgentQualityMetricsSnapshot, error)
}

type messageJourneyRepo struct {
	db *gorm.DB
}

// NewMessageJourneyRepository 构造仓储；db 为 nil 返回 nil（调用方按 repo==nil 判未装配）。
func NewMessageJourneyRepository(db *gorm.DB) MessageJourneyRepository {
	if db == nil {
		return nil
	}
	return &messageJourneyRepo{db: db}
}

// scoped 给查询补显式租户条件。多租户缺租户 fail-closed。
func (r *messageJourneyRepo) scoped(ctx context.Context) (*gorm.DB, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("message journey repository unavailable")
	}
	tid, ok := tenant.FromContext(ctx)
	if !ok || tid == 0 {
		if tenant.IsMultiTenant() {
			return nil, ErrLeadTenantRequired
		}
		tid = tenant.DefaultTenantID
	}
	return r.db.WithContext(ctx).Where("tenant_id = ?", tid), nil
}

// Sources 按「链路 × 平台」统计真接入量。
//
// bus 用 message_hub.extra 里的 sagex/bridge 标记反推：这两条是历史上报链，
// 各自在 extra 里打了自己的标记（ctx.sagex / bridge），比按平台猜更准。
func (r *messageJourneyRepo) Sources(ctx context.Context, since time.Time) ([]model.JourneyChannelSource, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return nil, err
	}
	var rows []model.JourneyChannelSource
	err = q.Table("message_hub").
		Select(`CASE
			WHEN extra LIKE '%"ctx.sagex":true%' OR extra LIKE '%"sagex":true%' THEN 'sagex'
			WHEN extra LIKE '%"bridge":true%' THEN 'bridge'
			WHEN group_code = 'web' THEN 'web_embed'
			ELSE 'webhook' END AS bus,
		group_code AS platform,
		COALESCE(SUM(CASE WHEN direction='inbound' THEN 1 ELSE 0 END),0) AS inbound,
		COALESCE(SUM(CASE WHEN direction='outbound' THEN 1 ELSE 0 END),0) AS outbound,
		COALESCE(SUM(CASE WHEN direction='inbound' AND (
			extra LIKE '%"analysis_eligible":true%' OR bridge_lead_eligible) THEN 1 ELSE 0 END),0) AS eligible,
		COALESCE(MAX(EXTRACT(EPOCH FROM created_at))::bigint,0) AS last_seen_at`).
		Where("created_at >= ?", since).
		Group("bus, group_code").
		Order("bus asc, group_code asc").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// BusSummary 总线读数：入站落库数、可分析条数、没有分析收据的条数。
//
// 「没有收据」才是总线这一段的真实缺口：消息进来了、也被标记为可分析，
// 但分析收据没建出来（入队失败），后面的 worker 永远看不到它。
// 不能用「status 未了结」当缺口 —— 入站 status 恒为 received，
// 那样会把全部消息算成卡住（实测 3705/3980，纯属噪声）。
func (r *messageJourneyRepo) BusSummary(ctx context.Context, since time.Time) (inbound, eligible, noReceipt int64, err error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	var row struct {
		Inbound   int64
		Eligible  int64
		NoReceipt int64
	}
	err = q.Table("message_hub AS mh").
		Select(`COALESCE(SUM(CASE WHEN direction='inbound' THEN 1 ELSE 0 END),0) AS inbound,
			COALESCE(SUM(CASE WHEN direction='inbound' AND (
				extra LIKE '%"analysis_eligible":true%' OR bridge_lead_eligible) THEN 1 ELSE 0 END),0) AS eligible,
			COALESCE(SUM(CASE WHEN direction='inbound' AND (
				extra LIKE '%"analysis_eligible":true%' OR bridge_lead_eligible)
				AND NOT EXISTS (SELECT 1 FROM lead_analysis_receipts r
					WHERE r.tenant_id = mh.tenant_id AND r.hub_id = mh.id) THEN 1 ELSE 0 END),0) AS no_receipt`).
		Where("mh.created_at >= ?", since).
		Scan(&row).Error
	if err != nil {
		return 0, 0, 0, err
	}
	return row.Inbound, row.Eligible, row.NoReceipt, nil
}

// ReplySummary 自动回复读数：生成条数、真正送达条数、平均端到端耗时。
//
// 「送达」只认 status='delivered'：pending/send_failed/failed 都是没送出去，
// 把它们算进成功会让「回复全失败」显示成 100% 成功率。
// 耗时用 GREATEST 兜住 sent_at 早于 created_at 的脏数据（负值会让平均值失去意义）。
func (r *messageJourneyRepo) ReplySummary(ctx context.Context, since time.Time) (JourneyReplyCounts, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return JourneyReplyCounts{}, err
	}
	var row JourneyReplyCounts
	err = q.Table("reply_dispatch_decisions").
		Select(`COALESCE(SUM(CASE WHEN decision = 'authorized' AND delivery_status = 'generated' THEN 1 ELSE 0 END), 0) AS generated,
			COALESCE(SUM(CASE WHEN decision = 'handed_off' AND delivery_status IN ('handed_off', 'accepted', 'sent') THEN 1 ELSE 0 END), 0) AS handed_off,
			COALESCE(SUM(CASE WHEN decision = 'confirmed' AND delivery_status = 'confirmed' THEN 1 ELSE 0 END), 0) AS confirmed,
			COALESCE(SUM(CASE WHEN delivery_status = 'failed' THEN 1 ELSE 0 END), 0) AS failed,
			COALESCE(SUM(CASE WHEN delivery_status = 'unknown' THEN 1 ELSE 0 END), 0) AS unknown`).
		Where("created_at >= ?", since).
		Scan(&row).Error
	if err != nil {
		return JourneyReplyCounts{}, err
	}
	directQuery, err := r.scoped(ctx)
	if err != nil {
		return JourneyReplyCounts{}, err
	}
	var directRow JourneyReplyCounts
	err = directQuery.Table("message_hub AS direct").
		Select(`COALESCE(SUM(CASE WHEN direct.status = 'delivered' THEN 1 ELSE 0 END), 0) AS confirmed,
			COALESCE(SUM(CASE WHEN direct.status IN ('failed', 'send_failed', 'expired') THEN 1 ELSE 0 END), 0) AS failed,
			COALESCE(SUM(CASE WHEN direct.status = 'unknown' THEN 1 ELSE 0 END), 0) AS unknown,
			COALESCE(SUM(CASE WHEN direct.status NOT IN ('delivered', 'failed', 'send_failed', 'expired', 'unknown') THEN 1 ELSE 0 END), 0) AS generated`).
		Where(`direct.created_at >= ? AND direct.direction = 'outbound' AND direct.is_ai_reply
			AND direct.extra ~ '"origin"[[:space:]]*:[[:space:]]*"ai"'
			AND direct.extra ~ '"scenario"[[:space:]]*:[[:space:]]*"auto_reply"'
			AND NOT EXISTS (SELECT 1 FROM reply_dispatch_decisions AS recorded WHERE recorded.tenant_id = direct.tenant_id AND recorded.outbound_hub_id = direct.id)`, since).
		Scan(&directRow).Error
	if err != nil {
		return JourneyReplyCounts{}, err
	}
	row.Generated += directRow.Generated
	row.Confirmed += directRow.Confirmed
	row.Failed += directRow.Failed
	row.Unknown += directRow.Unknown
	traceQuery, err := r.scoped(ctx)
	if err != nil {
		return JourneyReplyCounts{}, err
	}
	if err := traceQuery.Table("message_trace").
		Where("created_at >= ? AND node = ? AND status = ? AND COALESCE(output::jsonb->>'outcome', '') = 'skipped' AND COALESCE(output::jsonb->>'reason', '') IN ('group_not_authorized', 'group_identity_unknown', 'no_actionable_request', 'clarification_already_sent', 'reply_paused', 'reply_binding_changed')", since, "ai_trigger_decision", "skipped").
		Count(&row.Skipped).Error; err != nil {
		return JourneyReplyCounts{}, err
	}
	averageQuery, err := r.scoped(ctx)
	if err != nil {
		return JourneyReplyCounts{}, err
	}
	err = averageQuery.Table("message_hub AS outbound").
		Select("COALESCE(AVG(EXTRACT(EPOCH FROM GREATEST(outbound.sent_at - outbound.created_at, interval '0')) * 1000), 0)::bigint").
		Where(`outbound.created_at >= ? AND outbound.direction = 'outbound' AND outbound.is_ai_reply AND outbound.status = 'delivered'
			AND (
				(outbound.extra ~ '"origin"[[:space:]]*:[[:space:]]*"ai"'
					AND outbound.extra ~ '"scenario"[[:space:]]*:[[:space:]]*"auto_reply"'
					AND NOT EXISTS (SELECT 1 FROM reply_dispatch_decisions AS direct_record WHERE direct_record.tenant_id = outbound.tenant_id AND direct_record.outbound_hub_id = outbound.id))
				OR EXISTS (SELECT 1 FROM reply_dispatch_decisions AS confirmed_record WHERE confirmed_record.tenant_id = outbound.tenant_id AND confirmed_record.outbound_hub_id = outbound.id AND confirmed_record.decision = 'confirmed' AND confirmed_record.delivery_status = 'confirmed')
			)`, since).
		Scan(&row.AvgMs).Error
	return row, err
}

// DiscoverySummary 线索判定读数：判了多少、命中多少、还剩多少没判完，以及卡在哪一步。
//
// 「卡住」读分析收据（pending/frozen），不是读 cycle 状态：收据是「一条消息
// 要不要分析、分析到哪一步」的唯一凭据，cycle 只是其中一次的租约记录。
// 混用会把「排队的消息」和「重试中的周期」重复计数。
func (r *messageJourneyRepo) DiscoverySummary(ctx context.Context, since time.Time) (judged, matched, backlog int64, reasons []model.JourneyReasonCount, err error) {
	// 三次查询各自开新 Chain：GORM 的 *gorm.DB 是链式构造器，复用同一个
	// 变量会不断叠加 Table/Where（第二次查询会带上第一次的 created_at 条件，
	// 第三次再叠一次）。表现为「明明有 3900 条积压，Scan 回来是空」。
	judgements, err := r.scoped(ctx)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	var row struct {
		Judged  int64
		Matched int64
	}
	err = judgements.Table("lead_mining_judgements").
		Select(`COUNT(*) AS judged,
			COALESCE(SUM(CASE WHEN matched THEN 1 ELSE 0 END),0) AS matched`).
		Where("created_at >= ?", since).
		Scan(&row).Error
	if err != nil {
		return 0, 0, 0, nil, err
	}
	// 「卡在哪一步」分两处读，各自回答不同问题：
	//   1) 收据 pending/frozen：消息已入队但没判完（吞吐/租约）；
	//   2) 周期 failed 的 abandoned_reason：判定跑过但失败了（真实故障）。
	// 只读其中一处都会漏掉另一半，把「排队中」和「跑失败」混成一个数。
	var backlogRows []model.JourneyReasonCount
	receipts, err := r.scoped(ctx)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	if receiptErr := receipts.Table("lead_analysis_receipts").
		Select(`state AS reason, COUNT(*) AS count`).
		Where("state IN ('pending','frozen')").
		Group("state").
		Order("COUNT(*) DESC").
		Scan(&backlogRows).Error; receiptErr != nil {
		backlogRows = nil
	}
	var abandonedRows []model.JourneyReasonCount
	cycles, err := r.scoped(ctx)
	if err != nil {
		return 0, 0, 0, nil, err
	}
	// GROUP BY 也必须写完整表达式：`abandoned_reason` 只是别名，PostgreSQL
	// 不接受在 GROUP BY 里引用被 COALESCE 包裹过的别名。
	const abandonedReasonExpr = `COALESCE(NULLIF(result_json->>'abandoned_reason',''), 'unknown')`
	if abandonedErr := cycles.Table("lead_analysis_cycles").
		Select(abandonedReasonExpr + ` AS reason, COUNT(*) AS count`).
		Where("status = 'failed'").
		Group(abandonedReasonExpr).
		Order("COUNT(*) DESC").
		Limit(5).
		Scan(&abandonedRows).Error; abandonedErr != nil {
		abandonedRows = nil
	}
	backlogRows = append(backlogRows, abandonedRows...)
	for _, rr := range backlogRows {
		backlog += rr.Count
	}
	return row.Judged, row.Matched, backlog, backlogRows, nil
}

// ClueSummary 线索产出与反馈读数。
func (r *messageJourneyRepo) ClueSummary(ctx context.Context, since time.Time) (created int64, falsePositive int64, feedbacked int64, err error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	var row struct {
		Created       int64
		FalsePositive int64
		Feedbacked    int64
	}
	err = q.Table("clues").
		Select(`COUNT(*) AS created,
			COALESCE(SUM(CASE WHEN feedback_status='false_positive' THEN 1 ELSE 0 END),0) AS false_positive,
			COALESCE(SUM(CASE WHEN feedback_status IN ('false_positive','valid') THEN 1 ELSE 0 END),0) AS feedbacked`).
		Where("create_time >= ?", since.Unix()).
		Scan(&row).Error
	if err != nil {
		return 0, 0, 0, err
	}
	return row.Created, row.FalsePositive, row.Feedbacked, nil
}

// NotifySummary 通知读数：入了多少 outbox、真送达多少。
func (r *messageJourneyRepo) NotifySummary(ctx context.Context, since time.Time) (sent, delivered int64, err error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return 0, 0, err
	}
	var row struct {
		Sent      int64
		Delivered int64
	}
	err = q.Table("lead_notify_outbox").
		Select(`COUNT(*) AS sent,
			COALESCE(SUM(CASE WHEN status='delivered' THEN 1 ELSE 0 END),0) AS delivered`).
		Where("created_at >= ?", since).
		Scan(&row).Error
	if err != nil {
		return 0, 0, err
	}
	return row.Sent, row.Delivered, nil
}

// PipelineStuck 尚未完成效果结算的分析周期数（真正的「卡住」）。
func (r *messageJourneyRepo) PipelineStuck(ctx context.Context, since time.Time) (int64, error) {
	q, err := r.scoped(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = q.Table("lead_analysis_cycles").
		Where("created_at >= ? AND status NOT IN ('completed','done','finished','abandoned')", since).
		Count(&count).Error
	return count, err
}

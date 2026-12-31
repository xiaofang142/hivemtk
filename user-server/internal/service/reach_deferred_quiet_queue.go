// reach_deferred_quiet_queue.go 主动触达延迟出站的持久队列（D02）
//
// 替代 MemoryQuietHoursQueue 的生产路径：命中 quiet hours / 合规静默时把完整
// 发送意图落 reach_deferred_outbound，进程重启不丢队；到期 worker 按原意图
// 经原发送管线重发（带 bypass 标记，避免重发时再次判延产生重复行）。
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"hivemtk-user/internal/model"
	_db "hivemtk-user/internal/pkg/db"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
)

// quietHoursBypassCtxKey 重发链路的 quiet 豁免标记
type quietHoursBypassCtxKey struct{}

// WithQuietHoursBypass 给 ctx 打上豁免标记：延迟队列 worker 的重发不再过
// quiet/compliance 判延（这条消息已经等到窗口放开才重发，再判延会无限自旋）。
func WithQuietHoursBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, quietHoursBypassCtxKey{}, true)
}

func quietHoursBypassed(ctx context.Context) bool {
	v, _ := ctx.Value(quietHoursBypassCtxKey{}).(bool)
	return v
}

// quietDeferredMaxAttempts 重发失败上限（达到后判 failed，原因留 last_error）
const quietDeferredMaxAttempts = 3

// PersistentQuietHoursQueue 持久 quiet 延迟队列（实现 SendQuietHoursDeferer）。
type PersistentQuietHoursQueue struct {
	repo *repository.ReachDeferredOutboundRepository
	// quota 系统侧配额释放（FA-08）：取消/耗尽失败时返还仍处 reserved 的预占。
	quota SystemQuotaReleaser

	// mu 保护 worker 生命周期状态（Start/Stop/Running）。started 用 mutex 而不是
	// atomic：Stop 要把 cancel/done/started 作为一个整体读改写，拆成多个原子量
	// 会出现"看到新 cancel 但读到旧 done"的窗口。
	mu      sync.Mutex
	started bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// SetQuotaReleaser 注入系统侧释放器（装配点调用；nil=不参与配额结算）。
func (q *PersistentQuietHoursQueue) SetQuotaReleaser(r SystemQuotaReleaser) {
	q.quota = r
}

// deferredIntentID 从快照里还原配额意图键（管线预占时写入 metadata）。
func deferredIntentID(rec *model.ReachDeferredOutbound) string {
	if rec == nil || len(rec.RequestJSON) == 0 {
		return ""
	}
	raw, err := json.Marshal(rec.RequestJSON)
	if err != nil {
		return ""
	}
	var snapshot struct {
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return ""
	}
	intent, _ := snapshot.Metadata["action_intent_id"].(string)
	return intent
}

func releaseAfterDeferredFailure(markFailed func() error, release func()) error {
	if err := markFailed(); err != nil {
		return err
	}
	release()
	return nil
}

// releaseReservedQuota 尽力释放仍处 reserved 的预占；失败只留日志不阻断业务路径
// （取消动作本身已成功，返额失败走对账）。
func (q *PersistentQuietHoursQueue) releaseReservedQuota(ctx context.Context, rec *model.ReachDeferredOutbound, scene string) {
	if q.quota == nil {
		return
	}
	intent := deferredIntentID(rec)
	if intent == "" {
		return
	}
	if err := q.quota.ReleaseReservedIntent(ctx, intent); err != nil {
		logger.Warnf("[R-4] 延迟出站 %d %s 释放配额失败 intent=%s: %v", rec.ID, scene, intent, err)
	}
}

// NewPersistentQuietHoursQueue 构造
func NewPersistentQuietHoursQueue(repo *repository.ReachDeferredOutboundRepository) *PersistentQuietHoursQueue {
	return &PersistentQuietHoursQueue{repo: repo}
}

// Defer 实现 SendQuietHoursDeferer：完整发送意图落库，返回持久 job id。
// job id 写进 req.Metadata["deferred_job_id"]（接口保持 error 单返回值，历史实现不破坏）。
func (q *PersistentQuietHoursQueue) Defer(ctx context.Context, req *ReachSendRequest, sendAt time.Time) error {
	if q.repo == nil {
		return repository.ErrReachDeferredUnavailable
	}
	if req == nil {
		return errNilReachSendRequest
	}
	purpose := model.DeferredReachPurposeQuietHours
	if req.Metadata != nil {
		if p, ok := req.Metadata["defer_purpose"]; ok && p == model.DeferredReachPurposeCompliance {
			purpose = model.DeferredReachPurposeCompliance
		}
	}
	reqJSON, err := json.Marshal(req)
	if err != nil {
		return err
	}
	var snapshot model.JSONMap
	if err := json.Unmarshal(reqJSON, &snapshot); err != nil {
		return err
	}
	rec := &model.ReachDeferredOutbound{
		GroupCode:   req.GroupCode,
		AccountID:   req.AccountID,
		RecipientID: req.RecipientID,
		CustomerID:  req.CustomerID,
		OperatorID:  req.OperatorID,
		Purpose:     purpose,
		RequestJSON: snapshot,
		SendAt:      sendAt,
		Status:      model.DeferredReachStatusPending,
	}
	if err := q.repo.CreatePending(ctx, rec); err != nil {
		return err
	}
	if req.Metadata == nil {
		req.Metadata = map[string]string{}
	}
	req.Metadata["deferred_job_id"] = strconv.FormatUint(uint64(rec.ID), 10)
	logger.Warnf("[R-4] 触达命中静默窗口，已持久化延迟出站 job=%d channel=%s recipient=%s send_at=%s",
		rec.ID, req.Channel, req.RecipientID, sendAt.Format(time.RFC3339))
	return nil
}

// Start 启动到期重发 worker：认领（租约+token）→ 原管线重发（bypass quiet）→
// 成功 sent / 失败退避改排 / 次数用尽 failed；租约过期的 sending 行转 unknown 待人工核对。
func (q *PersistentQuietHoursQueue) Start(ctx context.Context, pipeline SendPipeline) {
	q.mu.Lock()
	if q.started {
		q.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	q.started = true
	q.cancel = cancel
	q.done = done
	q.mu.Unlock()

	utils.SafeGo(runCtx, "reach_send_pipeline.quiet_hours_persistent_queue", func(ctx context.Context) {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			// S-1（SaaS 走查）：本 worker 由装配层用 context.Background() 启动，
			// 没有租户上下文；多租户模式下 reach_deferred_outbound 的任意查询都会被
			// 租户回调拒绝（"需要租户上下文但 ctx 未绑定"），后果是到期延迟消息永远
			// 认领不到——日志每轮刷两行错误，功能却是彻底不生效。
			// 后台任务统一经 tenant.Fanout 进入：off 模式退化为默认租户单次执行，
			// on 模式逐活跃租户执行，回调内的 GORM 访问自动获得租户隔离。
			if _, err := tenant.Fanout(ctx, nil, func(tctx context.Context, _ uint) (int64, error) {
				q.dispatchDue(tctx, pipeline)
				return 0, nil
			}); err != nil {
				logger.Errorf("[R-4] 延迟出站派发失败: %v", err)
			}
		}
	})
}

// Stop 停止到期重发 worker 并等待它退出（F-S040-02）。
//
// ctx 只约束**等待**：取消后 worker 在下一次 select 就会返回；ctx 到期仍未退出
// 则返回 ctx.Err()，调用方（main 的退出序列）可以继续关库，而不是被一个卡在
// 慢查询上的 tick 无限拖住。可重复调用：第一次之后的调用直接返回 nil。
func (q *PersistentQuietHoursQueue) Stop(ctx context.Context) error {
	q.mu.Lock()
	cancel, done := q.cancel, q.done
	q.mu.Unlock()
	if cancel == nil {
		return nil
	}
	cancel()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-done:
		q.mu.Lock()
		if q.done == done {
			q.started = false
			q.cancel = nil
			q.done = nil
		}
		q.mu.Unlock()
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Running 报告 worker 是否在运行（测试/观测用）。
func (q *PersistentQuietHoursQueue) Running() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.started
}

// dispatchDue 单轮派发（导出为包内可测）
func (q *PersistentQuietHoursQueue) dispatchDue(ctx context.Context, pipeline SendPipeline) {
	now := time.Now()
	q.recoverExpiredLeases(ctx, now)

	picked, err := q.repo.PickDueForUpdate(ctx, now, 100)
	if err != nil {
		logger.Errorf("[R-4] 延迟出站认领失败: %v", err)
		return
	}
	for i := range picked {
		q.replayOne(ctx, pipeline, &picked[i])
	}
}

// replayOne 重发一条到期记录：按原意图进原管线，bypass 静默判延。
func (q *PersistentQuietHoursQueue) replayOne(ctx context.Context, pipeline SendPipeline, rec *model.ReachDeferredOutbound) {
	var req ReachSendRequest
	if len(rec.RequestJSON) > 0 {
		raw, err := json.Marshal(rec.RequestJSON)
		if err == nil {
			err = json.Unmarshal(raw, &req)
		}
		if err != nil {
			// 快照坏了重发无意义：落 failed 让人工看原因。
			if ferr := releaseAfterDeferredFailure(
				func() error {
					return q.repo.MarkFailed(ctx, rec.ID, rec.ClaimToken, "发送意图快照损坏: "+err.Error())
				},
				func() { q.releaseReservedQuota(ctx, rec, "快照损坏") },
			); ferr != nil {
				logger.Errorf("[R-4] 延迟出站 %d 快照损坏且终态回写失败: %v", rec.ID, ferr)
			}
			return
		}
	}
	resp := pipeline.Send(WithQuietHoursBypass(ctx), &req)
	switch {
	case resp.OutcomeUnknown:
		if err := q.repo.MarkSendingUnknown(ctx, rec.ID, rec.ClaimToken, resp.Error); err != nil {
			logger.Errorf("延迟出站 %d 转 unknown 失败: %v", rec.ID, err)
		}
	case resp.Success:
		if err := q.repo.MarkSent(ctx, rec.ID, rec.ClaimToken, time.Now()); err != nil {
			logger.Errorf("[R-4] 延迟出站 %d sent 回写失败: %v", rec.ID, err)
		}
	case resp.Deferred:
		// 兜底：bypass 生效时不应出现；出现（如 bypass 丢失）按改期处理，不重复入队。
		next := resp.DeferredAt
		if next.IsZero() {
			next = time.Now().Add(time.Minute)
		}
		if err := q.repo.ReschedulePending(ctx, rec.ID, rec.ClaimToken, next); err != nil {
			logger.Errorf("[R-4] 延迟出站 %d 改期失败: %v", rec.ID, err)
		}
	default:
		reason := resp.Error
		if reason == "" {
			reason = "重发未成功且无错误信息"
		}
		attempts := rec.Attempts + 1
		if attempts >= quietDeferredMaxAttempts {
			if err := releaseAfterDeferredFailure(
				func() error { return q.repo.MarkFailed(ctx, rec.ID, rec.ClaimToken, reason) },
				func() { q.releaseReservedQuota(ctx, rec, "耗尽失败") },
			); err != nil {
				logger.Errorf("[R-4] 延迟出站 %d failed 回写失败: %v", rec.ID, err)
			}
			logger.Warnf("[R-4] 延迟出站 %d 重发 %d 次仍失败，判 failed: %s", rec.ID, attempts, reason)
			return
		}
		next := nextDeferredRetryAt(time.Now())
		if err := q.repo.ScheduleRetry(ctx, rec.ID, rec.ClaimToken, next, reason); err != nil {
			logger.Errorf("[R-4] 延迟出站 %d 改排失败: %v", rec.ID, err)
		}
	}
}

// recoverExpiredLeases 租约过期的 sending 行转 unknown（不自动重发，防对客户双发）。
func (q *PersistentQuietHoursQueue) recoverExpiredLeases(ctx context.Context, now time.Time) {
	expired, err := q.repo.ListExpiredLeaseSending(ctx, now, 100)
	if err != nil {
		logger.Errorf("[R-4] 延迟出站租约过期行查询失败: %v", err)
		return
	}
	for i := range expired {
		if err := q.repo.MarkSendingUnknown(ctx, expired[i].ID, expired[i].ClaimToken, "重发租约过期，外部结果未知"); err != nil {
			logger.Errorf("[R-4] 延迟出站 %d 转 unknown 失败: %v", expired[i].ID, err)
		}
	}
}

// nextDeferredRetryAt 重发退避：1 分钟起步（管道内重试已由管线自己的 retry 步骤处理，
// 这里只管 worker 级的下一轮）。落在静默窗口内则顺延到窗口放开。
// 时区用 cstZone：这是 worker 节奏不是客户语义——真实放行判定在管线
// checkQuietHours 里按客户时区（J-12）再算一次，双闸不冲突。
func nextDeferredRetryAt(now time.Time) time.Time {
	next := now.Add(time.Minute)
	if inQuietHoursWindow(next, quietHoursStartHour, quietHoursEndHour, cstZone) {
		return nextQuietHoursRelease(next, quietHoursEndHour, cstZone)
	}
	return next
}

// ListDeferredOutbounds 管理页查询（透传仓储）
func (q *PersistentQuietHoursQueue) ListDeferredOutbounds(ctx context.Context, channel, status string, page, pageSize int) ([]model.ReachDeferredOutbound, int64, error) {
	return q.repo.ListPending(ctx, channel, status, page, pageSize)
}

// ErrDeferredQuotaRefundPending FA-REACH-03：取消已提交但返额尚未完成，
// 调用方须视为「未完全成功」，可重试或由对账入口重驱；绝不返回假成功。
var ErrDeferredQuotaRefundPending = errors.New("延迟触达已取消，但配额返还未完成，待重试/对账")

// CancelDeferredOutbound 管理页取消（仅 pending）。
// FA-08：取消=确定不会发送，仍处 reserved 的预占必须返还额度。
// FA-REACH-03：取消与「待返额」意图同事务原子提交；返额成功才标记 released，
// 失败保留 pending 并返回明确错误（记录可由重试/对账重驱），不再有假成功。
func (q *PersistentQuietHoursQueue) CancelDeferredOutbound(ctx context.Context, id uint) error {
	rec, err := q.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	intent := deferredIntentID(&rec)

	// 无配额释放器 / 无预占意图（含旧数据）：沿用原 CAS 取消，兼容既有语义。
	if q.quota == nil || intent == "" {
		return q.repo.CancelPending(ctx, id)
	}

	// 已取消行：released→幂等成功；仍 pending→重驱返额（重试/进程重启路径）。
	if rec.Status == model.DeferredReachStatusCancelled {
		if rec.QuotaReleaseStatus == model.DeferredQuotaReleaseDone {
			return nil
		}
		return q.refundCancelled(ctx, &rec, intent)
	}

	// pending 行：CAS 取消 + 置待返额意图（同一条 UPDATE）。CAS 未命中说明
	// 并发下状态已变，重读后按最新状态判定，不误报成功。
	rows, err := q.repo.CancelWithQuotaRefund(ctx, id)
	if err != nil {
		return err
	}
	if rows == 0 {
		fresh, ferr := q.repo.FindByID(ctx, id)
		if ferr != nil {
			return ferr
		}
		if fresh.Status == model.DeferredReachStatusCancelled {
			if fresh.QuotaReleaseStatus == model.DeferredQuotaReleaseDone {
				return nil
			}
			return q.refundCancelled(ctx, &fresh, deferredIntentID(&fresh))
		}
		return fmt.Errorf("延迟出站 %d 已非 pending，无法取消（status=%s）", id, fresh.Status)
	}
	rec.Status = model.DeferredReachStatusCancelled
	rec.QuotaReleaseStatus = model.DeferredQuotaReleasePending
	return q.refundCancelled(ctx, &rec, intent)
}

// refundCancelled 对已取消且待返额的行重驱返额。
// ReleaseReservedIntent 按 reservation 状态逐 scope 幂等（released 跳过），故部分释放
// 后重试安全：失败的 scope 重驱、已释放的不再返。返额成功才标记 released。
func (q *PersistentQuietHoursQueue) refundCancelled(ctx context.Context, rec *model.ReachDeferredOutbound, intent string) error {
	if err := q.quota.ReleaseReservedIntent(ctx, intent); err != nil {
		logger.Warnf("[R-4] 延迟出站 %d 取消后返额失败 intent=%s（保留待对账）: %v", rec.ID, intent, err)
		return fmt.Errorf("%w: 延迟出站 %d intent=%s: %v", ErrDeferredQuotaRefundPending, rec.ID, intent, err)
	}
	if err := q.repo.MarkQuotaReleased(ctx, rec.ID); err != nil {
		// 返额已真实发生，仅状态标记失败：重试时 ReleaseIntent 幂等不会重复返额。
		logger.Warnf("[R-4] 延迟出站 %d 返额成功但状态标记失败 intent=%s: %v", rec.ID, intent, err)
		return fmt.Errorf("%w: 延迟出站 %d 返额完成但状态标记失败: %v", ErrDeferredQuotaRefundPending, rec.ID, err)
	}
	return nil
}

// ReconcileCancelledQuotaRefunds 对账入口：重驱所有「已取消但返额未完成」的延迟出站。
// 返回成功数、仍失败数与首个错误，供后台任务/管理页据此告警或继续重试。
func (q *PersistentQuietHoursQueue) ReconcileCancelledQuotaRefunds(ctx context.Context, limit int) (ok, failed int, firstErr error) {
	if q.quota == nil {
		return 0, 0, nil
	}
	rows, err := q.repo.ListCancelledPendingRefunds(ctx, limit)
	if err != nil {
		return 0, 0, err
	}
	for i := range rows {
		intent := deferredIntentID(&rows[i])
		if intent == "" {
			// 无意图的旧数据不参与返额，直接结清避免卡在对账队列。
			if e := q.repo.MarkQuotaReleased(ctx, rows[i].ID); e != nil && firstErr == nil {
				firstErr = e
			}
			ok++
			continue
		}
		if e := q.refundCancelled(ctx, &rows[i], intent); e != nil {
			failed++
			if firstErr == nil {
				firstErr = e
			}
		} else {
			ok++
		}
	}
	return ok, failed, firstErr
}

// errNilReachSendRequest 入队对象缺失
var errNilReachSendRequest = errDeferredNilRequest{}

type errDeferredNilRequest struct{}

func (errDeferredNilRequest) Error() string {
	return "reach deferred outbound: nil 发送请求不是入队对象"
}

// 建表登记：与 webhook_outbound.go（DelayedOutboundReply）同一机制——
// 本文件是表的主要使用方，init 里挤进启动期 AutoMigrate。
func init() {
	_db.RegisterExtraModels(&model.ReachDeferredOutbound{})
}

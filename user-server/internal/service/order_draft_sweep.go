// order_draft_sweep.go 订单草稿的定时清扫（新规划任务清单 T-P2-06 ②）。
//
// 一句话职责：把"7 天没确认就过期"和"终态行留 90 天"这两条本来只写在注释里的
// 口径变成真的有人按节拍执行的东西。T-P2-01 交付了 ExpireOverdue / PurgeTerminal
// 两个方法，但全仓非测试调用点是 0 —— 没人调的保留期只是一个装饰性的常量。
//
// 为什么两条要放同一个 worker、且顺序固定为"先过期再清理"：
//   - 清理只删终态行，而 pending 变成终态的自动路径只有 ExpireOverdue 一条
//     （Confirm/Cancel 靠人点）。只跑清理的话，无人处理的过期 pending 永远留在表里，
//     "有清理"这件事在最常见的路径上是空的；
//   - 反过来先过期会把到期行刷成 expired 并把 updated_at 挪到现在，于是它至少还能
//     再留一个保留期 —— 这正是"复盘时查得到为什么没成单"要的那段时间。
//
// 多副本：每副本都会跑这一轮。库侧 ExpirePendingBatch 走 FOR UPDATE SKIP LOCKED，
// 各副本拿到互不相交的集合，因此 expired 统计事件不会记两遍；PurgeTerminal 是幂等删除。
// 内存底座（off/shadow 的读侧）各扫各的，与今天"各副本各看各的内存"一致。
package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils/logger"

	"gorm.io/gorm"
)

const (
	// DefaultOrderDraftSweepInterval 两轮清扫的间隔。取 6 小时是对齐"过期判据是天级
	// （7 天未确认）"这个粒度：更密的节拍只会多几次空转的 UPDATE，却不会让任何一张
	// 草稿更早地过期。
	DefaultOrderDraftSweepInterval = 6 * time.Hour
)

// OrderDraftSweepReport 一轮清扫的结果。
//
// 两条错误字段分开，因为处置动作不同：过期失败 = 工作台会一直显示一条其实早就该
// 作废的草稿；清理失败 = 表继续涨。合成一个 error 就分不清这轮是"没做成"还是"做了一半"。
type OrderDraftSweepReport struct {
	At          time.Time `json:"at"`
	Expired     int       `json:"expired"`
	Purged      int       `json:"purged"`
	ExpireError string    `json:"expire_error,omitempty"`
	PurgeError  string    `json:"purge_error,omitempty"`
	Store       string    `json:"store"`
	Durable     bool      `json:"durable"`
}

// Failed 本轮是否有任一半失败（端点与日志用）。
func (r *OrderDraftSweepReport) Failed() bool {
	return r != nil && (r.ExpireError != "" || r.PurgeError != "")
}

// OrderDraftSweepWorker 草稿清扫的节拍器。
type OrderDraftSweepWorker struct {
	svc       *OrderDraftService
	interval  time.Duration
	retention time.Duration
	// db 只为 tenant.Fanout 服务（枚举活跃租户用）；Fanout 当前签名虽不用它做查询，
	// 但把句柄留在 worker 上，装配层换回按 db 枚举的实现时无需再改调用点。
	db *gorm.DB

	startOnce sync.Once
	stop      chan struct{}
	wg        sync.WaitGroup

	mu         sync.RWMutex
	started    bool
	rounds     int64
	lastReport *OrderDraftSweepReport
	// expiredAll / purgedAll 是自本 worker 启动以来的**累计条数**，与 lastReport 分开存：
	// lastReport 逐轮覆盖，读它等于赌"采样撞上干活那一轮"（负载高时一次 sleep 能睡过整个窗口）。
	// 累计值单调不回收，读一次算一次。命名与写入形状照 approval_sweep.go 的 expiredAll，
	// 两个 sweeper 在装配日志/快照上因此是同一个读法。
	expiredAll int64
	purgedAll  int64
}

// NewOrderDraftSweepWorker 构造清扫 worker。
//
// interval <= 0 走 DefaultOrderDraftSweepInterval；retention <= 0 交给
// PurgeTerminal 自己回落到 defaultDraftRetention（90 天），两处不各写一份默认值。
//
// db 是可选变参：第一个非 nil 句柄交给 worker 做租户扇出，老调用方（内存底座、
// 单测）不传时行为与以前完全一致。
func NewOrderDraftSweepWorker(svc *OrderDraftService, interval, retention time.Duration, db ...*gorm.DB) *OrderDraftSweepWorker {
	if interval <= 0 {
		interval = DefaultOrderDraftSweepInterval
	}
	w := &OrderDraftSweepWorker{
		svc:       svc,
		interval:  interval,
		retention: retention,
		stop:      make(chan struct{}),
	}
	for _, handle := range db {
		if handle != nil {
			w.db = handle
			break
		}
	}
	return w
}

// Start 启动轮询协程（幂等）。svc 为 nil 时不启动并出声。
//
// 首轮在 interval 之后才跑，与 RecoveryQueueWorker 同口径：启动瞬间正有进程在重启，
// 这时做一轮全表 UPDATE 会与恢复期的读请求抢锁。
func (w *OrderDraftSweepWorker) Start(ctx context.Context) {
	if w == nil {
		return
	}
	w.startOnce.Do(func() {
		if w.svc == nil {
			logger.Warnf("[order-draft] ⚠️ 未注入草稿服务 ⇒ 清扫 worker 不启动（到期草稿不会自动过期）")
			return
		}
		w.mu.Lock()
		w.started = true
		w.mu.Unlock()
		w.wg.Add(1)
		go w.loop(ctx)
		logger.Infof("[order-draft] 清扫 worker 已启动：间隔=%s 保留期=%s 底座=%s durable=%t"+
			"（首轮在 %s 之后）",
			w.interval, w.retentionString(), w.svc.StoreKind(), w.svc.Durable(), w.interval)
	})
}

func (w *OrderDraftSweepWorker) retentionString() string {
	if w.retention <= 0 {
		return defaultDraftRetention.String() + "（默认）"
	}
	return w.retention.String()
}

// Stop 停止并等待进行中的那一轮收尾（幂等）。
func (w *OrderDraftSweepWorker) Stop(_ context.Context) {
	if w == nil {
		return
	}
	select {
	case <-w.stop:
		return
	default:
		close(w.stop)
	}
	w.wg.Wait()
	w.mu.Lock()
	w.started = false
	w.mu.Unlock()
}

// Running 轮询协程是否在跑。
func (w *OrderDraftSweepWorker) Running() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.started
}

// Interval 生效的节拍（端点回显用）。
func (w *OrderDraftSweepWorker) Interval() time.Duration { return w.interval }

// Rounds 已完成的轮次数（含失败轮）。
func (w *OrderDraftSweepWorker) Rounds() int64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.rounds
}

// ExpiredTotal 累计翻了多少条到期草稿（含失败轮里已成的那部分）。
//
// 与 LastReport 的分工：报告是"最近一轮"的快照，逐轮覆盖，读它只能赌采样撞上干活那一轮；
// 这两个计数单调不回收，"到没到过数"读一次就永久定论。空转轮不把计数抹回零 ——
// 那样它会退化成一个更慢的 LastReport。
func (w *OrderDraftSweepWorker) ExpiredTotal() int64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.expiredAll
}

// PurgedTotal 累计删了多少行过保留期的终态草稿。
func (w *OrderDraftSweepWorker) PurgedTotal() int64 {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.purgedAll
}

// LastReport 最近一轮的结果；从未跑过为 nil。
func (w *OrderDraftSweepWorker) LastReport() *OrderDraftSweepReport {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.lastReport == nil {
		return nil
	}
	copied := *w.lastReport
	return &copied
}

func (w *OrderDraftSweepWorker) loop(ctx context.Context) {
	defer w.wg.Done()
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.stop:
			return
		case <-ticker.C:
			w.RunOnce(ctx)
		}
	}
}

// RunOnce 跑一轮"过期 → 清理"，返回本轮结果。
//
// 有 DB 句柄时按租户扇出：Start 拿到的是 context.Background，on 模式下没有租户绑定，
// 隔离 callback 对 order_drafts 的访问会 fail-closed —— 直接跑等于清扫轮轮失败，
// 到期草稿永远不退场。Fanout 给每个活跃租户注入 ctx，回调里才真正跑两段清扫。
// 扇出结果在本层汇总成一份 report，rounds/counts 只加一次（不是每租户一轮）。
func (w *OrderDraftSweepWorker) RunOnce(ctx context.Context) *OrderDraftSweepReport {
	if w == nil {
		return w.runOnceScoped(ctx)
	}
	if w.db != nil && w.svc != nil {
		report := &OrderDraftSweepReport{At: time.Now()}
		_, err := tenant.Fanout(ctx, w.db, func(scoped context.Context, _ uint) (int64, error) {
			sub := w.runOnceScoped(scoped)
			report.Expired += sub.Expired
			report.Purged += sub.Purged
			report.ExpireError = joinSweepErrors(report.ExpireError, sub.ExpireError)
			report.PurgeError = joinSweepErrors(report.PurgeError, sub.PurgeError)
			if report.Store == "" {
				report.Store = sub.Store
				report.Durable = sub.Durable
			}
			return int64(sub.Expired + sub.Purged), nil
		})
		if err != nil {
			// Fanout 自身失败（on 模式枚举器漏装配、ctx 取消）意味着两段都没跑成：
			// 两个错误字段都记，Failed() 必须为真，不能静默成"扫过了但没有行"。
			msg := "租户扇出失败: " + err.Error()
			report.ExpireError = joinSweepErrors(report.ExpireError, msg)
			report.PurgeError = joinSweepErrors(report.PurgeError, msg)
		}
		// 枚举器缺失时回调一次都没进，Store/Durable 仍要从服务读出真实底座。
		if report.Store == "" {
			report.Store = w.svc.StoreKind()
			report.Durable = w.svc.Durable()
		}
		w.recordRound(report)
		return report
	}
	report := w.runOnceScoped(ctx)
	w.recordRound(report)
	return report
}

// runOnceScoped 在一个（已绑定租户的）ctx 内跑一轮的两段动作。
// 统计口径的累加放在 RunOnce 外层：扇出时一轮要跨多个租户，只有外层知道
// "这一轮"何时结束。
func (w *OrderDraftSweepWorker) runOnceScoped(ctx context.Context) *OrderDraftSweepReport {
	report := &OrderDraftSweepReport{At: time.Now()}
	if w == nil || w.svc == nil {
		report.ExpireError = "草稿服务未注入"
		report.PurgeError = report.ExpireError
		return report
	}
	// 两段各自独立成败：过期段失败**不**跳过清理段 —— 库里可能已经堆着一批准终态行，
	// 因为一次 UPDATE 失败就连带停掉删除，等于把可恢复的小故障放大成两个都不做。
	// 反过来清理失败也不影响过期结果已落库这件事。
	expired, err := w.svc.ExpireOverdue(ctx)
	if err != nil {
		report.ExpireError = err.Error()
		logger.Errorf("[order-draft] 清扫轮过期段失败 ⇒ 已翻 %d 条，剩余留待下一轮：%v", expired, err)
	}
	report.Expired = expired

	purged, err := w.svc.PurgeTerminal(ctx, w.retention)
	if err != nil {
		report.PurgeError = err.Error()
		logger.Errorf("[order-draft] 清扫轮清理段失败 ⇒ 已删 %d 行，保留期外的行留待下一轮：%v", purged, err)
	}
	report.Purged = purged

	report.Store = w.svc.StoreKind()
	report.Durable = w.svc.Durable()

	if report.Failed() {
		logger.Warnf("[order-draft] 清扫轮结束（有失败）：expired=%d purge_err=%q purged=%d expire_err=%q store=%s",
			report.Expired, report.ExpireError, report.Purged, report.PurgeError, report.Store)
		return report
	}
	logger.Infof("[order-draft] 清扫轮结束：expired=%d purged=%d store=%s durable=%t",
		report.Expired, report.Purged, report.Store, report.Durable)
	return report
}

// recordRound 把一轮（扇出汇总后的）结果计入读口。
func (w *OrderDraftSweepWorker) recordRound(report *OrderDraftSweepReport) {
	if w == nil || report == nil {
		return
	}
	w.mu.Lock()
	w.rounds++
	// 失败轮里已成的那部分也计入（过期段失败时 expired 是"已翻条数"，不是 0）：
	// 计数回答的是"库里少了多少行"，不是"这一轮整不整齐"。
	w.expiredAll += int64(report.Expired)
	w.purgedAll += int64(report.Purged)
	w.lastReport = report
	w.mu.Unlock()
}

// joinSweepErrors 汇总同一段在多个租户上的失败；任一租户的失败都要在报告里可见，
// 不能让"先报的那个"覆盖后面的。
func joinSweepErrors(existing, next string) string {
	if next == "" {
		return existing
	}
	if existing == "" {
		return next
	}
	return strings.Join([]string{existing, next}, "; ")
}

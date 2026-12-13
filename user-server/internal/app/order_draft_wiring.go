package app

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"

	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/repository"
	"hivemtk-user/internal/service"

	"gorm.io/gorm"
)

const OrderDraftFlagEnv = "FF_LTC_ORDER_DRAFT_DB"

type orderDraftMode string

const (
	orderDraftOff    orderDraftMode = "off"
	orderDraftShadow orderDraftMode = "shadow"
	orderDraftOn     orderDraftMode = "on"
)

func parseOrderDraftMode(raw string) orderDraftMode {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "":
		return orderDraftOff
	case "off", "false", "0", "no", "n", "none", "disabled":
		return orderDraftOff
	case "shadow", "observe", "watch", "mirror", "log":
		return orderDraftShadow
	case "on", "enforce", "active", "durable":
		return orderDraftOn
	}
	if b, err := strconv.ParseBool(v); err == nil {
		if b {
			return orderDraftShadow
		}
		return orderDraftOff
	}
	switch v {
	case "yes", "y":
		return orderDraftShadow
	}
	logger.Warnf("[order-draft] %s=%q 无法识别 ⇒ 按 off 处理（草稿不装配，仍是内存态且无人清扫）；可用值：off|shadow|on",
		OrderDraftFlagEnv, raw)
	return orderDraftOff
}

const SalesTriggerFlagEnv = "FF_LTC_SALES_TRIGGER"

func parseSalesTriggerEnabled(raw string) bool {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "true", "1", "yes", "y", "on", "enabled":
		return true
	case "", "off", "false", "0", "no", "n", "none", "disabled":
		return false
	}
	if b, err := strconv.ParseBool(v); err == nil {
		return b
	}
	logger.Warnf("[order-draft] %s=%q 无法识别 ⇒ 按 off 处理（触发器不接管分发，仍只建草稿）",
		SalesTriggerFlagEnv, raw)
	return false
}

const OrderDraftStoreNone = "none"

type OrderDraftRuntime struct {
	svc       *service.OrderDraftService
	extractor *service.OrderIntentExtractor
	sweeper   *service.OrderDraftSweepWorker
	mode      orderDraftMode

	producerAttached bool

	trigger        *service.SalesActionTrigger
	triggerEnabled bool

	journey  *service.CustomerJourneyService
	followup *service.FollowUpService
}

func (r *OrderDraftRuntime) Mode() string { return string(r.mode) }

var (
	orderDraftMu        sync.RWMutex
	orderDraftRuntime   *OrderDraftRuntime
	followUpHTTPService *service.FollowUpService
)

func currentOrderDraftRuntime() *OrderDraftRuntime {
	orderDraftMu.RLock()
	defer orderDraftMu.RUnlock()
	return orderDraftRuntime
}

func OrderDraftServiceForHTTP() *service.OrderDraftService {
	rt := currentOrderDraftRuntime()
	if rt == nil {
		return nil
	}
	return rt.svc
}

func JourneyFollowUpForHTTP() (*service.CustomerJourneyService, *service.FollowUpService) {
	orderDraftMu.RLock()
	defer orderDraftMu.RUnlock()
	if orderDraftRuntime == nil {
		return nil, followUpHTTPService
	}
	return orderDraftRuntime.journey, followUpHTTPService
}

func InitOrderDraftRuntime(db *gorm.DB) *OrderDraftRuntime {
	mode := parseOrderDraftMode(os.Getenv(OrderDraftFlagEnv))

	orderDraftMu.Lock()
	prev := orderDraftRuntime
	orderDraftRuntime = nil
	followUpHTTPService = nil
	orderDraftMu.Unlock()
	if prev != nil && prev.sweeper != nil {
		prev.sweeper.Stop(context.Background())
	}

	if mode == orderDraftOff {
		if db != nil {
			followup := service.NewFollowUpServiceWithStore(nil, repository.NewFollowUpReminderRepositoryWithDB(db))
			orderDraftMu.Lock()
			followUpHTTPService = followup
			orderDraftMu.Unlock()
		}
		logger.Infof("[order-draft] %s=off ⇒ 不装配草稿运行时：order_drafts 无写入方、到期草稿无人清扫"+
			"（与 T-P2-01 交付态一致）", OrderDraftFlagEnv)
		return nil
	}

	cfg := &service.OrderDraftConfig{}
	var svc *service.OrderDraftService
	switch mode {
	case orderDraftOn:
		if db != nil {
			svc = service.NewOrderDraftServiceWithRepo(cfg, repository.NewOrderDraftRepositoryWithDB(db))
		} else {
			logger.Warnf("[order-draft] %s=on 但 db 句柄缺席，退回内存底座（Durable=false）", OrderDraftFlagEnv)
			svc = service.NewOrderDraftService()
		}
	case orderDraftShadow:
		svc = service.NewOrderDraftServiceShadow(cfg)
	}

	rt := &OrderDraftRuntime{
		svc:       svc,
		extractor: service.NewOrderIntentExtractor(),
		mode:      mode,
	}
	if db != nil {
		svc.SetOrderService(context.Background(), service.NewOrderService())
	}
	journey := service.NewCustomerJourneyService()
	svc.SetJourney(context.Background(), journey)
	var followup *service.FollowUpService
	if db != nil {
		followup = service.NewFollowUpServiceWithStore(journey, repository.NewFollowUpReminderRepositoryWithDB(db))
	} else {
		followup = service.NewFollowUpService(journey)
	}
	svc.SetFollowUp(context.Background(), followup)
	rt.journey, rt.followup = journey, followup

	statsSvc := service.NewSalesEventStatsService()
	trigger := service.NewSalesActionTrigger(service.NewAITagger(), journey, followup, rt.extractor, statsSvc, nil)
	trigger.SetDraftService(context.Background(), svc)
	svc.SetTrigger(context.Background(), trigger)
	rt.trigger = trigger
	rt.triggerEnabled = parseSalesTriggerEnabled(os.Getenv(SalesTriggerFlagEnv))
	if rt.triggerEnabled {
		logger.Infof("[order-draft] ✅ %s 开启 ⇒ AI 响应由触发器接管分发（打标/推旅程/建草稿/排跟进/记事件五类副作用一次到位）",
			SalesTriggerFlagEnv)
	}
	rt.sweeper = service.NewOrderDraftSweepWorker(svc, service.DefaultOrderDraftSweepInterval, 0, db)
	rt.sweeper.Start(context.Background())

	orderDraftMu.Lock()
	orderDraftRuntime = rt
	if db != nil {
		followUpHTTPService = followup
	}
	orderDraftMu.Unlock()

	logger.Infof("[order-draft] ✅ 草稿运行时已装配：mode=%s store=%s durable=%t（开关 %s；"+
		"shadow 读走内存并镜像进库、Durable 仍为 false，on 才把权威副本交给库）",
		mode, svc.StoreKind(), svc.Durable(), OrderDraftFlagEnv)
	if mode == orderDraftShadow {
		logger.Infof("[order-draft] ⚠️ shadow 态：库里行数只用于对照，**重启仍会丢**；" +
			"转 on 前先核对 /api/agent/order-drafts/stats 的 counts 与 mirror.row_counts")
	}
	if mode == orderDraftOn && !svc.Durable() {
		logger.Warnf("[order-draft] ❌ mode=on 但底座退回内存（未拿到 DB 句柄）⇒ 草稿仍会重启即丢，查启动日志里的装配告警")
	}
	return rt
}

func StopOrderDraftRuntime() {
	orderDraftMu.Lock()
	rt := orderDraftRuntime
	orderDraftRuntime = nil
	followUpHTTPService = nil
	orderDraftMu.Unlock()
	if rt != nil && rt.sweeper != nil {
		rt.sweeper.Stop(context.Background())
		logger.Infof("[order-draft] 清扫 worker 已停止（轮次=%d）", rt.sweeper.Rounds())
	}
}

func attachOrderDraftProducer(o *service.SmartCSOrchestrator, rt *OrderDraftRuntime) bool {
	if o == nil || rt == nil {
		return false
	}
	o.SetOrderDraftProducer(orderDraftProduceFunc(rt))
	orderDraftMu.Lock()
	rt.producerAttached = true
	orderDraftMu.Unlock()
	logger.Info("[order-draft] ✅ 编排器已挂订单草稿生产者（AI 回复后提取意向建草稿）")
	return true
}

func orderDraftProduceFunc(rt *OrderDraftRuntime) func(context.Context, string, string, *service.SalesResponse) {
	return func(ctx context.Context, customerID, ownerID string, resp *service.SalesResponse) {
		if rt.triggerEnabled && rt.trigger != nil {
			rt.trigger.TriggerAfterSales(ctx, customerID, ownerID, resp)
			return
		}
		rt.svc.CreateDraftsFromSalesResponse(ctx, rt.extractor, customerID, ownerID, resp)
	}
}

type OrderDraftSnapshot struct {
	Mode      string
	Assembled bool

	Store       string
	Durable     bool
	Counts      map[string]int64
	CountsError string

	Mirror *service.OrderDraftMirrorStatus

	ProducerAttached bool

	TriggerAttached bool
	TriggerEnabled  bool

	SweepInterval string
	SweepRunning  bool
	SweepRounds   int64
	SweepLast     *service.OrderDraftSweepReport

	SweepExpiredTotal int64
	SweepPurgedTotal  int64
}

func GetOrderDraftSnapshot(ctx context.Context) OrderDraftSnapshot {
	orderDraftMu.RLock()
	rt := orderDraftRuntime
	var attached, trigAttached, trigEnabled bool
	if rt != nil {
		attached = rt.producerAttached
		trigAttached = rt.trigger != nil
		trigEnabled = rt.triggerEnabled
	}
	orderDraftMu.RUnlock()

	snap := OrderDraftSnapshot{
		Store:            OrderDraftStoreNone,
		ProducerAttached: attached,
		TriggerAttached:  trigAttached,
		TriggerEnabled:   trigEnabled,
	}
	if rt == nil {
		snap.Mode = string(parseOrderDraftMode(os.Getenv(OrderDraftFlagEnv)))
		snap.TriggerEnabled = parseSalesTriggerEnabled(os.Getenv(SalesTriggerFlagEnv))
		return snap
	}
	snap.Mode = rt.Mode()
	snap.Assembled = true
	snap.Store = rt.svc.StoreKind()
	snap.Durable = rt.svc.Durable()

	counts, err := rt.svc.DraftStatusCounts(ctx)
	if err != nil {
		snap.CountsError = err.Error()
	} else {
		snap.Counts = counts
	}
	if m, ok := rt.svc.MirrorStatus(ctx); ok {
		snap.Mirror = m
	}
	if rt.sweeper != nil {
		snap.SweepInterval = rt.sweeper.Interval().String()
		snap.SweepRunning = rt.sweeper.Running()
		snap.SweepRounds = rt.sweeper.Rounds()
		snap.SweepLast = rt.sweeper.LastReport()
		snap.SweepExpiredTotal = rt.sweeper.ExpiredTotal()
		snap.SweepPurgedTotal = rt.sweeper.PurgedTotal()
	}
	return snap
}

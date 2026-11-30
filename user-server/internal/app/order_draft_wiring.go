// order_draft_wiring.go 订单草稿竖的装配层（新规划任务清单 T-P2-06）。
//
// 一句话职责：T-P2-01 交付的三副底座（memory/db/shadow）+ T-P2-06 交付的定时清扫与
// 生产入口，在这里按一把旗子挂上运行时；在此之前整条竖全仓非测试构造点为 0
// （NewOrderDraftService* 无人 new、SalesWorkbenchService 零引用、TriggerAfterSales 无
// 生产调用方、ExpireOverdue/PurgeTerminal 零调用方），所以 order_drafts 这张表今天
// 一行都不会被生产路径写。判定这些事实的正是项8 那行 unwired 登记。
//
// 三态语义（顺序 = 风险递增，默认停在第一档）：
//
//	off（默认）  不装配任何东西：没有草稿服务、没有清扫协程、编排器不挂生产者。
//	             与交付态一致。
//	shadow     新建走影子底座：读一律走内存（对调用方零行为变化），写同时镜像进库，
//	             于是 order_drafts 里有真实行可与内存并排对照，而 Durable() 仍是 false。
//	on         新建走 DB 底座：权威副本进库，重启不丢、多副本共享同一份。
//
// 为什么"on 只影响新建"：底座选择发生在构造期，存量进程里已有的内存草稿不会凭空搬进
// 库。所以从 shadow 切到 on 时，库里只有切档之后被写过的那些行，观察端点上两个计数
// 必然对不上一次 —— 这是切档的已知代价，不是丢数据（本处不做事后搬运，见卡面执行结果）。
//
// 与 FF_LTC_KB_CANARY / FF_TOOL_CIRCUIT_BREAKER 同一取舍：布尔式真值（true/1/yes/on）
// 只到 shadow。一把能让业务数据换存储介质的旗子，不该因为有人按习惯写了 `=true`
// 就直接拿到"权威副本进库"的能力；要进库必须显式写 on。认不出的值判 off 并告警。
//
// 五层归属：旗子读取 + 依赖拼装在本文件；底座选择、影子镜像、清扫节拍的业务判据
// 全在 service（order_draft_store.go / order_draft_sweep.go）。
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

// OrderDraftFlagEnv 草稿持久化总开关。端点回显与运维口径都用这个常量，
// 免得文档写一个名字、代码读另一个。
const OrderDraftFlagEnv = "FF_LTC_ORDER_DRAFT_DB"

type orderDraftMode string

const (
	orderDraftOff    orderDraftMode = "off"
	orderDraftShadow orderDraftMode = "shadow"
	orderDraftOn     orderDraftMode = "on"
)

// parseOrderDraftMode 解析开关值（三态 + 真值降档，见文件头）。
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

// SalesTriggerFlagEnv 销售动作触发器开关：控制"AI 谈单响应后的那一次分发"走哪条路径。
//
// 为什么必须与草稿旗子分开（项11b 的关键取舍）：
//   - off（默认）：生产者走既有的 OrderDraftService.CreateDraftsFromSalesResponse，
//     只建草稿，行为与今天一致；
//   - 真值：生产者改走 SalesActionTrigger.TriggerAfterSales，交付其注释里那套
//     "商业产品级业务流"（打标签 / 推进旅程 / 提取意向建草稿 / 按意图排跟进 /
//     记销售事件），草稿仍由同一条 CreateFromIntent 口径产出。
//
// 两条分支**互斥**，不是可叠加的两步：同一份意向若被两条路径各处理一次，
// CreateFromIntent 的"同客户同产品 pending 合并"会把数量累加（3 次 → 6 次），
// 那是假订单数据，比少建一张草稿坏得多。
//
// 语义只分"关/开"而不做三态：这是行为开关而不是存储介质开关（草稿旗子那种
// 从内存换库的档位），shadow 档在这里没有可观察的中间态可言。
const SalesTriggerFlagEnv = "FF_LTC_SALES_TRIGGER"

// parseSalesTriggerEnabled 解析触发器开关：真值（true/1/yes/on）⇒ 开；
// 空/显式关（off|false|0|no|none|disabled）⇒ 关；不识别 ⇒ 关并出声
// （与 parseOrderDraftMode 同一 fail-closed 口径：认不出的值不给人多开一档行为）。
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

// OrderDraftStoreNone 未装配时的 store 回显值。
//
// 与三副底座的名字并列而不留空字符串：空串会被端点读成"字段没填"，
// 而"这个进程没有底座"是一个需要被明确说出来的状态。
const OrderDraftStoreNone = "none"

// OrderDraftRuntime 本进程的草稿运行时（服务 + 提取器 + 清扫 worker）。
type OrderDraftRuntime struct {
	svc       *service.OrderDraftService
	extractor *service.OrderIntentExtractor
	sweeper   *service.OrderDraftSweepWorker
	mode      orderDraftMode

	// producerAttached 编排器上到底挂没挂生产者。与 Assembled 分开记，是因为它们是
	// 两个独立的失败面：运行时装配在 Init 里，挂生产者在后一步。只回"运行时在"的话，
	// "装配了但没人调"这个本处开工前的原病灶就会被端点说成已修好。
	producerAttached bool

	// trigger 销售动作触发器（项11b）。非 nil = 本运行时装配了触发器（SetDraftService /
	// SetTrigger 两跳在 Init 里就已落位）；**是否由它接管 AI 响应的分发**另看 triggerEnabled，
	// 因为台账是静态判据（要的是"生产代码里真有这一跳"），而接管与否是会改变行为的运行期
	// 决定，必须能单独关 —— 否则打开草稿旗子就等于顺手打开了打标/排跟进/记事件。
	trigger        *service.SalesActionTrigger
	triggerEnabled bool

	// journey / followup 本运行时装配的旅程与跟进服务。除了喂给触发器和草稿服务，
	// 它们还是这两个组件在进程里**唯一**的写入方（states / pending 都是进程内内存），
	// 所以要留给读侧（项11a 的销售工作台）借 —— 工作台若自建一份，概览会回
	// "漏斗 0、待办 0"的空数据，那正是假性完成的形态。
	journey  *service.CustomerJourneyService
	followup *service.FollowUpService
}

// Mode 生效档位（off 时运行时根本不存在，故本方法只在已装配实例上调用）。
func (r *OrderDraftRuntime) Mode() string { return string(r.mode) }

// 全局运行时的锁口径：写入发生在 router.Setup()（HTTP 尚未开始收流量），读发生在收流量
// 之后与测试里。用锁而不是"约定先写后读"，是因为 Init 可被重复调用（见其文档），
// 而重复调用时端点的读侧协程已经在跑了。
var (
	orderDraftMu      sync.RWMutex
	orderDraftRuntime *OrderDraftRuntime
)

// currentOrderDraftRuntime 读全局运行时；未装配（旗子 off / 值无法识别）返回 nil。
func currentOrderDraftRuntime() *OrderDraftRuntime {
	orderDraftMu.RLock()
	defer orderDraftMu.RUnlock()
	return orderDraftRuntime
}

// OrderDraftServiceForHTTP 取当前草稿运行时的服务实例，未装配返回 nil。
//
// 单独开这个口是为了和待办底座同一关闸形状：路由照挂、服务缺席 ⇒ 每个请求回 503，
// 而不是回一份空列表。空列表是一句业务结论（"今天没有待确认草稿"），
// 拿"本进程压根没装配"去支撑它，销售就会停止处理本该处理的单。
func OrderDraftServiceForHTTP() *service.OrderDraftService {
	rt := currentOrderDraftRuntime()
	if rt == nil {
		return nil
	}
	return rt.svc
}

// JourneyFollowUpForHTTP 把本进程草稿竖装配的旅程与跟进服务借给读侧端点
// （项11a 销售工作台）用。两个都可能为 nil（旗子 off ⇒ 运行时不存在），
// 调用方按 nil 跳过对应板块即可 —— 这时概览里相关字段是 null，而不是编一个 0：
// 没有写入方的时候，"0 个客户进了漏斗"是一句会被当真的话。
func JourneyFollowUpForHTTP() (*service.CustomerJourneyService, *service.FollowUpService) {
	rt := currentOrderDraftRuntime()
	if rt == nil {
		return nil, nil
	}
	return rt.journey, rt.followup
}

// InitOrderDraftRuntime 按旗子装配草稿运行时；off 档返回 nil（并出声）。
//
// 先停旧的再装新的，可重复调用。不是防御性洁癖：
//   - 生产里 router.Setup 只跑一次，但测试进程里多个用例各自 Setup/Setup 两遍的话，
//     只装不停会攒出一堆并发清扫器，彼此抢同一批到期草稿（SKIP LOCKED 让它们各拿一份，
//     于是没有任何一轮看到全量，而每轮日志都自称"扫完了"）；
//   - off 分支也必须走到这一步：测试用 t.Setenv 把旗子切回 off 时，上一份的协程
//     不能留在进程里继续扫。
func InitOrderDraftRuntime(db *gorm.DB) *OrderDraftRuntime {
	mode := parseOrderDraftMode(os.Getenv(OrderDraftFlagEnv))

	orderDraftMu.Lock()
	prev := orderDraftRuntime
	orderDraftRuntime = nil
	orderDraftMu.Unlock()
	if prev != nil && prev.sweeper != nil {
		prev.sweeper.Stop(context.Background())
	}

	if mode == orderDraftOff {
		logger.Infof("[order-draft] %s=off ⇒ 不装配草稿运行时：order_drafts 无写入方、到期草稿无人清扫"+
			"（与 T-P2-01 交付态一致）", OrderDraftFlagEnv)
		return nil
	}

	cfg := &service.OrderDraftConfig{}
	var svc *service.OrderDraftService
	switch mode {
	case orderDraftOn:
		// on 档必须持久化：有句柄就走 DB 底座，没句柄退回内存并让 Durable()=false 可被观察到。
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
	// 确认成单这条腿的三把依赖在这里递进去（SetOrderService 此前全仓非测试构造点为零）。
	//
	// 为什么必须在这儿递而不是等调用方：Confirm 在 orderService 缺席时会退成
	// "生成本进程临时订单号"，草稿照样翻成 confirmed，销售看到的是一个 orders 表里
	// 不存在的订单号 —— 那比直接失败更坏，因为下一步（开票/对账）会打在假号上。
	// journey/followup 缺席只是"少推一次阶段、少排一次售后回访"，不产假数据。
	if db != nil {
		svc.SetOrderService(context.Background(), service.NewOrderService())
	}
	journey := service.NewCustomerJourneyService()
	svc.SetJourney(context.Background(), journey)
	// FA-27：跟进提醒接持久仓储——草稿链创建的售后回访与回款钩子、AI 工具共享
	// 同一权威存储（follow_up_reminders 表），今日跟进读侧立即可见，重启不丢。
	var followup *service.FollowUpService
	if db != nil {
		followup = service.NewFollowUpServiceWithStore(journey, repository.NewFollowUpReminderRepositoryWithDB(db))
	} else {
		followup = service.NewFollowUpService(journey)
	}
	svc.SetFollowUp(context.Background(), followup)
	rt.journey, rt.followup = journey, followup

	// 销售动作触发器的装配（项11b）。SetDraftService / SetTrigger 这两跳此前全仓非测试
	// 调用点为 0 —— 一个只写不读的引用（s.trigger）加一个永远没人递的注入点，正是
	// "实现了但没人调用"的形状。依赖必须在装配期递进去，理由与上面 SetOrderService 同一条：
	// 等调用方来递就等于没人递。
	//
	// 只装配、不接管：AI 响应走哪条分发另由 SalesTriggerFlagEnv 决定（见
	// orderDraftProduceFunc 的互斥分发）。分开是因为这两件事的风险不同 ——
	// 装配零行为变化，接管会多出打标/推旅程/排跟进/记事件四类副作用。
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
	// 清扫 worker 两档都装：ExpireOverdue 在内存底座上同样要跑 ——
	// "7 天未确认自动过期"这条口径此前只存在于注释里，从来没有调用方。
	rt.sweeper = service.NewOrderDraftSweepWorker(svc, service.DefaultOrderDraftSweepInterval, 0, db)
	rt.sweeper.Start(context.Background())

	orderDraftMu.Lock()
	orderDraftRuntime = rt
	orderDraftMu.Unlock()

	logger.Infof("[order-draft] ✅ 草稿运行时已装配：mode=%s store=%s durable=%t（开关 %s；"+
		"shadow 读走内存并镜像进库、Durable 仍为 false，on 才把权威副本交给库）",
		mode, svc.StoreKind(), svc.Durable(), OrderDraftFlagEnv)
	if mode == orderDraftShadow {
		logger.Infof("[order-draft] ⚠️ shadow 态：库里行数只用于对照，**重启仍会丢**；" +
			"转 on 前先核对 /api/agent/order-drafts/stats 的 counts 与 mirror.row_counts")
	}
	if mode == orderDraftOn && !svc.Durable() {
		// 这一条必须单独喊：mode=on 却拿到内存底座 = 运维以为已经重启不丢了。
		logger.Warnf("[order-draft] ❌ mode=on 但底座退回内存（未拿到 DB 句柄）⇒ 草稿仍会重启即丢，查启动日志里的装配告警")
	}
	return rt
}

// StopOrderDraftRuntime 停掉清扫协程并清空全局引用（幂等）。
//
// 为什么现在没有调用方而不是"留个 TODO"：优雅停机的正解位置是 cmd/api/main.go 的
// 退出序列（与 InitRecoveryWorker 返回的 worker 同一个坑位），而本处的改动范围不含
// main.go（原因写在 attachOrderDraftProducer 的注释里，不是偏好）。入口先备好，
// 那一行接得上；没有它，进程退出时清扫协程就是无人回收的泄漏。
func StopOrderDraftRuntime() {
	orderDraftMu.Lock()
	rt := orderDraftRuntime
	orderDraftRuntime = nil
	orderDraftMu.Unlock()
	if rt != nil && rt.sweeper != nil {
		rt.sweeper.Stop(context.Background())
		logger.Infof("[order-draft] 清扫 worker 已停止（轮次=%d）", rt.sweeper.Rounds())
	}
}

// attachOrderDraftProducer 把"AI 响应 → 意向提取 → 建草稿"挂到编排器上。
//
// 调用方：BuildSmartOrchestrator（internal/app/sales_engine_factory.go）。
// 为什么挂在那儿而不是 cmd/api/main.go：
//   - 本处的改动集刻意不含 main.go —— 它与 BuildSalesEngine 同属并行会话正在改的文件
//     （git status 里它是 unstaged），把它 staged 进本处提交会连带把别人的未提交工作
//     一起提交进去，那是拿别人的 WIP 换我这卡的装配位置；
//   - BuildSmartOrchestrator 是这条竖**唯一**的编排器构造点（验证：router.go 一处调用，
//     gormDB 形参现成），拿 DB 句柄不需要新增参数，装配时机与旗子读取都正好在
//     HTTP 收流量之前。
//
// 运行时为 nil（旗子 off）时什么都不挂：与"挂了一个什么都不做的生产者"不同，
// 前者是可断言的零改动（AC③ 靠这个形状）。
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

// orderDraftProduceFunc 构造要挂到编排器上的那个闭包。
//
// 单列出来的唯一理由是"测的那份就是生产用的那份"：内联在 attach 里的话，集成测试要么
// 去调 rt.svc 的某个方法（那是另一条代码路径，测过了也不证明闭包正确），要么没法测。
// 现在闭包的构造与注入共用这一个口。
func orderDraftProduceFunc(rt *OrderDraftRuntime) func(context.Context, string, string, *service.SalesResponse) {
	return func(ctx context.Context, customerID, ownerID string, resp *service.SalesResponse) {
		// 两条分支**互斥**，由 FF_LTC_SALES_TRIGGER 决定走哪一条，永不串联执行：
		// CreateFromIntent 对"同客户同产品 pending"的既有处理是数量累加（3 次 → 6 次），
		// 串联同一条响应两次就等于凭空翻倍，那是假订单数据，比少建一张草稿坏得多。
		if rt.triggerEnabled && rt.trigger != nil {
			rt.trigger.TriggerAfterSales(ctx, customerID, ownerID, resp)
			return
		}
		rt.svc.CreateDraftsFromSalesResponse(ctx, rt.extractor, customerID, ownerID, resp)
	}
}

// OrderDraftSnapshot 观察端点的输入（app 层快照，router 只负责渲染）。
//
// 为什么一次读这么多件：端点要回答的问题不是"有几张草稿"，而是"这个进程的草稿竖
// 现在到底是什么状态"。少了 mode/store/durable，运维就只能从"有计数"反推"已落库"，
// 而 shadow 档恰恰是"有库里的行、但权威副本不在这儿"的那种状态。
type OrderDraftSnapshot struct {
	// Mode 生效档位。已装配时 = **装配期**读到的那一次（改旗须重启，与熔断/审批门同一
	// 口径）；未装配时只能读当前 env —— 那正是"为什么没装配"的答案。
	Mode string
	// Assembled false = 旗子关着（或值无法识别），本进程没有草稿运行时。
	Assembled bool

	Store   string
	Durable bool
	// Counts 当前底座的各状态计数；读失败时 nil，配合 CountsError 看。
	Counts      map[string]int64
	CountsError string

	// Mirror 影子档的对照读数（库侧行数 + 镜像失败计数）；非影子档为 nil。
	Mirror *service.OrderDraftMirrorStatus

	ProducerAttached bool

	// TriggerAttached 销售动作触发器是否已装配（项11b 的可观测面：装配在 Init、
	// 与是否接管分发是两件事，分开回）。
	TriggerAttached bool
	// TriggerEnabled FF_LTC_SALES_TRIGGER 的装配期取值：true = AI 响应由触发器接管分发
	// （否则走只建草稿的老路径）。
	TriggerEnabled bool

	SweepInterval string
	SweepRunning  bool
	SweepRounds   int64
	SweepLast     *service.OrderDraftSweepReport

	SweepExpiredTotal int64
	SweepPurgedTotal  int64
}

// GetOrderDraftSnapshot 读当前草稿运行时状态。端点在 off 档也要能答上话，
// 所以这里永不返回 nil，只返回 Assembled=false 的快照。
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
		// 运行时缺席 ⇒ 触发器也不存在（它住在运行时里）；但开关本身还是要照读，
		// 否则运维问"这台机器到底开没开"时端点会回一个假的 false。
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
		// 累计条数和 rounds 一起带：rounds 空转也 ++，只有这两个数能回答
		// "库里到底少了多少行"（与 approval_runtime_wiring.go 的 ExpiredTotal 同一个读法）。
		snap.SweepExpiredTotal = rt.sweeper.ExpiredTotal()
		snap.SweepPurgedTotal = rt.sweeper.PurgedTotal()
	}
	return snap
}

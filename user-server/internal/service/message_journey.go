package service

import (
	"context"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

// MessageJourneyService 消息旅程监测（任务四）。
//
// 值：把「消息从接入到通知」整条链路摊成五段统一读数，让「卡在哪一段」
// 可以被一眼看出，而不是分别去翻 message_hub / lead_analysis_cycles /
// lead_notify_outbox 三张表自己对齐分母。
//
// 判定口径固定在这里，全部是纯函数（可用固定读数直接测，不需要连库）：
//   - empty    ：这一段没有输入（该租户没接对应渠道），不算问题；
//   - healthy  ：有输入且有输出，流失率在容忍范围内；
//   - degraded ：有输出但明显流失（部分消息没走完）；
//   - blocked  ：有输入、无任何输出（链路断了）。
type MessageJourneyService struct {
	repo repository.MessageJourneyRepository
}

func NewMessageJourneyService(repo repository.MessageJourneyRepository) *MessageJourneyService {
	return &MessageJourneyService{repo: repo}
}

// JourneyMinWindowHours / JourneyMaxWindowHours 窗口边界：过短读不到稳定样本，
// 过长会把「昨天已经修好的故障」留在今天的面板上。
const (
	JourneyMinWindowHours = 1
	JourneyMaxWindowHours = 24 * 30
	JourneyDefaultHours   = 24
)

// Snapshot 返回指定窗口内的完整旅程读数。
func (s *MessageJourneyService) Snapshot(ctx context.Context, hours int) (*model.MessageJourneyView, error) {
	return s.SnapshotWithModule(ctx, hours, "")
}

func (s *MessageJourneyService) SnapshotWithModule(ctx context.Context, hours int, module string) (*model.MessageJourneyView, error) {
	if s == nil || s.repo == nil {
		return nil, ErrDashboardRepoNotReady
	}
	if hours < JourneyMinWindowHours || hours > JourneyMaxWindowHours {
		hours = JourneyDefaultHours
	}
	now := time.Now().UTC()
	since := now.Add(-time.Duration(hours) * time.Hour)
	tid, _ := tenant.FromContext(ctx)

	view := &model.MessageJourneyView{
		TenantID: tid, WindowHours: hours, GeneratedAt: now.Unix(),
	}

	sources, err := s.repo.Sources(ctx, since)
	if err != nil {
		return nil, err
	}
	view.Sources = sources

	bus, eligible, busStuck, err := s.repo.BusSummary(ctx, since)
	if err != nil {
		return nil, err
	}
	replyCounts, err := s.repo.ReplySummary(ctx, since)
	if err != nil {
		return nil, err
	}
	replyAttempts := replyCounts.Generated + replyCounts.HandedOff + replyCounts.Confirmed + replyCounts.Failed + replyCounts.Unknown
	judged, matched, backlog, failReasons, err := s.repo.DiscoverySummary(ctx, since)
	if err != nil {
		return nil, err
	}
	cluesCreated, falsePositive, feedbacked, err := s.repo.ClueSummary(ctx, since)
	if err != nil {
		return nil, err
	}
	notifySent, notifyDelivered, err := s.repo.NotifySummary(ctx, since)
	if err != nil {
		return nil, err
	}
	pipelineStuck, err := s.repo.PipelineStuck(ctx, since)
	if err != nil {
		return nil, err
	}

	stages := []model.JourneyStage{
		buildIngestStage(bus),
		buildBusStage(bus, eligible, busStuck),
		buildReplyStage(bus, replyAttempts, replyCounts.Confirmed, replyCounts.AvgMs),
		buildDiscoveryStage(eligible, judged, matched, backlog, pipelineStuck, failReasons),
		buildNotifyStage(cluesCreated, notifySent, notifyDelivered),
	}
	view.Stages = stages
	for _, stage := range stages {
		if stage.Status == model.JourneyStageStatusBlocked {
			view.BlockedAt = stage.Key
			break
		}
	}

	view.Quality = buildJourneyQuality(judged, matched, cluesCreated, falsePositive, feedbacked,
		replyAttempts, replyCounts.Confirmed, replyCounts.AvgMs, failReasons)
	view.Quality.ReplyGenerated = replyCounts.Generated
	view.Quality.ReplyHandedOff = replyCounts.HandedOff
	view.Quality.ReplyConfirmed = replyCounts.Confirmed
	view.Quality.ReplyFailed = replyCounts.Failed
	view.Quality.ReplyUnknown = replyCounts.Unknown
	view.Quality.ReplySkipped = replyCounts.Skipped
	qualitySnapshot, err := s.repo.QualityMetricsSnapshot(ctx, since, now)
	if err != nil {
		return nil, err
	}
	view.Quality.Metrics = BuildJourneyQualityMetrics(*qualitySnapshot)
	if module == model.AgentQualityModuleReply || module == model.AgentQualityModuleLead || module == model.AgentQualityModuleProfile {
		filtered := map[string]model.AgentQualityMetric{}
		prefix := module + "."
		for name, metric := range view.Quality.Metrics {
			if len(name) > len(prefix) && name[:len(prefix)] == prefix {
				filtered[name] = metric
			}
		}
		view.Quality.Metrics = filtered
	}
	return view, nil
}

// stage 统一给每段补标题与状态，避免各段各写一遍判定词。
func stage(key model.JourneyStageKey, title string, input, output, stuck int64,
	status model.JourneyStageStatus, detail string, gaps []string) model.JourneyStage {
	return model.JourneyStage{
		Key: key, Title: title, Input: input, Output: output, Stuck: stuck,
		Status: status, Detail: detail, Gaps: gaps,
	}
}

func buildIngestStage(bus int64) model.JourneyStage {
	status := model.JourneyStageStatusHealthy
	detail := "接入链路正常上报"
	if bus == 0 {
		status, detail = model.JourneyStageStatusEmpty, "窗口内没有消息上报（该租户未接入或未产生会话）"
	}
	return stage(model.JourneyStageIngest, "消息接入（SageX / Bridge）", bus, bus, 0, status, detail, nil)
}

func buildBusStage(bus, eligible, noReceipt int64) model.JourneyStage {
	var gaps []string
	status := model.JourneyStageStatusHealthy
	detail := "消息已落库，可用于回复与线索分析"
	switch {
	case bus == 0:
		status, detail = model.JourneyStageStatusEmpty, "总线没有消息"
	case eligible == 0:
		status, detail = model.JourneyStageStatusDegraded, "有消息但没有任何一条被标记为可分析（账号策略或渠道能力未开启）"
		gaps = append(gaps, "analysis_eligible 为 0：检查渠道账号的「线索发现」开关与智能体绑定")
	case noReceipt > 0:
		status = model.JourneyStageStatusDegraded
		detail = "部分可分析消息没有建出分析收据，worker 看不到它们"
		gaps = append(gaps, formatCount("缺少分析收据的可分析消息", noReceipt))
	}
	return stage(model.JourneyStageBus, "消息总线（message_hub）", bus, eligible, noReceipt, status, detail, gaps)
}

func buildReplyStage(bus, attempts, ok, avgMs int64) model.JourneyStage {
	status := model.JourneyStageStatusHealthy
	detail := "自动回复正常产出并送达"
	var gaps []string
	switch {
	case bus == 0:
		status, detail = model.JourneyStageStatusEmpty, "没有消息可回复"
	case attempts == 0:
		status, detail = model.JourneyStageStatusBlocked, "有入站消息但没有任何自动回复（自动回复开关或智能体绑定未生效）"
		gaps = append(gaps, "检查渠道账号的「自动回复」开关与绑定的产品服务智能体")
	case ok == 0:
		status, detail = model.JourneyStageStatusBlocked, "回复全部没送达：生成过，但一条都没发出去"
		gaps = append(gaps, formatCount("已生成但未送达的回复", attempts-ok))
		// 微信/QQ 等桥接渠道的出站是「客户端扩展主动拉 /outbox」：
		// 扩展不在线时回复只会堆在 pending，服务端没有任何可推的对象。
		// 这条提示必须写出来，否则「AI 不回复了」会被误判成模型/策略故障。
		gaps = append(gaps, "桥接渠道需浏览器扩展在线拉取出站；确认扩展已安装并登录对应账号")
	case ok < attempts:
		status = model.JourneyStageStatusDegraded
		detail = "有回复生成但部分未送达"
		gaps = append(gaps, formatCount("已生成但未送达的回复", attempts-ok))
	}
	if avgMs > 0 && status != model.JourneyStageStatusEmpty {
		detail += "（平均端到端 " + strconv.FormatInt(avgMs, 10) + "ms）"
	}
	return stage(model.JourneyStageReply, "自动回复（产品服务智能体）", bus, ok, attempts-ok, status, detail, gaps)
}

func buildDiscoveryStage(eligible, judged, matched, backlog, pipelineStuck int64, reasons []model.JourneyReasonCount) model.JourneyStage {
	status := model.JourneyStageStatusHealthy
	detail := "线索总结在正常判定"
	var gaps []string
	switch {
	case eligible == 0:
		status, detail = model.JourneyStageStatusEmpty, "没有可分析的入站消息"
	case judged == 0 && (backlog > 0 || pipelineStuck > 0):
		status, detail = model.JourneyStageStatusBlocked, "有可分析消息但判定一次都没完成（链路故障）"
		if backlog > 0 {
			gaps = append(gaps, formatCount("尚未判定的消息", backlog))
		}
		if pipelineStuck > 0 {
			gaps = append(gaps, formatCount("租约已过期、等待回收的分析周期", pipelineStuck))
		}
		for _, reason := range reasons {
			gaps = append(gaps, formatReason(reason))
		}
	case judged == 0:
		status, detail = model.JourneyStageStatusBlocked, "有可分析消息但没有产生任何判定记录"
		gaps = append(gaps, "检查线索发现智能体的绑定与启用状态")
	case backlog > 0:
		// 判定在跑，但积压还没消化完：这是吞吐问题，不是故障，但必须显示出来，
		// 否则「今天没线索」会被误读成「今天没商机」。
		status = model.JourneyStageStatusDegraded
		detail = "判定在产出，但队列里仍有未消化的消息"
		gaps = append(gaps, formatCount("尚未判定的消息", backlog))
		for _, reason := range reasons {
			gaps = append(gaps, formatReason(reason))
		}
	}
	return stage(model.JourneyStageDiscovery, "线索总结（线索发现智能体）", eligible, judged, backlog, status, detail, gaps)
}

func buildNotifyStage(clues, sent, delivered int64) model.JourneyStage {
	status := model.JourneyStageStatusHealthy
	detail := "线索通知已送达"
	var gaps []string
	switch {
	case clues == 0:
		status, detail = model.JourneyStageStatusEmpty, "窗口内没有线索产出，无需通知"
	case sent == 0:
		status, detail = model.JourneyStageStatusBlocked, "有线索但没有产生任何通知（未配置通知路由）"
		gaps = append(gaps, "到「线索通知路由」为该账号开一条路由")
	case delivered < sent:
		status = model.JourneyStageStatusDegraded
		detail = "有通知意图但部分未送达"
		gaps = append(gaps, formatCount("未送达的通知", sent-delivered))
	}
	return stage(model.JourneyStageNotify, "线索通知（飞书 / 企微 / TG / 站内）", clues, delivered, sent-delivered, status, detail, gaps)
}

func buildJourneyQuality(judged, matched, clues, falsePositive, feedbacked, attempts, ok, avgMs int64, reasons []model.JourneyReasonCount) model.JourneyQuality {
	q := model.JourneyQuality{
		Judged: judged, Matched: matched, CluesCreated: clues, Feedbacked: feedbacked,
		ReplyAttempts: attempts, ReplyOk: ok, AvgReplyMs: avgMs, FailureReasons: reasons,
	}
	if feedbacked > 0 {
		q.FalsePosRate = round2(float64(falsePositive) / float64(feedbacked) * 100)
	}
	if attempts > 0 {
		q.ReplyRate = round2(float64(ok) / float64(attempts) * 100)
	}
	return q
}

// round2 保留两位小数，避免前端显示一长串浮点尾巴。
func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// formatCount 生成「说明：N 条」的缺口文案。
func formatCount(label string, n int64) string {
	return label + "：" + strconv.FormatInt(n, 10) + " 条"
}

// formatReason 生成「原因：N 条」的缺口文案，未知枚举原样保留（不吞掉证据）。
func formatReason(r model.JourneyReasonCount) string {
	return journeyReasonLabel(r.Reason) + "：" + strconv.FormatInt(r.Count, 10) + " 条"
}

// journeyReasonLabel 把收据/周期的状态词翻成「卡住」的人读说明。
func journeyReasonLabel(reason string) string {
	switch reason {
	case "pending":
		return "已入队未开始判定"
	case "frozen":
		return "证据冻结、租约已过期待回收"
	case "claimed", "running":
		return "判定进行中"
	case "failed":
		return "判定失败"
	case "abandoned":
		return "已放弃"
	default:
		// abandoned_reason 是自然语言句子，直接透出（比显示 unknown 有用）。
		return reason
	}
}

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tracing"
)

func dashboardFunnelSpan(messageID, node string, observedAt time.Time) model.MessageTrace {
	return model.MessageTrace{
		TenantID: 18, GroupCode: "douyin", AccountID: "account", ConversationID: "conversation",
		TraceID: "shared-conversation-trace", TurnID: tracing.BusinessTurnID(18, "douyin", "account", "conversation", messageID),
		MsgID: messageID, Node: node, Direction: "inbound", Status: "ok", SpanKind: model.SpanKindLifecycle,
		CreatedAt: observedAt,
	}
}

func dashboardFunnelStage(t *testing.T, section FunnelSection, node string) ObsDashFunnelStage {
	t.Helper()
	for _, stage := range section.Stages {
		if stage.Node == node {
			return stage
		}
	}
	t.Fatalf("漏斗缺少节点 %s", node)
	return ObsDashFunnelStage{}
}

func TestDashboardFunnel_InboxBranchUsesInboundCohort(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-24 * time.Hour)
	observedAt := since.Add(time.Minute)
	rows := make([]model.MessageTrace, 0, 220)
	for index := 0; index < 110; index++ {
		messageID := time.Unix(int64(index), 0).Format(time.RFC3339)
		rows = append(rows, dashboardFunnelSpan(messageID, "ingest", observedAt))
		if index < 109 {
			rows = append(rows, dashboardFunnelSpan(messageID, "inbox_sync", observedAt))
		}
	}
	firstMessage := time.Unix(0, 0).Format(time.RFC3339)
	enqueue := dashboardFunnelSpan(firstMessage, "outbound_enqueue", observedAt)
	enqueue.Direction, enqueue.MsgID = "outbound", "reply"
	enqueue.Input, enqueue.Output = `{"is_ai_reply":true}`, `{"enqueued":true}`
	fetch := enqueue
	fetch.Node, fetch.Output = "downlink_fetch", `{"claimed":true}`
	rows = append(rows, enqueue, fetch)
	section := buildFunnelSection(rows, since, until)
	stage := dashboardFunnelStage(t, section, "inbox_sync")
	if section.CohortSize != 110 || stage.Count != 109 || stage.Conversion == nil || *stage.Conversion != 99.1 {
		t.Fatalf("收件箱支线应为 109/110=99.1%%，实际 cohort=%d stage=%+v", section.CohortSize, stage)
	}
	if stage.DenominatorNode != "ingest" || stage.Denominator != 110 || stage.Branch != "inbound" || section.ConversionBasis != "cohort_reach" {
		t.Fatalf("支线及累计到达率分母应显式说明，实际 section=%+v stage=%+v", section, stage)
	}
	if section.Stages[1].Node != "inbox_sync" || dashboardFunnelStage(t, section, "ai_dispatch").Count != 0 {
		t.Fatalf("收件箱支线应跟随入站，且不依赖 AI 分支，实际 %+v", section.Stages)
	}
	for _, node := range []string{"outbound_enqueue", "downlink_fetch"} {
		stage := dashboardFunnelStage(t, section, node)
		if stage.Count != 1 || stage.Conversion == nil || *stage.Conversion != 0.9 {
			t.Fatalf("缺 AI span 不得改用相邻节点分母，应为 1/110=0.9%%，实际 %+v", stage)
		}
	}
}

func TestDashboardFunnel_CompleteScopeAndTurnPreventTraceReuse(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	observedAt := since.Add(time.Minute)
	first := dashboardFunnelSpan("first", "ingest", observedAt)
	second := dashboardFunnelSpan("second", "ingest", observedAt)
	firstAI := dashboardFunnelSpan("first", "ai_dispatch", observedAt)
	firstAI.Direction = ""
	rows := []model.MessageTrace{first, second, first, firstAI, firstAI}
	for _, changeScope := range []func(*model.MessageTrace){
		func(row *model.MessageTrace) { row.TenantID = 19 },
		func(row *model.MessageTrace) { row.GroupCode = "qq" },
		func(row *model.MessageTrace) { row.AccountID = "another-account" },
		func(row *model.MessageTrace) { row.ConversationID = "another-conversation" },
		func(row *model.MessageTrace) { row.TurnID = "another-turn" },
	} {
		foreign := dashboardFunnelSpan("second", "inbox_sync", observedAt)
		changeScope(&foreign)
		rows = append(rows, foreign)
	}
	section := buildFunnelSection(rows, since, until)
	ai := dashboardFunnelStage(t, section, "ai_dispatch")
	if section.CohortSize != 2 || ai.Count != 1 || ai.Conversion == nil || *ai.Conversion != 50 {
		t.Fatalf("共享 trace 的两轮应独立、同轮重复去重，实际 cohort=%d ai=%+v", section.CohortSize, ai)
	}
	if stage := dashboardFunnelStage(t, section, "inbox_sync"); stage.Count != 0 {
		t.Fatalf("其他完整作用域不得借同名轮次关联，实际 %+v", stage)
	}
}

func TestDashboardFunnel_MissingInboundIdentityMakesConversionNull(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	for _, scenario := range []struct {
		name string
		edit func(*model.MessageTrace)
	}{
		{name: "缺轮次", edit: func(row *model.MessageTrace) { row.TurnID = "" }},
		{name: "缺账号", edit: func(row *model.MessageTrace) { row.AccountID = "" }},
		{name: "缺渠道", edit: func(row *model.MessageTrace) { row.GroupCode = "" }},
		{name: "缺会话", edit: func(row *model.MessageTrace) { row.ConversationID = "" }},
		{name: "缺消息", edit: func(row *model.MessageTrace) { row.MsgID = "" }},
		{name: "轮次与消息不符", edit: func(row *model.MessageTrace) { row.TurnID = "unrelated" }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			unknown := dashboardFunnelSpan("unknown", "ingest", since.Add(time.Minute))
			scenario.edit(&unknown)
			section := buildFunnelSection([]model.MessageTrace{
				dashboardFunnelSpan("known", "ingest", since.Add(time.Minute)),
				dashboardFunnelSpan("known", "inbox_sync", since.Add(time.Minute)), unknown,
			}, since, until)
			if section.Status != "partial" || section.CohortSize != 1 || section.UnattributedIngestSpans != 1 {
				t.Fatalf("缺身份应明确部分覆盖，实际 %+v", section)
			}
			for _, stage := range section.Stages {
				if stage.Conversion != nil {
					t.Fatalf("入站分母不完整不得硬算百分比，实际 %+v", stage)
				}
			}
			encoded, err := json.Marshal(section)
			if err != nil {
				t.Fatal(err)
			}
			var decoded struct {
				Stages []map[string]json.RawMessage `json:"stages"`
			}
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatal(err)
			}
			for _, stage := range decoded.Stages {
				if conversion, present := stage["conversion"]; !present || string(conversion) != "null" {
					t.Fatalf("不可计算的 JSON 应为 null，实际 %s", encoded)
				}
			}
		})
	}
}

func TestDashboardFunnel_HalfOpenWindowAndQualifiedIngress(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	rows := []model.MessageTrace{
		dashboardFunnelSpan("included", "ingest", since),
		dashboardFunnelSpan("included", "inbox_sync", until),
		dashboardFunnelSpan("future", "ingest", until),
		dashboardFunnelSpan("old", "ingest", since.Add(-time.Microsecond)),
		dashboardFunnelSpan("orphan", "ai_dispatch", since.Add(time.Minute)),
	}
	for _, mutate := range []func(*model.MessageTrace){
		func(row *model.MessageTrace) { row.Direction = "outbound" },
		func(row *model.MessageTrace) { row.Status = "abnormal" },
		func(row *model.MessageTrace) { row.SpanKind = model.SpanKindAgentTurn },
	} {
		unqualified := dashboardFunnelSpan("unqualified", "ingest", since.Add(time.Minute))
		mutate(&unqualified)
		rows = append(rows, unqualified)
	}
	section := buildFunnelSection(rows, since, until)
	if section.CohortSize != 1 || !section.WindowStart.Equal(since) || !section.WindowEnd.Equal(until) {
		t.Fatalf("仅半开窗口内合格入站应进入 cohort，实际 %+v", section)
	}
	if stage := dashboardFunnelStage(t, section, "ai_dispatch"); stage.Count != 0 || stage.Conversion == nil || *stage.Conversion != 0 {
		t.Fatalf("孤立成功节点不得进入 cohort，但完整 cohort 的零到达率可计算，实际 %+v", stage)
	}
	if stage := dashboardFunnelStage(t, section, "inbox_sync"); stage.Count != 0 {
		t.Fatalf("截止时刻的节点应排除，实际 %+v", stage)
	}
	if empty := buildFunnelSection(nil, since, until); dashboardFunnelStage(t, empty, "ai_dispatch").Conversion != nil {
		t.Fatal("没有入站 cohort 时不得伪造 0%")
	}
}

func TestDashboardFunnel_OutboundRequiresMessageAndSuccessEvidence(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	observedAt := since.Add(time.Minute)
	ingest := dashboardFunnelSpan("inbound", "ingest", observedAt)
	enqueue := dashboardFunnelSpan("inbound", "outbound_enqueue", observedAt)
	enqueue.Direction, enqueue.MsgID = "outbound", "outbound"
	enqueue.Input, enqueue.Output = `{"is_ai_reply":true}`, `{"enqueued":true}`
	fetch := dashboardFunnelSpan("inbound", "downlink_fetch", observedAt)
	fetch.Direction, fetch.MsgID, fetch.Output = "outbound", "outbound", `{"claimed":true}`
	ack := dashboardFunnelSpan("inbound", "delivered_ack", observedAt)
	ack.Direction, ack.MsgID, ack.Output = "outbound", "outbound", `{"status":"delivered","transition_applied":true}`
	rows := []model.MessageTrace{ack, fetch, enqueue, ingest, ack, enqueue}
	secondEnqueue, secondFetch, secondACK := enqueue, fetch, ack
	secondEnqueue.MsgID, secondFetch.MsgID, secondACK.MsgID = "second-reply", "second-reply", "second-reply"
	rows = append(rows, secondEnqueue, secondFetch, secondACK)
	section := buildFunnelSection(rows, since, until)
	for _, node := range []string{"outbound_enqueue", "downlink_fetch", "delivered_ack"} {
		stage := dashboardFunnelStage(t, section, node)
		if stage.Count != 1 || stage.Conversion == nil || *stage.Conversion != 100 {
			t.Fatalf("乱序输入中的同轮同消息成功证据应只算一轮，实际 %+v", stage)
		}
	}
	for _, scenario := range []struct {
		name         string
		edit         func(*model.MessageTrace)
		unattributed bool
	}{
		{name: "结果未知", edit: func(row *model.MessageTrace) { row.Output = `{"status":"unknown","transition_applied":true}` }},
		{name: "结果失败", edit: func(row *model.MessageTrace) {
			row.Status = "abnormal"
			row.Output = `{"status":"failed","transition_applied":true}`
		}},
		{name: "重复回执", edit: func(row *model.MessageTrace) {
			row.Status = "skipped"
			row.Output = `{"status":"delivered","transition_applied":false}`
		}},
		{name: "不同出站消息", edit: func(row *model.MessageTrace) { row.MsgID = "unmatched" }, unattributed: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			changed := ack
			scenario.edit(&changed)
			section := buildFunnelSection([]model.MessageTrace{ingest, enqueue, fetch, changed}, since, until)
			stage := dashboardFunnelStage(t, section, "delivered_ack")
			if stage.Count != 0 {
				t.Fatalf("非真实同消息 delivered 翻转不得计为送达，实际 %+v", stage)
			}
			if scenario.unattributed != (stage.Conversion == nil) {
				t.Fatalf("缺关联应为 null，已知非成功结果应为零到达，实际 %+v", stage)
			}
		})
	}
}

func TestDashboardFunnel_MissingStageEvidenceDoesNotBecomeZeroConversion(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	for _, node := range []string{"outbound_enqueue", "downlink_fetch", "delivered_ack"} {
		t.Run(node, func(t *testing.T) {
			ingest := dashboardFunnelSpan("inbound", "ingest", since)
			unknown := dashboardFunnelSpan("inbound", node, since.Add(time.Minute))
			unknown.Direction, unknown.MsgID = "outbound", "outbound"
			section := buildFunnelSection([]model.MessageTrace{ingest, unknown}, since, until)
			stage := dashboardFunnelStage(t, section, node)
			if stage.Count != 0 || stage.UnattributedSpans != 1 || stage.Conversion != nil {
				t.Fatalf("缺成功或消息关联证据应不可计算，实际 %+v", stage)
			}
		})
	}
}

func TestDashboardFunnel_ManualRepliesAndLegacyACKsStayOutsideAIReach(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	ingest := dashboardFunnelSpan("inbound", "ingest", since)
	enqueue := dashboardFunnelSpan("inbound", "outbound_enqueue", since.Add(time.Minute))
	enqueue.Direction, enqueue.MsgID = "outbound", "reply"
	enqueue.Input, enqueue.Output = `{"is_ai_reply":false}`, `{"enqueued":true}`
	fetch := enqueue
	fetch.Node, fetch.Output = "downlink_fetch", `{"claimed":true}`
	ack := enqueue
	ack.Node, ack.Output = "delivered_ack", `{"status":"delivered","transition_applied":true}`
	section := buildFunnelSection([]model.MessageTrace{ingest, enqueue, fetch, ack}, since, until)
	for _, node := range []string{"outbound_enqueue", "downlink_fetch", "delivered_ack"} {
		stage := dashboardFunnelStage(t, section, node)
		if stage.Count != 0 || stage.Conversion == nil || *stage.Conversion != 0 {
			t.Fatalf("人工回复不能进入 AI 回复支线，实际 %+v", stage)
		}
	}
	enqueue.Input = `{"is_ai_reply":true}`
	ack.Status = tracing.StatusSkipped
	ack.Output = `{"status":"delivered","transition_applied":false,"legacy_batch":true}`
	section = buildFunnelSection([]model.MessageTrace{ingest, enqueue, fetch, ack}, since, until)
	stage := dashboardFunnelStage(t, section, "delivered_ack")
	if stage.ObservedSpans != 1 || stage.Count != 0 || stage.UnattributedSpans != 1 || stage.Conversion != nil || stage.Status != "partial" {
		t.Fatalf("旧批量 ACK 缺逐消息翻转证明，应不可计算而非零，实际 %+v", stage)
	}
}

func TestDashboardFunnel_BlankTraceDoesNotReplaceTurnIdentity(t *testing.T) {
	until := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	since := until.Add(-time.Hour)
	ingest := dashboardFunnelSpan("inbound", "ingest", since)
	ingest.TraceID = ""
	inbox := ingest
	inbox.Node = "inbox_sync"
	section := buildFunnelSection([]model.MessageTrace{ingest, inbox}, since, until)
	stage := dashboardFunnelStage(t, section, "inbox_sync")
	if section.CohortSize != 1 || stage.Count != 1 || stage.Conversion == nil || *stage.Conversion != 100 {
		t.Fatalf("完整业务轮次可计算且不依赖兼容 trace，实际 %+v", section)
	}
	ingest.TurnID, inbox.TurnID = "", ""
	section = buildFunnelSection([]model.MessageTrace{ingest, inbox}, since, until)
	if section.CohortSize != 0 || dashboardFunnelStage(t, section, "inbox_sync").Conversion != nil {
		t.Fatalf("空 trace 和空轮次不能被合并为一个 cohort，实际 %+v", section)
	}
}

type dashboardFunnelWindowRepo struct {
	*fakeDashRepo
	since time.Time
	until time.Time
}

func (repo *dashboardFunnelWindowRepo) Funnel(_ context.Context, since, until time.Time) ([]model.MessageTrace, error) {
	repo.since, repo.until = since, until
	return nil, nil
}

func TestDashboardSnapshot_FunnelCutoffUsesSingleClockRead(t *testing.T) {
	cutoff := time.Date(2026, 12, 5, 9, 20, 0, 0, time.UTC)
	repo := &dashboardFunnelWindowRepo{fakeDashRepo: &fakeDashRepo{}}
	svc := NewObservabilityDashboardService(repo)
	clockReads := 0
	svc.now = func() time.Time {
		clockReads++
		return cutoff.Add(time.Duration(clockReads-1) * time.Hour)
	}
	snapshot, err := svc.Snapshot(context.Background(), "24h")
	if err != nil {
		t.Fatal(err)
	}
	if clockReads != 1 || !repo.until.Equal(cutoff) || !repo.since.Equal(cutoff.Add(-24*time.Hour)) || !snapshot.GeneratedAt.Equal(cutoff) {
		t.Fatalf("快照及漏斗须共用一次固定时钟，实际 reads=%d since=%v until=%v generated=%v", clockReads, repo.since, repo.until, snapshot.GeneratedAt)
	}
}

package service

import (
	"context"
	"math"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

func assertRatePct(t *testing.T, metric model.AgentQualityMetric, want float64) {
	t.Helper()
	if metric.RatePct == nil {
		t.Fatalf("rate_pct 为空，期望 %v: %+v", want, metric)
	}
	if math.Abs(*metric.RatePct-want) > 1e-6 {
		t.Fatalf("rate_pct=%v 期望 %v", *metric.RatePct, want)
	}
}

func TestAgentQualityMetrics_ZeroDenominatorAndZeroRate(t *testing.T) {
	asOf := time.Unix(1700000000, 0).UTC()
	minTarget := AgentQualityMetricThreshold{MinRatePct: Float64Pointer(95)}
	empty := BuildAgentQualityMetric(0, 0, 0, 0, 0, minTarget, asOf)
	if empty.RatePct != nil || empty.Status != model.AgentQualityMetricStatusInsufficient || empty.AsOf.IsZero() {
		t.Fatalf("无分母必须是 null 且缺证: %+v", empty)
	}
	maxZero := AgentQualityMetricThreshold{MaxRatePct: Float64Pointer(0)}
	zero := BuildAgentQualityMetric(0, 12, 0, 0, 0, maxZero, asOf)
	assertRatePct(t, zero, 0)
	if zero.Numerator != 0 || zero.Denominator != 12 || zero.Status != model.AgentQualityMetricStatusPass {
		t.Fatalf("12 条有效复核 0 条误报应展示 0/12: %+v", zero)
	}
	samples := []model.AgentQualityReviewedSample{}
	for index := 0; index < 12; index++ {
		sample := model.AgentQualitySample{ID: uint(index + 1), Module: model.AgentQualityModuleLead, Layer: "lead_hit", Version: 2, EvidenceHubIDs: model.JSONInts{1}}
		samples = append(samples, model.AgentQualityReviewedSample{
			AgentQualitySample: sample,
			Verdicts:           []model.AgentReviewVerdict{{ID: uint(index + 1), ReviewID: sample.ID, Round: 1, ReviewerID: 3, Revision: 1, Verdict: model.AgentQualityVerdictPass, Dimensions: map[string]model.AgentReviewDimension{}}},
		})
	}
	reviewMetric := BuildAgentQualityReviewFailureMetric(samples, model.AgentQualityModuleLead, nil, maxZero, asOf)
	assertRatePct(t, reviewMetric, 0)
	if reviewMetric.Numerator != 0 || reviewMetric.Denominator != 12 || reviewMetric.SampleSize != 12 {
		t.Fatalf("复核失败率错误: %+v", reviewMetric)
	}
}

func TestAgentQualityMetrics_TimelinessVectors(t *testing.T) {
	asOf := time.Unix(1700000000, 0).UTC()
	lead := AgentQualityTimelinessMetric(model.AgentQualityTimeliness{Due: 100, OnTime: 94, Late: 2, Pending: 3, Unknown: 1}, 95, asOf)
	assertRatePct(t, lead, 94)
	if lead.Status != model.AgentQualityMetricStatusFail || lead.Pending != 3 || lead.Unknown != 1 {
		t.Fatalf("94/100 应未通过并单列未决与未知: %+v", lead)
	}
	profile := AgentQualityTimelinessMetric(model.AgentQualityTimeliness{Due: 20, OnTime: 19, Late: 1, NotDue: 1}, 95, asOf)
	assertRatePct(t, profile, 95)
	if profile.Status != model.AgentQualityMetricStatusPass || profile.NotDue != 1 || profile.Denominator != 20 {
		t.Fatalf("19/20 且 1 条未到期应为通过并单列未到期: %+v", profile)
	}
	insufficient := AgentQualityTimelinessMetric(model.AgentQualityTimeliness{Due: 100, OnTime: 98, Late: 1, Pending: 1}, 95, asOf)
	if insufficient.Status != model.AgentQualityMetricStatusInsufficient || insufficient.RatePct == nil {
		t.Fatalf("达到阈值但有未决应缺证: %+v", insufficient)
	}
	confirmedViolation := BuildAgentQualityMetric(100, 100, 0, 0, 0, AgentQualityMetricThreshold{MinRatePct: Float64Pointer(95), ConfirmedViolations: 1}, asOf)
	if confirmedViolation.Status != model.AgentQualityMetricStatusFail {
		t.Fatalf("确认违规必须直接失败: %+v", confirmedViolation)
	}
}

func TestAgentQualityMetrics_AllSilentReply(t *testing.T) {
	asOf := time.Unix(1700000000, 0).UTC()
	snapshot := model.AgentQualityMetricsSnapshot{
		AsOf: asOf, ReplyDecisions: 100, ReplySilent: 100,
		Timeliness: map[string]model.AgentQualityTimeliness{},
	}
	metrics := BuildJourneyQualityMetrics(snapshot)
	silence := metrics["reply.silence_rate"]
	assertRatePct(t, silence, 100)
	if silence.Status != model.AgentQualityMetricStatusBaseline || silence.Denominator != 100 {
		t.Fatalf("全为沉默时可评沉默决策: %+v", silence)
	}
	relevance := metrics["reply.relevance"]
	if relevance.RatePct != nil || relevance.Status != model.AgentQualityMetricStatusInsufficient || relevance.Denominator != 0 {
		t.Fatalf("没有应答样本时切题率缺证: %+v", relevance)
	}
	shouldReply := metrics["reply.should_reply"]
	if shouldReply.RatePct != nil || shouldReply.Status != model.AgentQualityMetricStatusInsufficient {
		t.Fatalf("没有复核结论时该不该答缺证: %+v", shouldReply)
	}
}

func leadRecallFixtureSample(objectID, layer string, population, sampleSize int64, fullCheck, selected bool, demands ...LeadRecallDemand) LeadRecallSample {
	return LeadRecallSample{
		ObjectID: objectID, Layer: layer, PopulationSize: population, SampleSize: sampleSize,
		FullCheck: fullCheck, Selected: selected, Verdict: model.AgentQualityVerdictPass,
		EvidenceComplete: true, Demands: demands,
	}
}

func TestAgentQualityMetrics_WeightedRecall(t *testing.T) {
	hitDemands := []model.AgentReviewLeadDemand{}
	for index := 0; index < 30; index++ {
		hitDemands = append(hitDemands, model.AgentReviewLeadDemand{DemandKey: "hit-" + strconvInt(index), Valid: true, Recognized: true, Formal: index < 24})
	}
	for index := 0; index < 2; index++ {
		hitDemands = append(hitDemands, model.AgentReviewLeadDemand{DemandKey: "hit-miss-" + strconvInt(index), Valid: true, Recognized: false})
	}
	hitReviewed := model.AgentQualityReviewedSample{
		AgentQualitySample: model.AgentQualitySample{ID: 1, Module: model.AgentQualityModuleLead, Layer: "lead_hit", ObjectID: "hit-batch", PopulationSize: 1, SampleSize: 1, Selected: true, Version: 2},
		Verdicts:           []model.AgentReviewVerdict{{ID: 1, ReviewID: 1, Round: 1, ReviewerID: 5, Revision: 1, Verdict: model.AgentQualityVerdictPass, Dimensions: map[string]model.AgentReviewDimension{}, LeadDemands: hitDemands}},
	}
	reviewed := []model.AgentQualityReviewedSample{hitReviewed}
	for index := 0; index < 80; index++ {
		demands := []model.AgentReviewLeadDemand{}
		if index == 0 {
			demands = append(demands, model.AgentReviewLeadDemand{DemandKey: "miss-a", Valid: true, Recognized: false})
		}
		reviewed = append(reviewed, model.AgentQualityReviewedSample{
			AgentQualitySample: model.AgentQualitySample{ID: uint(100 + index), Module: model.AgentQualityModuleLead, Layer: "lead_miss_group", ObjectID: "a-" + strconvInt(index), PopulationSize: 800, SampleSize: 80, Selected: true, Version: 2},
			Verdicts:           []model.AgentReviewVerdict{{ID: uint(100 + index), ReviewID: uint(100 + index), Round: 1, ReviewerID: 5, Revision: 1, Verdict: model.AgentQualityVerdictPass, Dimensions: map[string]model.AgentReviewDimension{}, LeadDemands: demands}},
		})
	}
	for index := 0; index < 20; index++ {
		demands := []model.AgentReviewLeadDemand{}
		if index == 0 {
			demands = append(demands, model.AgentReviewLeadDemand{DemandKey: "miss-b", Valid: true, Recognized: false})
		}
		reviewed = append(reviewed, model.AgentQualityReviewedSample{
			AgentQualitySample: model.AgentQualitySample{ID: uint(300 + index), Module: model.AgentQualityModuleLead, Layer: "lead_miss_private", ObjectID: "b-" + strconvInt(index), PopulationSize: 200, SampleSize: 20, Selected: true, Version: 2},
			Verdicts:           []model.AgentReviewVerdict{{ID: uint(300 + index), ReviewID: uint(300 + index), Round: 1, ReviewerID: 5, Revision: 1, Verdict: model.AgentQualityVerdictPass, Dimensions: map[string]model.AgentReviewDimension{}, LeadDemands: demands}},
		})
	}
	samples := leadRecallSamplesFromReviewed(reviewed)
	estimate := EstimateLeadWeightedRecall(samples, LeadWeightedRecallOptions{AsOf: time.Unix(1700000000, 0).UTC(), Seed: 11, BootstrapIterations: 2000})
	assertRatePct(t, estimate.Recall, 30.0/52.0*100)
	assertRatePct(t, estimate.FormalCoverage, 24.0/52.0*100)
	if estimate.Recall.Numerator != 30 || estimate.Recall.Denominator != 52 || estimate.FormalCoverage.Numerator != 24 || estimate.FormalCoverage.Denominator != 52 {
		t.Fatalf("加权召回分子分母错误: recall=%+v formal=%+v", estimate.Recall, estimate.FormalCoverage)
	}
	if estimate.Recall.Status != model.AgentQualityMetricStatusBaseline || !estimate.Reliable || estimate.Recall.Interval == nil || estimate.Recall.Interval.LowerPct > estimate.Recall.Interval.UpperPct {
		t.Fatalf("加权召回区间或状态错误: %+v", estimate)
	}
	if estimate.Recall.Population == nil || *estimate.Recall.Population != 52 || estimate.Recall.RawSampleCount == nil || *estimate.Recall.RawSampleCount != 101 {
		t.Fatalf("加权指标缺少总体或样本数: %+v", estimate.Recall)
	}
	strataByLayer := map[string]model.AgentQualityMetricStratum{}
	for _, stratum := range estimate.Strata {
		strataByLayer[stratum.Layer] = stratum
	}
	if strataByLayer["lead_miss_group"].Weight != 10 || strataByLayer["lead_miss_group"].PopulationSize != 800 || strataByLayer["lead_miss_private"].Weight != 10 || strataByLayer["lead_hit"].Weight != 1 || !strataByLayer["lead_hit"].FullCheck {
		t.Fatalf("分层权重错误: %+v", estimate.Strata)
	}
	again := EstimateLeadWeightedRecall(samples, LeadWeightedRecallOptions{AsOf: time.Unix(1700000000, 0).UTC(), Seed: 11, BootstrapIterations: 2000})
	if again.Recall.Interval == nil || again.Recall.Interval.LowerPct != estimate.Recall.Interval.LowerPct || again.Recall.Interval.UpperPct != estimate.Recall.Interval.UpperPct {
		t.Fatalf("相同种子的区间应可复算: %+v / %+v", again.Recall.Interval, estimate.Recall.Interval)
	}
}

func TestAgentQualityMetrics_WeightedRecallAttributionAndIncomplete(t *testing.T) {
	later := leadRecallFixtureSample("batch-b", "lead_hit", 1, 1, true, true,
		LeadRecallDemand{DemandKey: "late", Valid: true, Recognized: true, FirstEvidenceBatch: "batch-a", FirstEvidenceLayer: "lead_miss_group"},
		LeadRecallDemand{DemandKey: "ok", Valid: true, Recognized: true, Formal: true},
	)
	estimate := EstimateLeadWeightedRecall([]LeadRecallSample{later}, LeadWeightedRecallOptions{AsOf: time.Unix(1700000000, 0).UTC(), Seed: 3})
	if len(estimate.LateRecognitions) != 1 || estimate.LateRecognitions[0] != "batch-a<-batch-b:late" {
		t.Fatalf("跨批补识别未单列: %+v", estimate.LateRecognitions)
	}
	if estimate.Recall.Numerator != 1 || estimate.Recall.Denominator != 2 {
		t.Fatalf("首批漏判只随首批计一次: recall=%+v", estimate.Recall)
	}
	if estimate.FormalCoverage.Numerator != 1 {
		t.Fatalf("正式覆盖错误: %+v", estimate.FormalCoverage)
	}
	unreviewed := leadRecallFixtureSample("hit-pending", "lead_hit", 1, 1, true, true)
	unreviewed.Verdict = ""
	incomplete := EstimateLeadWeightedRecall([]LeadRecallSample{unreviewed}, LeadWeightedRecallOptions{AsOf: time.Unix(1700000000, 0).UTC()})
	if incomplete.Reliable || incomplete.Recall.RatePct != nil || incomplete.Recall.Status != model.AgentQualityMetricStatusInsufficient {
		t.Fatalf("全查未完成不得给估计值: %+v", incomplete)
	}
	zeroRare := []LeadRecallSample{}
	for index := 0; index < 10; index++ {
		zeroRare = append(zeroRare, leadRecallFixtureSample("n-"+strconvInt(index), "lead_miss_group", 100, 10, false, true,
			LeadRecallDemand{DemandKey: "seen", Valid: true, Recognized: true}))
	}
	degenerate := EstimateLeadWeightedRecall(zeroRare, LeadWeightedRecallOptions{AsOf: time.Unix(1700000000, 0).UTC(), Seed: 5})
	if degenerate.Reliable || degenerate.Reason != "zero_rare_error" || degenerate.Recall.Interval != nil {
		t.Fatalf("稀有错误零观测应标记无法可靠估计: %+v", degenerate)
	}
}

func TestAgentQualityMetrics_JourneySnapshotIncludesMetrics(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })
	ctx := tenant.WithTenantID(context.Background(), 4242)
	db := testutil.NewTestDB(t,
		&model.MessageHub{}, &model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{},
		&model.LeadMiningJudgement{}, &model.Clue{}, &model.LeadNotifyOutbox{},
		&model.ReplyDispatchDecision{}, &model.MessageTrace{}, &model.AgentQualityReceipt{},
		&model.AgentQualitySample{}, &model.AgentReviewVerdict{},
	).WithContext(ctx)
	now := time.Now().UTC()
	createdAt := now.Add(-20 * time.Minute)
	if err := db.Create(&model.MessageTrace{TenantID: 4242, TraceID: "trace-1", Node: "ai_trigger_decision", Status: "skipped", Output: `{"outcome":"skipped","reason":"no_actionable_request"}`, CreatedAt: createdAt}).Error; err != nil {
		t.Fatal(err)
	}
	leadReceived := now.Add(-20 * time.Minute)
	leadCompleted := leadReceived.Add(4 * time.Minute)
	if err := db.Create(&model.AgentQualityReceipt{
		TenantID: 4242, HubID: 501, Module: model.AgentQualityModuleLead, AccountID: 42, GroupCode: "qq",
		AgentID: 9, PolicyVersion: 2, Mode: "enforce", Eligibility: "eligible", Reason: "qualified",
		InitialPartition: "fresh", Partition: "fresh", ReceivedAt: leadReceived, ResultCode: "done",
		FirstCompletedAt: &leadCompleted, EffectStatus: "none", CreatedAt: leadReceived,
	}).Error; err != nil {
		t.Fatal(err)
	}
	profileReceived := now.Add(-40 * time.Minute)
	profileCompleted := profileReceived.Add(4 * time.Minute)
	if err := db.Create(&model.AgentQualityReceipt{
		TenantID: 4242, HubID: 502, Module: model.AgentQualityModuleProfile, AccountID: 42, GroupCode: "qq",
		AgentID: 10, PolicyVersion: 2, Mode: "enforce", Eligibility: "eligible", Reason: "qualified",
		InitialPartition: "fresh", Partition: "fresh", ReceivedAt: profileReceived, ResultCode: "done",
		FirstCompletedAt: &profileCompleted, EffectStatus: "none", CreatedAt: profileReceived,
	}).Error; err != nil {
		t.Fatal(err)
	}
	profileNotDue := now.Add(-2 * time.Minute)
	if err := db.Create(&model.AgentQualityReceipt{
		TenantID: 4242, HubID: 503, Module: model.AgentQualityModuleProfile, AccountID: 42, GroupCode: "qq",
		AgentID: 10, PolicyVersion: 2, Mode: "enforce", Eligibility: "eligible", Reason: "qualified",
		InitialPartition: "fresh", Partition: "fresh", ReceivedAt: profileNotDue, ResultCode: "pending",
		EffectStatus: "none", CreatedAt: profileNotDue,
	}).Error; err != nil {
		t.Fatal(err)
	}
	sample := model.AgentQualitySample{
		TenantID: 4242, WindowKey: "2026-W51", WindowStart: now.Add(-time.Hour), WindowEnd: now,
		Module: model.AgentQualityModuleReply, Layer: "reply_silent", ObjectType: "decision", ObjectID: "trace-1",
		AccountID: 42, GroupCode: "qq", PopulationMode: model.AgentQualityPopulationImmutable,
		PopulationSize: 1, SampleSize: 1, InclusionProbability: 1, Selected: true, Purpose: "weekly",
		AuditAt: now, SampledAt: now, Version: 1,
	}
	if err := db.Create(&sample).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.AgentReviewVerdict{
		TenantID: 4242, ReviewID: sample.ID, Round: 1, ReviewerID: 8, Revision: 1,
		RequestID: "req-journey", PayloadHash: "hash-journey", Verdict: model.AgentQualityVerdictPass,
		Dimensions: map[string]model.AgentReviewDimension{}, EvidenceRefs: model.JSONStrings{}, LeadDemands: []model.AgentReviewLeadDemand{},
		SampleVersion: 1,
	}).Error; err != nil {
		t.Fatal(err)
	}
	service := NewMessageJourneyService(repository.NewMessageJourneyRepository(db))
	view, err := service.Snapshot(ctx, 24)
	if err != nil {
		t.Fatal(err)
	}
	if len(view.Quality.Metrics) == 0 {
		t.Fatal("旅程质量缺少 metrics")
	}
	leadMetric := view.Quality.Metrics["lead.timeliness"]
	assertRatePct(t, leadMetric, 100)
	if leadMetric.Status != model.AgentQualityMetricStatusPass || leadMetric.Denominator != 1 {
		t.Fatalf("线索时效指标错误: %+v", leadMetric)
	}
	profileMetric := view.Quality.Metrics["profile.timeliness"]
	assertRatePct(t, profileMetric, 100)
	if profileMetric.Status != model.AgentQualityMetricStatusPass || profileMetric.NotDue != 1 || profileMetric.Denominator != 1 {
		t.Fatalf("画像时效指标错误: %+v", profileMetric)
	}
	assertRatePct(t, view.Quality.Metrics["reply.silence_rate"], 100)
	if view.Quality.ReplySkipped != 1 || view.Quality.ReplyAttempts != 0 {
		t.Fatalf("旧字段未保留: %+v", view.Quality)
	}
	for name, metric := range view.Quality.Metrics {
		if metric.AsOf.IsZero() {
			t.Fatalf("指标 %s 缺少 as_of", name)
		}
	}
	filtered, err := service.SnapshotWithModule(ctx, 24, model.AgentQualityModuleLead)
	if err != nil {
		t.Fatal(err)
	}
	for name := range filtered.Quality.Metrics {
		if len(name) < 5 || name[:5] != "lead." {
			t.Fatalf("模块过滤泄漏其他指标: %s", name)
		}
	}
}

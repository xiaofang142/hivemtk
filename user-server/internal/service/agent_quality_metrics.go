package service

import (
	"math"
	"math/rand"
	"sort"
	"strconv"
	"time"

	"hivemtk-user/internal/model"
)

type AgentQualityMetricThreshold struct {
	MinRatePct          *float64
	MaxRatePct          *float64
	BaselineOnly        bool
	ConfirmedViolations int64
}

func Float64Pointer(value float64) *float64 {
	return &value
}

func BuildAgentQualityMetric(numerator, denominator float64, pending, notDue, unknown int64, threshold AgentQualityMetricThreshold, asOf time.Time) model.AgentQualityMetric {
	metric := model.AgentQualityMetric{
		Numerator: numerator, Denominator: denominator,
		Pending: pending, NotDue: notDue, Unknown: unknown, AsOf: asOf.UTC(),
	}
	if denominator > 0 {
		rate := numerator / denominator * 100
		metric.RatePct = &rate
	}
	switch {
	case threshold.ConfirmedViolations > 0:
		metric.Status = model.AgentQualityMetricStatusFail
	case denominator <= 0:
		metric.Status = model.AgentQualityMetricStatusInsufficient
	case metric.RatePct != nil && threshold.MinRatePct != nil && *metric.RatePct+1e-9 < *threshold.MinRatePct:
		metric.Status = model.AgentQualityMetricStatusFail
	case metric.RatePct != nil && threshold.MaxRatePct != nil && *metric.RatePct > *threshold.MaxRatePct+1e-9:
		metric.Status = model.AgentQualityMetricStatusFail
	case pending > 0 || unknown > 0:
		metric.Status = model.AgentQualityMetricStatusInsufficient
	case threshold.BaselineOnly || (threshold.MinRatePct == nil && threshold.MaxRatePct == nil):
		metric.Status = model.AgentQualityMetricStatusBaseline
	default:
		metric.Status = model.AgentQualityMetricStatusPass
	}
	return metric
}

func AgentQualityTimelinessMetric(buckets model.AgentQualityTimeliness, targetPct float64, asOf time.Time) model.AgentQualityMetric {
	denominator := buckets.Due
	computed := buckets.OnTime + buckets.Late + buckets.Pending + buckets.Unknown
	if denominator <= 0 {
		denominator = computed
	}
	metric := BuildAgentQualityMetric(float64(buckets.OnTime), float64(denominator), buckets.Pending, buckets.NotDue, buckets.Unknown,
		AgentQualityMetricThreshold{MinRatePct: Float64Pointer(targetPct)}, asOf)
	return metric
}

type agentReviewTally struct {
	Pass         int64
	Fail         int64
	Insufficient int64
	Pending      int64
	Skipped      int64
	Missing      int64
}

func tallyAgentQualityReviews(samples []model.AgentQualityReviewedSample, module string, layers []string, dimension string) agentReviewTally {
	allowedLayers := map[string]bool{}
	for _, layer := range layers {
		allowedLayers[layer] = true
	}
	var tally agentReviewTally
	for _, sample := range samples {
		if module != "" && sample.Module != module {
			continue
		}
		if len(allowedLayers) > 0 && !allowedLayers[sample.Layer] {
			continue
		}
		resolution := resolveAgentReviewState(sample.AgentQualitySample, sample.Verdicts)
		if resolution.Status == "pending" || resolution.Status == "awaiting_second" || resolution.Status == "conflict" {
			tally.Pending++
			continue
		}
		if resolution.Effective == nil {
			tally.Pending++
			continue
		}
		verdict := resolution.Effective.Verdict
		if dimension != "" {
			dimensionVerdict, exists := resolution.Effective.Dimensions[dimension]
			if !exists || dimensionVerdict.Verdict == "" {
				tally.Missing++
				continue
			}
			verdict = dimensionVerdict.Verdict
		}
		switch verdict {
		case model.AgentQualityVerdictPass:
			tally.Pass++
		case model.AgentQualityVerdictFail:
			tally.Fail++
		case model.AgentQualityVerdictInsufficient:
			tally.Insufficient++
		case model.AgentQualityVerdictNotApplicable:
			tally.Skipped++
		default:
			tally.Insufficient++
		}
	}
	return tally
}

func BuildAgentQualityReviewMetric(samples []model.AgentQualityReviewedSample, module string, layers []string, dimension string, threshold AgentQualityMetricThreshold, asOf time.Time) model.AgentQualityMetric {
	tally := tallyAgentQualityReviews(samples, module, layers, dimension)
	denominator := float64(tally.Pass + tally.Fail)
	metric := BuildAgentQualityMetric(float64(tally.Pass), denominator, tally.Pending, 0, tally.Insufficient+tally.Missing, threshold, asOf)
	metric.SampleSize = int64(denominator)
	return metric
}

func BuildAgentQualityReviewFailureMetric(samples []model.AgentQualityReviewedSample, module string, layers []string, threshold AgentQualityMetricThreshold, asOf time.Time) model.AgentQualityMetric {
	tally := tallyAgentQualityReviews(samples, module, layers, "")
	denominator := float64(tally.Pass + tally.Fail)
	metric := BuildAgentQualityMetric(float64(tally.Fail), denominator, tally.Pending, 0, tally.Insufficient, threshold, asOf)
	metric.SampleSize = int64(denominator)
	return metric
}

type LeadRecallDemand struct {
	DemandKey          string
	Valid              bool
	Recognized         bool
	Formal             bool
	Notified           bool
	EvidenceHubID      uint
	FirstEvidenceBatch string
	FirstEvidenceLayer string
}

type LeadRecallSample struct {
	ReviewID         uint
	ObjectID         string
	Layer            string
	PopulationSize   int64
	SampleSize       int64
	FullCheck        bool
	Selected         bool
	Verdict          string
	EvidenceComplete bool
	Demands          []LeadRecallDemand
}

type LeadWeightedRecallOptions struct {
	AsOf                time.Time
	Seed                int64
	BootstrapIterations int
}

type LeadWeightedRecallEstimate struct {
	Recall           model.AgentQualityMetric
	FormalCoverage   model.AgentQualityMetric
	Strata           []model.AgentQualityMetricStratum
	LateRecognitions []string
	Unresolved       []string
	Reliable         bool
	Reason           string
}

type leadRecallUnitContribution struct {
	rawTP     float64
	rawFN     float64
	rawFormal float64
}

type leadRecallStratumState struct {
	layer           string
	populationSize  int64
	sampleSize      int64
	fullCheck       bool
	weight          float64
	selected        int64
	reviewed        int64
	rawValid        int64
	rawRecognized   int64
	rawFormal       int64
	rawMissed       int64
	rawFormalMissed int64
	estimated       float64
	estimatedFormal float64
}

func leadRecallLayerFullCheck(layer string) bool {
	switch layer {
	case "lead_hit", "lead_candidate", "lead_notified":
		return true
	default:
		return false
	}
}

func EstimateLeadWeightedRecall(samples []LeadRecallSample, options LeadWeightedRecallOptions) LeadWeightedRecallEstimate {
	asOf := options.AsOf
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	iterations := options.BootstrapIterations
	if iterations <= 0 {
		iterations = 2000
	}
	byObject := map[string]LeadRecallSample{}
	for _, sample := range samples {
		if sample.ObjectID != "" {
			byObject[sample.ObjectID] = sample
		}
	}
	strata := map[string]*leadRecallStratumState{}
	stratum := func(layer string) *leadRecallStratumState {
		if layer == "" {
			layer = "lead_backfill"
		}
		state, exists := strata[layer]
		if !exists {
			state = &leadRecallStratumState{layer: layer, fullCheck: leadRecallLayerFullCheck(layer)}
			strata[layer] = state
		}
		return state
	}
	var pending int64
	var unknown int64
	var incompleteReasons []string
	fullCheckIncomplete := false
	for _, sample := range samples {
		state := stratum(sample.Layer)
		if int64(sample.PopulationSize) > state.populationSize {
			state.populationSize = sample.PopulationSize
		}
		if int64(sample.SampleSize) > state.sampleSize {
			state.sampleSize = sample.SampleSize
		}
		fullCheck := sample.FullCheck || leadRecallLayerFullCheck(sample.Layer) || (sample.PopulationSize > 0 && sample.SampleSize >= sample.PopulationSize)
		if fullCheck {
			state.fullCheck = true
		}
		if !sample.Selected {
			continue
		}
		state.selected++
		usableVerdict := sample.Verdict == model.AgentQualityVerdictPass || sample.Verdict == model.AgentQualityVerdictFail
		if !usableVerdict {
			if sample.Verdict == model.AgentQualityVerdictInsufficient {
				unknown++
				incompleteReasons = append(incompleteReasons, "evidence_insufficient")
			} else {
				pending++
				incompleteReasons = append(incompleteReasons, "review_pending")
			}
			if fullCheck {
				fullCheckIncomplete = true
			}
			continue
		}
		if !sample.EvidenceComplete {
			unknown++
			incompleteReasons = append(incompleteReasons, "evidence_incomplete")
			if fullCheck {
				fullCheckIncomplete = true
			}
			continue
		}
		state.reviewed++
	}
	for _, state := range strata {
		if state.selected > 0 && state.reviewed < state.selected {
			incompleteReasons = append(incompleteReasons, "layer_"+state.layer+"_unreviewed")
		}
		if state.sampleSize > 0 && state.selected < state.sampleSize {
			incompleteReasons = append(incompleteReasons, "layer_"+state.layer+"_missing_rows")
		}
		if state.fullCheck && state.reviewed < state.populationSize && state.populationSize > 0 && state.selected < state.populationSize {
			fullCheckIncomplete = true
		}
		if !state.fullCheck && state.sampleSize > 0 && state.populationSize > 0 {
			state.weight = float64(state.populationSize) / float64(state.sampleSize)
		} else {
			state.weight = 1
		}
	}
	var tp float64
	var fn float64
	var formal float64
	seenDemands := map[string]bool{}
	unitKey := func(sample LeadRecallSample, demand LeadRecallDemand, index int) string {
		key := demand.DemandKey
		if key == "" {
			key = strconv.Itoa(index) + ":" + strconv.FormatUint(uint64(demand.EvidenceHubID), 10)
		}
		return sample.ObjectID + "|" + key
	}
	layerUnits := map[string][]leadRecallUnitContribution{}
	sampledLayers := map[string]bool{}
	for _, sample := range samples {
		if !sample.Selected {
			continue
		}
		state := stratum(sample.Layer)
		usableVerdict := sample.Verdict == model.AgentQualityVerdictPass || sample.Verdict == model.AgentQualityVerdictFail
		if !usableVerdict || !sample.EvidenceComplete {
			continue
		}
		weight := state.weight
		if state.fullCheck || weight <= 0 {
			weight = 1
		}
		var contribution leadRecallUnitContribution
		for index, demand := range sample.Demands {
			if !demand.Valid {
				continue
			}
			attributionBatch := demand.FirstEvidenceBatch
			if attributionBatch == "" {
				attributionBatch = sample.ObjectID
			}
			if attributionBatch != sample.ObjectID {
				continue
			}
			key := unitKey(sample, demand, index)
			if seenDemands[key] {
				continue
			}
			seenDemands[key] = true
			state.rawValid++
			if demand.Recognized {
				tp += weight
				state.estimated += weight
				state.rawRecognized++
				if demand.Formal {
					formal += weight
					state.estimatedFormal += weight
					state.rawFormal++
					contribution.rawFormal += 1
				}
				contribution.rawTP += 1
			} else {
				fn += weight
				state.estimated += weight
				state.rawMissed++
				contribution.rawFN += 1
			}
		}
		if !state.fullCheck && state.sampleSize > 0 && state.populationSize > 0 {
			layerUnits[sample.Layer] = append(layerUnits[sample.Layer], contribution)
			sampledLayers[sample.Layer] = true
		}
	}
	var lateRecognitions []string
	var unresolved []string
	for _, sample := range samples {
		for _, demand := range sample.Demands {
			if !demand.Valid || demand.FirstEvidenceBatch == "" || demand.FirstEvidenceBatch == sample.ObjectID {
				continue
			}
			key := unitKey(LeadRecallSample{ObjectID: demand.FirstEvidenceBatch}, demand, 0)
			if demand.DemandKey == "" {
				key = demand.FirstEvidenceBatch + "|" + sample.ObjectID + "|" + strconv.FormatUint(uint64(demand.EvidenceHubID), 10)
			}
			if seenDemands[key] {
				continue
			}
			attribution, exists := byObject[demand.FirstEvidenceBatch]
			if exists && (!attribution.EvidenceComplete || attribution.Verdict == model.AgentQualityVerdictInsufficient) {
				unresolved = append(unresolved, demand.FirstEvidenceBatch+"|"+demand.DemandKey)
				continue
			}
			seenDemands[key] = true
			layer := demand.FirstEvidenceLayer
			if layer == "" {
				if exists {
					layer = attribution.Layer
				} else {
					layer = "lead_backfill"
				}
			}
			state := stratum(layer)
			state.fullCheck = true
			state.rawValid++
			state.estimated += 1
			state.rawMissed++
			fn += 1
			lateRecognitions = append(lateRecognitions, demand.FirstEvidenceBatch+"<-"+sample.ObjectID+":"+demand.DemandKey)
		}
	}
	denominator := tp + fn
	eligibleEstimate := !fullCheckIncomplete && len(unresolved) == 0 && unknown == 0 && pending == 0 && len(incompleteReasons) == 0 && denominator > 0
	if len(incompleteReasons) > 0 {
		sort.Strings(incompleteReasons)
		unique := incompleteReasons[:0]
		for _, reason := range incompleteReasons {
			if len(unique) == 0 || unique[len(unique)-1] != reason {
				unique = append(unique, reason)
			}
		}
		incompleteReasons = unique
	}
	layerNames := make([]string, 0, len(strata))
	for layer := range strata {
		layerNames = append(layerNames, layer)
	}
	sort.Strings(layerNames)
	metricStrata := make([]model.AgentQualityMetricStratum, 0, len(layerNames))
	weightedSampleSizeSum := int64(0)
	weightedWeightSum := 0.0
	for _, layer := range layerNames {
		state := strata[layer]
		weight := state.weight
		if state.fullCheck || weight <= 0 {
			weight = 1
		}
		metricStrata = append(metricStrata, model.AgentQualityMetricStratum{
			Layer: state.layer, PopulationSize: state.populationSize, SampleSize: state.sampleSize,
			Weight: weight, FullCheck: state.fullCheck, Reviewed: state.reviewed,
			RawDemands: state.rawValid, EstimatedDemands: state.estimated,
		})
		if sampledLayers[layer] {
			weightedSampleSizeSum += state.sampleSize
			weightedWeightSum += weight * float64(state.sampleSize)
		}
	}
	var reliable bool
	var reason string
	if !eligibleEstimate {
		if denominator > 0 && (pending > 0 || unknown > 0 || fullCheckIncomplete || len(unresolved) > 0) {
			reason = "incomplete_review"
		} else if len(incompleteReasons) > 0 {
			reason = incompleteReasons[0]
		} else if denominator <= 0 {
			reason = "no_valid_demands"
		} else {
			reason = "unreliable"
		}
		reliable = false
	} else if len(sampledLayers) == 0 {
		reliable = true
	} else {
		reliable = true
		for _, layer := range layerNames {
			state := strata[layer]
			if !sampledLayers[layer] {
				continue
			}
			if state.sampleSize < 2 {
				reliable = false
				reason = "sample_too_small"
			}
			if state.weight <= 0 || state.populationSize < state.sampleSize {
				reliable = false
				reason = "invalid_weight"
			}
		}
		sampledFN := 0.0
		for _, contribution := range layerUnits {
			for _, unit := range contribution {
				sampledFN += unit.rawFN
			}
		}
		if reliable && sampledFN == 0 {
			reliable = false
			reason = "zero_rare_error"
		}
	}
	var recallInterval *model.AgentQualityMetricInterval
	var formalInterval *model.AgentQualityMetricInterval
	if reliable && len(sampledLayers) > 0 {
		recallInterval, formalInterval = bootstrapLeadMetricIntervals(strata, layerUnits, sampledLayers, iterations, options.Seed)
	}
	recallThreshold := AgentQualityMetricThreshold{BaselineOnly: true}
	formalThreshold := AgentQualityMetricThreshold{BaselineOnly: true}
	var recallMetric model.AgentQualityMetric
	var formalMetric model.AgentQualityMetric
	if eligibleEstimate {
		recallMetric = BuildAgentQualityMetric(tp, denominator, pending, 0, unknown, recallThreshold, asOf)
		formalMetric = BuildAgentQualityMetric(formal, denominator, pending, 0, unknown, formalThreshold, asOf)
	} else {
		recallMetric = model.AgentQualityMetric{
			Numerator: tp, Denominator: denominator, RatePct: nil,
			Pending: pending, Unknown: unknown, Status: model.AgentQualityMetricStatusInsufficient,
			AsOf: asOf.UTC(), Reason: reason,
		}
		formalMetric = recallMetric
		formalMetric.Numerator = formal
	}
	sampleCount := int64(0)
	for _, sample := range samples {
		if sample.Selected {
			sampleCount++
		}
	}
	populationEstimate := tp + fn
	weightedAverage := 1.0
	if weightedSampleSizeSum > 0 {
		weightedAverage = weightedWeightSum / float64(weightedSampleSizeSum)
	}
	for _, metric := range []*model.AgentQualityMetric{&recallMetric, &formalMetric} {
		metric.SampleSize = sampleCount
		metric.RawSampleCount = &sampleCount
		metric.Population = &populationEstimate
		metric.Weight = &weightedAverage
		metric.Strata = metricStrata
		if metricsReason := reason; metricsReason != "" && metric.Reason == "" {
			metric.Reason = metricsReason
		}
	}
	recallMetric.Interval = recallInterval
	formalMetric.Interval = formalInterval
	if !reliable && reason != "" {
		recallMetric.Reason = reason
		formalMetric.Reason = reason
	}
	return LeadWeightedRecallEstimate{
		Recall: recallMetric, FormalCoverage: formalMetric, Strata: metricStrata,
		LateRecognitions: lateRecognitions, Unresolved: unresolved, Reliable: reliable, Reason: reason,
	}
}

func percentile(values []float64, fraction float64) float64 {
	if len(values) == 0 {
		return 0
	}
	position := fraction * float64(len(values)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	if lower == upper {
		return values[lower]
	}
	return values[lower] + (values[upper]-values[lower])*(position-float64(lower))
}

func bootstrapLeadMetricIntervals(strata map[string]*leadRecallStratumState, units map[string][]leadRecallUnitContribution, sampledLayers map[string]bool, iterations int, seed int64) (*model.AgentQualityMetricInterval, *model.AgentQualityMetricInterval) {
	layerNames := make([]string, 0, len(strata))
	for layer := range strata {
		layerNames = append(layerNames, layer)
	}
	sort.Strings(layerNames)
	var fixedTP, fixedFN, fixedFormal float64
	for _, layer := range layerNames {
		state := strata[layer]
		if !state.fullCheck {
			continue
		}
		fixedTP += float64(state.rawRecognized)
		fixedFN += float64(state.rawMissed)
		fixedFormal += float64(state.rawFormal)
	}
	recallValues := make([]float64, 0, iterations)
	formalValues := make([]float64, 0, iterations)
	for replicate := 0; replicate < iterations; replicate++ {
		generator := rand.New(rand.NewSource(seed*7919 + int64(replicate)*104729 + 17))
		tp := fixedTP
		fn := fixedFN
		formal := fixedFormal
		for _, layer := range layerNames {
			if !sampledLayers[layer] {
				continue
			}
			state := strata[layer]
			layerUnits := units[layer]
			if len(layerUnits) == 0 || state.sampleSize <= 0 {
				continue
			}
			draws := int(state.sampleSize)
			for draw := 0; draw < draws; draw++ {
				unit := layerUnits[generator.Intn(len(layerUnits))]
				tp += state.weight * unit.rawTP
				fn += state.weight * unit.rawFN
				formal += state.weight * unit.rawFormal
			}
		}
		denominator := tp + fn
		if denominator <= 0 {
			continue
		}
		recallValues = append(recallValues, tp/denominator*100)
		formalValues = append(formalValues, formal/denominator*100)
	}
	if len(recallValues) == 0 {
		return nil, nil
	}
	sort.Float64s(recallValues)
	sort.Float64s(formalValues)
	recallInterval := &model.AgentQualityMetricInterval{LowerPct: percentile(recallValues, 0.025), UpperPct: percentile(recallValues, 0.975)}
	formalInterval := &model.AgentQualityMetricInterval{LowerPct: percentile(formalValues, 0.025), UpperPct: percentile(formalValues, 0.975)}
	return recallInterval, formalInterval
}

func BuildJourneyQualityMetrics(snapshot model.AgentQualityMetricsSnapshot) map[string]model.AgentQualityMetric {
	asOf := snapshot.AsOf
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	metrics := map[string]model.AgentQualityMetric{}
	baseline := AgentQualityMetricThreshold{BaselineOnly: true}
	metrics["reply.answer_rate"] = BuildAgentQualityMetric(float64(snapshot.ReplyAnswered), float64(snapshot.ReplyDecisions), 0, 0, 0, baseline, asOf)
	metrics["reply.silence_rate"] = BuildAgentQualityMetric(float64(snapshot.ReplySilent), float64(snapshot.ReplyDecisions), 0, 0, 0, baseline, asOf)
	metrics["reply.timeliness"] = AgentQualityTimelinessMetric(snapshot.Timeliness[model.AgentQualityModuleReply], 95, asOf)
	metrics["lead.timeliness"] = AgentQualityTimelinessMetric(snapshot.Timeliness[model.AgentQualityModuleLead], 95, asOf)
	metrics["profile.timeliness"] = AgentQualityTimelinessMetric(snapshot.Timeliness[model.AgentQualityModuleProfile], 95, asOf)
	metrics["reply.should_reply"] = BuildAgentQualityReviewMetric(snapshot.ReviewedSamples, model.AgentQualityModuleReply, []string{"reply_answered", "reply_silent"}, "", AgentQualityMetricThreshold{MinRatePct: Float64Pointer(95)}, asOf)
	metrics["reply.relevance"] = BuildAgentQualityReviewMetric(snapshot.ReviewedSamples, model.AgentQualityModuleReply, []string{"reply_answered"}, "", AgentQualityMetricThreshold{MinRatePct: Float64Pointer(95)}, asOf)
	metrics["reply.group_identity"] = BuildAgentQualityReviewMetric(snapshot.ReviewedSamples, model.AgentQualityModuleReply, nil, "group_identity", AgentQualityMetricThreshold{MinRatePct: Float64Pointer(95)}, asOf)
	metrics["reply.false_positive_rate"] = BuildAgentQualityReviewFailureMetric(snapshot.ReviewedSamples, model.AgentQualityModuleReply, nil, AgentQualityMetricThreshold{MaxRatePct: Float64Pointer(0)}, asOf)
	metrics["reply.confirmed_delivery"] = BuildAgentQualityMetric(float64(snapshot.ReplyConfirmed), float64(snapshot.ReplyDispatchTotal), snapshot.ReplyDispatchPending, 0, snapshot.ReplyDispatchUnknown, baseline, asOf)
	metrics["lead.false_positive_rate"] = BuildAgentQualityReviewFailureMetric(snapshot.ReviewedSamples, model.AgentQualityModuleLead, nil, AgentQualityMetricThreshold{MaxRatePct: Float64Pointer(0)}, asOf)
	metrics["profile.tag_semantic"] = BuildAgentQualityReviewMetric(snapshot.ReviewedSamples, model.AgentQualityModuleProfile, []string{"profile_tag"}, "", AgentQualityMetricThreshold{MinRatePct: Float64Pointer(95)}, asOf)
	metrics["profile.empty_result_review"] = BuildAgentQualityReviewMetric(snapshot.ReviewedSamples, model.AgentQualityModuleProfile, []string{"profile_empty"}, "", baseline, asOf)
	var traceNumerator int64
	var traceDenominator int64
	for _, sample := range snapshot.ReviewedSamples {
		if sample.Module != model.AgentQualityModuleProfile || sample.Layer != "profile_tag" {
			continue
		}
		traceDenominator++
		if len(sample.EvidenceHubIDs) > 0 || len(sample.EvidenceRefs) > 0 {
			traceNumerator++
		}
	}
	metrics["profile.tag_evidence_trace"] = BuildAgentQualityMetric(float64(traceNumerator), float64(traceDenominator), 0, 0, 0,
		AgentQualityMetricThreshold{MinRatePct: Float64Pointer(100)}, asOf)
	leadSamples := leadRecallSamplesFromReviewed(snapshot.ReviewedSamples)
	leadEstimate := EstimateLeadWeightedRecall(leadSamples, LeadWeightedRecallOptions{AsOf: asOf, Seed: int64(len(leadSamples)) + 1})
	metrics["lead.recall"] = leadEstimate.Recall
	metrics["lead.formal_coverage"] = leadEstimate.FormalCoverage
	return metrics
}

func leadRecallSamplesFromReviewed(reviewed []model.AgentQualityReviewedSample) []LeadRecallSample {
	samples := make([]LeadRecallSample, 0, len(reviewed))
	for _, sample := range reviewed {
		if sample.Module != model.AgentQualityModuleLead {
			continue
		}
		resolution := resolveAgentReviewState(sample.AgentQualitySample, sample.Verdicts)
		verdict := ""
		complete := false
		demands := []LeadRecallDemand{}
		if resolution.Effective != nil {
			verdict = resolution.Effective.Verdict
			complete = verdict == model.AgentQualityVerdictPass || verdict == model.AgentQualityVerdictFail
			for _, demand := range resolution.Effective.LeadDemands {
				demands = append(demands, LeadRecallDemand{
					DemandKey: demand.DemandKey, Valid: demand.Valid, Recognized: demand.Recognized,
					Formal: demand.Formal, Notified: demand.Notified, EvidenceHubID: demand.EvidenceHubID,
					FirstEvidenceBatch: demand.FirstEvidenceBatch, FirstEvidenceLayer: demand.FirstEvidenceLayer,
				})
			}
		} else if len(sample.Verdicts) > 0 {
			last := sample.Verdicts[len(sample.Verdicts)-1]
			verdict = last.Verdict
			if verdict == model.AgentQualityVerdictInsufficient {
				complete = false
			}
		}
		fullCheck := leadRecallLayerFullCheck(sample.Layer) || (sample.PopulationSize > 0 && sample.SampleSize >= sample.PopulationSize)
		samples = append(samples, LeadRecallSample{
			ReviewID: sample.ID, ObjectID: sample.ObjectID, Layer: sample.Layer,
			PopulationSize: sample.PopulationSize, SampleSize: sample.SampleSize,
			FullCheck: fullCheck, Selected: sample.Selected,
			Verdict: verdict, EvidenceComplete: complete, Demands: demands,
		})
	}
	return samples
}

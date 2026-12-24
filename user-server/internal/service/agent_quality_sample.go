package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

type AgentQualitySampleLayerRule struct {
	FullCheck bool
	Minimum   int64
}

type AgentQualitySampleOptions struct {
	WindowKey   string
	WindowStart time.Time
	WindowEnd   time.Time
	Module      string
	AccountID   uint
	Seed        string
	BlindSeed   string
	TotalTarget int64
	Layers      map[string]AgentQualitySampleLayerRule
	Mutable     bool
	AuditAt     time.Time
	Purpose     string
}

type AgentQualityLayerPlan struct {
	PopulationSize int64   `json:"population_size"`
	SampleSize     int64   `json:"sample_size"`
	Weight         float64 `json:"weight"`
	BlindSize      int64   `json:"blind_size"`
	FullCheck      bool    `json:"full_check"`
}

type AgentQualitySamplePlanSummary struct {
	Population int                              `json:"population"`
	Selected   int                              `json:"selected"`
	Blind      int                              `json:"blind"`
	Layers     map[string]AgentQualityLayerPlan `json:"layers"`
}

type AgentQualitySampleGenerationResult struct {
	WindowKey      string                           `json:"window_key"`
	Module         string                           `json:"module"`
	PopulationMode string                           `json:"population_mode"`
	PopulationSize int                              `json:"population_size"`
	SelectedSize   int                              `json:"selected_size"`
	BlindSize      int                              `json:"blind_size"`
	Inserted       int64                            `json:"inserted"`
	Samples        []model.AgentQualitySample       `json:"samples"`
	Layers         map[string]AgentQualityLayerPlan `json:"layers"`
}

func agentQualitySampleHash(seed string, parts ...string) string {
	digest := sha256.New()
	digest.Write([]byte(seed))
	for _, part := range parts {
		digest.Write([]byte{0})
		digest.Write([]byte(part))
	}
	return hex.EncodeToString(digest.Sum(nil))
}

func AgentQualitySampleKey(seed string, module, layer, objectType, objectID string) string {
	return agentQualitySampleHash(seed, module, layer, objectType, objectID)
}

func agentQualityBlindCount(sampleSize int64) int64 {
	if sampleSize <= 0 {
		return 0
	}
	return (sampleSize + 9) / 10
}

func defaultAgentQualityLayerRules(module string) (map[string]AgentQualitySampleLayerRule, int64, error) {
	switch module {
	case model.AgentQualityModuleReply:
		return map[string]AgentQualitySampleLayerRule{
			"reply_answered": {},
			"reply_silent":   {},
		}, 100, nil
	case model.AgentQualityModuleLead:
		return map[string]AgentQualitySampleLayerRule{
			"lead_hit":       {FullCheck: true},
			"lead_candidate": {FullCheck: true},
			"lead_notified":  {FullCheck: true},
			"lead_miss":      {},
		}, 100, nil
	case model.AgentQualityModuleProfile:
		return map[string]AgentQualitySampleLayerRule{
			"profile_tag":   {Minimum: 100},
			"profile_empty": {Minimum: 30},
		}, 130, nil
	default:
		return nil, 0, ErrAgentQualityInvalid
	}
}

func AllocateAgentQualityQuotas(populations map[string]int64, minimums map[string]int64, fullCheck map[string]bool, totalTarget int64) map[string]int64 {
	quotas := make(map[string]int64, len(populations))
	layers := make([]string, 0, len(populations))
	for layer, population := range populations {
		if population <= 0 {
			quotas[layer] = 0
			continue
		}
		layers = append(layers, layer)
	}
	sort.Strings(layers)
	sampled := make([]string, 0, len(layers))
	for _, layer := range layers {
		if fullCheck[layer] {
			quotas[layer] = populations[layer]
			continue
		}
		sampled = append(sampled, layer)
	}
	if len(sampled) == 0 {
		return quotas
	}
	minimumQuota := func(layer string) int64 {
		minimum := minimums[layer]
		if minimum < 1 {
			minimum = 1
		}
		if minimum > populations[layer] {
			minimum = populations[layer]
		}
		return minimum
	}
	var populationSum int64
	var minimumSum int64
	for _, layer := range sampled {
		populationSum += populations[layer]
		minimumSum += minimumQuota(layer)
	}
	target := totalTarget
	if target < int64(len(sampled)) {
		target = int64(len(sampled))
	}
	if target < minimumSum {
		target = minimumSum
	}
	if populationSum <= target {
		for _, layer := range sampled {
			quotas[layer] = populations[layer]
		}
		return quotas
	}
	type shareState struct {
		layer   string
		quota   int64
		floor   int64
		frac    float64
		ideal   float64
		minimum int64
	}
	states := make([]shareState, 0, len(sampled))
	var assigned int64
	for _, layer := range sampled {
		ideal := float64(target) * float64(populations[layer]) / float64(populationSum)
		floor := int64(math.Floor(ideal + 1e-9))
		minimum := minimumQuota(layer)
		quota := floor
		if quota < minimum {
			quota = minimum
		}
		if quota > populations[layer] {
			quota = populations[layer]
		}
		states = append(states, shareState{layer: layer, quota: quota, floor: floor, frac: ideal - float64(floor), ideal: ideal, minimum: minimum})
		assigned += quota
	}
	for assigned > target {
		reduced := false
		for index := range states {
			if assigned <= target {
				break
			}
			if states[index].quota > states[index].minimum && states[index].quota > states[index].floor {
				states[index].quota--
				assigned--
				reduced = true
			}
		}
		if !reduced {
			for index := range states {
				if assigned <= target {
					break
				}
				if states[index].quota > states[index].minimum {
					states[index].quota--
					assigned--
					reduced = true
				}
			}
		}
		if !reduced {
			break
		}
	}
	sort.SliceStable(states, func(i, j int) bool {
		if states[i].frac == states[j].frac {
			return states[i].layer < states[j].layer
		}
		return states[i].frac > states[j].frac
	})
	for left := target - assigned; left > 0; {
		progressed := false
		for index := range states {
			if left == 0 {
				break
			}
			if states[index].quota < populations[states[index].layer] {
				states[index].quota++
				left--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	for _, state := range states {
		if state.quota > populations[state.layer] {
			state.quota = populations[state.layer]
		}
		quotas[state.layer] = state.quota
	}
	return quotas
}

func BuildAgentQualitySamplePlan(candidates []model.AgentQualitySampleCandidate, options AgentQualitySampleOptions) ([]model.AgentQualitySample, AgentQualitySamplePlanSummary, error) {
	if strings.TrimSpace(options.WindowKey) == "" || strings.TrimSpace(options.Module) == "" || strings.TrimSpace(options.Seed) == "" {
		return nil, AgentQualitySamplePlanSummary{}, ErrAgentQualityInvalid
	}
	defaultRules, defaultTarget, err := defaultAgentQualityLayerRules(options.Module)
	if err != nil {
		return nil, AgentQualitySamplePlanSummary{}, err
	}
	if options.Layers == nil {
		options.Layers = defaultRules
	}
	if options.TotalTarget <= 0 {
		options.TotalTarget = defaultTarget
	}
	if options.BlindSeed == "" {
		options.BlindSeed = options.Seed + ":blind"
	}
	if options.AuditAt.IsZero() {
		options.AuditAt = time.Now().UTC()
	}
	if options.Purpose == "" {
		options.Purpose = "weekly"
	}
	populationMode := model.AgentQualityPopulationImmutable
	if options.Mutable {
		populationMode = model.AgentQualityPopulationMutable
	}
	grouped := map[string][]model.AgentQualitySampleCandidate{}
	for _, candidate := range candidates {
		if candidate.Module == "" {
			candidate.Module = options.Module
		}
		if candidate.Module != options.Module || candidate.ObjectID == "" || candidate.ObjectType == "" || candidate.Layer == "" {
			return nil, AgentQualitySamplePlanSummary{}, ErrAgentQualityInvalid
		}
		grouped[candidate.Layer] = append(grouped[candidate.Layer], candidate)
	}
	populations := make(map[string]int64, len(grouped))
	minimums := make(map[string]int64, len(options.Layers))
	fullCheck := make(map[string]bool, len(options.Layers))
	for layer, rule := range options.Layers {
		minimums[layer] = rule.Minimum
		fullCheck[layer] = rule.FullCheck
	}
	for layer := range grouped {
		populations[layer] = int64(len(grouped[layer]))
	}
	quotas := AllocateAgentQualityQuotas(populations, minimums, fullCheck, options.TotalTarget)
	rows := make([]model.AgentQualitySample, 0, len(candidates))
	summary := AgentQualitySamplePlanSummary{Layers: map[string]AgentQualityLayerPlan{}}
	layerNames := make([]string, 0, len(grouped))
	for layer := range grouped {
		layerNames = append(layerNames, layer)
	}
	sort.Strings(layerNames)
	for _, layer := range layerNames {
		layerCandidates := grouped[layer]
		for index := range layerCandidates {
			layerCandidates[index].SampleKey = agentQualitySampleHash(options.Seed, options.Module, layer, layerCandidates[index].ObjectType, layerCandidates[index].ObjectID)
		}
		sort.SliceStable(layerCandidates, func(i, j int) bool {
			if layerCandidates[i].SampleKey == layerCandidates[j].SampleKey {
				if layerCandidates[i].ObjectType == layerCandidates[j].ObjectType {
					return layerCandidates[i].ObjectID < layerCandidates[j].ObjectID
				}
				return layerCandidates[i].ObjectType < layerCandidates[j].ObjectType
			}
			return layerCandidates[i].SampleKey < layerCandidates[j].SampleKey
		})
		populationSize := int64(len(layerCandidates))
		sampleSize := quotas[layer]
		if sampleSize > populationSize {
			sampleSize = populationSize
		}
		blindSize := agentQualityBlindCount(sampleSize)
		blindProbability := 0.0
		if sampleSize > 0 {
			blindProbability = float64(blindSize) / float64(sampleSize)
		}
		selectedIndexes := make([]int, 0, sampleSize)
		for index := range layerCandidates {
			selected := int64(index) < sampleSize
			if selected {
				selectedIndexes = append(selectedIndexes, index)
			}
		}
		blindSelected := map[int]bool{}
		if blindSize > 0 && len(selectedIndexes) > 0 {
			blindOrder := append([]int(nil), selectedIndexes...)
			blindRanks := make(map[int]string, len(blindOrder))
			for _, index := range blindOrder {
				candidate := layerCandidates[index]
				blindRanks[index] = agentQualitySampleHash(options.BlindSeed, options.Module, layer, candidate.ObjectType, candidate.ObjectID)
			}
			sort.SliceStable(blindOrder, func(i, j int) bool {
				left, right := blindRanks[blindOrder[i]], blindRanks[blindOrder[j]]
				if left == right {
					return blindOrder[i] < blindOrder[j]
				}
				return left < right
			})
			for i := int64(0); i < blindSize && int(i) < len(blindOrder); i++ {
				blindSelected[blindOrder[i]] = true
			}
		}
		inclusion := 0.0
		if populationSize > 0 {
			inclusion = float64(sampleSize) / float64(populationSize)
		}
		summary.Layers[layer] = AgentQualityLayerPlan{
			PopulationSize: populationSize,
			SampleSize:     sampleSize,
			Weight:         agentQualityLayerWeight(populationSize, sampleSize, fullCheck[layer]),
			BlindSize:      blindSize,
			FullCheck:      fullCheck[layer],
		}
		for index, candidate := range layerCandidates {
			selected := int64(index) < sampleSize
			blind := selected && blindSelected[index]
			row := model.AgentQualitySample{
				WindowKey: options.WindowKey, WindowStart: options.WindowStart, WindowEnd: options.WindowEnd,
				Module: options.Module, Layer: layer, ObjectType: candidate.ObjectType, ObjectID: candidate.ObjectID,
				AccountID: candidate.AccountID, GroupCode: candidate.GroupCode, IsGroup: candidate.IsGroup,
				Scene: candidate.Scene, PolicyVersion: candidate.PolicyVersion, PopulationMode: populationMode,
				PopulationSize: populationSize, SampleSize: sampleSize, InclusionProbability: inclusion,
				Seed: options.Seed, SampleKey: candidate.SampleKey, Selected: selected, Purpose: options.Purpose,
				Blind: blind, BlindSeed: options.BlindSeed, BlindProbability: blindProbability,
				AuditAt: options.AuditAt, SampledAt: options.AuditAt, Version: 1,
				SourceUserID:   candidate.SourceUserID,
				EvidenceHubIDs: model.JSONInts(candidate.EvidenceHubIDs),
				EvidenceRefs:   model.JSONStrings(candidate.EvidenceRefs),
			}
			if row.EvidenceHubIDs == nil {
				row.EvidenceHubIDs = model.JSONInts{}
			}
			if row.EvidenceRefs == nil {
				row.EvidenceRefs = model.JSONStrings{}
			}
			if selected {
				summary.Selected++
			}
			if blind {
				summary.Blind++
			}
			rows = append(rows, row)
		}
		summary.Population += len(layerCandidates)
	}
	return rows, summary, nil
}

func agentQualityLayerWeight(populationSize, sampleSize int64, fullCheck bool) float64 {
	if fullCheck || sampleSize <= 0 || sampleSize >= populationSize {
		return 1
	}
	return float64(populationSize) / float64(sampleSize)
}

type AgentQualitySampleService struct {
	repository *repository.AgentQualitySampleRepository
	resolve    func(context.Context, uint) (CustomerDataScope, error)
}

func NewAgentQualitySampleService(repository *repository.AgentQualitySampleRepository, resolve func(context.Context, uint) (CustomerDataScope, error)) *AgentQualitySampleService {
	return &AgentQualitySampleService{repository: repository, resolve: resolve}
}

func resolveAgentQualityScope(ctx context.Context, userID uint, resolve func(context.Context, uint) (CustomerDataScope, error)) (CustomerDataScope, error) {
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenantID == 0 || tenant.IsSystemScope(ctx) || userID == 0 || resolve == nil {
		return CustomerDataScope{}, ErrAgentQualityForbidden
	}
	scope, err := resolve(ctx, userID)
	if err != nil || scope.UserID != userID {
		return CustomerDataScope{}, ErrAgentQualityForbidden
	}
	return scope, nil
}

func agentQualityAccountAllowed(scope CustomerDataScope, accountID uint) bool {
	if scope.AllAccounts {
		return true
	}
	reference := strconv.FormatUint(uint64(accountID), 10)
	for _, account := range scope.AccountIDs {
		if strings.TrimSpace(account) == reference {
			return true
		}
	}
	for _, rule := range scope.AccountRules {
		if strings.TrimSpace(rule.AccountID) == reference {
			return true
		}
	}
	return false
}

func agentQualityScopedAccountIDs(scope CustomerDataScope) []uint {
	seen := map[uint]bool{}
	ids := []uint{}
	add := func(reference string) {
		value, err := strconv.ParseUint(strings.TrimSpace(reference), 10, 64)
		if err == nil && value > 0 && !seen[uint(value)] {
			seen[uint(value)] = true
			ids = append(ids, uint(value))
		}
	}
	for _, reference := range scope.AccountIDs {
		add(reference)
	}
	for _, rule := range scope.AccountRules {
		add(rule.AccountID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *AgentQualitySampleService) GenerateWeeklySamples(ctx context.Context, userID uint, options AgentQualitySampleOptions) (AgentQualitySampleGenerationResult, error) {
	var result AgentQualitySampleGenerationResult
	scope, err := resolveAgentQualityScope(ctx, userID, s.resolve)
	if err != nil {
		return result, err
	}
	if !scope.AllAccounts {
		if options.AccountID == 0 || !agentQualityAccountAllowed(scope, options.AccountID) {
			return result, ErrAgentQualityForbidden
		}
	} else if options.AccountID > 0 && !agentQualityAccountAllowed(scope, options.AccountID) {
		return result, ErrAgentQualityForbidden
	}
	if s.repository == nil {
		return result, errors.New("quality sample repository unavailable")
	}
	if strings.TrimSpace(options.WindowKey) == "" || !options.WindowEnd.After(options.WindowStart) || strings.TrimSpace(options.Seed) == "" {
		return result, ErrAgentQualityInvalid
	}
	defaultRules, defaultTarget, err := defaultAgentQualityLayerRules(options.Module)
	if err != nil {
		return result, err
	}
	if options.Layers == nil {
		options.Layers = defaultRules
	}
	if options.TotalTarget <= 0 {
		options.TotalTarget = defaultTarget
	}
	candidates, err := s.repository.ListPopulationCandidates(ctx, options.WindowStart, options.WindowEnd, options.Module, options.AccountID)
	if err != nil {
		return result, err
	}
	rows, summary, err := BuildAgentQualitySamplePlan(candidates, options)
	if err != nil {
		return result, err
	}
	inserted, err := s.repository.SaveSamples(ctx, rows, options.Mutable)
	if err != nil {
		return result, err
	}
	persisted, err := s.repository.ListWindowSamples(ctx, options.WindowKey, options.Module)
	if err != nil {
		return result, err
	}
	mode := model.AgentQualityPopulationImmutable
	if options.Mutable {
		mode = model.AgentQualityPopulationMutable
	}
	result = AgentQualitySampleGenerationResult{
		WindowKey: options.WindowKey, Module: options.Module, PopulationMode: mode,
		PopulationSize: summary.Population, SelectedSize: summary.Selected, BlindSize: summary.Blind,
		Inserted: inserted, Samples: persisted, Layers: summary.Layers,
	}
	return result, nil
}

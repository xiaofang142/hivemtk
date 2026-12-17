package llm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"
)

type ModelRouteConfigEvidence struct {
	Scenario   DispatchScenario `json:"scenario"`
	Provider   string           `json:"provider"`
	Fallbacks  []string         `json:"fallbacks"`
	CostWeight int              `json:"cost_weight"`
	MaxLatency int              `json:"max_latency"`
	MinQuality float64          `json:"min_quality"`
	Version    int              `json:"version"`
	Weight     int              `json:"weight"`
}

type ModelRouteSelection struct {
	Sequence          int                       `json:"sequence"`
	SelectedAt        time.Time                 `json:"selected_at"`
	Scenario          DispatchScenario          `json:"scenario"`
	RequestedModel    string                    `json:"requested_model"`
	RouteSource       string                    `json:"route_source"`
	Branch            string                    `json:"branch"`
	Route             *ModelRouteConfigEvidence `json:"route"`
	RouteSHA256       string                    `json:"route_sha256"`
	ParentRouteSHA256 string                    `json:"parent_route_sha256"`
	Candidates        []string                  `json:"candidates"`
	FallbackSource    string                    `json:"fallback_source"`
	PolicyVersion     uint64                    `json:"policy_version"`
	AllowedModels     []string                  `json:"allowed_models"`
	AuthorizationHash string                    `json:"authorization_sha256"`
	OverrideActive    bool                      `json:"override_active"`
	OverrideSHA256    string                    `json:"override_sha256"`
}

type ModelAttemptEvidence struct {
	Sequence          int                  `json:"sequence"`
	SelectionSequence int                  `json:"selection_sequence"`
	Provider          string               `json:"provider"`
	Model             string               `json:"model"`
	ProviderSHA256    string               `json:"provider_sha256"`
	Fallback          bool                 `json:"fallback"`
	FallbackSource    string               `json:"fallback_source"`
	FallbackPermitted bool                 `json:"fallback_permitted"`
	SelectionCaptured bool                 `json:"selection_captured"`
	Failure           ModelFailureEvidence `json:"failure"`
}

type ModelDispatchEvidence struct {
	SchemaVersion string                 `json:"schema_version"`
	RequestID     string                 `json:"request_id"`
	Selections    []ModelRouteSelection  `json:"selections"`
	Attempts      []ModelAttemptEvidence `json:"attempts"`
	Failure       ModelFailureEvidence   `json:"failure"`
}

func modelEvidenceSHA256(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	checksum := sha256.Sum256(encoded)
	return hex.EncodeToString(checksum[:])
}

func routeConfigEvidence(route *ScenarioRoute) *ModelRouteConfigEvidence {
	if route == nil {
		return nil
	}
	return &ModelRouteConfigEvidence{
		Scenario: route.Scenario, Provider: route.Provider, Fallbacks: slices.Clone(route.Fallbacks),
		CostWeight: route.CostWeight, MaxLatency: route.MaxLatency, MinQuality: route.MinQuality,
		Version: route.Version, Weight: route.Weight,
	}
}

func cloneDispatchRoute(route *ScenarioRoute) *ScenarioRoute {
	if route == nil {
		return nil
	}
	cloned := *route
	cloned.Fallbacks = slices.Clone(route.Fallbacks)
	if route.CanaryRoute != nil {
		canary := *route.CanaryRoute
		canary.Fallbacks = slices.Clone(canary.Fallbacks)
		canary.CanaryRoute = nil
		cloned.CanaryRoute = &canary
	}
	return &cloned
}

func (trace *ModelDispatchTrace) selectRoute(req DispatchRequest, parent, active *ScenarioRoute, override *GlobalLLMOverride, persisted bool) int {
	if trace == nil {
		return 0
	}
	var canary *ScenarioRoute
	if parent != nil {
		canary = parent.CanaryRoute
	}
	selection := ModelRouteSelection{
		Sequence: len(trace.Selections) + 1, SelectedAt: time.Now().UTC(), Scenario: req.Scenario,
		RequestedModel: req.Model,
		RouteSource:    "runtime", Branch: "primary", Route: routeConfigEvidence(active),
		RouteSHA256: modelEvidenceSHA256(routeConfigEvidence(active)),
		ParentRouteSHA256: modelEvidenceSHA256(struct {
			Primary *ModelRouteConfigEvidence `json:"primary"`
			Canary  *ModelRouteConfigEvidence `json:"canary"`
		}{routeConfigEvidence(parent), routeConfigEvidence(canary)}),
		PolicyVersion: trace.PolicyVersion, AllowedModels: slices.Clone(trace.AllowedFallbacks),
		OverrideActive: globalLLMOverrideActive(override),
	}
	if parent == nil {
		selection.Branch, selection.RouteSource = "none", "missing"
	} else if active != parent {
		selection.Branch = "canary"
	}
	if persisted {
		selection.RouteSource = "persisted"
	}
	slices.Sort(selection.AllowedModels)
	switch {
	case trace.AllowRouteFallbacks:
		selection.FallbackSource = "route_permission"
	case trace.PolicyVersion != 0:
		selection.FallbackSource = "versioned_policy"
	default:
		selection.FallbackSource = "explicit_allowlist"
	}
	selection.AuthorizationHash = modelEvidenceSHA256(struct {
		Source  string   `json:"source"`
		Version uint64   `json:"version"`
		Models  []string `json:"models"`
	}{selection.FallbackSource, selection.PolicyVersion, selection.AllowedModels})
	if selection.OverrideActive {
		selection.OverrideSHA256 = modelEvidenceSHA256(struct {
			Enabled bool   `json:"enabled"`
			Model   string `json:"model"`
			APIType string `json:"api_type"`
		}{override.Enabled, override.Model, override.APIType})
	}
	trace.Selections = append(trace.Selections, selection)
	return selection.Sequence
}

func (trace *ModelDispatchTrace) selectCandidates(sequence int, candidates []string) {
	if trace != nil && sequence > 0 {
		trace.Selections[sequence-1].Candidates = slices.Clone(candidates)
	}
}

func (trace *ModelDispatchTrace) selectionPermits(sequence int, model string, fallback bool) bool {
	if trace == nil || !fallback {
		return true
	}
	if sequence <= 0 {
		return trace.permits(model, fallback)
	}
	selection := trace.Selections[sequence-1]
	return selection.FallbackSource == "route_permission" || slices.Contains(selection.AllowedModels, model)
}

func (trace *ModelDispatchTrace) Evidence(requestID string) ModelDispatchEvidence {
	evidence := ModelDispatchEvidence{SchemaVersion: "model_dispatch_evidence_v1", RequestID: requestID,
		Selections: slices.Clone(trace.Selections), Failure: trace.FinalFailure}
	for index, attempt := range trace.Attempts {
		failure := attempt.FailureEvidence
		if attempt.Failure != "" && failure.Category == "" {
			failure = ModelFailureEvidence{Category: "unknown", Source: "unknown", Stage: "unknown"}
		}
		evidence.Attempts = append(evidence.Attempts, ModelAttemptEvidence{
			Sequence: index + 1, SelectionSequence: attempt.SelectionSequence,
			Provider: attempt.Provider, Model: attempt.Model, ProviderSHA256: attempt.ProviderSHA256,
			Fallback: attempt.Fallback, FallbackSource: attempt.FallbackSource, FallbackPermitted: attempt.FallbackPermitted,
			SelectionCaptured: attempt.SelectionSequence > 0,
			Failure:           failure,
		})
	}
	return evidence
}

func providerConfigEvidenceSHA256(provider *ProviderConfig) string {
	return modelEvidenceSHA256(struct {
		Name           string  `json:"name"`
		Model          string  `json:"model"`
		APIType        string  `json:"api_type"`
		Source         string  `json:"source"`
		TenantID       uint    `json:"tenant_id"`
		Enabled        bool    `json:"enabled"`
		KeyInvalid     bool    `json:"key_invalid"`
		MinQuality     float64 `json:"quality_score"`
		Latency        int     `json:"avg_latency_ms"`
		MaxRPM         int     `json:"max_rpm"`
		ContextWindow  int     `json:"context_window"`
		RequestTimeout int     `json:"request_timeout_seconds"`
	}{provider.Name, provider.Model, provider.APIType, provider.ProviderSource(), provider.TenantID,
		provider.Enabled, provider.KeyInvalid, provider.QualityScore, provider.AvgLatencyMs,
		provider.MaxRPM, provider.ContextWindow, provider.RequestTimeoutSeconds})
}

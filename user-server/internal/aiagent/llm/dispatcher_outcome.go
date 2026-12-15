package llm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/pkg/tenant"
)

var (
	ErrModelNoRoute     = errors.New("no route for scenario")
	ErrModelUnavailable = errors.New("requested model unavailable")
	modelInstanceID     = uuid.NewString()[:12]
)

type ModelDispatchTrace struct {
	AllowedFallbacks    []string
	AllowRouteFallbacks bool
	SelectionReason     string
	Overridden          bool
	RetryProvider       string
	Attempts            []ModelAttempt
}

type ModelAttempt struct {
	Provider   string
	Model      string
	StartedAt  time.Time
	DurationMS int64
	Failure    string
	Fallback   bool
	Overridden bool
	Cost       float64
}

func ModelDispatchFailure(err error) string {
	var limited *RateLimitError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrModelNoRoute):
		return "no_route"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &limited):
		return "rate_limit"
	case errors.Is(err, ErrLLMOutputInvalid), errors.Is(err, ErrLLMOutputTruncated), errors.Is(err, ErrLLMOutputFiltered),
		strings.Contains(err.Error(), "empty response from LLM"), strings.Contains(err.Error(), "decode response:"):
		return "invalid_response"
	}
	if failure := classifyErrorClass(false, err.Error()); failure == "rate_limit" || failure == "timeout" {
		return failure
	}
	return "call_failed"
}

func (trace *ModelDispatchTrace) permits(model string, fallback bool) bool {
	return trace == nil || !fallback || trace.AllowRouteFallbacks || slices.Contains(trace.AllowedFallbacks, model)
}

func (trace *ModelDispatchTrace) markInvalidResponse() {
	if trace != nil && len(trace.Attempts) > 0 {
		last := &trace.Attempts[len(trace.Attempts)-1]
		last.Failure = "invalid_response"
		trace.RetryProvider = last.Provider
	}
}

func (trace *ModelDispatchTrace) record(provider *ProviderConfig, started time.Time, fallback, overridden bool, result *DispatchResult, err error) {
	if trace == nil {
		return
	}
	attempt := ModelAttempt{Provider: provider.Name, Model: provider.Model, StartedAt: started,
		DurationMS: time.Since(started).Milliseconds(), Failure: ModelDispatchFailure(err), Fallback: fallback, Overridden: overridden}
	if result != nil {
		attempt.Cost = result.Cost
	}
	trace.Attempts = append(trace.Attempts, attempt)
}

type ModelRuntimeStatus struct {
	InstanceID      string
	LoadVersion     string
	Loaded          int
	Matching        int
	Overridden      bool
	Reason          string
	LoadedProviders map[string]bool `json:"-"`
}

func (d *Dispatcher) ModelRuntimeStatus(ctx context.Context, model string, scenario DispatchScenario) ModelRuntimeStatus {
	status := ModelRuntimeStatus{InstanceID: modelInstanceID, Overridden: globalLLMOverrideActive(GetGlobalLLMOverride()), LoadedProviders: make(map[string]bool)}
	tenantID, ok := tenant.FromContext(ctx)
	if !ok || tenant.IsSystemScope(ctx) || d == nil {
		status.Reason = "unselectable"
		return status
	}
	model = strings.TrimSpace(model)
	route := d.GetRoute(scenario)
	providers := d.GetProviderList()
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	digest := sha256.New()
	encoder := json.NewEncoder(digest)
	if route != nil {
		_ = encoder.Encode(route.Version)
	}
	visibleEnabled := 0
	rateLimited := 0
	hidden := false
	for _, provider := range providers {
		if model == "" || strings.TrimSpace(provider.Model) != model {
			continue
		}
		if provider.TenantID != 0 && provider.TenantID != tenant.DefaultTenantID && provider.TenantID != tenantID {
			hidden = true
			continue
		}
		status.Loaded++
		status.LoadedProviders[provider.Name] = provider.Enabled
		_ = encoder.Encode([]any{provider.Name, model, provider.Enabled, provider.KeyInvalid, provider.QualityScore, provider.AvgLatencyMs, provider.MaxRPM})
		if !provider.Enabled {
			continue
		}
		visibleEnabled++
		if route == nil || provider.KeyInvalid || (provider.IsPlatformProvider() && !IsPlatformProxyConfigured()) ||
			(route.MinQuality > 0 && provider.QualityScore < route.MinQuality) || (route.MaxLatency > 0 && provider.AvgLatencyMs > route.MaxLatency) {
			continue
		}
		if failover := GetGlobalFailover(); failover != nil && failover.IsCircuitOpen(provider.Name) {
			continue
		}
		if !d.modelRPMAvailable(ctx, provider.Name, provider.MaxRPM) {
			rateLimited++
			continue
		}
		status.Matching++
	}
	status.LoadVersion = fmt.Sprintf("%x", digest.Sum(nil)[:8])
	switch {
	case model == "":
		status.Reason = "unspecified"
	case status.Overridden:
		status.Reason = "global_override"
	case route == nil:
		status.Reason = "no_route"
	case status.Matching > 0:
		status.Reason = "available"
	case rateLimited > 0:
		status.Reason = "rate_limit"
	case visibleEnabled > 0:
		status.Reason = "unselectable"
	case status.Loaded > 0:
		status.Reason = "disabled"
	case hidden:
		status.Reason = "unselectable"
	default:
		status.Reason = "unregistered"
	}
	return status
}

func (d *Dispatcher) modelRPMAvailable(ctx context.Context, name string, maxRPM int) bool {
	if maxRPM <= 0 {
		return true
	}
	if cache.GlobalIsRedis() {
		key := fmt.Sprintf("mtk:llm:rpm:%s:%d", name, time.Now().Truncate(time.Minute).Unix())
		raw, err := cache.GetGlobalCache().Get(context.Background(), key)
		if err != nil || raw == "" {
			return true
		}
		count, err := strconv.ParseInt(raw, 10, 64)
		return err != nil || count < int64(maxRPM)
	}
	d.mu.RLock()
	bucket := d.rpmCounter[name]
	d.mu.RUnlock()
	if bucket == nil {
		return true
	}
	bucket.mu.Lock()
	defer bucket.mu.Unlock()
	return time.Now().After(bucket.resetAt) || bucket.count < maxRPM
}

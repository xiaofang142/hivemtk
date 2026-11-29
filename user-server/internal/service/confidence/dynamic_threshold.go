package confidence

import (
	"context"
	"math"
	"time"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
)

// DynamicThresholdCalculator 4 因子动态阈值计算器
type DynamicThresholdCalculator struct {
	policyEngine *ThresholdPolicyEngine
}

// NewDynamicThresholdCalculator 创建计算器
func NewDynamicThresholdCalculator(engine *ThresholdPolicyEngine) *DynamicThresholdCalculator {
	return &DynamicThresholdCalculator{policyEngine: engine}
}

// ThresholdInput 计算入参
type ThresholdInput struct {
	IntentType        string
	CustomerLevel     string
	AgentAvailability float64
	Now               time.Time
}

// Calculate 计算 4 因子动态阈值
//
// T = base[intent] + α*customer_level + β*timeslot + γ*agent_availability
// 最终 clip 到 [0.4, 0.95]
//
// 因子说明：
//   - customer_level: vip +1, low -1, normal 0；权重 α = 0.05
//   - timeslot:       高峰(10-12, 14-16) -1（放宽让更多进人工）, 低谷(0-7) +1（加严避免无人值守）, 其他 0；权重 β = 0.05
//   - agent_availability: 空闲>50% -1（多转人工）, 空闲<10% +1（加严避免堆积）, 其他 0；权重 γ = 0.10
func (c *DynamicThresholdCalculator) Calculate(ctx context.Context, in *ThresholdInput) float64 {
	if c.policyEngine == nil {
		return 0.70
	}
	policy := c.policyEngine.GetPolicy(ctx, in.IntentType)
	if policy == nil {
		return 0.70
	}

	t := policy.BaseThreshold

	var clFactor float64
	switch in.CustomerLevel {
	case "vip":
		clFactor = 1.0
	case "low":
		clFactor = -1.0
	default:
		clFactor = 0
	}
	t += policy.CustomerLevelWeight * clFactor

	hour := in.Now.Hour()
	var tsFactor float64
	switch {
	case (hour >= 10 && hour < 12) || (hour >= 14 && hour < 16):
		tsFactor = -1.0
	case hour >= 0 && hour < 7:
		tsFactor = 1.0
	default:
		tsFactor = 0
	}
	t += policy.TimeslotWeight * tsFactor

	var avFactor float64
	switch {
	case in.AgentAvailability > 0.5:
		avFactor = -1.0
	case in.AgentAvailability < 0.1:
		avFactor = 1.0
	default:
		avFactor = 0
	}
	t += policy.AgentAvailabilityWeight * avFactor

	t = math.Max(0.40, math.Min(0.95, t))
	return t
}

// DetermineBand 根据 conf 和 threshold 决定决策区间
//
// band 边界由策略的 BandHandoffUpper / BandFallbackUpper / BandReviewUpper 决定，
// 允许不同意图有不同的区间边界（运营可调）；动态阈值 threshold 是 auto 的上车门：
// conf 低于阈值时不允许自动回复，最多落到 review（边界审核）。
//
// 口径（F-S108-03）：
//   - [0, BandHandoffUpper)                        → handoff
//   - [BandHandoffUpper, BandFallbackUpper)        → llm_fallback
//   - [BandFallbackUpper, max(BandReviewUpper,T))  → review
//   - [max(BandReviewUpper, T), 1.0]               → auto   （T = threshold）
//
// 以前的实现接收 threshold 却从不读它：Calculate 算出的 VIP/时段/坐席可用度因子
// 只落库不生效，夜间 VIP 高阈值请求仍会按固定 0.75 直接自动回复。
func (c *DynamicThresholdCalculator) DetermineBand(conf, threshold float64, policy *model.ThresholdPolicy) string {
	handoffUpper, fallbackUpper, reviewUpper := 0.40, 0.60, 0.75
	if policy != nil {
		handoffUpper = policy.BandHandoffUpper
		fallbackUpper = policy.BandFallbackUpper
		reviewUpper = policy.BandReviewUpper
	}
	if conf < handoffUpper {
		return dto.BandHandoff
	}
	if conf < fallbackUpper {
		return dto.BandLLMFallback
	}
	if conf < reviewUpper {
		return dto.BandReview
	}
	// 固定 band 已到 auto 区间，但动态阈值更高时降级为 review：
	// threshold 的语义就是"低于它不要自动回"。
	if conf < threshold {
		return dto.BandReview
	}
	return dto.BandAuto
}

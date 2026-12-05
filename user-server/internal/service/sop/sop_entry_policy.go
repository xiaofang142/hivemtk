package sop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hivemtk-user/internal/model"
)

const (
	SOPEntryModeOnce     = "once"
	SOPEntryModeCooldown = "cooldown"
	SOPEntryModeAlways   = "always"
)

const (
	SOPErrorClassTransient = "transient"
	SOPErrorClassPermanent = "permanent"
)

const (
	NodeEventGoalAchieved = "goal_achieved"
	NodeEventSkipped      = "skipped"
)

var ErrSOPEntrySuppressed = errors.New("sop entry suppressed by entry_policy")

type SOPEntryPolicy struct {
	Mode         string `json:"mode"`
	CooldownDays int    `json:"cooldown_days,omitempty"`
	GoalExit     string `json:"goal_exit,omitempty"`
}

func DefaultSOPEntryPolicy() SOPEntryPolicy {
	return SOPEntryPolicy{Mode: SOPEntryModeOnce}
}

func ParseSOPEntryPolicy(cfg model.JSONMap) SOPEntryPolicy {
	policy := DefaultSOPEntryPolicy()
	if cfg == nil {
		return policy
	}
	raw, ok := cfg["entry_policy"]
	if !ok || raw == nil {
		return policy
	}
	var m map[string]any
	switch v := raw.(type) {
	case map[string]any:
		m = v
	case string:
		if err := json.Unmarshal([]byte(v), &m); err != nil {
			return policy
		}
	default:
		return policy
	}
	if s, ok := m["mode"].(string); ok && s != "" {
		switch s {
		case SOPEntryModeOnce, SOPEntryModeCooldown, SOPEntryModeAlways:
			policy.Mode = s
		default:
			policy.Mode = SOPEntryModeOnce
		}
	}
	if f, ok := m["cooldown_days"].(float64); ok && f > 0 {
		policy.CooldownDays = int(f)
	} else if i, ok := m["cooldown_days"].(int); ok && i > 0 {
		policy.CooldownDays = i
	}
	if s, ok := m["goal_exit"].(string); ok {
		policy.GoalExit = strings.TrimSpace(s)
	}
	return policy
}

func ValidateSOPEntryPolicy(p SOPEntryPolicy) error {
	switch p.Mode {
	case SOPEntryModeOnce:
	case SOPEntryModeCooldown:
		if p.CooldownDays <= 0 {
			return fmt.Errorf("entry_policy.mode=cooldown 时 cooldown_days 必须为正整数")
		}
	case SOPEntryModeAlways:
	default:
		return fmt.Errorf("entry_policy.mode 非法：%q（支持 once|cooldown|always）", p.Mode)
	}
	return nil
}

func ValidateSOPTriggerConfigEntryPolicy(cfg model.JSONMap) error {
	if cfg == nil {
		return nil
	}
	raw, ok := cfg["entry_policy"]
	if !ok || raw == nil {
		return nil
	}
	return ValidateSOPEntryPolicy(ParseSOPEntryPolicy(cfg))
}

func goalExitAchieved(expr string, data model.JSONMap) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false
	}
	matched, err := SOPEvaluateCompoundCondition(expr, data)
	if err != nil {
		return false
	}
	return matched
}

func (p SOPEntryPolicy) cooldownWindow() time.Duration {
	if p.CooldownDays <= 0 {
		return 0
	}
	return time.Duration(p.CooldownDays) * 24 * time.Hour
}

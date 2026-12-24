package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
)

func m5Session() *model.CustomerSession {
	return &model.CustomerSession{GroupCode: "douyin", Priority: 1}
}

func m5Agents() []AgentInfo {
	t0 := time.Date(2026, 8, 26, 10, 0, 0, 0, time.UTC)
	return []AgentInfo{
		{AgentID: 1, AgentName: "A1", Online: true, ActiveSess: 3, Capacity: 10, LastAssign: t0.Add(2 * time.Hour)},
		{AgentID: 2, AgentName: "A2", Online: true, ActiveSess: 9, Capacity: 10, LastAssign: t0},
		{AgentID: 3, AgentName: "A3", Online: true, ActiveSess: 1, Capacity: 10, LastAssign: t0.Add(1 * time.Hour)},
	}
}

func TestAssignWithStrategy_RoundRobinRotation(t *testing.T) {
	svc := NewAssignmentService()
	d, err := svc.AssignWithStrategy(context.Background(), m5Session(), m5Agents(), "round_robin")
	if err != nil {
		t.Fatalf("AssignWithStrategy(round_robin): %v", err)
	}
	if d.Strategy != string(StrategyRoundRobin) {
		t.Errorf("Strategy = %q, want round_robin", d.Strategy)
	}
	if d.AgentID != 2 {
		t.Errorf("AgentID = %d, want 2（LastAssign 最早的坐席）", d.AgentID)
	}
}

func TestAssignWithStrategy_RoundRobinSkipsFull(t *testing.T) {
	svc := NewAssignmentService()
	candidates := []AgentInfo{
		{AgentID: 1, Online: true, ActiveSess: 10, Capacity: 10, LastAssign: time.Time{}},
		{AgentID: 2, Online: true, ActiveSess: 0, Capacity: 5, LastAssign: time.Now()},
	}
	d, err := svc.AssignWithStrategy(context.Background(), m5Session(), candidates, "round_robin")
	if err != nil {
		t.Fatalf("AssignWithStrategy: %v", err)
	}
	if d.AgentID != 2 {
		t.Errorf("AgentID = %d, want 2（满载坐席应被跳过）", d.AgentID)
	}
}

func TestResolveAutoAssignMode_ManualExplicitError(t *testing.T) {
	if _, err := ResolveAutoAssignMode("manual"); !errors.Is(err, ErrManualAssignNotAllowed) {
		t.Errorf("manual 应返回 ErrManualAssignNotAllowed, got %v", err)
	}
}

func TestResolveAutoAssignMode_UnknownStrategyRejected(t *testing.T) {
	for _, bad := range []string{"random", "least-busy", "ROUND_ROBIN ", "auto_assign"} {
		if _, err := ResolveAutoAssignMode(bad); !errors.Is(err, ErrUnknownAssignStrategy) {
			t.Errorf("mode=%q 应返回 ErrUnknownAssignStrategy, got %v", bad, err)
		}
	}
}

func TestResolveAutoAssignMode_ValidModes(t *testing.T) {
	cases := map[string]AssignmentStrategy{
		"":            StrategyLeastBusy,
		"least_busy":  StrategyLeastBusy,
		"skill_match": StrategyLeastBusy,
		"owner_route": StrategyLeastBusy,
		"round_robin": StrategyRoundRobin,
	}
	for in, want := range cases {
		got, err := ResolveAutoAssignMode(in)
		if err != nil {
			t.Errorf("mode=%q unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("mode=%q resolved=%q want=%q", in, got, want)
		}
	}
}

func TestAssignWithStrategy_DefaultUnchanged(t *testing.T) {
	svc := NewAssignmentService()
	d, err := svc.AssignWithStrategy(context.Background(), m5Session(), m5Agents(), "")
	if err != nil {
		t.Fatalf("AssignWithStrategy(\"\"): %v", err)
	}
	if d.Strategy != string(StrategySkillMatch) || d.AgentID != 3 {
		t.Errorf("got strategy=%s agent=%d, want skill_match/3", d.Strategy, d.AgentID)
	}
}

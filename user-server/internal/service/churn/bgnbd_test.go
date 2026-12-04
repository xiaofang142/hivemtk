package churn

import (
	"math"
	"testing"
)

var refParams = Params{R: 0.24, Alpha: 4.41, A: 0.79, B: 2.43}

func TestD22_PAliveSemantics(t *testing.T) {
	frequent := PAlive(refParams, 10, 38, 39)
	churned := PAlive(refParams, 1, 1, 39)
	if frequent <= churned {
		t.Errorf("高频近期客户 P(alive)=%.3f 应高于沉寂客户 %.3f", frequent, churned)
	}
	if frequent <= 0 || frequent > 1 {
		t.Errorf("P(alive) 应在 (0,1), got %v", frequent)
	}
}

func TestD22_Hyp2F1Converges(t *testing.T) {
	got := hyp2F1(2.5, 1.2, 3.3, 0.5)
	if math.IsNaN(got) || math.IsInf(got, 0) {
		t.Fatalf("2F1 应收敛, got %v", got)
	}

	if got0 := hyp2F1(2.5, 1.2, 3.3, 0); got0 != 1 {
		t.Errorf("2F1(...;0)=1, got %v", got0)
	}
}

func TestD22_CondExpectationMonotonic(t *testing.T) {
	e1 := ConditionalExpectedPurchases(refParams, 2, 20, 39, 10)
	e2 := ConditionalExpectedPurchases(refParams, 2, 20, 39, 30)
	if e2 < e1 {
		t.Errorf("条件期望应随窗口单调不减: E(10)=%.3f E(30)=%.3f", e1, e2)
	}
}

func TestD22_FitConverges(t *testing.T) {
	_ = Params{R: 0.5, Alpha: 5.0, A: 1.2, B: 2.0}

	stats := make([]CustomerStats, 0, 200)
	seed := uint64(42)
	next := func() float64 {
		seed = seed*6364136223846793005 + 1442695040888963407
		return float64(seed>>11) / float64(1<<53)
	}
	for i := 0; i < 200; i++ {
		T := 5 + next()*25
		x := math.Floor(next() * 6)
		tx := T * (0.3 + 0.6*next())
		if x == 0 {
			tx = 0
		}
		stats = append(stats, CustomerStats{X: x, Tx: tx, T: T})
	}
	res := Fit(FitInput{Stats: stats})
	if !res.Converged {
		t.Fatal("拟合应收敛")
	}

	if math.IsNaN(res.Params.R) || math.IsInf(res.Params.R, 0) {
		t.Errorf("参数应有限: %+v", res.Params)
	}
}

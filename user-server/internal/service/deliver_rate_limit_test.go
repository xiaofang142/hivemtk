package service

import (
	"context"
	"testing"
)

func TestDeliverClaimThrottled(t *testing.T) {
	cases := []struct {
		name          string
		recentClaims  int64
		limit         int
		wantThrottled bool
	}{
		{"limit<=0 = 参数侧停用，永不限", 999999, 0, false},
		{"limit 负值同停用", 100, -1, false},
		{"近窗认领数达到阈值 → 拦", 60, 60, true},
		{"近窗认领数超阈值 → 拦", 61, 60, true},
		{"近窗认领数低于阈值 → 放行", 59, 60, false},
		{"零认领 → 放行", 0, 60, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deliverClaimThrottled(tc.recentClaims, tc.limit); got != tc.wantThrottled {
				t.Errorf("deliverClaimThrottled(%d, %d) = %v，期望 %v",
					tc.recentClaims, tc.limit, got, tc.wantThrottled)
			}
		})
	}
}

func TestBridgeDeliverRateLimitPerMin_NotWired_FallsBackToDefault(t *testing.T) {
	SetGlobalForTest(nil)
	t.Cleanup(func() { SetGlobalForTest(nil) })
	if got := BridgeDeliverRateLimitPerMin(context.Background()); got != BridgeDeliverRateLimitDefault {
		t.Errorf("未装配时 = %d，期望默认 %d", got, BridgeDeliverRateLimitDefault)
	}
	if BridgeDeliverRateLimitDefault != 60 {
		t.Errorf("默认值应与架构文档 §4.2 承诺的 60/min 同值，实际 %d", BridgeDeliverRateLimitDefault)
	}
}

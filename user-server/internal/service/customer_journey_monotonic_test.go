package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/cache"
)

// F-S082-04 单调性回归钉子：系统事件（登录/浏览/点击等）只能把客户往漏斗前方推，
// 已经成交的客户再浏览一次页面不得被改回 contact。生产侧守卫在 Transition 里返回
// (nil, nil)（与“已在目标阶段”同幂等语义），本文件把该行为与显式人工回退的放行
// 一并钉住，避免守卫被删或 journeyStageIsRegression 被改成恒 false 后无人发现。

// ① 系统事件回退被守卫静默忽略：不发事件、不改权威阶段、不写回退历史。
func TestJourneySystemEventCannotRegressStage(t *testing.T) {
	ctx := context.Background()
	c := cache.NewMemoryCache()
	svc := NewCustomerJourneyServiceWithCache(c)

	// 先由一个正常的系统事件把客户推进到 won。
	ev, err := svc.Transition(ctx, "cust", StageWon, "system", "", "", nil)
	if err != nil || ev == nil {
		t.Fatalf("前置：推进到 won 应成功并产生事件，got event=%v err=%v", ev, err)
	}

	var before JourneyState
	if err := c.GetJSON(ctx, journeyStateKey("cust"), &before); err != nil {
		t.Fatalf("前置：无法从 cache 读取权威状态: %v", err)
	}
	if before.CurrentStage != StageWon {
		t.Fatalf("前置：权威阶段应为 %s，实际 %s", StageWon, before.CurrentStage)
	}
	historyLen := len(before.StageHistory)

	// 系统事件试图把 won 回退到 contact：守卫应返回 (nil, nil)。
	ignored, err := svc.Transition(ctx, "cust", StageContact, "system", "", "", nil)
	if err != nil {
		t.Fatalf("回退被忽略时不应返回错误: %v", err)
	}
	if ignored != nil {
		t.Fatalf("系统事件回退应被守卫忽略（返回 nil event），实际得到 %+v", ignored)
	}

	// 权威阶段仍是 won —— 不能只看本实例 L1。
	if got := svc.authoritativeStage(ctx, "cust"); got != StageWon {
		t.Errorf("系统事件回退后权威阶段应仍为 %s，实际 %s", StageWon, got)
	}

	// cache 中没有写入回退历史：StageHistory 长度未增加。
	var after JourneyState
	if err := c.GetJSON(ctx, journeyStateKey("cust"), &after); err != nil {
		t.Fatalf("回退后无法从 cache 读取权威状态: %v", err)
	}
	if len(after.StageHistory) != historyLen {
		t.Errorf("回退被忽略时 StageHistory 不应增长：before=%d after=%d",
			historyLen, len(after.StageHistory))
	}
}

// ② 纯函数判定口径：哪些是回退、谁有权显式回退。
func TestJourneyStageRegressionClassification(t *testing.T) {
	t.Run("regression detection", func(t *testing.T) {
		cases := []struct {
			name       string
			from, to   JourneyStage
			regression bool
		}{
			{"won to contact", StageWon, StageContact, true},
			{"quoted to interested", StageQuoted, StageInterested, true},
			{"lead to contact is forward", StageLead, StageContact, false},
			{"sleeping to won is reactivation", StageSleeping, StageWon, false},
			{"unknown stages cannot be compared", StageWon, JourneyStage("never_seen"), false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := journeyStageIsRegression(tc.from, tc.to); got != tc.regression {
					t.Errorf("journeyStageIsRegression(%s, %s) = %v, want %v",
						tc.from, tc.to, got, tc.regression)
				}
			})
		}
	})

	t.Run("explicit regression permission", func(t *testing.T) {
		allowCases := []struct {
			name     string
			source   string
			metadata map[string]any
			allowed  bool
		}{
			{"system event is denied", "system", nil, false},
			{"manual operation is allowed", "manual", nil, true},
			{"explicit allow_regress flag is allowed", "system", map[string]any{"allow_regress": true}, true},
		}
		for _, tc := range allowCases {
			t.Run(tc.name, func(t *testing.T) {
				if got := journeyStageRegressionAllowed(tc.source, tc.metadata); got != tc.allowed {
					t.Errorf("journeyStageRegressionAllowed(%q, %v) = %v, want %v",
						tc.source, tc.metadata, got, tc.allowed)
				}
			})
		}
	})
}

// ③ 守卫没有把人工回退一并钉死：manual 源应正常产生回退事件并改阶段。
func TestJourneyExplicitManualRegressionStillWorks(t *testing.T) {
	ctx := context.Background()
	svc := NewCustomerJourneyServiceWithCache(cache.NewMemoryCache())

	ev, err := svc.Transition(ctx, "cust", StageWon, "system", "", "", nil)
	if err != nil || ev == nil {
		t.Fatalf("前置：推进到 won 应成功并产生事件，got event=%v err=%v", ev, err)
	}

	manualEv, err := svc.Transition(ctx, "cust", StageContact, "manual", "op", "", nil)
	if err != nil {
		t.Fatalf("人工回退不应返回错误: %v", err)
	}
	if manualEv == nil {
		t.Fatal("人工回退应产生事件，守卫不应拦截 manual 源")
	}
	if manualEv.FromStage != StageWon || manualEv.ToStage != StageContact {
		t.Errorf("人工回退事件阶段不对：from=%s to=%s", manualEv.FromStage, manualEv.ToStage)
	}
	if got := svc.authoritativeStage(ctx, "cust"); got != StageContact {
		t.Errorf("人工回退后权威阶段应为 %s，实际 %s", StageContact, got)
	}
}

package trace_learning

import "testing"

func resetInsightMaxLenProvider() {
	insightMaxLenProvider = func() int { return DefaultInsightMaxLen }
}

func TestInsightMaxLenSeam(t *testing.T) {
	t.Cleanup(resetInsightMaxLenProvider)
	resetInsightMaxLenProvider()

	if got := InsightMaxLen(); got != DefaultInsightMaxLen {
		t.Fatalf("未注入 = %d, 期望兜底 %d", got, DefaultInsightMaxLen)
	}
	SetInsightMaxLenProvider(func() int { return 40 })
	if got := InsightMaxLen(); got != 40 {
		t.Fatalf("注入 40 后 = %d", got)
	}
	for _, bad := range []int{0, -1} {
		SetInsightMaxLenProvider(func() int { return bad })
		if got := InsightMaxLen(); got != DefaultInsightMaxLen {
			t.Fatalf("注入 %d 时 = %d, 期望回落 %d", bad, got, DefaultInsightMaxLen)
		}
	}
	SetInsightMaxLenProvider(func() int { return 40 })
	SetInsightMaxLenProvider(nil)
	if got := InsightMaxLen(); got != 40 {
		t.Fatalf("传 nil 后 = %d，期望仍是被注入的 40", got)
	}
}

package service

import (
	"errors"
	"testing"
	"time"
)

func TestSecurityAuditDates_ParseBusinessBoundaries(t *testing.T) {
	previousLocal := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = previousLocal })
	for _, test := range []struct {
		name       string
		startDate  string
		endDate    string
		wantStart  string
		wantBefore string
	}{
		{name: "同日", startDate: "2026-12-01", endDate: "2026-12-01", wantStart: "2026-12-01T00:00:00+08:00", wantBefore: "2026-12-02T00:00:00+08:00"},
		{name: "跨年", startDate: "2026-12-31", endDate: "2027-01-01", wantStart: "2026-12-31T00:00:00+08:00", wantBefore: "2027-01-02T00:00:00+08:00"},
		{name: "闰日", startDate: "2028-02-29", endDate: "2028-02-29", wantStart: "2028-02-29T00:00:00+08:00", wantBefore: "2028-03-01T00:00:00+08:00"},
		{name: "只有开始", startDate: "2026-12-01", wantStart: "2026-12-01T00:00:00+08:00"},
		{name: "只有结束", endDate: "2026-12-01", wantBefore: "2026-12-02T00:00:00+08:00"},
		{name: "无日期"},
	} {
		t.Run(test.name, func(t *testing.T) {
			start, before, err := securityAuditDateBounds(test.startDate, test.endDate)
			if err != nil {
				t.Fatalf("合法日期不应出错: %v", err)
			}
			assertBound := func(bound *time.Time, want string) {
				t.Helper()
				if want == "" {
					if bound != nil {
						t.Fatalf("空日期不应生成边界，实际 %v", bound)
					}
					return
				}
				if bound == nil || bound.Format(time.RFC3339) != want {
					t.Fatalf("业务日边界应为 %s，实际 %v", want, bound)
				}
			}
			assertBound(start, test.wantStart)
			assertBound(before, test.wantBefore)
		})
	}
}

func TestSecurityAuditDates_RejectInvalidBoundaries(t *testing.T) {
	for _, test := range [][2]string{
		{"2026-02-29", ""}, {"", "2026-12-32"}, {"2026-12-02", "2026-12-01"},
		{"2026-12-2", ""}, {"", "2026-12-01T00:00:00Z"}, {"0000-01-01", ""}, {" 2026-12-01", ""},
	} {
		if _, _, err := securityAuditDateBounds(test[0], test[1]); !errors.Is(err, ErrSecurityAuditDateRange) {
			t.Fatalf("非法范围 %v 应返回日期范围错误，实际 %v", test, err)
		}
	}
}

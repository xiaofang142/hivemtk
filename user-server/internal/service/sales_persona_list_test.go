package service

import (
	"math"
	"testing"
	"time"
)

func TestListStaffs_OverallScoreMatchesReport(t *testing.T) {
	db := fa42DB(t)
	now := time.Now()
	const staffID = uint(46)
	fa42Session(t, db, "s46a", "acc46a", staffID, now.AddDate(0, 0, -2))
	fa42Session(t, db, "s46b", "acc46b", staffID, now.AddDate(0, 0, -2))
	customerAt := now.Add(-2 * time.Hour)
	fa42Message(t, db, "s46a", "customer", "cust", customerAt)
	fa42Message(t, db, "s46a", "agent", "46", customerAt.Add(5*time.Second))
	fa42Order(t, db, "acc46a", now.Add(-time.Hour))

	svc := NewSalesPersonaService()
	report, err := svc.BuildReport(fa42Ctx(), staffID)
	if err != nil {
		t.Fatalf("BuildReport: %v", err)
	}
	if report.OverallScore <= 0 {
		t.Fatalf("前置条件失败：样本应产生非零综合分，实际 %+v", report.OverallScore)
	}
	staffs, err := svc.ListStaffs(fa42Ctx())
	if err != nil {
		t.Fatalf("ListStaffs: %v", err)
	}
	var found map[string]any
	for _, row := range staffs {
		if row["staff_id"] == staffID {
			found = row
			break
		}
	}
	if found == nil {
		t.Fatalf("列表缺少员工 %d: %+v", staffID, staffs)
	}
	got, ok := found["overall_score"].(float64)
	if !ok {
		t.Fatalf("列表项必须返回 overall_score，实际 %+v", found)
	}
	if math.Abs(got-report.OverallScore) > 1e-9 {
		t.Fatalf("列表综合分 %.6f 应与详情 %.6f 一致", got, report.OverallScore)
	}
}

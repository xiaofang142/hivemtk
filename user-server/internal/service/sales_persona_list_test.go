package service

import (
	"fmt"
	"math"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"hivemtk-user/internal/model"

	"gorm.io/gorm"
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
	if err := db.WithContext(fa42Ctx()).Create(&model.SOPExecution{
		SOPID: 1, CustomerID: "cust46", SessionID: "s46a", StartedAt: now.Add(-time.Hour),
	}).Error; err != nil {
		t.Fatalf("seed sop execution: %v", err)
	}
	var execution model.SOPExecution
	if err := db.WithContext(fa42Ctx()).Where("session_id = ?", "s46a").First(&execution).Error; err != nil {
		t.Fatalf("query sop execution: %v", err)
	}
	if err := db.WithContext(fa42Ctx()).Create(&model.SOPExecEvent{
		ExecutionID: execution.ID, SOPID: 1, NodeID: "objection-1", NodeType: "objection",
		EventType: "completed", CreatedAt: now.Add(-time.Hour),
	}).Error; err != nil {
		t.Fatalf("seed sop exec event: %v", err)
	}
	if err := db.WithContext(fa42Ctx()).Create(&model.RagSession{
		ID: "rag46", UserID: "46", CreatedAt: now.Add(-time.Hour),
	}).Error; err != nil {
		t.Fatalf("seed rag session: %v", err)
	}

	const secondStaffID = uint(47)
	fa42Session(t, db, "s47a", "acc47a", secondStaffID, now.AddDate(0, 0, -2))
	fa42Session(t, db, "s47b", "acc47b", secondStaffID, now.AddDate(0, 0, -2))
	secondCustomerAt := now.Add(-3 * time.Hour)
	fa42Message(t, db, "s47a", "customer", "cust", secondCustomerAt)
	fa42Message(t, db, "s47a", "agent", "47", secondCustomerAt.Add(5*time.Second))
	fa42Order(t, db, "acc47a", now.Add(-time.Hour))
	prevCustomerAt := now.AddDate(0, 0, -40)
	fa42Session(t, db, "s47prev", "acc47prev", secondStaffID, prevCustomerAt.Add(-time.Hour))
	fa42Message(t, db, "s47prev", "customer", "cust", prevCustomerAt)
	fa42Message(t, db, "s47prev", "agent", "47", prevCustomerAt.Add(50*time.Second))

	svc := NewSalesPersonaService()
	report, err := svc.BuildReport(fa42Ctx(), staffID)
	if err != nil {
		t.Fatalf("BuildReport: %v", err)
	}
	if report.OverallScore <= 0 {
		t.Fatalf("前置条件失败：样本应产生非零综合分，实际 %+v", report.OverallScore)
	}
	if got := fa42Item(report, "response_speed"); got.Status != "ok" || got.Score != 100 || got.Sample != 1 {
		t.Fatalf("response_speed 应为 100 分/样本 1，实际 %+v", got)
	}
	if got := fa42Item(report, "conversion"); got.Status != "ok" || got.Score != 50 || got.Sample != 2 {
		t.Fatalf("conversion 应为 50 分/样本 2，实际 %+v", got)
	}
	if got := fa42Item(report, "satisfaction"); got.Status != "ok" || got.Score != 100 || got.Sample != 2 {
		t.Fatalf("satisfaction 应为 100 分/样本 2，实际 %+v", got)
	}
	if got := fa42Item(report, "followup"); got.Status != "ok" || got.Score != 100 || got.Sample != 2 {
		t.Fatalf("followup 应为 100 分/样本 2，实际 %+v", got)
	}
	if got := fa42Item(report, "sop_usage").Score; got != 5 {
		t.Fatalf("sop_usage 分数期望 5，实际 %v", got)
	}
	if got := fa42Item(report, "knowledge_usage").Score; got != 2 {
		t.Fatalf("knowledge_usage 分数期望 2，实际 %v", got)
	}
	if got := fa42Item(report, "objection_handling").Score; got != 3 {
		t.Fatalf("objection_handling 分数期望 3，实际 %v", got)
	}
	secondReport, err := svc.BuildReport(fa42Ctx(), secondStaffID)
	if err != nil {
		t.Fatalf("BuildReport(47): %v", err)
	}
	if got := fa42Item(secondReport, "response_speed").Trend; got != "up" {
		t.Fatalf("47 响应速度趋势期望 up，实际 %q", got)
	}

	staffs, err := svc.ListStaffs(fa42Ctx())
	if err != nil {
		t.Fatalf("ListStaffs: %v", err)
	}
	found := map[uint]map[string]any{}
	for _, row := range staffs {
		if id, ok := row["staff_id"].(uint); ok {
			found[id] = row
		}
	}
	for _, tc := range []struct {
		staffID uint
		report  *PersonaReport
	}{
		{staffID: staffID, report: report},
		{staffID: secondStaffID, report: secondReport},
	} {
		row := found[tc.staffID]
		if row == nil {
			t.Fatalf("列表缺少员工 %d: %+v", tc.staffID, staffs)
		}
		got, ok := row["overall_score"].(float64)
		if !ok {
			t.Fatalf("列表项必须返回 overall_score，实际 %+v", row)
		}
		if math.Abs(got-tc.report.OverallScore) > 1e-9 {
			t.Fatalf("员工 %d 列表综合分 %.6f 应与详情 %.6f 一致", tc.staffID, got, tc.report.OverallScore)
		}
	}
}

func TestListStaffs_QueryCountStaysConstantWithStaffCount(t *testing.T) {
	db := fa42DB(t)
	now := time.Now()
	const staffCount = 8
	for i := 0; i < staffCount; i++ {
		staffID := uint(60 + i)
		sessionID := fmt.Sprintf("s%d", staffID)
		accountID := fmt.Sprintf("acc%d", staffID)
		fa42Session(t, db, sessionID, accountID, staffID, now.AddDate(0, 0, -2))
		fa42Message(t, db, sessionID, "customer", "cust", now.Add(-2*time.Hour))
		fa42Message(t, db, sessionID, "agent", strconv.FormatUint(uint64(staffID), 10), now.Add(-2*time.Hour+5*time.Second))
		fa42Order(t, db, accountID, now.Add(-time.Hour))
	}

	var queryCount atomic.Int64
	countQuery := func(*gorm.DB) { queryCount.Add(1) }
	if err := db.Callback().Query().Before("gorm:query").Register("test:count_persona_query", countQuery); err != nil {
		t.Fatalf("register query counter: %v", err)
	}
	if err := db.Callback().Row().Before("gorm:row").Register("test:count_persona_row", countQuery); err != nil {
		t.Fatalf("register row counter: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Callback().Query().Remove("test:count_persona_query")
		_ = db.Callback().Row().Remove("test:count_persona_row")
	})

	queryCount.Store(0)
	svc := NewSalesPersonaService()
	staffs, err := svc.ListStaffs(fa42Ctx())
	if err != nil {
		t.Fatalf("ListStaffs: %v", err)
	}
	if len(staffs) != staffCount {
		t.Fatalf("列表员工数期望 %d，实际 %d", staffCount, len(staffs))
	}
	queries := queryCount.Load()
	if queries == 0 {
		t.Fatalf("查询计数回调未生效")
	}
	if queries > 20 {
		t.Fatalf("列表查询次数不应随员工数增长，%d 名员工产生 %d 次查询", staffCount, queries)
	}
	t.Logf("staffCount=%d queries=%d", staffCount, queries)
	for _, row := range staffs {
		staffID, ok := row["staff_id"].(uint)
		if !ok {
			t.Fatalf("列表项缺少 staff_id: %+v", row)
		}
		report, err := svc.BuildReport(fa42Ctx(), staffID)
		if err != nil {
			t.Fatalf("BuildReport(%d): %v", staffID, err)
		}
		got, ok := row["overall_score"].(float64)
		if !ok || math.Abs(got-report.OverallScore) > 1e-9 {
			t.Fatalf("员工 %d 列表综合分 %v 应与详情 %.6f 一致", staffID, row["overall_score"], report.OverallScore)
		}
	}
}

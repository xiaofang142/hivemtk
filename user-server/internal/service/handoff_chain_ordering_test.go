package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestHandoffCheckRules_EscalationFailureLeavesNoDecisionMarker(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	db := testutil.NewTestDB(t, &model.CustomerSession{}, &model.SystemConfigKV{}, &model.HandoffDecisionRecord{})
	svc := NewHandoffChainService().WithDB(db)

	triggered, err := svc.CheckRules(context.Background(), "sess_missing_for_ordering")
	if err != nil {
		t.Fatalf("CheckRules 返回错误: %v", err)
	}
	if len(triggered) != 0 {
		t.Errorf("升级失败却报告触发规则 %v", triggered)
	}

	var decisions int64
	if err := db.Model(&model.HandoffDecisionRecord{}).Count(&decisions).Error; err != nil {
		t.Fatalf("统计决策记录失败: %v", err)
	}
	if decisions != 0 {
		t.Errorf("升级失败仍写了 %d 条决策记录 ⇒ 下一轮会把它当成已应用跳过（F-S017-04 回归）", decisions)
	}
}

func TestHandoffDecisionIDFitsColumn(t *testing.T) {
	id := handoffDecisionID("escalate_24h", "sess_really_long_identifier_that_exceeds_column_width_0123456789")
	if len(id) > 64 || len(id) == 0 {
		t.Fatalf("decision id length = %d, want 1..64", len(id))
	}
	if id != handoffDecisionID("escalate_24h", "sess_really_long_identifier_that_exceeds_column_width_0123456789") {
		t.Fatal("decision id must be deterministic")
	}
	if got := truncateHandoffRunes("abcdef", 3); got != "abc" {
		t.Fatalf("truncateRunes = %q", got)
	}
}

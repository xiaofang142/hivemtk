package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestDashboardFunnelRepository_FixedWindowAndTenant(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageTrace{})
	ctx := tenant.OnlyTenant(context.Background(), 18)
	since := time.Date(2026, 12, 5, 8, 20, 0, 0, time.UTC)
	until := since.Add(time.Hour)
	rows := []model.MessageTrace{
		{TenantID: 18, Node: "ingest", CreatedAt: since, TurnID: "turn", AccountID: "account", GroupCode: "douyin", ConversationID: "conversation", MsgID: "inbound", Status: "ok", Direction: "inbound", Input: `{"content":"customer text"}`},
		{TenantID: 18, Node: "inbox_sync", CreatedAt: until.Add(-time.Microsecond), TurnID: "turn", AccountID: "account", GroupCode: "douyin", ConversationID: "conversation", MsgID: "inbound", Status: "ok", Direction: "inbound"},
		{TenantID: 18, Node: "outbound_enqueue", CreatedAt: since.Add(time.Minute), TurnID: "turn", AccountID: "account", GroupCode: "douyin", ConversationID: "conversation", MsgID: "outbound", Status: "ok", Direction: "outbound", Input: `{"is_ai_reply":true}`, Output: `{"enqueued":true}`},
		{TenantID: 18, Node: "ingest", CreatedAt: since.Add(-time.Microsecond)},
		{TenantID: 18, Node: "ingest", CreatedAt: until},
		{TenantID: 18, Node: "tool_call", CreatedAt: since.Add(time.Minute), SpanKind: model.SpanKindToolCall},
		{TenantID: 18, Node: "inbox_sync", CreatedAt: since.Add(time.Minute), SpanKind: model.SpanKindAgentTurn},
		{TenantID: 19, Node: "ingest", CreatedAt: since, TurnID: "turn"},
	}
	for index := range rows {
		if err := database.WithContext(tenant.OnlyTenant(context.Background(), rows[index].TenantID)).Create(&rows[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewObservabilityDashboardRepository(database).Funnel(ctx, since, until)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("固定半开窗口及单租户应仅返回三条生命周期观测，实际 %+v", got)
	}
	for _, row := range got {
		if row.TenantID != 18 || row.TurnID != "turn" || row.AccountID != "account" || row.CreatedAt.Before(since) || !row.CreatedAt.Before(until) {
			t.Fatalf("仓储必须保留关联键并排除范围外数据，实际 %+v", row)
		}
		if row.Node == "outbound_enqueue" {
			if row.MsgID != "outbound" || row.Input != `{"is_ai_reply":true}` || row.Output != `{"enqueued":true}` {
				t.Fatalf("出站关联及成功证明必须保留，实际 %+v", row)
			}
		} else if row.MsgID != "inbound" || row.Input != "" {
			t.Fatalf("入站应保留消息键且不读取正文，实际 %+v", row)
		}
	}
}

func TestDashboardFunnelRepository_RejectsInvalidScopesAndWindow(t *testing.T) {
	database := testutil.NewTestDB(t, &model.MessageTrace{})
	repo := NewObservabilityDashboardRepository(database)
	confirmed := tenant.OnlyTenant(context.Background(), 18)
	canceled, cancel := context.WithCancel(confirmed)
	cancel()
	since := time.Date(2026, 12, 5, 8, 20, 0, 0, time.UTC)
	for _, scenario := range []struct {
		name  string
		ctx   context.Context
		until time.Time
	}{
		{name: "空上下文", until: since.Add(time.Hour)},
		{name: "系统上下文", ctx: tenant.WithSystemScope(confirmed), until: since.Add(time.Hour)},
		{name: "取消上下文", ctx: canceled, until: since.Add(time.Hour)},
		{name: "空窗口", ctx: confirmed, until: since},
		{name: "反向窗口", ctx: confirmed, until: since.Add(-time.Hour)},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if _, err := repo.Funnel(scenario.ctx, since, scenario.until); err == nil {
				t.Fatal("无效范围必须明确拒绝")
			}
		})
	}
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	if _, err := repo.Funnel(context.Background(), since, since.Add(time.Hour)); err == nil {
		t.Fatal("多租户模式缺租户必须拒绝，不能扫描所有租户")
	}
}

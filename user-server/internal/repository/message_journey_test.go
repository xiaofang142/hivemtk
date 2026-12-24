package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

// 旅程看板的分母必须真读库：链式构造器复用、聚合别名与关键字撞名这类错
// 在纯函数层看不出，只有连库跑一遍才会暴露成「有数据但读成 0」。
func newJourneyRepoFixture(t *testing.T) (*messageJourneyRepo, context.Context, *gorm.DB) {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	db := testutil.NewTestDB(t,
		&model.LeadAnalysisReceipt{}, &model.LeadAnalysisCycle{},
		&model.LeadMiningJudgement{}, &model.Clue{},
		&model.LeadNotifyOutbox{}, &model.MessageHub{},
	)
	ctx := tenant.WithTenantID(context.Background(), 4242)
	return &messageJourneyRepo{db: db}, ctx, db
}

// DiscoverySummary 的三次查询必须各自独立：复用同一个 *gorm.DB 会让第二次
// 查询带上第一次的 created_at 条件，积压被读成 0（线上实际发生过）。
func TestJourneyRepo_DiscoverySummaryReadsBacklogIndependently(t *testing.T) {
	repo, ctx, db := newJourneyRepoFixture(t)

	// 收据：pending 3 + frozen 2；cycle：failed 1。判定记录 4 条（2 命中）。
	for i, state := range []string{"pending", "pending", "pending", "frozen", "frozen"} {
		row := &model.LeadAnalysisReceipt{
			TenantID: 4242, HubID: int64(100 + i), Module: "lead",
			ScopeID: "a:1", State: state,
		}
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("写入收据失败: %v", err)
		}
	}
	if err := db.WithContext(ctx).Create(&model.LeadAnalysisCycle{
		CycleID: "c-failed", TenantID: 4242, ScopeID: "a:1", Status: "failed",
		LeaseToken: "t", LeaseUntil: time.Now(), DueAt: time.Now(),
		ResultJSON: `{"abandoned_reason":"cycle exceeded max age 1h0m0s"}`,
	}).Error; err != nil {
		t.Fatalf("写入失败周期: %v", err)
	}
	for i := 0; i < 4; i++ {
		row := &model.LeadMiningJudgement{
			TenantID: 4242, JudgementID: "j" + string(rune('a'+i)), Matched: i < 2,
		}
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("写入判定记录失败: %v", err)
		}
	}

	judged, matched, backlog, reasons, err := repo.DiscoverySummary(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if judged != 4 || matched != 2 {
		t.Fatalf("判定读数不正确: judged=%d matched=%d", judged, matched)
	}
	if backlog != 6 {
		t.Fatalf("积压必须是 收据5 + 失败周期1 = 6，实际 %d（复用链会让它变成 0）", backlog)
	}
	got := map[string]int64{}
	for _, r := range reasons {
		got[r.Reason] += r.Count
	}
	if got["pending"] != 3 || got["frozen"] != 2 {
		t.Fatalf("收据状态计数不正确: %+v", got)
	}
	if got["cycle exceeded max age 1h0m0s"] != 1 {
		t.Fatalf("失败周期原因必须保留原始句子: %+v", got)
	}
}

// BusSummary 的「缺少分析收据」必须是真缺口：没有收据的可分析消息才算，
// 有收据的一条都不该算。
func TestJourneyRepo_BusSummaryCountsOnlyMessagesWithoutReceipt(t *testing.T) {
	repo, ctx, db := newJourneyRepoFixture(t)

	build := func(msgID string, eligible bool) *model.MessageHub {
		extra := model.JSONMap{}
		if eligible {
			extra["analysis_eligible"] = true
		}
		return &model.MessageHub{
			TenantID: 4242, GroupCode: "personal_wx", AccountID: "10", Direction: "inbound",
			MsgType: "text", Status: "received", MsgID: msgID, Extra: extra,
		}
	}
	withReceipt := build("m-a", true)
	withoutReceiptMsg := build("m-b", true)
	plain := build("m-c", false)

	for _, row := range []*model.MessageHub{withReceipt, withoutReceiptMsg, plain} {
		if err := db.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("写入消息失败: %v", err)
		}
	}
	if err := db.WithContext(ctx).Create(&model.LeadAnalysisReceipt{
		TenantID: 4242, HubID: int64(withReceipt.ID), Module: "lead", ScopeID: "a:1", State: "consumed",
	}).Error; err != nil {
		t.Fatalf("写入收据失败: %v", err)
	}

	inbound, eligible, noReceipt, err := repo.BusSummary(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if inbound != 3 || eligible != 2 {
		t.Fatalf("入站/可分析计数不正确: inbound=%d eligible=%d", inbound, eligible)
	}
	if noReceipt != 1 {
		t.Fatalf("只有一条可分析消息缺收据，实际 %d", noReceipt)
	}
}

// S016 P1 修复回归（F-S016-01 / F-S016-02）。
package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

// F-S016-01：列表关键词是 OR 组，必须整体加括号，否则 disable/category/intent
// 只 AND 到最后一个 OR 分支，问题命中行绕过其它过滤条件。
func TestFAQListWithFilter_ORGroupScopedByOtherFilters(t *testing.T) {
	db := testutil.NewTestDB(t, &model.FAQEntry{})
	repo := NewFAQRepository(db)
	ctx := context.Background()

	enabled := true
	disabled := false
	rows := []*model.FAQEntry{
		{Question: "如何申请退款", Answer: "在订单页申请", Category: "aftersale", Intent: "refund", Enabled: &enabled},
		{Question: "退款多久到账", Answer: "1-3 个工作日", Category: "aftersale", Intent: "refund", Enabled: &disabled},
		{Question: "退款常见问题", Answer: "见帮助中心", Category: "faq", Intent: "general", Enabled: &enabled},
		{Question: "如何开发票", Answer: "退款单也能开发票", Category: "invoice", Intent: "invoice", Enabled: &enabled},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed faq: %v", err)
		}
	}

	cases := []struct {
		name   string
		filter FAQListParams
		want   []uint
	}{
		{
			name:   "keyword+enabled=false",
			filter: FAQListParams{Keyword: "退款", Enabled: &disabled, Page: 1, PageSize: 50},
			want:   []uint{rows[1].ID},
		},
		{
			name:   "keyword+category",
			filter: FAQListParams{Keyword: "退款", Category: "aftersale", Page: 1, PageSize: 50},
			want:   []uint{rows[0].ID, rows[1].ID},
		},
		{
			name:   "keyword+intent",
			filter: FAQListParams{Keyword: "退款", Intent: "refund", Page: 1, PageSize: 50},
			want:   []uint{rows[0].ID, rows[1].ID},
		},
		{
			// 仅关键词时 OR 语义必须保留（question 与 answer 都可命中）。
			name:   "keyword-only keeps OR semantics",
			filter: FAQListParams{Keyword: "退款", Page: 1, PageSize: 50},
			want:   []uint{rows[0].ID, rows[1].ID, rows[2].ID, rows[3].ID},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, total, err := repo.ListWithFilter(ctx, tc.filter)
			if err != nil {
				t.Fatalf("ListWithFilter: %v", err)
			}
			if total != int64(len(tc.want)) {
				t.Fatalf("total = %d, want %d", total, len(tc.want))
			}
			if len(got) != len(tc.want) {
				t.Fatalf("rows = %d, want %d", len(got), len(tc.want))
			}
			want := make(map[uint]bool, len(tc.want))
			for _, id := range tc.want {
				want[id] = true
			}
			for _, entry := range got {
				if !want[entry.ID] {
					t.Fatalf("unexpected faq id %d (%q) in result", entry.ID, entry.Question)
				}
			}
		})
	}
}

// F-S016-01：候选集加载的 (agent_id = ? OR agent_id IS NULL) 同样必须加括号，
// 否则 enabled=true 只约束 agent 私有分支，共享的 disabled 行会被选中。
func TestFAQListCandidates_AgentORGroupKeepsEnabled(t *testing.T) {
	db := testutil.NewTestDB(t, &model.FAQEntry{})
	repo := NewFAQRepository(db)
	ctx := context.Background()

	enabled := true
	disabled := false
	agent := uint(42)
	otherAgent := uint(43)
	rows := []*model.FAQEntry{
		{Question: "shared-enabled", Answer: "a", Enabled: &enabled},
		{Question: "shared-disabled", Answer: "a", Enabled: &disabled},
		{Question: "agent-enabled", Answer: "a", Enabled: &enabled, AgentID: &agent},
		{Question: "other-agent", Answer: "a", Enabled: &enabled, AgentID: &otherAgent},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed faq: %v", err)
		}
	}

	got, err := repo.ListCandidates(ctx, agent, 100)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("candidates = %d, want 2 (shared enabled + agent enabled)", len(got))
	}
	for _, entry := range got {
		if entry.Question == "shared-disabled" {
			t.Fatalf("共享禁用 FAQ 不应出现在候选集")
		}
		if entry.Enabled == nil || !*entry.Enabled {
			t.Fatalf("候选集只能包含 enabled=true 的行，%q enabled=%v", entry.Question, entry.Enabled)
		}
	}
}

// F-S016-01：抖音卡片关键词 OR 组加括号后 is_active 仍生效（Count 与 Find 同步）。
func TestDouyinCardGetList_ORGroupScopedByIsActive(t *testing.T) {
	db := testutil.NewTestDB(t, &model.DouyinCard{})
	repo := NewDouyinCardRepository(db)
	ctx := context.Background()

	rows := []*model.DouyinCard{
		{Platform: model.CardPlatformDouyin, Title: "年度好物推荐", IsActive: true},
		{Platform: model.CardPlatformDouyin, Title: "年度好物清仓", IsActive: false},
		{Platform: model.CardPlatformDouyin, Title: "普通卡片", Description: "年度好物详情", IsActive: false},
		{Platform: model.CardPlatformDouyin, Title: "普通卡片二", Tags: "年度好物", IsActive: true},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed card: %v", err)
		}
	}

	active := true
	cards, total, err := repo.GetList(ctx, CardListFilter{Keyword: "年度好物", IsActive: &active, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("GetList(active): %v", err)
	}
	if total != 2 || len(cards) != 2 {
		t.Fatalf("active list = %d (total %d), want 2", len(cards), total)
	}
	for _, card := range cards {
		if !card.IsActive {
			t.Fatalf("is_active=true 过滤失效，返回了 %q", card.Title)
		}
	}

	inactive := false
	cards, total, err = repo.GetList(ctx, CardListFilter{Keyword: "年度好物", IsActive: &inactive, Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("GetList(inactive): %v", err)
	}
	if total != 2 || len(cards) != 2 {
		t.Fatalf("inactive list = %d (total %d), want 2", len(cards), total)
	}
	for _, card := range cards {
		if card.IsActive {
			t.Fatalf("is_active=false 过滤失效，返回了 %q", card.Title)
		}
	}
}

// F-S016-01：仪表盘 status IN (...) 必须整体约束 (last_message_at > ? OR IS NULL)，
// 否则 closed 且从未有消息的会话会被算进在线/AI 处理等状态计数。
func TestDashboardCountSessionsByStatus_ORGroupScopedByStatus(t *testing.T) {
	db := testutil.NewTestDB(t, &model.CustomerSession{})
	repo := NewDashboardStatsRepository(db)
	ctx := context.Background()

	now := time.Now()
	recent := now.Add(-time.Minute)
	stale := now.Add(-48 * time.Hour)
	rows := []*model.CustomerSession{
		{SessionID: "online-null", Status: model.SessionStatusAIHandling},
		{SessionID: "online-recent", Status: model.SessionStatusAIHandling, LastMessageAt: &recent},
		{SessionID: "closed-null", Status: model.SessionStatusClosed},
		{SessionID: "closed-recent", Status: model.SessionStatusClosed, LastMessageAt: &recent},
		{SessionID: "online-stale", Status: model.SessionStatusAIHandling, LastMessageAt: &stale},
	}
	for _, row := range rows {
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed session: %v", err)
		}
	}

	got, err := repo.CountSessionsByStatus(ctx, []model.SessionStatus{model.SessionStatusAIHandling}, now.Add(-time.Hour))
	if err != nil {
		t.Fatalf("CountSessionsByStatus: %v", err)
	}
	// 在线口径 = (状态命中) AND (最近有消息 OR 新会话尚未有消息)：
	// online-null + online-recent = 2；closed-null 必须被状态过滤排除。
	if got != 2 {
		t.Fatalf("count = %d, want 2 (closed-null must not leak into ai_handling)", got)
	}

	closed, err := repo.CountSessionsBySingleStatus(ctx, model.SessionStatusClosed)
	if err != nil {
		t.Fatalf("CountSessionsBySingleStatus: %v", err)
	}
	if closed != 2 {
		t.Fatalf("closed count = %d, want 2", closed)
	}
}

// F-S016-02：GORM UPDATE 会丢弃 Order/Limit，修复后用子查询只翻转最近一行。
func TestFeedbackRecordUpdateCustomerAcceptBySession_OnlyLatestRow(t *testing.T) {
	db := testutil.NewTestDB(t, &model.FeedbackRecordORM{})
	repo := NewFeedbackRecordRepository(db)
	ctx := context.Background()

	seed := func(sessionID string, accept bool) *model.FeedbackRecordORM {
		t.Helper()
		row := &model.FeedbackRecordORM{SessionID: sessionID, CustomerAccept: accept, AIReply: "reply"}
		if err := db.Create(row).Error; err != nil {
			t.Fatalf("seed feedback record: %v", err)
		}
		return row
	}
	older := seed("sess-latest", false)
	newest := seed("sess-latest", false)
	otherSession := seed("sess-other", false)

	n, err := repo.UpdateCustomerAcceptBySession(ctx, "sess-latest")
	if err != nil {
		t.Fatalf("UpdateCustomerAcceptBySession: %v", err)
	}
	if n != 1 {
		t.Fatalf("RowsAffected = %d, want 1 (only the latest row)", n)
	}
	assertAccept := func(id uint, want bool) {
		t.Helper()
		var row model.FeedbackRecordORM
		if err := db.First(&row, id).Error; err != nil {
			t.Fatalf("reload %d: %v", id, err)
		}
		if row.CustomerAccept != want {
			t.Fatalf("record %d customer_accept = %v, want %v", id, row.CustomerAccept, want)
		}
	}
	assertAccept(newest.ID, true)
	assertAccept(older.ID, false)
	assertAccept(otherSession.ID, false)

	// 幂等：没有未接受行时再调用不产生副作用。
	n, err = repo.UpdateCustomerAcceptBySession(ctx, "sess-latest")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if n != 0 {
		t.Fatalf("second RowsAffected = %d, want 0", n)
	}
	// 最近一条已接受后，重复调用不得回头翻转更早的记录。
	assertAccept(newest.ID, true)
	assertAccept(older.ID, false)
	assertAccept(otherSession.ID, false)
}

// F-S016-02：软删除的“最新”行不算最近一条，不能被它挡住仍存活的未接受行。
func TestFeedbackRecordUpdateCustomerAcceptBySession_SkipsSoftDeletedLatest(t *testing.T) {
	db := testutil.NewTestDB(t, &model.FeedbackRecordORM{})
	repo := NewFeedbackRecordRepository(db)
	ctx := context.Background()

	live := &model.FeedbackRecordORM{SessionID: "sess-soft-del", AIReply: "live"}
	if err := db.Create(live).Error; err != nil {
		t.Fatalf("seed live: %v", err)
	}
	deleted := &model.FeedbackRecordORM{SessionID: "sess-soft-del", AIReply: "deleted"}
	if err := db.Create(deleted).Error; err != nil {
		t.Fatalf("seed deleted: %v", err)
	}
	if err := db.Delete(&model.FeedbackRecordORM{}, deleted.ID).Error; err != nil {
		t.Fatalf("soft delete: %v", err)
	}

	n, err := repo.UpdateCustomerAcceptBySession(ctx, "sess-soft-del")
	if err != nil {
		t.Fatalf("UpdateCustomerAcceptBySession: %v", err)
	}
	if n != 1 {
		t.Fatalf("RowsAffected = %d, want 1 (live row)", n)
	}
	var row model.FeedbackRecordORM
	if err := db.First(&row, live.ID).Error; err != nil {
		t.Fatalf("reload live: %v", err)
	}
	if !row.CustomerAccept {
		t.Fatalf("live row should be accepted")
	}
}

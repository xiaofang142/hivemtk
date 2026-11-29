package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
)

func newS015SessionRepo(t *testing.T) (*CustomerSessionRepository, *gorm.DB, context.Context) {
	t.Helper()
	database := testutil.NewTestDB(t, &model.CustomerSession{})
	ctx := tenant.WithTenantID(context.Background(), 1)
	return NewCustomerSessionRepositoryWithDB(database), database, ctx
}

// F-S015-02：PG 的 `ORDER BY last_message_at DESC` 把 NULL 排最前，
// 从未收到消息的新会话会压过刚收到消息的会话，编排器据此复用错会话。
func TestS015ActiveSessionOrderingPrefersMessaged(t *testing.T) {
	repo, database, ctx := newS015SessionRepo(t)
	now := time.Now()
	messagedAt := now.Add(-time.Minute)
	rows := []*model.CustomerSession{
		{
			TenantID: 1, SessionID: "sess-messaged", OneID: "one-1", UserID: "u-1",
			Status: model.SessionStatusPending, LastMessageAt: &messagedAt,
			CreatedAt: now.Add(-30 * time.Minute),
		},
		{
			// 从未收到消息：last_message_at 为 NULL，但 created_at 很新（TTL 内）。
			TenantID: 1, SessionID: "sess-empty", OneID: "one-1", UserID: "u-1",
			Status: model.SessionStatusPending, CreatedAt: now,
		},
	}
	for _, row := range rows {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed session %s: %v", row.SessionID, err)
		}
	}

	got, err := repo.GetActiveByOneID(ctx, "one-1")
	if err != nil {
		t.Fatalf("GetActiveByOneID: %v", err)
	}
	if got == nil || got.SessionID != "sess-messaged" {
		t.Fatalf("GetActiveByOneID 必须返回最近有消息的会话，实际 %+v", got)
	}

	if got, err = repo.GetActiveByUserIDWithin(ctx, "u-1", time.Hour); err != nil {
		t.Fatalf("GetActiveByUserIDWithin: %v", err)
	}
	if got == nil || got.SessionID != "sess-messaged" {
		t.Fatalf("GetActiveByUserIDWithin 必须返回最近有消息的会话，实际 %+v", got)
	}

	// 同款排序的既有函数一并锁住，避免回退。
	if got, err = repo.GetActiveByUserID(ctx, "u-1"); err != nil {
		t.Fatalf("GetActiveByUserID: %v", err)
	}
	if got == nil || got.SessionID != "sess-messaged" {
		t.Fatalf("GetActiveByUserID 必须返回最近有消息的会话，实际 %+v", got)
	}
}

// F-S015-06：批量关闭的 UPDATE 必须重新校验 status/cutoff。
// 在 SELECT 与 UPDATE 之间把会话改成 resolved（模拟新入站/坐席接管），
// 该行不得被关闭。
func TestS015AutoCloseStaleSessionsRechecksState(t *testing.T) {
	repo, database, ctx := newS015SessionRepo(t)
	staleAt := time.Now().Add(-48 * time.Hour)
	freshAt := time.Now().Add(-time.Minute)
	for _, row := range []*model.CustomerSession{
		{
			TenantID: 1, SessionID: "stale-1", Status: model.SessionStatusPending,
			LastMessageAt: &staleAt, CreatedAt: staleAt,
		},
		{
			TenantID: 1, SessionID: "fresh-1", Status: model.SessionStatusPending,
			LastMessageAt: &freshAt, CreatedAt: freshAt,
		},
	} {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed session %s: %v", row.SessionID, err)
		}
	}

	flipped := false
	database.Callback().Update().Before("gorm:update").Register("s015_flip_status_before_autoclose", func(tx *gorm.DB) {
		if _, ok := tx.Statement.Model.(*model.CustomerSession); !ok || flipped {
			return
		}
		flipped = true
		// 独立的 Statement，避免污染正在构建的 UPDATE。
		if err := tx.Session(&gorm.Session{NewDB: true}).
			Exec("UPDATE customer_sessions SET status = ? WHERE session_id = ?",
				string(model.SessionStatusResolved), "stale-1").Error; err != nil {
			t.Errorf("模拟并发状态变更失败: %v", err)
		}
	})

	n, err := repo.AutoCloseStaleSessions(ctx, 24*time.Hour, 10)
	if err != nil {
		t.Fatalf("AutoCloseStaleSessions: %v", err)
	}
	if n != 0 {
		t.Fatalf("状态已变更的会话不得被批量关闭，RowsAffected=%d", n)
	}
	var reloaded model.CustomerSession
	if err := database.WithContext(ctx).Where("session_id = ?", "stale-1").First(&reloaded).Error; err != nil {
		t.Fatalf("reload stale-1: %v", err)
	}
	if reloaded.Status != model.SessionStatusResolved {
		t.Fatalf("会话被强制改写为 %q，期望保留 resolved", reloaded.Status)
	}
	if reloaded.ClosedAt != nil {
		t.Fatalf("会话被误关: closed_at=%v", reloaded.ClosedAt)
	}
}

// F-S015-12：SLA 指标过滤了一个从未写入过的状态 "open"，恒为 0。
func TestS015CountOpenSessionsSince24hUsesRealStatuses(t *testing.T) {
	repo, database, ctx := newS015SessionRepo(t)
	now := time.Now()
	for _, row := range []*model.CustomerSession{
		{TenantID: 1, SessionID: "s-pending", Status: model.SessionStatusPending, CreatedAt: now},
		{TenantID: 1, SessionID: "s-human", Status: model.SessionStatusHumanHandling, CreatedAt: now},
		{TenantID: 1, SessionID: "s-resolved", Status: model.SessionStatusResolved, CreatedAt: now},
		{TenantID: 1, SessionID: "s-legacy-open", Status: model.SessionStatus("open"), CreatedAt: now},
	} {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed session %s: %v", row.SessionID, err)
		}
	}
	n, err := repo.CountOpenSessionsSince24h(ctx)
	if err != nil {
		t.Fatalf("CountOpenSessionsSince24h: %v", err)
	}
	if n != 2 {
		t.Fatalf("进行中会话数=%d，期望 2（pending + human_handling；resolved 与非状态机的 open 不计）", n)
	}
}

// F-S015-10：管理端写操作命中 0 行时不能静默成功。
func TestS015SessionWritesReportMissingRow(t *testing.T) {
	repo, _, ctx := newS015SessionRepo(t)
	const missing = uint(999999)
	if err := repo.AssignAgent(ctx, missing, 7, "agent"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("AssignAgent 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
	if err := repo.UpdateStatus(ctx, missing, model.SessionStatusClosed); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("UpdateStatus 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
	if err := repo.UpdateHandlerType(ctx, missing, model.HandlerTypeHuman); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("UpdateHandlerType 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
	if err := repo.UpdateTags(ctx, "no-such-session", "[]"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("UpdateTags 未命中必须返回 ErrRecordNotFound，实际 %v", err)
	}
}

// F-S015-07：会话工作台列表的排序必须 NULLS LAST 且有 id 兜底，
// 否则 NULL 会话永远占据第一页、翻页在并列行上漂移。
func TestS015SessionListOrderingStable(t *testing.T) {
	repo, database, ctx := newS015SessionRepo(t)
	now := time.Now()
	for _, row := range []*model.CustomerSession{
		{TenantID: 1, SessionID: "s-null", Status: model.SessionStatusPending, CreatedAt: now.Add(-time.Minute)},
		{TenantID: 1, SessionID: "s-messaged", Status: model.SessionStatusPending, LastMessageAt: &now, CreatedAt: now.Add(-2 * time.Minute)},
	} {
		if err := database.WithContext(ctx).Create(row).Error; err != nil {
			t.Fatalf("seed session %s: %v", row.SessionID, err)
		}
	}
	for name, pageFn := range map[string]func() ([]*model.CustomerSession, int64, error){
		"GetByMerchant": func() ([]*model.CustomerSession, int64, error) {
			return repo.GetByMerchant(ctx, "", 1, 1)
		},
		"GetByMerchantForAgent": func() ([]*model.CustomerSession, int64, error) {
			return repo.GetByMerchantForAgent(ctx, "", 1, 1, 7)
		},
	} {
		page, total, err := pageFn()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if total != 2 || len(page) != 1 {
			t.Fatalf("%s: total=%d len=%d", name, total, len(page))
		}
		if page[0].SessionID != "s-messaged" {
			t.Fatalf("%s 第一页返回 %q，NULL last_message_at 必须排在有消息的会话之后", name, page[0].SessionID)
		}
	}
}

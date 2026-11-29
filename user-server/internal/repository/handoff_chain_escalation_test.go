// handoff_chain_escalation_test.go 升级会话的状态域与 CAS 回归（F-S017-01）。
//
// 旧实现写 "escalated" 这个枚举外值：队列/活跃/TTL/自动关闭全部按 model.SessionStatus
// 过滤，升级后的会话反而从人工队列里消失，且永久留在未解决扫描窗内。
// 这组判据钉住：状态必须落在枚举内、升级后仍可被活跃/待分配查询看到，
// 且终态/缺失行必须报错而不是静默成功。
package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestEscalateSession_WritesEnumStatusAndSurfacesInActiveQueues(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	db := testutil.NewTestDB(t, &model.CustomerSession{})
	ctx := context.Background()

	recent := time.Now().Add(-time.Minute)
	if err := db.WithContext(ctx).Create(&model.CustomerSession{
		SessionID:     "sess_escalate_enum",
		UserID:        "u_escalate_enum",
		OneID:         "one_escalate_enum",
		Status:        model.SessionStatusPending,
		Rating:        5,
		CreatedAt:     time.Now().Add(-30 * time.Hour),
		LastMessageAt: &recent,
	}).Error; err != nil {
		t.Fatalf("种会话失败: %v", err)
	}

	r := NewHandoffChainRepositoryWithDB(db)
	if err := r.EscalateSession(ctx, "sess_escalate_enum"); err != nil {
		t.Fatalf("升级会话失败: %v", err)
	}

	var got model.CustomerSession
	if err := db.WithContext(ctx).Where("session_id = ?", "sess_escalate_enum").First(&got).Error; err != nil {
		t.Fatalf("读回会话失败: %v", err)
	}
	if got.Status != model.SessionStatusWaiting {
		t.Fatalf("升级后 status=%q，期望 %q（枚举外状态会让所有队列过滤漏掉它）", got.Status, model.SessionStatusWaiting)
	}

	sessionRepo := NewCustomerSessionRepositoryWithDB(db)
	active, err := sessionRepo.GetActiveByUserID(ctx, "u_escalate_enum")
	if err != nil {
		t.Fatalf("GetActiveByUserID: %v", err)
	}
	if active.SessionID != "sess_escalate_enum" {
		t.Errorf("升级后的会话不再算活跃（拿到 %q）⇒ 下一条入站消息会新开一个会话", active.SessionID)
	}

	pendingUnassigned, err := sessionRepo.CountPendingUnassigned(ctx)
	if err != nil {
		t.Fatalf("CountPendingUnassigned: %v", err)
	}
	if pendingUnassigned != 1 {
		t.Errorf("待分配数=%d，期望 1（升级后的会话必须进入人工待接入池）", pendingUnassigned)
	}

	ids, err := r.ListUnresolvedSessionIDs(ctx, 50)
	if err != nil {
		t.Fatalf("ListUnresolvedSessionIDs: %v", err)
	}
	found := false
	for _, id := range ids {
		if id == "sess_escalate_enum" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("升级后的会话不在未解决扫描集 %v 里 ⇒ cron 不再评估它", ids)
	}
}

func TestEscalateSession_RefusesTerminalAndMissingSessions(t *testing.T) {
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(tenant.ModeOff) })

	db := testutil.NewTestDB(t, &model.CustomerSession{})
	ctx := context.Background()

	resolvedAt := time.Now().Add(-time.Hour)
	if err := db.WithContext(ctx).Create(&model.CustomerSession{
		SessionID:  "sess_already_resolved",
		OneID:      "one_sess_already_resolved",
		Status:     model.SessionStatusResolved,
		Rating:     5,
		CreatedAt:  time.Now().Add(-30 * time.Hour),
		ResolvedAt: &resolvedAt,
	}).Error; err != nil {
		t.Fatalf("种已解决会话失败: %v", err)
	}

	r := NewHandoffChainRepositoryWithDB(db)
	if err := r.EscalateSession(ctx, "sess_already_resolved"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("升级已解决会话返回 err=%v，期望 ErrRecordNotFound", err)
	}

	var got model.CustomerSession
	if err := db.WithContext(ctx).Where("session_id = ?", "sess_already_resolved").First(&got).Error; err != nil {
		t.Fatalf("读回会话失败: %v", err)
	}
	if got.Status != model.SessionStatusResolved {
		t.Errorf("终态被改写：status=%s，期望仍是 resolved", got.Status)
	}
	if got.ResolvedAt == nil {
		t.Error("resolved_at 被清空 ⇒ 终态行变成 status 活跃 + 已解决时刻并存的脏行")
	}

	if err := r.EscalateSession(ctx, "sess_does_not_exist"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("升级不存在的会话返回 err=%v，期望 ErrRecordNotFound（0 行不能当成功）", err)
	}
}

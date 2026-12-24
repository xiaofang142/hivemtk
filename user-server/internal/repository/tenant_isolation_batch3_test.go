package repository

import (
	"context"
	"strconv"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

// message_hub 的 ListByHubQuery 曾完全没有租户谓词：
// 线上实测租户 1 有 778 条，接口返回 785（泄漏 7）。
func TestMessageHubRepository_ListByHubQuery_IsolatesTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.MessageHub{})
	repo := NewMessageHubRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 611)
	ctxB := tenant.WithTenantID(context.Background(), 612)

	for i := 0; i < 3; i++ {
		if err := db.WithContext(ctxA).Create(&model.MessageHub{
			GroupCode: "wecom", AccountID: "own-acc", MsgID: "own-msg-" + strconv.Itoa(i),
			Direction: "inbound", MsgType: "text", Content: "本租户消息",
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 8; i++ {
		if err := db.WithContext(ctxB).Create(&model.MessageHub{
			GroupCode: "wecom", AccountID: "oth-acc", MsgID: "oth-msg-" + strconv.Itoa(i),
			Direction: "inbound", MsgType: "text", Content: "他租户消息",
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.ListByHubQuery(ctxA, HubListQuery{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 3 || len(list) != 3 {
		t.Fatalf("total=%d rows=%d, want 3（本租户 3 条，他租户 8 条不应出现）", total, len(list))
	}
	for _, m := range list {
		if m.TenantID != 611 {
			t.Fatalf("串租户：tenant_id=%d content=%s", m.TenantID, m.Content)
		}
	}
}

// customer_sessions 的 GetByMerchant / GetByMerchantForAgent 曾无租户谓词：
// 线上实测租户 1 有 368 条，接口返回 372（泄漏 4）。
func TestCustomerSessionRepository_ListIsolatesTenant(t *testing.T) {
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() {
		tenant.ResetRegistryForTest()
		tenant.SetMode(tenant.ModeOff)
	})
	db := testutil.NewTestDB(t, &model.CustomerSession{})
	repo := NewCustomerSessionRepositoryWithDB(db)
	ctxA := tenant.WithTenantID(context.Background(), 621)
	ctxB := tenant.WithTenantID(context.Background(), 622)

	for i := 0; i < 4; i++ {
		if err := db.WithContext(ctxA).Create(&model.CustomerSession{
			SessionID: "own-sess-" + strconv.Itoa(i), UserID: "own-" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create A %d: %v", i, err)
		}
	}
	for i := 0; i < 6; i++ {
		if err := db.WithContext(ctxB).Create(&model.CustomerSession{
			SessionID: "oth-sess-" + strconv.Itoa(i), UserID: "other-" + strconv.Itoa(i),
		}).Error; err != nil {
			t.Fatalf("create B %d: %v", i, err)
		}
	}

	list, total, err := repo.GetByMerchant(ctxA, "", 1, 20)
	if err != nil {
		t.Fatalf("GetByMerchant: %v", err)
	}
	if total != 4 || len(list) != 4 {
		t.Fatalf("GetByMerchant total=%d rows=%d, want 4", total, len(list))
	}
	for _, s := range list {
		if s.TenantID != 621 {
			t.Fatalf("串租户：tenant_id=%d user=%s", s.TenantID, s.UserID)
		}
	}

	_, agentTotal, err := repo.GetByMerchantForAgent(ctxA, "", 1, 20, 5)
	if err != nil {
		t.Fatalf("GetByMerchantForAgent: %v", err)
	}
	if agentTotal != 4 {
		t.Fatalf("GetByMerchantForAgent total=%d, want 4", agentTotal)
	}
}

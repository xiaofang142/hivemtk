package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

type inboxStaffStub struct {
	byID   map[uint]*model.SystemUser
	byName map[string]*model.SystemUser
}

func (s *inboxStaffStub) GetByID(_ context.Context, id uint) (*model.SystemUser, error) {
	return s.byID[id], nil
}
func (s *inboxStaffStub) GetByUsername(_ context.Context, name string) (*model.SystemUser, error) {
	return s.byName[name], nil
}

// TestNormalizeAssignToUser 回归人工分配：assigned_to 存 username，API 传数字 user_id 时必须归一；
// 跨租户/停用/未知用户必须拒绝，避免“分配给 2”后 cs01 看不到（2026-11-29 实测 403）。
func TestNormalizeAssignToUser(t *testing.T) {
	user := &model.SystemUser{ID: 2, TenantID: 1, Username: "cs01", Role: "customer_service", Status: 1, Enabled: true}
	svc := &InboxService{staffRepo: &inboxStaffStub{
		byID: map[uint]*model.SystemUser{2: user}, byName: map[string]*model.SystemUser{"cs01": user},
	}}
	ctx := context.Background()
	for _, raw := range []string{"2", "cs01"} {
		got, err := svc.normalizeAssignToUser(ctx, raw)
		if err != nil || got != "cs01" {
			t.Fatalf("assignee %q 应归一为 cs01，实际 %q err=%v", raw, got, err)
		}
	}
	disabled := *user
	disabled.Status = 0
	svc.staffRepo = &inboxStaffStub{byID: map[uint]*model.SystemUser{2: &disabled}}
	if _, err := svc.normalizeAssignToUser(ctx, "2"); err == nil {
		t.Fatal("停用用户不得被分配")
	}
	otherTenant := *user
	otherTenant.TenantID = 2
	svc.staffRepo = &inboxStaffStub{byID: map[uint]*model.SystemUser{2: &otherTenant}}
	if _, err := svc.normalizeAssignToUser(ctx, "2"); err == nil {
		t.Fatal("跨租户用户不得被分配")
	}
	if _, err := svc.normalizeAssignToUser(ctx, "missing"); err == nil {
		t.Fatal("未知用户不得被分配")
	}
}

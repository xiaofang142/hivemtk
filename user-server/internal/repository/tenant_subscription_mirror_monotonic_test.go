package repository

import (
	"context"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestTenantSubscriptionMirrorUpsertIfNotOlder(t *testing.T) {
	db := subSetupDB(t)
	repo := NewTenantSubscriptionMirrorRepositoryWithDB(db)
	base := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	older := base.Add(-time.Hour)
	newer := base.Add(time.Hour)

	cases := []struct {
		name        string
		existing    *model.TenantSubscriptionMirror
		incoming    *model.TenantSubscriptionMirror
		wantWritten bool
		wantPeriod  *time.Time
		wantTrial   *time.Time
		wantStatus  string
	}{
		{
			name:        "首次写入直接落库",
			incoming:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			wantWritten: true, wantPeriod: &base, wantTrial: &base, wantStatus: "active",
		},
		{
			name:        "到期时间倒退拒绝",
			existing:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			incoming:    &model.TenantSubscriptionMirror{Status: "expired", CurrentPeriodEnd: &older, TrialExpiresAt: &base},
			wantWritten: false, wantPeriod: &base, wantTrial: &base, wantStatus: "active",
		},
		{
			name:        "体验期倒退拒绝",
			existing:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			incoming:    &model.TenantSubscriptionMirror{Status: "expired", CurrentPeriodEnd: &base, TrialExpiresAt: &older},
			wantWritten: false, wantPeriod: &base, wantTrial: &base, wantStatus: "active",
		},
		{
			name:        "相同时间接受",
			existing:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			incoming:    &model.TenantSubscriptionMirror{Status: "trial", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			wantWritten: true, wantPeriod: &base, wantTrial: &base, wantStatus: "trial",
		},
		{
			name:        "到期时间前进接受",
			existing:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			incoming:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &newer, TrialExpiresAt: &base},
			wantWritten: true, wantPeriod: &newer, wantTrial: &base, wantStatus: "active",
		},
		{
			name:        "到期时间缺失不覆盖",
			existing:    &model.TenantSubscriptionMirror{Status: "active", CurrentPeriodEnd: &base, TrialExpiresAt: &base},
			incoming:    &model.TenantSubscriptionMirror{Status: "expired", TrialExpiresAt: &base},
			wantWritten: false, wantPeriod: &base, wantTrial: &base, wantStatus: "active",
		},
		{
			name:        "无既有数据时缺失字段可写入",
			incoming:    &model.TenantSubscriptionMirror{Status: "trial", TrialExpiresAt: &base},
			wantWritten: true, wantTrial: &base, wantStatus: "trial",
		},
	}

	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := tenant.WithTenantID(context.Background(), uint(90+i))
			if c.existing != nil {
				if _, err := repo.UpsertIfNotOlder(ctx, c.existing); err != nil {
					t.Fatalf("预置镜像失败: %v", err)
				}
			}
			written, err := repo.UpsertIfNotOlder(ctx, c.incoming)
			if err != nil {
				t.Fatalf("UpsertIfNotOlder: %v", err)
			}
			if written != c.wantWritten {
				t.Fatalf("written = %v, want %v", written, c.wantWritten)
			}
			row, err := repo.Get(ctx)
			if err != nil || row == nil {
				t.Fatalf("回查镜像失败: row=%+v err=%v", row, err)
			}
			if !timePtrEqual(row.CurrentPeriodEnd, c.wantPeriod) {
				t.Fatalf("current_period_end = %v, want %v", row.CurrentPeriodEnd, c.wantPeriod)
			}
			if !timePtrEqual(row.TrialExpiresAt, c.wantTrial) {
				t.Fatalf("trial_expires_at = %v, want %v", row.TrialExpiresAt, c.wantTrial)
			}
			if row.Status != c.wantStatus {
				t.Fatalf("status = %s, want %s", row.Status, c.wantStatus)
			}
		})
	}
}

func timePtrEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

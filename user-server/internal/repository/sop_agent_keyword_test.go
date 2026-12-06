package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSopAgentRepository_List_FilterByKeyword(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPAgent{})
	if err := db.Exec("TRUNCATE TABLE sop_agents RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate sop_agents: %v", err)
	}
	repo := NewSopAgentRepository(db)
	ctx := context.Background()

	seed := []model.SOPAgent{
		{Name: "价格异议 SOP", Description: "客户对价格有异议时的应对策略", Scenario: "sales", IsActive: true},
		{Name: "沉默客户唤醒", Description: "长期未回复客户的二次触达", Scenario: "sales", IsActive: true},
		{Name: "退款流程", Description: "退款申请的标准话术与审批", Scenario: "service", IsActive: false},
	}
	for i := range seed {
		if err := repo.Create(ctx, &seed[i]); err != nil {
			t.Fatalf("create seed %d: %v", i, err)
		}
	}

	cases := []struct {
		name     string
		keyword  string
		wantHits int64
	}{
		{"命中名称", "价格", 1},
		{"命中描述", "退款", 1},
		{"命中多条", "客户", 2},
		{"不可能命中", "zzz_no_match", 0},
		{"空关键词返回全量", "", 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			list, total, err := repo.List(ctx, "", "", tc.keyword, 1, 20)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			if total != tc.wantHits {
				t.Fatalf("keyword=%q total=%d, want %d", tc.keyword, total, tc.wantHits)
			}
			if int64(len(list)) != tc.wantHits {
				t.Fatalf("keyword=%q rows=%d, want %d", tc.keyword, len(list), tc.wantHits)
			}
		})
	}
}

func TestSopAgentRepository_List_IsolatesTenant(t *testing.T) {
	db := testutil.NewTestDB(t, &model.SOPAgent{})
	if err := db.Exec("TRUNCATE TABLE sop_agents RESTART IDENTITY").Error; err != nil {
		t.Fatalf("truncate sop_agents: %v", err)
	}
	repo := NewSopAgentRepository(db)
	ctx := context.Background()

	seed := []model.SOPAgent{
		{TenantID: 1, Name: "本租户 SOP", Scenario: "sales", IsActive: true},
		{TenantID: 2, Name: "他租户 SOP", Scenario: "sales", IsActive: true},
	}
	for i := range seed {
		if err := db.Create(&seed[i]).Error; err != nil {
			t.Fatalf("create seed %d: %v", i, err)
		}
	}

	list, total, err := repo.List(ctx, "", "", "", 1, 20)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 {
		t.Fatalf("total=%d, want 1（只应看到本租户）", total)
	}
	for _, a := range list {
		if a.TenantID != 1 {
			t.Fatalf("串租户：返回了 tenant_id=%d 的记录 %q", a.TenantID, a.Name)
		}
	}
}

package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
)

func TestCustomerDedupe_KeepsNamesWithSortedIDs(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	created := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	customers := []model.Customer{
		{TenantID: 1, ID: "pair-a", UnifiedID: "pair-a", Name: "示例公司", CreatedAt: created},
		{TenantID: 1, ID: "pair-z", UnifiedID: "pair-z", Name: "示例-公司", CreatedAt: created.Add(time.Hour)},
	}
	if err := database.WithContext(ctx).Create(&customers).Error; err != nil {
		t.Fatal(err)
	}
	pairs, err := NewCustomerDedupeService().FindDuplicates(ctx, DedupeScanOptions{Scope: CustomerDataScope{AllAccounts: true, UserID: 7}, NameThreshold: 100})
	if err != nil || len(pairs) != 1 {
		t.Fatalf("候选数 %d，错误 %v", len(pairs), err)
	}
	pair := pairs[0]
	if pair.LeftID != customers[0].ID || pair.LeftName != customers[0].Name || pair.RightID != customers[1].ID || pair.RightName != customers[1].Name {
		t.Fatalf("候选名称与编号不匹配 %+v", pair)
	}
}

func TestCustomerDedupe_ScansAcrossRepositoryPages(t *testing.T) {
	database := setupMultiEntityDedupeDB(t)
	ctx := tenant.WithTenantID(context.Background(), 1)
	createdAt := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	customers := make([]model.Customer, 206)
	for index := range customers {
		customerID := fmt.Sprintf("dedupe-page-%03d", index)
		customers[index] = model.Customer{
			TenantID:        1,
			ID:              customerID,
			UnifiedID:       customerID,
			Name:            fmt.Sprintf("独立客户%03d", index),
			SourceAccountID: "acct-allowed",
			Tags:            "[]",
			ChurnRisk:       "low",
			CreatedAt:       createdAt.Add(time.Duration(index) * time.Minute),
		}
	}
	for _, index := range []int{0, 204, 205} {
		customers[index].Name = "跨页重复客户"
	}
	customers[205].SourceAccountID = "acct-denied"
	if err := database.WithContext(ctx).Create(&customers).Error; err != nil {
		t.Fatalf("创建跨页客户夹具失败: %v", err)
	}

	testCases := []struct {
		name           string
		scope          CustomerDataScope
		maxCustomers   int
		wantPair       bool
		wantCandidates int
	}{
		{
			name:           "全部账号读取跨页候选",
			scope:          CustomerDataScope{AllAccounts: true, UserID: 7},
			maxCustomers:   5000,
			wantPair:       true,
			wantCandidates: 3,
		},
		{
			name:           "全部账号遵守扫描上限",
			scope:          CustomerDataScope{AllAccounts: true, UserID: 7},
			maxCustomers:   200,
			wantCandidates: 1,
		},
		{
			name:           "受限账号读取跨页候选",
			scope:          CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acct-allowed"}},
			maxCustomers:   5000,
			wantPair:       true,
			wantCandidates: 1,
		},
		{
			name:         "受限账号遵守扫描上限",
			scope:        CustomerDataScope{UserID: 7, RestrictedAccounts: true, AccountIDs: []string{"acct-allowed"}},
			maxCustomers: 200,
		},
	}
	service := NewCustomerDedupeService()
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			candidates, err := service.FindDuplicates(ctx, DedupeScanOptions{
				Scope:         testCase.scope,
				MaxCustomers:  testCase.maxCustomers,
				NameThreshold: 100,
			})
			if err != nil {
				t.Fatalf("跨页查重失败: %v", err)
			}
			if len(candidates) != testCase.wantCandidates {
				t.Errorf("候选数量=%d，期望=%d，实际=%+v", len(candidates), testCase.wantCandidates, candidates)
			}
			foundPair := false
			for _, candidate := range candidates {
				if candidate.LeftID == customers[0].ID && candidate.RightID == customers[204].ID {
					foundPair = true
				}
				if testCase.scope.RestrictedAccounts &&
					(candidate.LeftID == customers[205].ID || candidate.RightID == customers[205].ID) {
					t.Errorf("受限账号返回了越权候选: %+v", candidate)
				}
			}
			if foundPair != testCase.wantPair {
				t.Errorf("跨页候选存在=%t，期望=%t", foundPair, testCase.wantPair)
			}
		})
	}
}

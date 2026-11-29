// custom_report_dim_test.go —— F-S051-01 回归：维度白名单必须显式，未知维度报错。
//
// 历史缺陷：users 源把 user_type 与 churn_risk 合并到同一分支，导致「用户类型」
// 报表静默返回流失风险分布；其余源把未知维度静默回落到默认列。本文件锁死两点：
//   1. user_type 绝不返回 churn_risk 的聚合结果（customers 表没有 user_type 列）；
//   2. 四个聚合器的未知维度都返回 ErrReportDimUnsupported，而不是某个默认列。
package repository

import (
	"context"
	"errors"
	"testing"

	sysmodel "hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
)

func TestAggregateUsersByDim_UserTypeNotAliasedToChurnRisk(t *testing.T) {
	db := testutil.NewTestDB(t, &sysmodel.Customer{})
	ctx := context.Background()
	repo := NewCustomReportRepositoryWithDB(db)

	for _, risk := range []string{"low", "low", "high"} {
		if err := db.WithContext(ctx).Create(&sysmodel.Customer{ChurnRisk: risk}).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	rows, err := repo.AggregateUsersByDim(ctx, "user_type", nil, nil)
	if !errors.Is(err, ErrReportDimUnsupported) {
		t.Fatalf("user_type 必须返回 ErrReportDimUnsupported，got rows=%+v err=%v", rows, err)
	}
	if len(rows) != 0 {
		t.Fatalf("user_type 不应返回任何聚合行（更不得复用 churn_risk），got %+v", rows)
	}

	// churn_risk 自身仍必须可用，且分组正确（防止「修掉别名」时把正确维度也删掉）。
	rows, err = repo.AggregateUsersByDim(ctx, "churn_risk", nil, nil)
	if err != nil {
		t.Fatalf("churn_risk 分组失败: %v", err)
	}
	got := map[string]int64{}
	for _, r := range rows {
		got[r.DimValue] = r.Count
	}
	if got["low"] != 2 || got["high"] != 1 {
		t.Fatalf("churn_risk 分组期望 low×2/high×1，got %+v", got)
	}
}

func TestAggregateByDim_UnknownDimensionRejected(t *testing.T) {
	db := testutil.NewTestDB(t,
		&sysmodel.Customer{}, &sysmodel.CustomerSession{},
		&sysmodel.UnifiedMessage{}, &sysmodel.Clue{})
	ctx := context.Background()
	repo := NewCustomReportRepositoryWithDB(db)

	cases := []struct {
		name string
		dim  string
		call func(dim string) error
	}{
		{"sessions", "region", func(dim string) error {
			_, err := repo.AggregateSessionsByDim(ctx, dim, nil, nil)
			return err
		}},
		{"messages", "user_type", func(dim string) error {
			_, err := repo.AggregateMessagesByDim(ctx, dim, nil, nil)
			return err
		}},
		{"clues", "platform", func(dim string) error {
			_, err := repo.AggregateCluesByDim(ctx, dim, nil, nil)
			return err
		}},
		{"users", "source", func(dim string) error {
			_, err := repo.AggregateUsersByDim(ctx, dim, nil, nil)
			return err
		}},
	}
	for _, tc := range cases {
		if err := tc.call(tc.dim); !errors.Is(err, ErrReportDimUnsupported) {
			t.Fatalf("%s 未知维度 %q 期望 ErrReportDimUnsupported，got %v", tc.name, tc.dim, err)
		}
	}
}

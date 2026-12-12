package repository

import (
	"context"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"
)

func TestSecurityAuditDates_RepositoryPaginationAndTenant(t *testing.T) {
	previousMode := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previousMode) })
	database := testutil.NewTestDB(t, &model.SecurityAudit{})
	ctx := tenant.WithTenantID(context.Background(), 751)
	otherCtx := tenant.WithTenantID(context.Background(), 752)
	repo := NewSecurityAuditRepository()
	repo.SetDB(ctx, database)
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("CST", 8*3600))
	end := start.AddDate(0, 0, 1)
	for index, startedAt := range []time.Time{start.Add(-time.Microsecond), start, start.Add(7 * time.Hour), end.Add(-time.Microsecond), end, end.Add(time.Hour)} {
		audit := model.SecurityAudit{AuditName: "日期测试", StartedAt: startedAt, CreatedAt: start.AddDate(0, 0, 10).Add(time.Duration(index) * time.Minute)}
		if err := database.WithContext(ctx).Create(&audit).Error; err != nil {
			t.Fatalf("写入日期记录失败: %v", err)
		}
	}
	if err := database.WithContext(otherCtx).Create(&model.SecurityAudit{AuditName: "其他租户", StartedAt: start, CreatedAt: start}).Error; err != nil {
		t.Fatalf("写入其他租户记录失败: %v", err)
	}
	idsOf := func(rows []model.SecurityAudit) []uint {
		ids := make([]uint, len(rows))
		for index, row := range rows {
			if row.TenantID != 751 {
				t.Fatalf("读取到了其他租户 %d 的记录", row.TenantID)
			}
			ids[index] = row.ID
		}
		return ids
	}
	for _, test := range []struct {
		name   string
		from   *time.Time
		before *time.Time
		want   []uint
	}{
		{name: "同日", from: &start, before: &end, want: []uint{4, 3, 2}},
		{name: "只有起点", from: &start, want: []uint{6, 5, 4, 3, 2}},
		{name: "只有终点", before: &end, want: []uint{4, 3, 2, 1}},
		{name: "清空日期", want: []uint{6, 5, 4, 3, 2, 1}},
		{name: "没有匹配", from: &end, before: &end, want: []uint{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var offsetIDs []uint
			for page := 1; page <= len(test.want)/2+1; page++ {
				rows, total, err := repo.ListByStartedAt(ctx, page, 2, test.from, test.before)
				if err != nil || total != int64(len(test.want)) {
					t.Fatalf("offset 总数应为 %d，实际 %d err=%v", len(test.want), total, err)
				}
				offsetIDs = append(offsetIDs, idsOf(rows)...)
			}
			if !reflect.DeepEqual(append([]uint{}, offsetIDs...), test.want) {
				t.Fatalf("offset 跨页记录应为 %v，实际 %v", test.want, offsetIDs)
			}
			var keysetIDs []uint
			cursor := ""
			for page := 0; page <= len(test.want); page++ {
				rows, total, nextCursor, err := repo.ListKeysetByStartedAt(ctx, cursor, 2, test.from, test.before)
				if err != nil || total != int64(len(test.want)) {
					t.Fatalf("keyset 总数应为 %d，实际 %d err=%v", len(test.want), total, err)
				}
				keysetIDs = append(keysetIDs, idsOf(rows)...)
				if nextCursor == "" {
					break
				}
				if nextCursor == cursor {
					t.Fatal("keyset 游标未前进")
				}
				cursor = nextCursor
			}
			if !reflect.DeepEqual(append([]uint{}, keysetIDs...), test.want) {
				t.Fatalf("keyset 跨页记录应为 %v，实际 %v", test.want, keysetIDs)
			}
		})
	}
	if rows, total, err := repo.ListByStartedAt(context.Background(), 1, 2, &start, &end); err == nil || total != 0 || len(rows) != 0 {
		t.Fatalf("缺租户的 offset 读取应拒绝，实际 rows=%d total=%d err=%v", len(rows), total, err)
	}
	if rows, total, cursor, err := repo.ListKeysetByStartedAt(context.Background(), "", 2, &start, &end); err == nil || total != 0 || len(rows) != 0 || cursor != "" {
		t.Fatalf("缺租户的 keyset 读取应拒绝，实际 rows=%d total=%d err=%v", len(rows), total, err)
	}
	if rows, total, err := repo.ListByStartedAt(otherCtx, 1, 2, &start, &end); err != nil || total != 1 || len(rows) != 1 || rows[0].TenantID != 752 {
		t.Fatalf("其他租户应只能读自身 1 条，实际 rows=%d total=%d err=%v", len(rows), total, err)
	}
}

package service

import (
	"context"
	"reflect"
	"testing"
	"time"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/repository"
)

func retentionTenantMode(t *testing.T, mode tenant.Mode, ids []uint) {
	t.Helper()
	previous := tenant.CurrentMode()
	tenant.SetMode(mode)
	tenant.SetActiveTenantLoader(func(context.Context) ([]uint, error) { return ids, nil })
	t.Cleanup(func() {
		tenant.SetActiveTenantLoader(nil)
		tenant.SetMode(previous)
	})
}

func TestRetentionCleaner_TenantPolicyUsesBoundTenant(t *testing.T) {
	database := setupRetentionSvcTestDB(t)
	retentionTenantMode(t, tenant.ModeOn, []uint{2001, 2002})
	now := time.Now().Truncate(time.Microsecond)
	rows := []model.APILog{
		{ID: 1, TenantID: 2001, CreatedAt: now.AddDate(0, 0, -10)},
		{ID: 2, TenantID: 2001, CreatedAt: now.AddDate(0, 0, -3)},
		{ID: 3, TenantID: 2002, CreatedAt: now.AddDate(0, 0, -10)},
		{ID: 4, TenantID: 2002, CreatedAt: now.AddDate(0, 0, -40)},
	}
	for index := range rows {
		if err := database.WithContext(tenant.WithTenantID(context.Background(), rows[index].TenantID)).Create(&rows[index]).Error; err != nil {
			t.Fatal(err)
		}
	}
	var reads []uint
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), []RetentionSpec{{
		Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 30,
		AutomaticDeletionApproved: true,
		Days: func(ctx context.Context) int {
			tenantID, _ := tenant.FromContext(ctx)
			reads = append(reads, tenantID)
			if tenantID == 2001 {
				return 7
			}
			return 30
		},
	}})
	cleaner.nowFn = func() time.Time { return now }
	results := cleaner.RunOnce(context.Background())
	if !reflect.DeepEqual(reads, []uint{2001, 2002}) {
		t.Fatalf("策略读取未绑定各租户，实际=%v", reads)
	}
	if len(results) != 1 || results[0].Err != nil || results[0].Deleted != 2 {
		t.Fatalf("各租户清理结果错误: %+v", results)
	}
	var survivors []uint
	if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.APILog{}).Order("id").Pluck("id", &survivors).Error; err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(survivors, []uint{2, 3}) {
		t.Fatalf("租户窗口删除集合错误，保留=%v", survivors)
	}
	if repeated := cleaner.RunOnce(context.Background()); len(repeated) != 1 || repeated[0].Err != nil || repeated[0].Deleted != 0 {
		t.Fatalf("同一窗口重复执行不幂等: %+v", repeated)
	}
}

func TestRetentionCleaner_TenantPolicyDefaultTenantIsBound(t *testing.T) {
	database := setupRetentionSvcTestDB(t)
	retentionTenantMode(t, tenant.ModeOff, nil)
	var reads []uint
	cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), []RetentionSpec{{
		Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 30,
		AutomaticDeletionApproved: true,
		Days: func(ctx context.Context) int {
			id, _ := tenant.FromContext(ctx)
			reads = append(reads, id)
			return 30
		},
	}})
	results := cleaner.RunOnce(context.Background())
	if len(results) != 1 || results[0].Err != nil || !reflect.DeepEqual(reads, []uint{tenant.DefaultTenantID}) {
		t.Fatalf("单机模式策略没有显式默认租户: reads=%v results=%+v", reads, results)
	}
}

func TestRetentionCleaner_TenantPolicyRejectsUnsafeContext(t *testing.T) {
	for _, scenario := range []string{"missing_loader", "invalid_tenant", "system_scope", "off_system_scope", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			database := setupRetentionSvcTestDB(t)
			retentionTenantMode(t, tenant.ModeOn, []uint{2001})
			row := model.APILog{CreatedAt: time.Now().AddDate(0, 0, -40)}
			if err := database.WithContext(tenant.WithTenantID(context.Background(), 2001)).Create(&row).Error; err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			switch scenario {
			case "missing_loader":
				tenant.SetActiveTenantLoader(nil)
			case "invalid_tenant":
				tenant.SetActiveTenantLoader(func(context.Context) ([]uint, error) { return []uint{0}, nil })
			case "system_scope":
				ctx = tenant.WithSystemScope(ctx)
			case "off_system_scope":
				tenant.SetMode(tenant.ModeOff)
				ctx = tenant.WithSystemScope(ctx)
			case "cancelled":
				tenant.SetMode(tenant.ModeOff)
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			reads := 0
			cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), []RetentionSpec{{
				Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: 30,
				AutomaticDeletionApproved: true,
				Days:                      func(context.Context) int { reads++; return 30 },
			}})
			results := cleaner.RunOnce(ctx)
			if len(results) != 1 || results[0].Err == nil || results[0].Deleted != 0 || reads != 0 {
				t.Fatalf("不安全上下文未在读取策略前拒绝: reads=%d results=%+v", reads, results)
			}
			var remaining int64
			if err := database.WithContext(tenant.WithSystemScope(context.Background())).Model(&model.APILog{}).Count(&remaining).Error; err != nil {
				t.Fatal(err)
			}
			if remaining != 1 {
				t.Fatalf("拒绝清理后记录丢失: %d", remaining)
			}
		})
	}
}

func TestRetentionCleaner_TenantPolicyRejectsInvalidFallback(t *testing.T) {
	for _, fallback := range []int{0, -1} {
		database := setupRetentionSvcTestDB(t)
		retentionTenantMode(t, tenant.ModeOff, nil)
		if err := database.Create(&model.APILog{CreatedAt: time.Now().Add(-time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
		cleaner := NewRetentionCleaner(repository.NewRetentionCleanupRepoWithDB(database), []RetentionSpec{{
			Table: "api_logs", Model: model.APILog{}, TimeCol: "created_at", DefaultDays: fallback,
			AutomaticDeletionApproved: true,
			Days:                      func(context.Context) int { return 0 },
		}})
		results := cleaner.RunOnce(context.Background())
		if len(results) != 1 || results[0].Err == nil || results[0].Deleted != 0 {
			t.Fatalf("双重无效窗口未拒绝: fallback=%d results=%+v", fallback, results)
		}
		var remaining int64
		if err := database.Model(&model.APILog{}).Count(&remaining).Error; err != nil || remaining != 1 {
			t.Fatalf("无效窗口删除了记录: remaining=%d err=%v", remaining, err)
		}
	}
}

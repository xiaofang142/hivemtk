package repository

import (
	"context"
	"errors"
	"sync"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/testutil"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func TestTenantConfigParam_HistoryBoundaryCannotBeResetOrOverwritten(t *testing.T) {
	for _, operation := range []string{"update", "single-reset", "group-reset"} {
		t.Run(operation, func(t *testing.T) {
			database := testutil.NewTestDB(t, &model.TenantConfigParam{}, &model.TenantConfigParamAuditLog{}, &model.ConfigParam{})
			ctx := tenant.OnlyTenant(context.Background(), 7)
			repo := NewTenantConfigParamRepository(database)
			value := `{"version":1,"phase":"frozen","max_hub_id":"123"}`
			if err := database.WithContext(ctx).Create(&model.TenantConfigParam{TenantID: 7, Group: "smart_cs", Key: "reply_recovery_history_boundary", Value: value}).Error; err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "update":
				if err := repo.UpsertOverride(ctx, 7, "smart_cs", "reply_recovery_history_boundary", `{}`, value, 1); err == nil {
					t.Fatal("generic update must reject immutable boundary")
				}
			case "single-reset":
				if _, err := repo.DeleteOverride(ctx, 7, "smart_cs", "reply_recovery_history_boundary", value, `{}`, 1); err == nil {
					t.Fatal("single reset must reject immutable boundary")
				}
			case "group-reset":
				if _, err := repo.BulkDeleteGroup(ctx, 7, "smart_cs", 1); err != nil {
					t.Fatal(err)
				}
			}
			stored, err := repo.GetByGroupKey(ctx, 7, "smart_cs", "reply_recovery_history_boundary")
			if err != nil || stored == nil || stored.Value != value {
				t.Fatalf("%s changed boundary: %+v %v", operation, stored, err)
			}
		})
	}
}

func TestTenantConfigParam_HistoryBoundaryReadsOnlyTenantOverride(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	if err := database.Create(&model.ConfigParam{Group: ReplyRecoveryHistoryGroup, Key: ReplyRecoveryHistoryKey,
		ValueType: "json", Value: `{"version":1,"phase":"hold","max_hub_id":"0"}`, DefaultValue: "{}"}).Error; err != nil {
		t.Fatal(err)
	}
	repo := NewTenantConfigParamRepository(database)
	if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 7); err != nil || boundary != nil {
		t.Fatalf("不得继承平台边界：%+v %v", boundary, err)
	}
	historyReplyBoundary(t, database, ctx, 701)
	if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 7); err != nil || boundary == nil || boundary.MaxHubID != "701" {
		t.Fatalf("必须读取本租户覆盖行：%+v %v", boundary, err)
	}
	if _, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 8); err == nil {
		t.Fatal("显式租户与上下文不一致必须拒绝")
	}
	if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(tenant.OnlyTenant(context.Background(), 8), 8); err != nil || boundary != nil {
		t.Fatalf("其他租户不得继承本租户覆盖：%+v %v", boundary, err)
	}
	if err := database.Callback().Query().Before("gorm:query").Register("test:history_boundary_read_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "tenant_config_params" {
			tx.AddError(errors.New("override read unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Query().Remove("test:history_boundary_read_failure") })
	if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 7); err == nil || boundary != nil {
		t.Fatalf("读取失败不得当成未配置：%+v %v", boundary, err)
	}
}

func TestTenantConfigParam_HistoryBoundaryRejectsInvalidPersistedValues(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	repo := NewTenantConfigParamRepository(database)
	for _, value := range []string{`{}`, `null`, `{`, `{"version":1,"phase":"frozen","max_hub_id":7}`,
		`{"version":1,"phase":"frozen","max_hub_id":"-1"}`, `{"version":1,"phase":"frozen","max_hub_id":"01"}`,
		`{"version":1,"phase":"frozen","max_hub_id":"9223372036854775808"}`, `{"version":2,"phase":"frozen","max_hub_id":"7"}`,
		`{"version":1,"phase":"open","max_hub_id":"7"}`, `{"version":1,"phase":"hold","max_hub_id":"7"}`} {
		row := model.TenantConfigParam{TenantID: 7, Group: ReplyRecoveryHistoryGroup, Key: ReplyRecoveryHistoryKey, Value: value}
		if err := database.Where("tenant_id = ? AND param_group = ? AND key = ?", 7, row.Group, row.Key).Delete(&model.TenantConfigParam{}).Error; err != nil {
			t.Fatal(err)
		}
		if err := database.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 7); err == nil || boundary != nil {
			t.Fatalf("无效边界 %s 必须拒绝：%+v %v", value, boundary, err)
		}
	}
}

func TestTenantConfigParam_HistoryFreezeUsesTenantMaximumOnceAcrossRestart(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	repo := NewTenantConfigParamRepository(database)
	if _, err := repo.FreezeReplyRecoveryHistory(ctx, 7, 9); err == nil {
		t.Fatal("没有 hold 时不得冻结")
	}
	if boundary, err := repo.HoldReplyRecoveryHistory(ctx, 7, 9); err != nil || boundary.Phase != "hold" {
		t.Fatalf("设置 hold 失败：%+v %v", boundary, err)
	}
	for _, hub := range []model.MessageHub{
		{ID: 701, TenantID: 7, GroupCode: "douyin", AccountID: "account-a", ConversationID: "freeze", MsgID: "old", Direction: "inbound"},
		{ID: 705, TenantID: 7, GroupCode: "douyin", AccountID: "account-a", ConversationID: "freeze", MsgID: "deleted", Direction: "outbound"},
		{ID: 999, TenantID: 8, GroupCode: "douyin", AccountID: "account-b", ConversationID: "other-tenant", MsgID: "other", Direction: "inbound"},
	} {
		if err := database.Create(&hub).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Where("tenant_id = ? AND id = ?", 7, 705).Delete(&model.MessageHub{}).Error; err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for attempt := 0; attempt < 2; attempt++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			boundary, err := NewTenantConfigParamRepository(database).FreezeReplyRecoveryHistory(ctx, 7, 9)
			if err == nil && (boundary == nil || boundary.Phase != "frozen" || boundary.MaxHubID != "705") {
				err = errors.New("wrong tenant maximum")
			}
			results <- err
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Create(&model.MessageHub{ID: 1001, TenantID: 7, GroupCode: "douyin", AccountID: "account-a", ConversationID: "freeze", MsgID: "future", Direction: "inbound"}).Error; err != nil {
		t.Fatal(err)
	}
	restarted := NewTenantConfigParamRepository(database)
	for _, operation := range []func(context.Context, uint, uint) (*ReplyRecoveryHistoryBoundary, error){restarted.HoldReplyRecoveryHistory, restarted.FreezeReplyRecoveryHistory} {
		if boundary, err := operation(ctx, 7, 9); err != nil || boundary.MaxHubID != "705" || boundary.Phase != "frozen" {
			t.Fatalf("重启不得改变已冻结边界：%+v %v", boundary, err)
		}
	}
	var audits int64
	if err := database.Model(&model.TenantConfigParamAuditLog{}).Where("tenant_id = ?", 7).Count(&audits).Error; err != nil || audits != 2 {
		t.Fatalf("重复冻结不得重复追加审计：%d %v", audits, err)
	}
}

func TestTenantConfigParam_HistoryFreezeAuditFailureRetainsHold(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	repo := NewTenantConfigParamRepository(database)
	if _, err := repo.HoldReplyRecoveryHistory(ctx, 7, 9); err != nil {
		t.Fatal(err)
	}
	if err := database.Callback().Create().Before("gorm:create").Register("test:history_freeze_audit_failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "tenant_config_param_audit_logs" {
			tx.AddError(errors.New("audit unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Create().Remove("test:history_freeze_audit_failure") })
	if _, err := repo.FreezeReplyRecoveryHistory(ctx, 7, 9); err == nil {
		t.Fatal("审计失败不得提交冻结")
	}
	if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 7); err != nil || boundary.Phase != "hold" {
		t.Fatalf("冻结失败必须保留 hold：%+v %v", boundary, err)
	}
}

func TestTenantConfigParam_HistoryFreezeCASFailureRetainsHoldAndAudit(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	repo := NewTenantConfigParamRepository(database)
	if _, err := repo.HoldReplyRecoveryHistory(ctx, 7, 9); err != nil {
		t.Fatal(err)
	}
	if err := database.Callback().Update().Before("gorm:update").Register("test:history_freeze_cas", func(tx *gorm.DB) {
		if tx.Statement.Table == "tenant_config_params" {
			tx.Statement.AddClause(clause.Where{Exprs: []clause.Expression{clause.Eq{Column: "param_value", Value: "changed"}}})
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Callback().Update().Remove("test:history_freeze_cas") })
	if _, err := repo.FreezeReplyRecoveryHistory(ctx, 7, 9); !errors.Is(err, ErrReplyRecoveryHistoryBoundary) {
		t.Fatalf("CAS 未命中必须报错：%v", err)
	}
	if boundary, err := repo.ReadReplyRecoveryHistoryBoundary(ctx, 7); err != nil || boundary.Phase != "hold" {
		t.Fatalf("CAS 失败应保留 hold：%+v %v", boundary, err)
	}
	var audits int64
	if err := database.Model(&model.TenantConfigParamAuditLog{}).Where("tenant_id = ?", 7).Count(&audits).Error; err != nil || audits != 1 {
		t.Fatalf("CAS 失败不得追加冻结审计：%d %v", audits, err)
	}
}

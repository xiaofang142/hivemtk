package repository

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestTenantConfigParam_HistoryAuditReadbackChecksBoundaryAndActor(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	repo := NewTenantConfigParamRepository(database)
	hold, err := repo.HoldReplyRecoveryHistory(ctx, 7, 9)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 7, hold, 9); err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 7, hold, 10); err == nil {
		t.Fatal("首次写入审计必须匹配操作者")
	}
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 8, hold, 9); err == nil {
		t.Fatal("审计不得跨租户读取")
	}
	frozen, err := repo.FreezeReplyRecoveryHistory(ctx, 7, 9)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 7, frozen, 9); err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 7, frozen, 0); err != nil {
		t.Fatalf("重复相同调用可核对原操作者审计：%v", err)
	}
	changed := *frozen
	changed.MaxHubID = "1"
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 7, &changed, 0); err == nil {
		t.Fatal("审计 H 与读回 H 不同必须拒绝")
	}
	if err := database.WithContext(ctx).Model(&model.TenantConfigParamAuditLog{}).
		Where("tenant_id = ? AND param_group = ? AND param_key = ? AND action = ?", 7, ReplyRecoveryHistoryGroup, ReplyRecoveryHistoryKey, "history_freeze").
		UpdateColumn("new_value", "invalid").Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.CheckReplyRecoveryHistoryAudit(ctx, 7, frozen, 0); err == nil {
		t.Fatal("无效审计值必须阻断成功输出")
	}
}

func TestTenantConfigParam_HistoryAuditReadbackDoesNotUseOtherKeys(t *testing.T) {
	database, ctx, _ := historyReplyRepositoryFixture(t)
	boundary := &ReplyRecoveryHistoryBoundary{Version: 1, Phase: "frozen", MaxHubID: "0"}
	for _, row := range []model.TenantConfigParamAuditLog{
		{TenantID: 8, ParamGroup: ReplyRecoveryHistoryGroup, ParamKey: ReplyRecoveryHistoryKey, Action: "history_freeze", ActorID: 9},
		{TenantID: 7, ParamGroup: "other", ParamKey: ReplyRecoveryHistoryKey, Action: "history_freeze", ActorID: 9},
		{TenantID: 7, ParamGroup: ReplyRecoveryHistoryGroup, ParamKey: "other", Action: "history_freeze", ActorID: 9},
		{TenantID: 7, ParamGroup: ReplyRecoveryHistoryGroup, ParamKey: ReplyRecoveryHistoryKey, Action: "history_hold", ActorID: 9},
	} {
		row.NewValue = `{"version":1,"phase":"frozen","max_hub_id":"0"}`
		if err := database.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := NewTenantConfigParamRepository(database).CheckReplyRecoveryHistoryAudit(ctx, 7, boundary, 9); err == nil {
		t.Fatal("其他租户、键或动作的审计不能证明本次冻结")
	}
}

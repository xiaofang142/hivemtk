// ai_agent_binding_rebind_test.go 渠道绑定「解绑→重绑 / 换主」回归（F-S013-01/02）。
//
// idx_channel_binding_unique 是普通唯一索引（不含 deleted_at 谓词）：
//   - Delete 只写 deleted_at，键仍被占 ⇒ 重绑同 (channel_type, account_id, chat_id)
//     必须复活软删行，不能直接 INSERT（F-S013-01）；
//   - ReplacePrimaryBinding 先清 is_primary 再 INSERT 同键行，第二次切换必然 23505；
//     必须在事务内就地更新同一行（F-S013-02）。
package repository

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/tenant"

	"gorm.io/gorm"
)

// cabEnsureUniqueBindingIndex 测试库是 AutoMigrate 出来的，模型上没有声明
// idx_channel_binding_unique（生产由 v3.70.0 迁移建表达式唯一索引）。这里补建，
// 否则「同键重复」在测试里根本不会撞约束，回归测试就是空转。
func cabEnsureUniqueBindingIndex(t *testing.T, db *gorm.DB) {
	t.Helper()
	sys := tenant.WithSystemScope(context.Background())
	err := db.WithContext(sys).Exec(
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_channel_binding_unique ` +
			`ON channel_agent_bindings (tenant_id, group_code, account_id, COALESCE(chat_id, ''))`).Error
	if err != nil {
		t.Fatalf("创建绑定唯一索引失败: %v", err)
	}
}

// TestChannelAgentBindingDeleteThenRebindRestoresRow 解绑后重绑同一渠道账号必须成功，
// 且复活原行（唯一键仍是同一行），活行恰好一条。
func TestChannelAgentBindingDeleteThenRebindRestoresRow(t *testing.T) {
	db := cabDB(t)
	cabEnsureUniqueBindingIndex(t, db)
	ctxA := tenant.WithTenantID(context.Background(), cabTenantA)
	repo := NewChannelAgentBindingRepositoryWithDB(db)

	first := cabSeed(t, db, ctxA, 9301, true)
	if err := repo.Delete(ctxA, first.ID); err != nil {
		t.Fatalf("解绑失败: %v", err)
	}

	second := &model.ChannelAgentBinding{
		GroupCode: cabChannelType, AccountID: cabAccountID,
		AgentID: 9302, IsPrimary: boolPtr(true), Enabled: boolPtr(true),
	}
	if err := repo.Create(ctxA, second); err != nil {
		t.Fatalf("解绑后重绑同键失败（软删行仍占唯一键 ⇒ 23505）: %v", err)
	}
	if second.ID != first.ID {
		t.Errorf("重绑应复活软删行 id=%d，实际得到 id=%d（新建行会让旧键继续占位）", first.ID, second.ID)
	}

	var live []model.ChannelAgentBinding
	if err := db.WithContext(ctxA).
		Where("group_code = ? AND account_id = ?", cabChannelType, cabAccountID).
		Find(&live).Error; err != nil {
		t.Fatalf("回读绑定失败: %v", err)
	}
	if len(live) != 1 {
		t.Fatalf("活行数 = %d, want 1", len(live))
	}
	if live[0].AgentID != 9302 || live[0].DeletedAt.Valid {
		t.Errorf("复活行状态不对: agent_id=%d deleted=%v", live[0].AgentID, live[0].DeletedAt.Valid)
	}

	var total int64
	if err := db.WithContext(ctxA).Unscoped().Model(&model.ChannelAgentBinding{}).
		Where("group_code = ? AND account_id = ?", cabChannelType, cabAccountID).
		Count(&total).Error; err != nil {
		t.Fatalf("统计（含软删）失败: %v", err)
	}
	if total != 1 {
		t.Errorf("表内同键行数（含软删）= %d, want 1：应复活而非新增", total)
	}

	primary, err := repo.GetPrimaryByChannelAccount(ctxA, cabChannelType, cabAccountID)
	if err != nil {
		t.Fatalf("查主绑定失败: %v", err)
	}
	if primary == nil || primary.AgentID != 9302 {
		t.Errorf("重绑后主绑定 = %+v, want agent 9302", primary)
	}
}

// TestChannelAgentBindingReplacePrimarySwitchesAgent 第二次及以后的「切换智能体」
// 必须成功：旧主行被就地改绑，而不是清标记后 INSERT 同键（必然 23505）。
func TestChannelAgentBindingReplacePrimarySwitchesAgent(t *testing.T) {
	db := cabDB(t)
	cabEnsureUniqueBindingIndex(t, db)
	ctxA := tenant.WithTenantID(context.Background(), cabTenantA)
	repo := NewChannelAgentBindingRepositoryWithDB(db)

	cabSeed(t, db, ctxA, 9401, true)

	got, err := repo.ReplacePrimaryBinding(ctxA, cabChannelType, cabAccountID, 9402)
	if err != nil {
		t.Fatalf("第一次切换失败: %v", err)
	}
	if got == nil || got.AgentID != 9402 || !flagOrTrue(got.IsPrimary) || !flagOrTrue(got.Enabled) {
		t.Fatalf("第一次切换结果不对: %+v", got)
	}

	got, err = repo.ReplacePrimaryBinding(ctxA, cabChannelType, cabAccountID, 9403)
	if err != nil {
		t.Fatalf("第二次切换失败（清旧主后 INSERT 同键 ⇒ 23505）: %v", err)
	}
	if got == nil || got.AgentID != 9403 || !flagOrTrue(got.IsPrimary) {
		t.Fatalf("第二次切换结果不对: %+v", got)
	}

	var list []model.ChannelAgentBinding
	if err := db.WithContext(ctxA).
		Where("group_code = ? AND account_id = ?", cabChannelType, cabAccountID).
		Find(&list).Error; err != nil {
		t.Fatalf("回读绑定失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("同键行数 = %d, want 1（切换不能留下多行）", len(list))
	}
	if list[0].AgentID != 9403 || !flagOrTrue(list[0].IsPrimary) {
		t.Errorf("切换后行 = %+v, want agent 9403 primary", list[0])
	}
}

// TestChannelAgentBindingCreatePrimaryDuplicateKeepsOldPrimary service.Create 的主绑定
// 路径必须是「清除 + 创建」同一事务：新主撞唯一键时整体回滚，旧主仍在。
func TestChannelAgentBindingCreatePrimaryDuplicateKeepsOldPrimary(t *testing.T) {
	db := cabDB(t)
	cabEnsureUniqueBindingIndex(t, db)
	ctxA := tenant.WithTenantID(context.Background(), cabTenantA)
	repo := NewChannelAgentBindingRepositoryWithDB(db)

	cabSeed(t, db, ctxA, 9501, true)

	err := repo.CreatePrimaryBinding(ctxA, &model.ChannelAgentBinding{
		GroupCode: cabChannelType, AccountID: cabAccountID,
		AgentID: 9502, IsPrimary: boolPtr(true), Enabled: boolPtr(true),
	})
	if err == nil {
		t.Fatal("同键重复创建应报唯一键冲突")
	}
	if !IsDuplicateKeyErr(err) {
		t.Fatalf("期望唯一键错误，实际: %v", err)
	}

	primary, err := repo.GetPrimaryByChannelAccount(ctxA, cabChannelType, cabAccountID)
	if err != nil {
		t.Fatalf("查主绑定失败: %v", err)
	}
	if primary == nil {
		t.Fatal("创建失败后渠道账号没有主绑定：清除动作未随事务回滚")
	}
	if primary.AgentID != 9501 {
		t.Errorf("回滚后主绑定 agent_id=%d, want 9501（旧主必须保留）", primary.AgentID)
	}

	var live []model.ChannelAgentBinding
	if err := db.WithContext(ctxA).
		Where("group_code = ? AND account_id = ?", cabChannelType, cabAccountID).
		Find(&live).Error; err != nil {
		t.Fatalf("回读绑定失败: %v", err)
	}
	if len(live) != 1 {
		t.Errorf("活行数 = %d, want 1", len(live))
	}
}

func TestChannelAgentBindingWriteNormalizesGroupCode(t *testing.T) {
	db := cabDB(t)
	ctxA := tenant.WithTenantID(context.Background(), cabTenantA)
	repo := NewChannelAgentBindingRepositoryWithDB(db)

	binding := &model.ChannelAgentBinding{
		GroupCode: "douyin", AccountID: "acct-normalized-create", AgentID: 9601,
	}
	if err := repo.Create(ctxA, binding); err != nil {
		t.Fatalf("create binding: %v", err)
	}
	if binding.GroupCode != "sagex" {
		t.Fatalf("created group_code = %q, want sagex", binding.GroupCode)
	}
	var stored model.ChannelAgentBinding
	if err := db.WithContext(ctxA).Where("account_id = ? AND group_code = ?", binding.AccountID, "sagex").First(&stored).Error; err != nil {
		t.Fatalf("read stored binding: %v", err)
	}

	replaced, err := repo.ReplacePrimaryBinding(ctxA, "xhs", "acct-normalized-replace", 9602)
	if err != nil {
		t.Fatalf("replace binding: %v", err)
	}
	if replaced == nil || replaced.GroupCode != "sagex" {
		t.Fatalf("replaced group_code = %+v, want sagex", replaced)
	}
}
